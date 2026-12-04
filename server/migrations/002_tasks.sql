CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    title TEXT NOT NULL CHECK (length(btrim(title)) > 0),
    description TEXT NOT NULL DEFAULT '',
    lifecycle TEXT NOT NULL DEFAULT 'finite' CHECK (lifecycle IN ('finite', 'ongoing')),
    status TEXT NOT NULL DEFAULT 'inbox',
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
    version BIGINT NOT NULL DEFAULT 1,
    CONSTRAINT chk_task_lifecycle_status CHECK (
        (lifecycle = 'ongoing' AND status IN ('active', 'archived')) OR
        (lifecycle = 'finite' AND status IN ('inbox', 'todo', 'next', 'waiting', 'someday', 'done', 'canceled'))
    )
);

CREATE TABLE task_edges (
    parent_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    child_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (parent_id, child_id),
    CHECK (parent_id != child_id)
);

CREATE UNIQUE INDEX idx_tasks_external_id ON tasks (created_by_actor_id, external_id)
    WHERE external_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX idx_tasks_status_due ON tasks (status, due_at) WHERE deleted_at IS NULL;
CREATE INDEX idx_tasks_scheduled ON tasks (scheduled_date) WHERE deleted_at IS NULL;
CREATE INDEX idx_tasks_tags ON tasks USING GIN (tags);
CREATE INDEX idx_tasks_ref_ids ON tasks USING GIN (ref_ids);
CREATE INDEX idx_task_edges_child ON task_edges (child_id);
