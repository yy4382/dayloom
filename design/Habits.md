# Habits（通用行为与状态追踪）模块设计

Habits 是 DayLoom 的通用行为与主观状态追踪引擎。底层抽象为“带值类型、方向与周期规则的追踪项（`Tracker`）”以及“按逻辑日落盘的记录流（`TrackerEntry`）”，不把特定跨模块联动规则硬编码进表结构，而是通过统一的写入接口和人类手动覆盖保护位承接人工记录与外部自动化写入。

---

## 一、需求文档

### 1.1 底层核心原语

1. **三种基础值类型（覆盖正反向习惯、计量与状态打分）**：
   - `boolean`：二元状态（完成/未完成）。配合目标方向 `polarity`（`positive` 正向完成 / `negative` 反向戒除）与 `default_pass`（是否默认未记录即视为达标），干净统一地表达普通打卡与反向戒除（如“不熬夜”“不刷短视频”），无需重复造表。
   - `numeric`：带单位的数值记录（如 `ml`、`分钟`、`杯`）。支持指定达标方向（`at_least` 至少达到 / `at_most` 不超过）以及单日多次写入时的聚合方式（`sum` 累加 / `last` 取最新值）。
   - `rating`：区间整数打分（如 `1` 到 `5`），用于量化精力、情绪、专注度等主观状态。
2. **弹性周期规则**：
   - 支持 `daily`（每日）、`weekly_n`（每周达到 N 天）、`monthly_n`（每月达到 N 天）、`interval`（每间隔 N 天一次）。周期达标状态基于记录动态计算，补录历史记录后统计自动准确更新。
3. **手动覆盖保护（`is_manual_override`）**：
   - 任何一条追踪记录都可以由人类客户端写入，也可以由外部 Agent 或事件订阅者自动写入。
   - 一旦人类手动修改了某追踪项在某个逻辑日的记录，该记录打上 `is_manual_override = true` 标记，后续来自非人类 Actor 的自动化写入必须尊重人工修改，默认跳过覆盖。
4. **全局 ID 引用**：`trackers` 和 `tracker_entries` 均携带 `ref_ids UUID[]`，用于关联其他模块实体（例如把某个学习习惯关联到具体课程任务，或把某次打卡记录关联到触发它的运动记录或消费交易）。

### 1.2 典型上层应用场景（由平台事件总线与外部 Agent 承接）

Habits 底层不硬编码其他模块的指标字段名（如 Health 步数或 Accounting 科目）。跨模块自动打卡统一建立在 [Agent.md](./Agent.md) 定义的领域事件总线之上：

- **健康数据驱动习惯**：外部自动化脚本或轻量事件订阅者监听 `health.daily_updated` 事件，当某日运动时长达到阈值或入睡时间早于设定值时，调用 `log_tracker_entry` 写入对应习惯，并将健康记录 ID 填入 `ref_ids`。
- **消费记录驱动习惯**：监听 `accounting.transaction_created` 事件，当出现特定分类或标签消费（例如咖啡、含糖饮料）时，自动调用 `log_tracker_entry` 累加数值或记录反向破戒，并把交易 ID 写入 `ref_ids`。
- **任务完成推进习惯**：监听 `tasks.task_updated` 事件，当某个目标下的任务变为 `done` 时自动推进关联习惯。

---

## 二、UI/UX 设计

---

## 三、代码架构设计

### 3.1 数据库表结构

```sql
CREATE TABLE trackers (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    group_name TEXT NOT NULL DEFAULT '',
    icon TEXT,
    color TEXT,
    value_type TEXT NOT NULL CHECK (value_type IN ('boolean', 'numeric', 'rating')),
    polarity TEXT NOT NULL DEFAULT 'positive' CHECK (polarity IN ('positive', 'negative')),
    default_pass BOOLEAN NOT NULL DEFAULT FALSE,        -- 未记录时是否默认视为通过（适用于反向戒除）
    -- 周期配置
    schedule_kind TEXT NOT NULL CHECK (schedule_kind IN ('daily', 'weekly_n', 'monthly_n', 'interval')),
    schedule_target INT NOT NULL DEFAULT 1,
    -- 数值与评分配置
    unit TEXT,
    target_value DOUBLE PRECISION,
    target_comparator TEXT CHECK (target_comparator IN ('at_least', 'at_most')),
    numeric_aggregation TEXT NOT NULL DEFAULT 'sum' CHECK (numeric_aggregation IN ('sum', 'last')),
    quick_step DOUBLE PRECISION,
    rating_min INT DEFAULT 1,
    rating_max INT DEFAULT 5,
    sort_order INT NOT NULL DEFAULT 0,
    is_archived BOOLEAN NOT NULL DEFAULT FALSE,
    ref_ids UUID[] NOT NULL DEFAULT '{}',
    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE tracker_entries (
    id UUID PRIMARY KEY,
    tracker_id UUID NOT NULL REFERENCES trackers(id),
    logical_date DATE NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    bool_value BOOLEAN,
    numeric_value DOUBLE PRECISION,
    rating_value INT,
    note TEXT NOT NULL DEFAULT '',
    is_manual_override BOOLEAN NOT NULL DEFAULT FALSE,
    ref_ids UUID[] NOT NULL DEFAULT '{}',
    external_id TEXT,
    created_by_actor_id UUID NOT NULL REFERENCES actors(id),
    updated_by_actor_id UUID NOT NULL REFERENCES actors(id),
    source_kind TEXT NOT NULL,
    source_ref JSONB,
    metadata JSONB NOT NULL DEFAULT '{}',
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_tracker_entries_external_id
    ON tracker_entries (created_by_actor_id, external_id)
    WHERE external_id IS NOT NULL AND deleted_at IS NULL;

CREATE INDEX idx_tracker_entries_date
    ON tracker_entries (tracker_id, logical_date DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_trackers_ref_ids ON trackers USING GIN (ref_ids);
CREATE INDEX idx_tracker_entries_ref_ids ON tracker_entries USING GIN (ref_ids);
```

### 3.2 写入并发与覆盖保护策略

`HabitsService.LogEntry` 在写入或更新记录时执行统一规则：

1. 若写入方 `actor.kind == 'human_client'`，自动标记 `is_manual_override = true`。
2. 若写入方为非人类 Actor（`agent` 或 `automation`），先检查目标 `(tracker_id, logical_date)` 是否已存在 `is_manual_override = true` 的有效记录；若存在则跳过覆盖并返回状态说明，防止自动化任务冲掉人工修正。
3. 对于 `value_type = 'numeric'` 且 `numeric_aggregation = 'sum'` 的追踪项，每次写入追加新行并在查询时实时求和，保留单次记录时间戳并支持撤销单次误操作；其余类型按逻辑日取最新有效值或幂等 Upsert。

### 3.3 核心 API 与 MCP 接口

- `GET /api/v1/habits/trackers` / `POST /api/v1/habits/trackers` / `PATCH /api/v1/habits/trackers/{id}`：追踪项定义管理。
- `POST /api/v1/habits/trackers/{id}/entries`：写入打卡、数值或打分（支持 `external_id` 幂等与 `ref_ids`）。
- `GET /api/v1/habits/daily?date=YYYY-MM-DD`：查询指定逻辑日所有活跃追踪项的聚合值与周期达标状态。
- `GET /api/v1/habits/trackers/{id}/stats?from=...&to=...`：返回区间热力图、周期达标率与趋势序列。
- MCP 工具：`list_trackers`、`create_tracker`、`log_tracker_entry`。
