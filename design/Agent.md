# Agent、事件总线与 MCP 架构设计

本文档定义 DayLoom 的薄 Agent 边界、Actor 身份与权限体系、全链路溯源审计、通用领域事件总线（含 Webhook）以及 MCP Server 协议规范。

---

## 一、需求文档

### 1.1 薄 Agent 边界

- **DayLoom 是结构化环境，不是重型 Agent 编排器**：后端负责提供强类型、幂等、可审计的读写接口与事件通知，不内置外部数据源爬虫（例如定时轮询 GitHub、邮件、日历）或多步 LLM 自主循环。
- **外部 Agent 平等接入**：任何外部 Agent（本地编码助手、定时脚本、手机快捷指令或独立运行的个人 Agent）都通过标准 MCP 协议或 REST API 读写数据，与人类客户端地位完全对等。
- **后端仅保留极薄的无状态加工接口**：仅限直接服务于媒体与文本摄入的可插拔异步处理器（例如语音转文字、文本轻度整理），不越权修改其他业务模块。

### 1.2 身份、权限与信任边界

- **单用户多 Actor 建模**：每个人类客户端（`human_client`）、外部 Agent（`agent`）和自动化适配器（`automation`）均作为独立 Actor 分配令牌。
- **最小权限作用域（Scopes）**：按 `<module>:<action>` 精细授权，包含 `today:read`、`journal:read`、`journal:write`、`tasks:read`、`tasks:write`、`accounting:read`、`accounting:write`、`habits:read`、`habits:write`、`health:read`、`health:write`、`preferences:read`、`preferences:write`、`audit:read`、`audit:revert`。
- **直接写入 + 强制溯源 + 一键撤销**：具备写权限的 Actor 可直接写入正式数据，每次写操作强制写入审计快照。人类可随时按单条或批次一键撤销。

### 1.3 幂等与去重

1. **请求级幂等（`idempotency_key`）**：同一 Actor 重试相同幂等键时直接返回首次结果，支撑客户端离线补传与 Agent 网络重试。
2. **业务级外部去重（`external_id`）**：外部同步方传入稳定外部标识（例如外部事件 ID 或账单流水号），重复提交时按 `(created_by_actor_id, external_id)` 执行幂等更新或跳过。

### 1.4 通用领域事件总线与 Webhook

为了避免在业务模块数据库表里硬编码跨模块联动逻辑，平台提供统一的领域事件能力：

- **标准事件发布**：任何业务实体发生创建、更新、删除或聚合重算时，在事务提交后发出统一结构的领域事件（`event_type`、`module`、`entity_id`、`logical_date`、`actor_id`、`payload`）。
- **两类消费者**：
  1. **进程内轻量订阅者**：用于系统内部的低延迟联动（例如健康样本写入后触发日聚合重算）。
  2. **外部 Webhook 订阅**：用户可配置 Webhook 目标地址与关注的事件类型过滤条件。外部 Agent 或自动化脚本通过订阅事件实现跨模块联动（例如收到 `health.daily_updated` 后按个人规则写入 Habits，或收到 `accounting.transaction_created` 后自动记录咖啡因习惯），保持业务模块彼此零耦合。

---

## 二、UI/UX 设计

---

## 三、代码架构设计

### 3.1 统一领域服务层

REST API 与 MCP Server 仅作为协议传输层，统一经过鉴权、作用域检查与幂等中间件后调用同一套 Go Domain Services：

```mermaid
flowchart TD
    HTTP["REST API Handler\n(HTTP/JSON)"] --> MW["鉴权 + Scope 校验 + 幂等中间件"]
    MCP["MCP Server Handler\n(Streamable HTTP)"] --> MW
    MW --> Ctx["RequestContext\n(ActorID, Scopes, IdempotencyKey, Reason)"]
    Ctx --> Svc["Go Domain Services\n(Journal / Tasks / Accounting / Habits / Health / Today / Preferences)"]
    Svc --> PG[("PostgreSQL\n业务写入 + 审计日志 + Outbox 事件同事务")]
    PG --> Dispatcher["Outbox 事件分发器\n(进程内订阅者 + 外部 Webhook 重试投递)"]
```

### 3.2 MCP Server 协议设计

