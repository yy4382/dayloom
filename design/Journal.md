# Journal（时间线卡片与媒体记录）模块设计

Journal 是 DayLoom 的通用时间线卡片模块。底层提供独立卡片存储、通用媒体附件管理和可插拔的异步内容加工管线（原稿与加工稿分离），用于承接手动文字、语音记录、图片片段以及外部 Agent 写入的各类事件卡片。

---

## 一、需求文档

### 1.1 底层核心能力

1. **独立时间线卡片**：每次记录在目标 `logical_date` 下生成一张独立卡片，包含精确发生时间 `occurred_at`、原文内容 `raw_content`、可选加工内容 `processed_content`、标签 `tags`、媒体附件列表、全局跨模块引用 `ref_ids` 以及完整溯源信息。
2. **通用媒体附件与异步摄入**：支持附带音频或图片文件。提交带音频的卡片时，后端立即持久化卡片与音频文件并返回可用实体，耗时的语音转写与文本整理全部交由平台异步任务管线后台完成，不阻塞客户端提交。
3. **原稿与加工稿严格分离**：
   - `raw_content` 永久保留原始输入或原始语音转写文本，不被自动化流程覆盖。
   - `processed_content` 存放可选的异步加工结果（例如去除口癖、补充标点、提取建议标签），绝不改写原意，也不越权修改其他业务模块的数据。用户可随时在原稿与加工稿之间切换显示，或手动编辑覆盖。
4. **全量检索**：支持按关键词全文检索（同时覆盖 `raw_content` 与 `processed_content`）、按标签、按来源 Actor、按日期区间及按 `ref_ids` 组合筛选。

### 1.2 典型上层应用场景（建立在平台通用底座之上）

以下场景均不需要在 Journal 底层硬编码专用逻辑，直接复用 Journal 内核与 [Overall.md](./Overall.md) 中的平台能力：

- **睡前一键语音复盘**：利用 iOS 客户端的通用系统快捷入口框架（`AppIntent` + Live Activity），在用户自定义的时段展示“快速录音”入口；录完音频后直接写入本地离线队列并调用通用的 `POST /api/v1/journal/cards/media` 接口提交。
- **外部事件自动归档**：外部 Agent（例如 GitHub 同步脚本）通过 MCP `create_journal_card` 传入 `external_id` 和 `source_ref`，将当天值得记录的外部动态写入时间线。
- **从卡片孵化任务**：客户端或外部 Agent 读取某张卡片后，调用 Tasks 接口创建任务并把该卡片的全局 ID 写入新任务的 `ref_ids`。

---

## 二、UI/UX 设计

---

## 三、代码架构设计

### 3.1 异步媒体与内容加工状态机

```mermaid
stateDiagram-v2
    [*] --> local_queued: 客户端离线队列持久化媒体与元数据
    local_queued --> uploading: 网络可用后带幂等键上传
    uploading --> pending_processing: 后端落库卡片与媒体并入队异步任务
    pending_processing --> raw_ready: 媒体转写完成写入 raw_content
    raw_ready --> polishing: 可选触发文本轻度整理任务
    polishing --> done: 写入 processed_content 与建议标签
    pending_processing --> failed: 转写失败（保留媒体文件，支持重试）
    polishing --> raw_ready: 整理失败（静默降级展示 raw_content）
```

纯文本或外部 Agent 卡片在创建时直接进入 `done` 状态（若未开启文本加工）。

### 3.2 数据库表结构

```sql
CREATE TABLE journal_cards (
    id UUID PRIMARY KEY,
    logical_date DATE NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    card_type TEXT NOT NULL CHECK (card_type IN ('text', 'voice', 'agent_event')),
    raw_content TEXT NOT NULL DEFAULT '',
    processed_content TEXT,
    display_mode TEXT NOT NULL DEFAULT 'processed' CHECK (display_mode IN ('raw', 'processed')),
    processing_status TEXT NOT NULL DEFAULT 'done'
        CHECK (processing_status IN ('pending_processing', 'raw_ready', 'polishing', 'done', 'failed')),
    processing_error TEXT,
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
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE journal_media (
    id UUID PRIMARY KEY,
    card_id UUID NOT NULL REFERENCES journal_cards(id),
    media_type TEXT NOT NULL CHECK (media_type IN ('audio', 'image')),
    storage_key TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL,
    duration_ms INT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_journal_external_id
    ON journal_cards (created_by_actor_id, external_id)
    WHERE external_id IS NOT NULL AND deleted_at IS NULL;

CREATE INDEX idx_journal_logical_date
    ON journal_cards (logical_date DESC, occurred_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_journal_tags ON journal_cards USING GIN (tags);
CREATE INDEX idx_journal_ref_ids ON journal_cards USING GIN (ref_ids);
```

### 3.3 可插拔内容处理器接口

后端在 `internal/journal/` 中通过最小接口隔离第三方模型供应商，具体实现通过配置切换：

```go
type Transcriber interface {
    Transcribe(ctx context.Context, audio io.Reader, mimeType string) (string, error)
}

type TextProcessor interface {
    Process(ctx context.Context, rawText string, existingTags []string) (ProcessResult, error)
}
```

- **失败降级**：转写失败时永久保留音频文件并将卡片标为 `failed`，允许后续触发重试；文本整理失败时卡片保持 `raw_ready` 状态，不影响阅读。
- **媒体清理策略**：音频与图片默认长期保留；支持在 `user_preferences` 中按需配置转写完成 N 天后的自动清理策略。

### 3.4 核心 API 与 MCP 接口

- `POST /api/v1/journal/cards`：创建纯文本或外部事件卡片（支持 `external_id` 幂等 Upsert）。
- `POST /api/v1/journal/cards/media`：上传媒体文件（音频/图片）并创建卡片，音频类卡片自动入队异步转写任务。
- `PATCH /api/v1/journal/cards/{id}`：编辑内容、切换 `display_mode`、更新标签、`ref_ids` 或归属日期。
- `POST /api/v1/journal/cards/{id}/retry`：重试失败的异步处理任务。
- `GET /api/v1/journal/cards`：按日期、标签、来源、关键词及 `ref_ids` 分页查询。
- MCP 工具：`create_journal_card`、`update_journal_card`、`search_records`。
