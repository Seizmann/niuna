# niuna-backend

Go backend for RexiO Niuna: HTTP API, GitHub webhook receiver, review
engine, and the Postgres-backed job worker. It is the only component
that talks to the database (Supabase Postgres) and the only holder of
backend secrets.

Roadmap steps 3-4 provide: config, structured logging, HTTP server
with health/readiness endpoints, Postgres pool, job queue + worker
skeleton, Docker image, GHCR deployment pipeline, and the GitHub App
webhook receiver with installation tracking and app-auth client
skeleton. The review engine (step 5) is not implemented yet: webhook
PR/comment events enqueue IDs-only jobs that no handler consumes yet,
so keep `WORKER_ENABLED=false` until step 5.

## Layout

```text
cmd/server/        entry point (server + healthcheck subcommand)
internal/config/   environment config, validated at startup
internal/server/   HTTP routing, middleware, foundation endpoints
internal/db/       pgx connection pool
internal/jobs/     Postgres job queue and worker
internal/githubapp/ GitHub App auth, webhook receiver, installation tracking
internal/buildinfo/ version/commit injected at build time
```

## Endpoints

| Route | Purpose |
| --- | --- |
| `GET /healthz` | Liveness. No database check. Used by Docker HEALTHCHECK. |
| `GET /readyz` | Readiness. `200` when the database answers, `503` when `DATABASE_URL` is unset (`not_configured`) or unreachable. |
| `GET /api/v1/meta` | Service name, version, commit, environment, whether the GitHub App is configured. |
| `POST /webhooks/github` | GitHub App webhook receiver. HMAC-verified; `503 not_configured` until `GITHUB_WEBHOOK_SECRET` is set. |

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
| `WORKER_ENABLED` | `false` | Starts the job worker. Off until real handlers land (step 5). Requires `DATABASE_URL`. |
| `WORKER_CONCURRENCY` | `2` | Jobs processed at once (1–32). |
| `GITHUB_APP_ID` | — | Numeric GitHub App ID. Required in production; must be set together with the private key. |
| `GITHUB_APP_PRIVATE_KEY` | — | App RSA private key PEM. One line with literal `\n` escapes or real multiline PEM. Required in production. Never logged. |
| `GITHUB_WEBHOOK_SECRET` | — | Webhook HMAC secret. Required in production; without it the webhook route answers `503 not_configured`. |
| `GITHUB_APP_SLUG` | `rexio-niuna` | App slug used to detect `@rexio-niuna` commands. |

Later steps add LLM and auth variables already named in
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
`limit_comment`. Webhook PR/comment events enqueue the first three
(step 4); no handlers are registered yet, so keep the worker off until
step 5 — unknown types fail safely through the retry/dead path.

## GitHub App webhooks (step 4)

`POST /webhooks/github` verifies `X-Hub-Signature-256` (HMAC-SHA256,
constant-time compare, 5 MiB body cap) before parsing anything.
Unsigned or badly signed deliveries get `401`; unknown events are
acknowledged `202 ignored`. Every path is idempotent: installation
events upsert, and PR/comment jobs dedupe on the GitHub delivery ID,
so redeliveries never double-enqueue or double-count.

| Event | Handling |
| --- | --- |
| `ping` | `202 pong` (works once the secret is set, even without a database). |
| `installation` created / unsuspend / new_permissions_accepted | Upsert installation + repositories; free plan activates the first 2 repositories. |
| `installation` suspend | Mark suspended; PR/comment work is ignored while suspended. |
| `installation` deleted | Mark uninstalled, deactivate repositories, cancel queued jobs. Rows are kept for the deletion grace period, not hard-deleted. |
| `installation_repositories` added / removed | Upsert added repositories (free-limit aware); mark removed ones removed + inactive. |
| `pull_request` opened / reopened / ready_for_review | Enqueue `auto_review` job (IDs only). Draft and bot-authored PRs are ignored. |
| `pull_request` synchronize | Enqueue `incremental_review` job (IDs only). |
| `issue_comment` / `pull_request_review_comment` created | If the comment mentions `@rexio-niuna review|explain|summary`, enqueue a `command` job with the comment ID. The comment text is never stored; step 6 re-fetches it and checks author/collaborator permission. |

**Metadata only:** job payloads contain IDs, repository full name,
PR number, head SHA, and sender login — never PR titles/bodies,
diffs, or comment text. Installation tracking stores account/repo
metadata and dashboard settings only.

App auth (`internal/githubapp`): RS256 app JWTs (`iss` = app ID) and
installation access-token exchange with an in-memory cache. No product
API calls yet; step 5 adds review posting and check runs.

### Registering the GitHub App (owner checklist)

Registration is an owner action in the SpritexAI organization; the
code above is ready for it. In order:

1. GitHub → SpritexAI organization → Settings → Developer settings →
   GitHub Apps → **New GitHub App**.
2. Name: **RexiO Niuna** (verify availability; if taken, the owner
   chooses the fallback and sets `GITHUB_APP_SLUG` to match).
3. Homepage URL: `https://niuna.rexio.pro`.
4. Webhook: active, URL `https://niuna-api.rexio.pro/webhooks/github`,
   and generate a webhook secret — it goes into the home-server `.env`
   as `GITHUB_WEBHOOK_SECRET`, entered by the owner personally.
5. Permissions (minimal plus Checks, REQUIREMENT.md section 3):
   Contents **Read-only**, Pull requests **Read and write**, Checks
   **Read and write**, Metadata **Read-only**. Everything else: no
   access. (Adding permissions later forces installations to
   re-approve.)
6. Subscribe to events: `pull_request`, `issue_comment`,
   `pull_request_review_comment`, `installation`,
   `installation_repositories`.
7. Where can this GitHub App be installed: **Any account** (public
   product). Create the app, then upload the avatar
   (`assets/niuna-avatar.png` in this repo).
8. Generate a private key and note the App ID. Put both in the
   home-server `.env` (`GITHUB_APP_ID`, `GITHUB_APP_PRIVATE_KEY` with
   literal `\n` escapes on one line) — server env only, never in chat
   or git.
9. Deploy the backend (below), confirm `GET /api/v1/meta` reports
   `github_app_configured: true`, then install the app on beta
   repositories and watch the `ping` + `installation` deliveries in
   the app's Advanced settings (Recent Deliveries) return `202`.

### Testing webhooks locally

No real secret needed: run with a throwaway secret and sign fixture
payloads yourself.

```bash
GITHUB_WEBHOOK_SECRET=test-secret go run ./cmd/server &
python3 - <<'EOF'
import hashlib, hmac, json, urllib.request
body = json.dumps({"zen": "Keep it logically awesome.", "hook_id": 1}).encode()
sig = "sha256=" + hmac.new(b"test-secret", body, hashlib.sha256).hexdigest()
req = urllib.request.Request("http://127.0.0.1:8080/webhooks/github", data=body, headers={
    "Content-Type": "application/json",
    "X-GitHub-Event": "ping",
    "X-GitHub-Delivery": "local-test-1",
    "X-Hub-Signature-256": sig,
})
print(urllib.request.urlopen(req).read())
EOF
```

Expect `{"event":"ping","status":"pong"}`. Installation/PR fixtures
additionally need `DATABASE_URL` pointing at a migrated Postgres.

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