- **挂载与鉴权**：挂载在 `dayloomd` 的 `/mcp` 路径（Streamable HTTP），通过 `Authorization: Bearer <token>` 识别 Actor 身份。
- **MCP Resources（只读上下文）**：
  - `dayloom://today`：当前逻辑日的 Today 聚合数据。
  - `dayloom://days/{logical_date}`：指定逻辑日的全模块聚合数据。
  - `dayloom://tasks/views`：所有已保存的任务视图及其查询定义。
  - `dayloom://accounting/accounts`：完整会计科目树与账户列表。
  - `dayloom://habits/trackers`：全部活跃追踪项定义与当日状态。
- **MCP Tools（全模块对等读写与视图操作）**：
  - 聚合与配置：`get_day_summary`、`search_records`、`get_preferences`、`update_preference`
  - Journal：`create_journal_card`、`update_journal_card`
  - Tasks：`create_task`、`update_task`、`link_task_parent`、`list_task_views`、`create_task_view`、`update_task_view`、`run_task_view`、`query_tasks`、`get_task_related_entities`
  - Accounting：`create_transaction`、`create_simple_expense`、`void_transaction`、`get_account_balances`、`query_transactions`
  - Habits：`list_trackers`、`create_tracker`、`log_tracker_entry`
  - Health：`query_health_daily`、`query_health_samples`、`query_health_workouts`
  - 审计：`list_recent_audit_events`、`revert_audit_event`

所有写操作 Tool 均接受可选的 `idempotency_key` 与 `reason` 参数，返回结构化 JSON 实体摘要。

### 3.3 数据库表结构

```sql
CREATE TABLE actors (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('human_client', 'agent', 'automation')),
    icon TEXT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE api_tokens (
    id UUID PRIMARY KEY,
    actor_id UUID NOT NULL REFERENCES actors(id),
    token_hash TEXT NOT NULL UNIQUE,
    token_prefix TEXT NOT NULL,
    scopes TEXT[] NOT NULL,
    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE audit_events (
    id UUID PRIMARY KEY,
    actor_id UUID NOT NULL REFERENCES actors(id),
    module TEXT NOT NULL,                   -- journal / tasks / accounting / habits / health / preferences
    action TEXT NOT NULL,                   -- create / update / delete / revert
    entity_type TEXT NOT NULL,
    entity_id UUID NOT NULL,
    reason TEXT,
    before_snapshot JSONB,
    after_snapshot JSONB,
    reverted_by_event_id UUID REFERENCES audit_events(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE idempotency_records (
    actor_id UUID NOT NULL REFERENCES actors(id),
    idempotency_key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_status INT NOT NULL,
    response_body JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (actor_id, idempotency_key)
);

-- 事务性 Outbox 领域事件表（保证业务写入与事件发出原子一致）
CREATE TABLE domain_events (
    id UUID PRIMARY KEY,
    event_type TEXT NOT NULL,               -- 如 'journal.card_created', 'health.daily_updated'
    module TEXT NOT NULL,
    entity_id UUID,
    logical_date DATE,
    actor_id UUID NOT NULL REFERENCES actors(id),
    payload JSONB NOT NULL DEFAULT '{}',
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE webhook_subscriptions (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    target_url TEXT NOT NULL,
    secret_hash TEXT NOT NULL,
    event_types TEXT[] NOT NULL,            -- 订阅的事件类型通配或精确列表
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_events_entity ON audit_events (entity_type, entity_id, created_at DESC);
CREATE INDEX idx_audit_events_actor ON audit_events (actor_id, created_at DESC);
CREATE INDEX idx_domain_events_unpublished ON domain_events (created_at ASC) WHERE published_at IS NULL;
```

### 3.4 撤销（Revert）实现机制

- **常规实体（Journal / Tasks / Habits / Preferences）**：读取 `audit_events.before_snapshot`。原动作为 `create` 时执行软删除；原动作为 `update` 时恢复快照字段，并写入一条 `action = 'revert'` 的审计记录。
- **复式账本（Accounting）**：撤销新建交易时自动生成等额反向红字冲销分录，原交易标记 `voided_by_transaction_id`，保持账本平衡且历史不可篡改。
