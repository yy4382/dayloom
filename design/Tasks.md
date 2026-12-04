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

相对日期 token（如 `today`、`today+3d`、`week_end`）在每次执行视图时按当前逻辑日动态求值。

### 3.4 核心 API 与 MCP 接口

- `POST /api/v1/tasks` / `PATCH /api/v1/tasks/{id}` / `DELETE /api/v1/tasks/{id}`：任务增删改。
- `POST /api/v1/tasks/{id}/parents` / `DELETE /api/v1/tasks/{id}/parents/{parent_id}`：维护多对多父子关系。
- `GET /api/v1/tasks/{id}/related`：基于去重后代 ID 集合按 `ref_ids` 检索跨模块关联实体。
- `GET /api/v1/tasks/views` / `POST /api/v1/tasks/views` / `PATCH /api/v1/tasks/views/{id}` / `DELETE /api/v1/tasks/views/{id}`：视图管理。
- `POST /api/v1/tasks/views/{id}/run` 与 `POST /api/v1/tasks/query`：运行保存的视图或执行临时查询。
- MCP 工具：`create_task`、`update_task`、`link_task_parent`、`query_tasks`、`list_task_views`、`create_task_view`、`update_task_view`、`run_task_view`、`get_task_related_entities`。
