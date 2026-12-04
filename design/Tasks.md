# Tasks（任务与项目）模块设计

Tasks 是 DayLoom 的任务与项目管理模块。底层将“项目”与“任务”统一建模为同构实体，配合多对多防环 DAG 嵌套和结构化 Saved Query 视图引擎，同时服务于人类多视角管理、上层聚合页面（如 Today）以及外部 Agent 操作。

---

## 一、需求文档

### 1.1 底层核心原语

1. **项目与任务同构（单一 `Task` 实体）**：
   - 不拆分独立的“项目表”与“任务表”。两者唯一本质差异在于是否存在终点，通过 `lifecycle` 字段表达：
     - `ongoing`（无终止态）：代表持续存在的领域或长期容器（例如“学业”“健康管理”），仅有 `active` 与 `archived` 状态。
     - `finite`（有终止态）：代表有明确终点的项目或具体事项（例如“编译器设计课程”“提交 Lab 2”），具备轻量 GTD 状态：`inbox`、`todo`、`next`、`waiting`、`someday`、`done`、`canceled`。
2. **多对多父子嵌套（DAG）**：
   - 任意 `Task` 可包含多个子 `Task`，也可同时归属于多个父 `Task`（写入时强制防环校验）。
3. **结构化视图引擎（Saved Query Views）**：
   - 视图是持久化存储的结构化查询定义（过滤条件、排序规则、分组方式），不属于某个硬编码页面。
   - 人类客户端与外部 Agent 均可自由创建、修改、删除和执行任意视图。
   - **与 Today 页解耦**：`task_views` 表本身不维护“是否为 Today 视图”的硬编码列。Today 页等上层展示页面仅在全局 `user_preferences`（如 `today.task_view_id`）中引用目标视图 ID。
4. **全局 ID 引用**：通过 `ref_ids UUID[]` 引用任意其他模块实体，同时支持作为被引用对象供其他模块关联。

### 1.2 典型上层应用场景

- **Today 任务清单**：用户或 Agent 将 `user_preferences["today.task_view_id"]` 指向名为“今日待办”的视图，Today 页直接运行该视图并渲染结果。
- **GTD 收集与整理**：新建任务默认落入 `inbox` 状态，通过“收件箱”视图定期整理归类或挂入上层持续领域。
- **按上层领域查看跨模块全貌**：查询某个上层 `Task`（例如 `学业`）时，后端递归展开其去重后的所有后代 `Task` ID 集合，再按 `ref_ids && $ids` 联合检索关联的习惯、日记卡片和记账交易。这是全局 ID 引用上的一个普通查询接口，不改变各模块平级关系。

---

## 二、UI/UX 设计

### 2.1 打开 Tasks 时，先看接下来能做什么

Tasks 默认打开「下一步」，集中显示用户已挑出的可执行事项。页首是列表名，下面直接排任务。左上角的「清单」可切换到收件箱、其他清单或项目。返回原清单时保留滚动位置。在宽屏上，清单目录常驻左侧，两端沿用相同的名称与操作。

| 入口 | 用户来这里做什么 | 列表如何组织 |
| --- | --- | --- |
| 收件箱 | 记下想法，稍后决定怎么处理 | 显示尚待整理的事项，先显示最早收下的。目录在有积压时显示数量。 |
| 下一步 | 选一件现在能动手的事 | 显示状态为「下一步」、计划日已到或未设计划日的任务。临近的截止时间写在对应任务旁。 |
| 计划 | 看将来哪天要做什么 | 按计划日分组显示尚未结束的事项。过去仍未处理的计划归入「此前计划」，保留原日期。 |
| 项目与领域 | 围绕一个目标工作 | 打开后先看直接子项。从共享任务返回时，回到进入它的那个项目。 |
| 其他清单 | 找待办、等待、以后再做或已结束的事项 | 这些清单和用户保存的视图都可从目录进入。常用查询可在筛选结果页命名保存，下次直接打开。 |

### 2.2 记下来，再决定什么时候做

例如，路上想起「给印厂发封面」。在任意清单点新增，键盘焦点直接落在标题上。输入标题即可保存到收件箱，关闭输入框后仍在原来的清单。输入框在保存前显示目的地。在项目内点「添加子任务」则沿用当前项目，新事项保存为该项目的待办。

整理收件箱时，点标题在原位展开任务。标题下先显示备注，再提供「下一步」「安排日期」和「归入项目」。其余属性放在「更多」中。选好项目和日期后，一次确认保存。任务移出收件箱时，下一条补到原位置。单独填写备注或只指定项目时，仍可留在收件箱继续整理。

