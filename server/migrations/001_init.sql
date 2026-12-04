CREATE TABLE IF NOT EXISTS actors (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('human_client', 'agent', 'automation')),
    icon TEXT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS api_tokens (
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

CREATE TABLE IF NOT EXISTS audit_events (
    id UUID PRIMARY KEY,
    actor_id UUID NOT NULL REFERENCES actors(id),
    module TEXT NOT NULL,
    action TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id UUID NOT NULL,
    reason TEXT,
    before_snapshot JSONB,
    after_snapshot JSONB,
    reverted_by_event_id UUID REFERENCES audit_events(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS idempotency_records (
    actor_id UUID NOT NULL REFERENCES actors(id),
    idempotency_key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_status INT NOT NULL,
    response_body JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (actor_id, idempotency_key)
);

CREATE TABLE IF NOT EXISTS user_preferences (
    key TEXT PRIMARY KEY,
    value JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS journal_cards (
    id UUID PRIMARY KEY,
    logical_date DATE NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    card_type TEXT NOT NULL DEFAULT 'text' CHECK (card_type IN ('text', 'voice', 'agent_event')),
    raw_content TEXT NOT NULL DEFAULT '',
    processed_content TEXT,
    display_mode TEXT NOT NULL DEFAULT 'raw' CHECK (display_mode IN ('raw', 'processed')),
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

CREATE UNIQUE INDEX IF NOT EXISTS idx_journal_external_id
    ON journal_cards (created_by_actor_id, external_id)
    WHERE external_id IS NOT NULL AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_journal_logical_date
    ON journal_cards (logical_date DESC, occurred_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_journal_tags ON journal_cards USING GIN (tags);
CREATE INDEX IF NOT EXISTS idx_journal_ref_ids ON journal_cards USING GIN (ref_ids);
CREATE INDEX IF NOT EXISTS idx_audit_events_entity ON audit_events (entity_type, entity_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_actor ON audit_events (actor_id, created_at DESC);
