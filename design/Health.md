# Health（通用健康数据同步与聚合）模块设计

Health 模块在后端提供标准化的健康离散样本、运动记录与按日聚合统计的幂等增量同步协议；Apple HealthKit 同步桥作为 iOS 端的首个数据源适配器，负责将设备本地健康数据单向只读同步到后端。

---

## 一、需求文档

### 1.1 底层核心原语

1. **与具体厂商解耦的标准化健康模型**：
   - **离散样本（`health_samples`）**：统一承载睡眠阶段、静息心率、心率变异性（HRV SDNN）、体重、体脂率、血氧等按时间点或时间段采样的指标。
   - **运动记录（`health_workouts`）**：统一承载带起止时间、运动类型、时长、距离、消耗热量与平均心率的单次运动会话，支持通过 `ref_ids` 关联其他模块实体。
   - **可重建的日聚合投影（`health_daily_rollups`）**：按 `logical_date` 预计算的每日宽表摘要（含去重步数、活动能量、睡眠各阶段时长、运动总时长、静息心率、HRV、体重），供 Today 页、趋势分析和外部 Agent 低延迟查询，且随时可从原始样本重建。
2. **单向只读幂等增量同步协议**：
   - 以 `(source_provider, external_id)` 作为每条样本与运动记录的唯一去重键，支持批量新增、更新以及删除同步（同步方上报已删除的 `external_id` 列表，后端软删除并重算受影响日期的日聚合）。
   - 每次日聚合重算完成后，向平台领域事件总线发布 `health.daily_updated` 事件。
3. **跨午夜睡眠归属规则**：跨午夜睡眠按结束起床时间（`end_at`）映射归属到起床当天的 `logical_date`，确保当天视图直接展示昨晚的睡眠结果。

### 1.2 首个数据源适配器：iOS Apple HealthKit 同步桥

Apple Health 仅存在于 iOS 设备本地，由 iOS 客户端承担数据源适配器角色，通过标准同步协议向后端上报：

- **首次历史回填**：授权后支持按选定时间范围（默认最近 90 天，可选更长周期）分批上传历史数据。
- **日常自动增量同步**：注册 HealthKit 后台观察者与后台刷新任务，在系统允许的后台窗口和每次打开应用时自动触发增量同步。
- **多设备步数去重**：Apple Watch 与 iPhone 同时计步时，原始样本直接相加会产生重复。iOS 适配器在步数和活动能量等累计型指标上调用 `HKStatisticsCollectionQuery` 获取 HealthKit 去重后的日统计值上报；离散事件（睡眠阶段、运动、HRV、心率、体重）则上报原始样本与原生 UUID 作为 `external_id`。

---

## 二、UI/UX 设计

---

## 三、代码架构设计

### 3.1 增量同步与事件发布流程

```mermaid
sequenceDiagram
    participant Source as 数据源适配器 (如 iOS HealthKit)
    participant API as Go Backend (/health/sync/batch)
    participant PG as PostgreSQL
    participant Bus as 领域事件总线

    Source->>Source: 读取增量变更 (新增/删除 + 去重日统计)
    Source->>API: POST /api/v1/health/sync/batch (带幂等键)
    API->>PG: 按 (source_provider, external_id) Upsert 与软删除
    API->>PG: 重算受影响 logical_date 的 health_daily_rollups
    API->>Bus: 发布 health.daily_updated(logical_date)
    API-->>Source: 200 OK
    Source->>Source: 确认后端成功后持久化本地同步游标 (如 HKQueryAnchor)
```

只有后端返回 `200 OK` 后，数据源适配器才提交本地同步游标（例如 iOS 端的 `HKQueryAnchor`）。中途失败时直接从旧游标重试，后端唯一索引保证幂等。

### 3.2 数据库表结构

```sql
CREATE TABLE health_samples (
    id UUID PRIMARY KEY,
    source_provider TEXT NOT NULL,          -- 数据源适配器标识，如 'apple_health'
    external_id TEXT NOT NULL,              -- 上游原生唯一 ID（如 HealthKit UUID）
    sample_type TEXT NOT NULL,              -- 'sleep_stage', 'hrv_sdnn', 'resting_hr', 'body_mass' 等
    logical_date DATE NOT NULL,
    start_at TIMESTAMPTZ NOT NULL,
    end_at TIMESTAMPTZ NOT NULL,
    numeric_value DOUBLE PRECISION,
    category_value TEXT,
    unit TEXT,
    device_name TEXT,
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_provider, external_id)
);

CREATE TABLE health_workouts (
    id UUID PRIMARY KEY,
    source_provider TEXT NOT NULL,
    external_id TEXT NOT NULL,
    logical_date DATE NOT NULL,
    workout_type TEXT NOT NULL,
    start_at TIMESTAMPTZ NOT NULL,
    end_at TIMESTAMPTZ NOT NULL,
    duration_seconds INT NOT NULL,
    active_energy_kcal DOUBLE PRECISION,
    distance_meters DOUBLE PRECISION,
    avg_heart_rate DOUBLE PRECISION,
    device_name TEXT,
    ref_ids UUID[] NOT NULL DEFAULT '{}',
    metadata JSONB NOT NULL DEFAULT '{}',
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_provider, external_id)
);

-- 可重建的按日聚合读视图
CREATE TABLE health_daily_rollups (
    logical_date DATE PRIMARY KEY,
    steps INT,
    active_energy_kcal DOUBLE PRECISION,
    workout_count INT NOT NULL DEFAULT 0,
    workout_minutes INT NOT NULL DEFAULT 0,
    sleep_total_minutes INT,
    sleep_deep_minutes INT,
    sleep_rem_minutes INT,
    sleep_core_minutes INT,
    sleep_start_at TIMESTAMPTZ,
    sleep_end_at TIMESTAMPTZ,
    resting_hr_avg DOUBLE PRECISION,
    hrv_sdnn_avg DOUBLE PRECISION,
    weight_kg DOUBLE PRECISION,
    last_synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_health_samples_type_date
    ON health_samples (sample_type, logical_date DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_health_workouts_date
    ON health_workouts (logical_date DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_health_workouts_ref_ids ON health_workouts USING GIN (ref_ids);
```

### 3.3 核心 API 与 MCP 接口

- `POST /api/v1/health/sync/batch`：通用健康增量批量同步接口（提交新增样本、运动记录、去重日统计和已删除 `external_id` 列表）。
- `GET /api/v1/health/daily?from=YYYY-MM-DD&to=YYYY-MM-DD`：查询日期区间内的每日健康聚合数据。
- `GET /api/v1/health/samples?type=...&from=...&to=...`：查询原始离散样本明细（如绘制睡眠阶段分布）。
- `GET /api/v1/health/workouts?from=...&to=...`：查询运动记录明细。
- MCP 工具：`query_health_daily`、`query_health_samples`、`query_health_workouts`。
