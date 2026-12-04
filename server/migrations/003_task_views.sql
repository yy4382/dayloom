CREATE TABLE task_views (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    query_spec JSONB NOT NULL,
    created_by_actor_id UUID NOT NULL REFERENCES actors(id),
    updated_by_actor_id UUID NOT NULL REFERENCES actors(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
