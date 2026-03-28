# Cloudlet

Cloudlet is a small IaaS-style control plane written in Go.

It does not start real virtual machines. It focuses on the backend pieces around a compute API: instance state, safe retries, async workers, audit logs, metrics, and a transactional outbox.

## Simple architecture

```text
Client
  |
  v
HTTP API
  |
  v
Postgres
  |-- instances
  |-- jobs
  |-- audit_logs
  |-- idempotency_keys
  `-- outbox_events

Lifecycle worker <--- jobs
Outbox worker    <--- outbox_events
Prometheus       <--- /metrics
```

The API records the requested change first. Workers then pick up database-backed jobs and move the instance forward. This keeps request handling small and makes retries safer.

## What it does

- Create, list, resize, and delete compute instances.
- Store instance state in Postgres.
- Move instances through a guarded lifecycle state machine.
- Run background workers for provisioning, resize, deletion, and outbox processing.
- Require an idempotency key for instance creation.
- Keep audit logs and outbox events in the database.
- Expose health, readiness, and Prometheus metrics endpoints.

## Run locally

You need Docker and Docker Compose.

```sh
docker compose up --build
```

The API listens on port `8080`.

Check the service:

```sh
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz
```

## Try the instance API

Create an instance:

```sh
curl -i -X POST http://localhost:8080/instances \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: demo-create-1' \
  -d '{"name":"demo","cpu":2,"memory_mb":1024,"image":"ubuntu"}'
```

List instances:

```sh
curl http://localhost:8080/instances
```

The worker should move the new instance from `PENDING` to `PROVISIONING` and then `RUNNING`.

Resize an instance:

```sh
curl -i -X PATCH http://localhost:8080/instances/<instance_id>/resize \
  -H 'Content-Type: application/json' \
  -d '{"cpu":4,"memory_mb":2048}'
```

Delete an instance:

```sh
curl -i -X DELETE http://localhost:8080/instances/<instance_id>
```

## Idempotency

Create requests must include `Idempotency-Key`.

Sending the same key with the same request body returns the saved response. Sending the same key with a different body returns a conflict.

## Metrics

Prometheus metrics are available at:

```sh
curl http://localhost:8080/metrics
```

Useful metrics include HTTP request counts, HTTP latency, worker job counts, and worker job duration.

## Database checks

Postgres is exposed on port `5432` for local inspection.

```sh
docker compose exec postgres psql -U cloudlet -d cloudlet
```

A few useful tables:

- `instances`
- `jobs`
- `audit_logs`
- `idempotency_keys`
- `outbox_events`

Example:

```sql
SELECT id, name, status, version FROM instances ORDER BY created_at DESC;
SELECT event_type, status, attempts FROM outbox_events ORDER BY created_at DESC;
```

## Tests

Run the Go tests:

```sh
go test ./...
```

## Stop the stack

```sh
docker compose down
```

Use `-v` if you also want to remove the local Postgres volume:

```sh
docker compose down -v
```
