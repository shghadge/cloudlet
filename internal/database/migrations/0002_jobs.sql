CREATE TABLE jobs (
    id text PRIMARY KEY,
    type text NOT NULL CHECK (type IN ('provision_instance', 'terminate_instance', 'resize_instance')),
    instance_id text NOT NULL REFERENCES instances(id),
    status text NOT NULL CHECK (status IN ('PENDING', 'RUNNING', 'SUCCEEDED', 'FAILED')),
    attempts integer NOT NULL DEFAULT 0,
    last_error text,
    run_after timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX jobs_pending_idx ON jobs (run_after, created_at) WHERE status = 'PENDING';