「计划做」和「必须完成」分开设置。例如周二准备发稿、周五中午截稿，计划列表把任务排在周二，任务行显示「周五 12:00 截止」。把计划推迟到周三只移动列表位置，截止时间仍为周五中午。仅安排日期的收件箱事项转为待办，用户也可明确选为「下一步」。

### 2.3 在列表里完成，也能反悔

一行从左到右为完成按钮、任务标题和必要的日期提示。跨项目清单在标题下用小字标明所属项目，项目内部省略重复的项目名。逾期同时用文字和颜色标明。字号放大时允许标题和日期换行。持续领域用可展开的目录图标，有终点的任务才显示完成按钮。

点标题查看详情，点完成按钮只勾选该项。勾选后短暂保留原行，再从当前清单移除，并提供「撤销」。撤销恢复原状态，重新按当前清单规则排序。完成项目时，若仍有未完成子项，确认框说明子项会保留。共享子项在其他项目中的状态也保持原样。手势操作均可通过可见按钮或辅助功能操作完成，读屏分别朗读任务标题和完成动作。

清空收件箱后显示「收件箱已清空」，可直接回到「下一步」。查询失败时保留上一次读到的列表并提供重试。首次加载失败则显示读取错误。保存失败保留输入与原有归属，勾选失败恢复任务行。只有查询成功且确实没有结果时才显示空清单。

### 2.4 Today 的任务卡片

Today 用一张紧凑卡片展示所选任务视图。卡片标题使用视图名称，下方按视图顺序展示能放下的任务行，点标题进入完整清单。卡片沿用 Tasks 的完成和撤销操作。同一任务出现在卡片和项目中时，两处按同一任务 ID 更新。切换历史日期时，查询中的相对日期以所选逻辑日为基准。界面展示该日期条件下的当前记录，历史状态快照另需数据支持。

---

## 三、代码架构设计

### 3.1 数据库表结构

```sql
CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    lifecycle TEXT NOT NULL DEFAULT 'finite' CHECK (lifecycle IN ('finite', 'ongoing')),
    status TEXT NOT NULL DEFAULT 'inbox'
        CHECK (status IN ('inbox', 'todo', 'next', 'waiting', 'someday', 'done', 'canceled', 'active', 'archived')),
    priority SMALLINT NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 3),
    scheduled_date DATE,
    due_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    tags TEXT[] NOT NULL DEFAULT '{}',
    ref_ids UUID[] NOT NULL DEFAULT '{}',
    external_id TEXT,
    created_by_actor_id UUID NOT NULL REFERENCES actors(id),
    updated_by_actor_id UUID NOT NULL REFERENCES actors(id),
    source_kind TEXT NOT NULL,
    source_ref JSONB,
    metadata JSONB NOT NULL DEFAULT '{}',
    deleted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_task_lifecycle_status CHECK (
        (lifecycle = 'ongoing' AND status IN ('active', 'archived')) OR
        (lifecycle = 'finite' AND status IN ('inbox', 'todo', 'next', 'waiting', 'someday', 'done', 'canceled'))
    )
);

-- 多对多有向无环边表
CREATE TABLE task_edges (
    parent_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    child_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (parent_id, child_id),
    CHECK (parent_id != child_id)
);

-- 通用命名查询视图（不与具体前端页面耦合）
CREATE TABLE task_views (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    query_spec JSONB NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    created_by_actor_id UUID NOT NULL REFERENCES actors(id),
    updated_by_actor_id UUID NOT NULL REFERENCES actors(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_tasks_external_id
    ON tasks (created_by_actor_id, external_id)
    WHERE external_id IS NOT NULL AND deleted_at IS NULL;

CREATE INDEX idx_tasks_status_due ON tasks (status, due_at) WHERE deleted_at IS NULL;
CREATE INDEX idx_tasks_scheduled ON tasks (scheduled_date) WHERE deleted_at IS NULL;
CREATE INDEX idx_tasks_tags ON tasks USING GIN (tags);
CREATE INDEX idx_tasks_ref_ids ON tasks USING GIN (ref_ids);
CREATE INDEX idx_task_edges_child ON task_edges (child_id);
```

### 3.2 DAG 防环与后代去重展开

- **防环校验**：写入 `(parent_id, child_id)` 边前，在事务内执行反向递归 CTE 从 `parent_id` 向上追溯所有祖先；若命中 `child_id` 则返回 `400 Bad Request` 拒绝写入。
- **菱形依赖去重**：执行后代展开查询时使用 `WITH RECURSIVE` 并对结果集做 `DISTINCT id`，避免同一子任务因存在多条祖先路径而被重复统计。

