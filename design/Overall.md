# DayLoom 整体设计

DayLoom（日纬）是面向单用户自用的全功能个人生活管理应用。它由一套通用的平台底层能力和五个平级业务模块（Journal、Tasks、Accounting、Habits、Health）组成，通过上层组合视图（例如 Today 页）和跨模块引用编织在一起，同时将人类客户端与外部 Agent 放在同等地位。

每份设计文档均包含三个部分：需求文档、UI/UX 设计、代码架构设计。

## 文档索引

- [Overall.md](./Overall.md)：产品定位、七项平台底层能力、全局数据与配置规范、技术栈、仓库结构与部署方案。
- [Agent.md](./Agent.md)：薄 Agent 边界、Actor 身份与令牌权限、溯源审计与撤销、领域事件总线与 MCP 协议规范。
- [Journal.md](./Journal.md)：独立时间线卡片、通用媒体附件与异步内容加工管线。
- [Tasks.md](./Tasks.md)：项目与任务同构模型、多对多防环 DAG 与通用 Saved Query 视图引擎。
- [Accounting.md](./Accounting.md)：严格平衡的复式记账内核、多币种汇率、预算与幂等批量入账。
- [Habits.md](./Habits.md)：通用行为与状态追踪引擎、弹性周期与手动覆盖保护机制。
- [Health.md](./Health.md)：通用健康样本与运动增量同步协议、可重建日聚合与 iOS HealthKit 适配器。

---

## 一、需求文档

### 1.1 核心定位与分层原则

1. **服务端为单一事实来源**：所有业务数据、配置和审计记录统一保存在自托管 PostgreSQL 数据库中，由 Go 后端提供服务。iOS 端和 MyGo 桌面端是后端的交互层，附带本地缓存与轻量离线队列。
2. **底座通用，场景上移**：底层只抽象真正跨模块复用的通用机制与最小数据原语；具体的日常用法（例如睡前实时活动录音、微信账单导入、运动达标自动打卡）都作为上层配置、外围适配器或外部 Agent 场景承接，不写死在核心数据模型中。
3. **人类界面与 Agent 接口同等重要**：REST API 与 MCP Server 共用同一套 Go 领域服务层与校验规则，能力完全对等。
4. **单用户多身份模型**：系统仅服务单一主人账号，但将每个客户端、自动化脚本和外部 Agent 建模为独立 Actor，用于精细权限控制与全链路溯源。

### 1.2 七项平台级通用底层能力

DayLoom 的所有业务模块与上层场景均建立在以下七项平台能力之上：

1. **Actor 身份、最小权限与溯源审计**：统一令牌鉴权、请求幂等、变更前后快照与一键撤销（详见 [Agent.md](./Agent.md)）。
2. **全局实体 ID 与轻量引用**：所有核心实体共用全局 UUIDv7 主键，主表按需携带 `ref_ids UUID[]` 与 GIN 索引实现跨模块引用，不建中心化链接大表。
3. **逻辑日期与时间语义**：所有按天归属的记录统一使用 `logical_date`（`DATE`）配可配置日切点（默认 `04:00`），并保留精确 UTC 时间戳 `occurred_at`（`TIMESTAMPTZ`），解决熬夜跨午夜归属问题。
4. **对等双通道接口**：REST API 与 MCP Server 共享同一领域服务层，禁止绕过领域校验直接操作数据库。
5. **领域事件总线与 Webhook**：任意模块的数据变更都会发出标准领域事件。跨模块自动化联动和外部 Agent 响应式触发统一消费该事件流，不在业务表里硬编码跨模块耦合字段。
6. **持久化异步任务管线**：基于 PostgreSQL 的可靠后台任务队列与可插拔处理器接口，统一承接语音转写、文本轻度整理、汇率更新、日聚合重算等非阻塞异步任务。
7. **客户端通用输入与离线基建**：
   - 本地 SQLite 缓存（默认缓存近期数据与基础元数据）+ 携带 `idempotency_key` 的轻量离线写入队列，恢复网络后按序补传。
   - 操作系统级快捷入口框架：iOS 端提供通用的 `AppIntent`、Live Activity、Widget 与 Shortcuts 封装；桌面端提供全局快捷键与命令面板。具体绑定什么动作（如快速录音、快速记账、快速打卡）由上层场景决定。

