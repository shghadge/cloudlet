CREATE TABLE instances (
    id text PRIMARY KEY,
    name text NOT NULL,
    status text NOT NULL CHECK (status IN ('PENDING', 'PROVISIONING', 'RUNNING', 'TERMINATING', 'DELETED', 'FAILED', 'RESIZING')),
    cpu integer NOT NULL CHECK (cpu > 0),
    memory_mb integer NOT NULL CHECK (memory_mb > 0),
    image text NOT NULL,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);

CREATE TABLE audit_logs (
    id bigserial PRIMARY KEY,
    instance_id text REFERENCES instances(id),
    event_type text NOT NULL,
    actor text NOT NULL DEFAULT 'system',
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