### 3.3 视图查询 DSL（`query_spec`）

`task_views.query_spec` 由强类型 Go 结构体序列化存储，并在服务端编译为参数化 SQL：

```json
{
  "filter": {
    "lifecycles": ["finite"],
    "statuses": ["next", "todo"],
    "ancestor_task_ids": [],
    "include_descendants": true,
    "due_before": "today+3d",
    "scheduled_on_or_before": "today",
    "tags_any": [],
    "has_parent": null,
    "ref_ids_any": []
  },
  "combine": "and",
  "sort": [
    { "field": "due_at", "dir": "asc", "nulls": "last" },
    { "field": "priority", "dir": "desc" }
  ],
  "group_by": "parent",
  "limit": 100
}
```

完整 DSL 的相对日期 token（如 `today`、`today+3d`、`week_end`）在每次执行视图时按当前逻辑日动态求值。

当前接口接受的查询示例如下。它返回所选逻辑日已经可以开始的「下一步」任务。可选的 `parent_id` 将结果限于某个项目的直接子项。

```json
{"name":"可以开始","query_spec":{"statuses":["next"],"available_only":true}}
```

### 3.4 核心 API 与 MCP 接口

- `POST /api/v1/tasks` / `PATCH /api/v1/tasks/{id}` / `DELETE /api/v1/tasks/{id}`：任务增删改。
- `POST /api/v1/tasks/{id}/parents` / `DELETE /api/v1/tasks/{id}/parents/{parent_id}`：维护多对多父子关系。
- `GET /api/v1/tasks/{id}/related`：基于去重后代 ID 集合按 `ref_ids` 检索跨模块关联实体。
- `GET /api/v1/tasks/views` / `POST /api/v1/tasks/views` / `PATCH /api/v1/tasks/views/{id}` / `DELETE /api/v1/tasks/views/{id}`：视图管理。
- `POST /api/v1/tasks/views/{id}/run` 与 `POST /api/v1/tasks/query`：分别为保存视图与临时查询的设计入口。当前通过 `GET /api/v1/tasks` 执行临时筛选，保存视图的运行接口接受 `logical_date`。
- MCP 工具：`create_task`、`update_task`、`link_task_parent`、`query_tasks`、`list_task_views`、`create_task_view`、`update_task_view`、`run_task_view`、`get_task_related_entities`。

### 3.5 客户端接口与适配器

iOS 的 Tasks 和 Today 共用同一份任务集合。正式应用通过 REST 读写 PostgreSQL，SwiftUI 预览使用独立的内存适配器。内置清单和 Today 卡片在客户端按同一逻辑日期筛选任务。自定义清单目前可组合状态、直接父项和「隐藏未来计划」，定义与 Today 所选清单保存在服务端。第 3.3 节中的递归筛选、自定义排序与分组属于后续扩展。跨模块关联已预留可选的客户端接口，具体模块的适配器待接入。

| 接口边界 | 调用方与约定 | 未接入时的行为 |
| --- | --- | --- |
| 任务读写 | 清单与编辑器按任务 ID 读取、创建和修改任务。项目内新建还需提交父项 ID，由服务端保证创建和归属一起成功。写入结果返回任务 ID 和已保存状态。 | 预览适配器在隔离的样例数据上执行同样的读写。正式客户端仅在真实适配器可用时开放编辑。 |
| 清单查询 | Tasks 提交查询定义或保存的视图 ID，以及作为相对日期基准的逻辑日。结果保留服务端排序、分组和任务 ID。 | 预览用同一组任务演示收件箱、下一步和项目间的移动。服务端接入时需支持「计划日为空或已到」以及显式传入的日期基准。 |
| Today 任务卡片 | Today 提供所选逻辑日与配置的视图 ID。Tasks 提供摘要、打开完整清单的目标和任务操作。Tasks 独立运行时无需加载 Today。 | 尚未接入 Tasks 时省略卡片。已配置的视图被删除时显示「重新选择清单」。 |
| 跨模块关联 | 项目详情按需请求关联记录。各模块的适配器返回记录 ID、显示标题和打开目标，任务编辑器只保存引用 ID。 | 没有适配器时隐藏对应入口，保留已有引用。某个模块读取失败时仅在关联区域提供重试，用户仍可操作任务。 |

预览验收可使用同一条「给印厂发封面」贯穿各页。先只填标题保存，再从收件箱将它归入「秋季画册」、选为下一步，并安排到所选逻辑日。项目、下一步清单和配置为该清单的 Today 卡片都应显示同一个任务。在卡片中完成后撤销，三个位置都应恢复。移除跨模块适配器后，仍应能完成这组操作。