### 1.3 上层组合视图：Today 页面

- 五个业务模块各自拥有独立 Tab，同时都在 Today 页中占有一个展示区。
- Today 页本身是纯上层聚合视图，不向任何业务表反向注入“是否显示在 Today”的专用列。各模块在 Today 的展示内容由统一的用户配置表（`user_preferences`）驱动，例如 `today.task_view_id` 指向 `task_views` 中的某个通用视图 ID。
- 支持按 `logical_date` 切换任意历史日期，一次聚合请求返回当天全部模块摘要与卡片流。

### 1.4 分期实施路线

1. **第一阶段（平台底座 + Journal + Tasks）**：完成 Go 后端骨架、PostgreSQL 迁移、Actor 鉴权审计、领域事件总线、异步任务队列、MCP 框架、Journal 内核、Tasks 同构与视图引擎、Today 聚合接口及 iOS 基础壳与离线队列。
2. **第二阶段（Health + Habits）**：完成 Health 通用增量同步协议与 iOS HealthKit 适配器、Habits 追踪内核与基于领域事件的自动记录示例。
3. **第三阶段（Accounting）**：完成复式记账内核、多币种汇率、预算报表、幂等批量入账及首批外围导入适配器。
4. **第四阶段（MyGo 桌面端与联合查询）**：完成 MyGo 纯 Go 原生桌面端，以及基于全局 ID 引用的跨模块联合检索与分析视图。

---

## 二、UI/UX 设计

---

## 三、代码架构设计

### 3.1 系统整体架构

```mermaid
flowchart LR
    subgraph Clients["人类客户端与系统快捷入口"]
        IOS["iOS App\n(薄 SwiftUI + UIKit\n离线队列 + AppIntents/LiveActivity\nHealthKit 数据源适配器)"]
        Desktop["MyGo 桌面端\n(纯 Go mygo/ui\n共享 Go 领域类型)"]
    end

    subgraph External["外部 Agent 与外围适配器"]
        MCPClient["外部 Agent\n(Claude Code / OpenClaw / 脚本)"]
        Adapters["外围适配器\n(快捷指令 / 账单解析 / 定时同步)"]
    end

    subgraph Backend["自托管 Go 后端 (单体模块化)"]
        HTTP["REST API (HTTP/JSON)"]
        MCP["MCP Server (Streamable HTTP)"]
        Auth["Actor 鉴权 + 幂等中间件"]
        Domain["统一领域服务层\nJournal / Tasks / Accounting / Habits / Health / Today"]
        EventBus["领域事件总线 + Webhook 分发"]
        Jobs["PostgreSQL 持久化异步任务管线"]
    end

    subgraph Storage["持久化存储"]
        PG[("PostgreSQL")]
        ObjStore[("对象存储 / 本地文件卷")]
    end

    IOS -->|HTTPS + Idempotency-Key| HTTP
    Desktop -->|HTTPS + Idempotency-Key| HTTP
    Adapters -->|HTTPS| HTTP
    MCPClient -->|MCP Protocol| MCP

    HTTP --> Auth
    MCP --> Auth
    Auth --> Domain
    Domain --> PG
    Domain --> ObjStore
    Domain --> EventBus
    EventBus --> Jobs
    Jobs --> Domain
```

### 3.2 技术栈选型

