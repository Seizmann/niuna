# niuna-backend

Go backend for RexiO Niuna: HTTP API, GitHub webhook receiver, review
engine, and the Postgres-backed job worker. It is the only component
that talks to the database (Supabase Postgres) and the only holder of
backend secrets.

Roadmap step 3 (backend foundation) provides: config, structured
logging, HTTP server with health/readiness endpoints, Postgres pool,
job queue + worker skeleton, Docker image, and the GHCR deployment
pipeline. The webhook receiver (step 4) and review engine (step 5) are
not implemented yet.

## Layout

```text
cmd/server/        entry point (server + healthcheck subcommand)
internal/config/   environment config, validated at startup
internal/server/   HTTP routing, middleware, foundation endpoints
internal/db/       pgx connection pool
internal/jobs/     Postgres job queue and worker
internal/buildinfo/ version/commit injected at build time
```

## Endpoints

| Route | Purpose |
| --- | --- |
| `GET /healthz` | Liveness. No database check. Used by Docker HEALTHCHECK. |
| `GET /readyz` | Readiness. `200` when the database answers, `503` when `DATABASE_URL` is unset (`not_configured`) or unreachable. |
| `GET /api/v1/meta` | Service name, version, commit, environment. |

Unknown routes return a JSON `404`; wrong methods a JSON `405`. Every
response carries an `X-Request-ID` header, echoed in error bodies and
access logs. Logs are structured JSON (method, path, status, duration,
request ID); bodies, query strings, and headers are never logged.

## Configuration

Environment only; secrets are entered by the project owner on the
server, never committed. See the root `.env.example` for all names.

| Variable | Default | Notes |
| --- | --- | --- |
| `APP_ENV` | `development` | `development`, `test`, or `production`. Production requires `DATABASE_URL`. |
| `PORT` | `8080` | HTTP listen port. |
| `DATABASE_URL` | — | Supabase Postgres connection string. In production use the **transaction-mode pooler** URL (port 6543), not the direct connection; the pool forces pgx's simple query protocol for that pooler (see `internal/db`). Optional in development (server starts, `/readyz` reports not-ready). |
| `DATABASE_MAX_CONNS` | `10` | pgx pool cap (1–100). |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `WORKER_ENABLED` | `false` | Starts the job worker. Off until real handlers land (steps 4–5). Requires `DATABASE_URL`. |
| `WORKER_CONCURRENCY` | `2` | Jobs processed at once (1–32). |

Later steps add GitHub App, LLM, and auth variables already named in
`.env.example`; they are not read yet.

## Job queue

Postgres-backed, no Redis (REQUIREMENT.md section 7). Workers claim
with `FOR UPDATE SKIP LOCKED`, retry with exponential backoff (30s
doubling, capped at 15 minutes), and move to `dead` at `max_attempts`.
Stale locks (crashed workers) are requeued after 10 minutes. Enqueue
supports a dedupe key for idempotency.

**Payloads carry IDs only** — never user code, diffs, or comment
bodies. Enqueue enforces a JSON object of at most 8 KB, matching the
schema cap. Job types: `auto_review`, `incremental_review`, `command`,
`limit_comment`. No handlers are registered yet; unknown types fail
safely through the retry/dead path.

## Local development

```bash
cd apps/niuna-backend
go run ./cmd/server            # http://localhost:8080/healthz
gofmt -l .
go vet ./...
go test -race ./...
```

Integration tests run against real PostgreSQL when `TEST_DATABASE_URL`
is set (migrations from `supabase/migrations/` must be applied first).
They connect through `internal/db.Connect`, the exact production pool
configuration (simple query protocol for the transaction-mode pooler),
so pooler-only failures are caught in CI;
they are skipped otherwise. CI runs them in the "Integration tests
against real PostgreSQL" job.

## Deployment (home server)

Merging to `main` publishes `ghcr.io/seizmann/niuna-backend` (tags:
`latest` and the commit SHA; version tags publish their tag too).
Pull requests never publish images.

On the home server, from a checkout of this repository:

1. Copy `.env.example` to `.env` and fill it in personally
   (`DATABASE_URL` and `PORT` are required; keep `APP_ENV` unset in
   `.env` — compose forces `production`).
2. Apply database migrations to Supabase (see `supabase/README.md`).
3. Deploy:

   ```bash
   ./infra/deploy.sh pull          # latest image, digest-pinned
   ./infra/deploy.sh status
   ./infra/deploy.sh rollback      # previous image
   ./infra/deploy.sh logs
   ```

   The script validates `.env`, pulls the image, starts the backend
   via `infra/docker-compose.yml` (loopback-only port), waits for
   `/readyz`, and rolls back automatically on health failure.
4. Point Cloudflare Tunnel at the backend: route
   `niuna-api.rexio.pro` to `http://127.0.0.1:<PORT>` in the tunnel
   configuration on the home server. This step is the owner's; it is
   documented here, not automated.

Nothing in this repository deploys itself: merging publishes an image,
and a human runs the deploy script on the home server.