| 层级 | 选型 | 选型理由 |
| --- | --- | --- |
| 后端语言与架构 | Go（模块化单体） | 单二进制部署简单，并发与内存稳定，直接与 MyGo 桌面端共享 DTO 与客户端 SDK。 |
| 数据库 | PostgreSQL 16+ | 强事务一致性满足复式记账，支持 `JSONB`、`UUID[]` GIN 索引和递归 CTE 查询。 |
| 异步任务队列 | 基于 PostgreSQL 的持久化任务表（如 River 或轻量自研队列） | 避免额外运维 Redis，任务入队与业务写入可纳入同一数据库事务。 |
| 文件存储 | 本地文件卷或 S3 兼容存储，通过统一 `BlobStore` 接口抽象 | 音频与图片等二进制媒体不入库，存储后端可无缝切换。 |
| iOS 客户端 | Swift（薄 SwiftUI 壳 + 复杂页面用 UIKit）+ GRDB.swift（SQLite） | 原生支持 HealthKit、ActivityKit、App Intents 与后台录音；UIKit 保证复杂列表和表单可控性。 |
| 桌面客户端 | MyGo（`mygo.run`，纯 Go `mygo/ui` 原生渲染模式） | 无 CGO、无 Webview 体积负担，直接复用仓库内 Go 协议包与客户端 SDK。 |

### 3.3 仓库结构规划（Monorepo）

```text
dayloom/
├── design/                 # 设计文档（仅保留本索引列出的 7 个文件）
├── pkg/
│   ├── protocol/           # 共享 Go 请求/响应 DTO、枚举、错误码
│   └── client/             # Go HTTP Client SDK（MyGo 桌面端与外部脚本共用）
├── server/
│   ├── cmd/dayloomd/       # 后端入口（REST API + MCP Server + 后台 Worker）
│   ├── internal/
│   │   ├── platform/       # 配置、PG、事务、BlobStore、事件总线、持久化任务队列
│   │   ├── identity/       # Actor、Token 鉴权、权限校验、审计日志、幂等表
│   │   ├── preferences/    # 系统与上层视图配置（如 logical_day_cutoff、today.task_view_id）
│   │   ├── today/          # Today 上层聚合查询服务
│   │   ├── journal/        # 时间线卡片与异步内容加工内核
│   │   ├── tasks/          # 同构任务/项目、DAG 与通用视图引擎
│   │   ├── accounting/     # 复式记账内核、汇率、预算与批量入账
│   │   ├── habits/         # 通用追踪引擎
│   │   ├── health/         # 通用健康样本存储与日聚合
│   │   ├── api/            # REST HTTP 路由与 Handler
│   │   └── mcp/            # MCP Server Tool / Resource 定义
│   └── migrations/         # SQL 迁移脚本
├── ios/                    # Xcode 工程（主 App + 通用快捷入口 Extension + HealthKit 同步桥）
└── desktop/                # MyGo 纯 Go 桌面客户端工程
```

### 3.4 全局数据与配置规范

- **全局主键与轻量引用**：所有核心实体使用全局唯一 UUIDv7 主键；跨模块引用统一使用各主表自带的 `ref_ids UUID[] NOT NULL DEFAULT '{}'` 与 GIN 索引。
- **统一溯源字段**：所有可写入的业务主表统一包含 `created_by_actor_id`、`updated_by_actor_id`、`source_kind`、`source_ref JSONB`。
- **逻辑日期与精确时间**：归属日期统一用 `logical_date DATE`，发生时间统一用 `occurred_at TIMESTAMPTZ`。
- **个性化扩展**：核心主表预留 `metadata JSONB NOT NULL DEFAULT '{}'` 承载未来个性化属性。
- **软删除**：除复式记账采用作废与红字冲销外，其余业务表统一使用 `deleted_at TIMESTAMPTZ`。
- **系统与页面配置表（`user_preferences`）**：以键值 `key TEXT PRIMARY KEY, value JSONB` 存储全局日切点、本位币、Today 页引用的视图 ID 等上层配置，避免把上层页面配置泄漏进业务领域表。

### 3.5 部署方案

- 单台 VPS 或家用服务器通过 Docker Compose 运行 `dayloomd` 与 `postgres:16`。
- 前置 Caddy 或 Nginx 提供 HTTPS 终止，配合 Tailscale 或公网域名（强制 TLS + Actor Bearer Token）供客户端与外部 Agent 接入。
- 每日定时执行 `pg_dump` 加密备份至异地对象存储。
