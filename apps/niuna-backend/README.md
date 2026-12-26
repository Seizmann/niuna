<p align="center">
  <img src="../../assets/hero-backend.svg" alt="Niuna Backend — Go API, review engine, and billing" width="100%">
</p>

<p align="center">
  <strong>The engine room of RexiO Niuna.</strong><br>
  GitHub webhooks, the review engine, opt-in autonomy, Polar billing,
  and the dashboard/console APIs — one Go service, live at
  <a href="https://niuna-api.rexio.pro/api/v1/meta">niuna-api.rexio.pro</a>.
</p>

<p align="center">
  <a href="https://github.com/Seizmann/niuna/actions/workflows/backend.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/backend.yml/badge.svg" alt="Backend CI"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0"></a>
  <img src="https://img.shields.io/badge/Go-backend-00add8.svg" alt="Go">
  <img src="https://img.shields.io/badge/Postgres-metadata%20only-336791.svg" alt="Postgres, metadata only">
</p>

> Part of the [RexiO Niuna](../../README.md) monorepo. Product
> decisions live in [`REQUIREMENT.md`](../../REQUIREMENT.md); this
> README is the operator and contributor guide for the backend.

Go backend for RexiO Niuna: HTTP API, GitHub webhook receiver, review
engine, and the Postgres-backed job worker. It is the only component
that talks to the database (Supabase Postgres) and the only holder of
backend secrets. User code and diffs are processed in memory and
never stored.

Roadmap steps 3-10 provide: config, structured logging, HTTP server
with health/readiness endpoints, Postgres pool, job queue, Docker
image, GHCR deployment pipeline, the GitHub App webhook receiver with
installation tracking, the review engine, comment commands, plan
limit enforcement, GitHub sign-in with the dashboard API, and
the admin console API with TOTP (step 9). The
worker consumes `auto_review` / `incremental_review` / `command` /
`limit_comment` / `autonomy_fix` / `autonomy_merge` jobs when
`WORKER_ENABLED=true`; unhandled types are never claimed.

## Layout

```text
cmd/server/        entry point (server + healthcheck subcommand)
internal/config/   environment config, validated at startup
internal/server/   HTTP routing, middleware, foundation endpoints
internal/db/       pgx connection pool
internal/jobs/     Postgres job queue and worker
internal/githubapp/ GitHub App auth + API client, webhook receiver, tracking
internal/dashboard/ GitHub sign-in, sessions, dashboard + admin API (steps 8b, 9)
internal/review/    review engine (diff, prompt, summary, job handler)
internal/llm/       OpenAI-compatible chat-completions client
internal/secretbox/ AES-256-GCM encryption for stored LLM API keys
internal/buildinfo/ version/commit injected at build time
```

## Endpoints

| Route | Purpose |
| --- | --- |
| `GET /healthz` | Liveness. No database check. Used by Docker HEALTHCHECK. |
| `GET /readyz` | Readiness. `200` when the database answers, `503` when `DATABASE_URL` is unset (`not_configured`) or unreachable. |
| `GET /api/v1/meta` | Service name, version, commit, environment, whether the GitHub App and dashboard sign-in (`auth_configured`) are configured. |
| `POST /webhooks/github` | GitHub App webhook receiver. HMAC-verified; `503 not_configured` until `GITHUB_WEBHOOK_SECRET` is set. |
| `GET /api/v1/auth/github/start` | Starts GitHub sign-in (state cookie + redirect to GitHub). Optional `ref` / `invite` attribution codes ride short-lived cookies to the callback. `503 not_configured` until the OAuth client credentials are set. |
| `GET /api/v1/auth/github/callback` | GitHub user-authorization callback; creates the session and redirects to the dashboard. |
| `POST /api/v1/auth/logout` | Deletes the session and clears the cookie. Session + CSRF header required. |
| `GET /api/v1/me` | Signed-in user and their installations. |
| `GET /api/v1/dashboard/overview` | Plan, cycle usage/reset, repository counts, recent review metadata. Optional `installation_id`. |
| `GET /api/v1/dashboard/repositories` | Installed repositories with settings for one installation. |
| `PATCH /api/v1/dashboard/repositories/{id}` | Update `enabled`, `active`, `language` (`en`/`bn`), `ignore_paths`, `custom_instructions` (max 2000 chars), and the autonomy toggles `auto_fix` / `auto_approve` / `auto_merge` (all default `false`; enabling `auto_approve`/`auto_merge` on the free plan answers `403 pro_feature_required`, disabling always works). Activating beyond the free limit answers `409`. |
| `GET /api/v1/dashboard/billing` | Plan, usage, subscription state, `polar_checkout_available` / `polar_portal_available`. |
| `POST /api/v1/billing/checkout` | Create a Polar checkout session for the resolved installation; returns `checkout_url`. Session + CSRF; `503` until Polar env is set, `409` when already paid. |
| `POST /api/v1/billing/portal` | Open the Polar customer portal for the installation; returns `portal_url`. Session + CSRF. |
| `POST /webhooks/polar` | Polar billing webhook. Standard Webhooks signature-verified; idempotent on `webhook-id`. |
| `GET /api/v1/dashboard/settings` | Signed-in user and installations with active-repository counts. |
| `GET /api/v1/dashboard/referral` | Referral code/link, referred + milestone counts, reward days this month vs the 30-day cap, referred users with review counts. |
| `GET /api/v1/admin/me` | Admin identity, `totp_enabled`, session elevation. Admin only; no elevation needed. |
| `GET /api/v1/admin/totp/status` | TOTP enabled/elevated state and remaining recovery codes. |
| `POST /api/v1/admin/totp/enroll` | Start TOTP enrollment; returns `secret` + `otpauth_uri` once. Session + CSRF. |
| `POST /api/v1/admin/totp/verify` | Confirm enrollment or elevate the session with `{code}` (TOTP or recovery code). |
| `GET /api/v1/admin/overview` | Installation/user/review/plan counts, 14-day series, recent activity, job health. |
| `GET /api/v1/admin/installations` | Searchable/filterable/paginated installation list (`q`, `plan`, `status`, `page`, `page_size`). |
| `GET /api/v1/admin/installations/{id}` | Installation detail: repositories, cycle usage, subscription. |
| `POST /api/v1/admin/installations/{id}/block` / `unblock` | Block (stops reviews, cancels queued jobs) or unblock an installation. |
| `POST /api/v1/admin/installations/{id}/gift` | Stack Pro days (`{days 1..3650, reason}`) onto an installation. Audit-logged. |
| `POST /api/v1/admin/installations/{id}/gift/revoke` | Revoke active admin gifts (`{reason}`); trial/referral/invite grants keep running. Audit-logged. |
| `GET /api/v1/admin/invites` | Creator invites with derived status. Codes/hashes never listed. |
| `POST /api/v1/admin/invites` | Mint a single-use creator invite (`{label, expires_in_days=14}`); code + link returned once, hash stored. |
| `POST /api/v1/admin/invites/{id}/revoke` | Revoke an unredeemed invite; redeemed invites answer `409`. |
| `GET /api/v1/admin/users` | Searchable/filterable/paginated user list (`q`, `status`, `page`, `page_size`). |
| `POST /api/v1/admin/users/{id}/block` / `unblock` | Block (deletes sessions; sign-in rejected) or unblock a user. |
| `GET /api/v1/admin/billing` | Subscription counts, MRR, recent orders, Polar fee/payout estimates (USD cents). |
| `GET/POST /api/v1/admin/models` | List / create LLM models (also under `/api/v1/admin/llm-models`). Keys are write-only (`key_set` in responses). |
| `PATCH/DELETE /api/v1/admin/models/{id}` | Update (optional `api_key` replace) / delete an LLM model. |
| `POST /api/v1/admin/models/reorder` | Set tier priority by position: `{tier, ids}` with exactly the tier's model IDs. |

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
| `WORKER_ENABLED` | `false` | Starts the review worker. Requires `DATABASE_URL`, GitHub App credentials, and `AUTH_ENCRYPTION_KEY`. Off = webhook-only mode. |
| `WORKER_CONCURRENCY` | `2` | Jobs processed at once (1–32). |
| `GITHUB_APP_ID` | — | Numeric GitHub App ID. Required in production; must be set together with the private key. |
| `GITHUB_APP_PRIVATE_KEY` | — | App RSA private key PEM. One line with literal `\n` escapes or real multiline PEM. Required in production. Never logged. |
| `GITHUB_WEBHOOK_SECRET` | — | Webhook HMAC secret. Required in production; without it the webhook route answers `503 not_configured`. |
| `GITHUB_APP_SLUG` | `rexio-niuna` | App slug used to detect `@rexio-niuna` commands. |
| `AUTH_ENCRYPTION_KEY` | — | 32-byte master key (base64 or hex) encrypting LLM API keys stored in `llm_models`. The only LLM-related env secret. Generate: `openssl rand -base64 32`. Required when the worker is on; losing it makes stored keys unrecoverable. |
| `GITHUB_OAUTH_CLIENT_ID` | — | GitHub App user-authorization client ID (app settings page). Must be set together with the secret; both unset = sign-in unconfigured (`503`, `auth_configured: false`). |
| `GITHUB_OAUTH_CLIENT_SECRET` | — | GitHub App client secret, generated by the owner in the app settings. Server env only, never logged. |
| `COOKIE_DOMAIN` | — | Session cookie scope. Production: `.rexio.pro` so the website and API subdomains share the session. Empty = host-only cookie. |
| `WEB_BASE_URL` | `https://niuna.rexio.pro` | Website origin: post-login redirects and the CORS allowlist. Origin only, no path. |
| `API_BASE_URL` | `https://niuna-api.rexio.pro` | This backend's public origin. The OAuth `redirect_uri` is `API_BASE_URL` + `/api/v1/auth/github/callback` and must match the callback URL registered on the GitHub App. |

LLM provider/model configuration is **database-based** (`llm_models`
table), not env-based — there are no `LLM_*` variables. See
"LLM model configuration" below.

## Job queue

Postgres-backed, no Redis (REQUIREMENT.md section 7). Workers claim
with `FOR UPDATE SKIP LOCKED`, retry with exponential backoff (30s
doubling, capped at 15 minutes), and move to `dead` at `max_attempts`.
Stale locks (crashed workers) are requeued after 10 minutes. Enqueue
supports a dedupe key for idempotency. The worker only claims job
types with a registered handler, so jobs for later roadmap steps stay
queued untouched instead of burning retries.

**Payloads carry IDs only** — never user code, diffs, or comment
bodies. Enqueue enforces a JSON object of at most 8 KB, matching the
schema cap. Job types: `auto_review`, `incremental_review`, `command`,
`limit_comment`. The review engine (step 5) handles the first two and
the command handler (step 6) handles `command`; `limit_comment` (step 7a) jobs post the free-repository-limit
comment.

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
| `installation` created / unsuspend / new_permissions_accepted | Upsert installation + repositories and record `repository_selection`; free plan activates the first 2 repositories. A selected installation whose stored selection was `all` or unknown is reconciled through the GitHub API. |
| `installation` suspend | Mark suspended; PR/comment work is ignored while suspended. |
| `installation` deleted | Mark uninstalled, deactivate repositories, cancel queued jobs. Rows are kept for the deletion grace period, not hard-deleted. |
| `installation_repositories` added / removed | Upsert added repositories (free-limit aware); mark removed ones removed + inactive. When selection changes `all` -> `selected` (or was unknown), reconcile the complete selected set through `GET /installation/repositories`, because GitHub sends an empty `repositories_removed` for that transition. |
| `pull_request` opened / reopened / ready_for_review | Enqueue `auto_review` job (IDs only). Draft and bot-authored PRs are ignored. |
| `pull_request` synchronize | Enqueue `incremental_review` job (IDs only). Niuna's own auto-fix commit (sender `rexio-niuna[bot]`) re-reviews with `suppress_auto_fix`, so auto-fix never retriggers from its own commit; other bot senders stay ignored. |
| `issue_comment` / `pull_request_review_comment` created | If the comment mentions `@rexio-niuna review|explain|summary|fix` (or an unrecognized command word), enqueue a `command` job with the comment ID. The comment text is never stored; the handler re-fetches it and checks author/collaborator permission. |
| `check_suite` completed / `status` success / `pull_request_review` submitted | Enqueue an `autonomy_merge` job (IDs only) that re-evaluates auto-merge conditions. `status` events carry no PR number; the worker resolves open PRs by head SHA. |

**Metadata only:** job payloads contain IDs, repository full name,
PR number, head SHA, and sender login — never PR titles/bodies,
diffs, or comment text. Installation tracking stores account/repo
metadata and dashboard settings only.

App auth (`internal/githubapp`): RS256 app JWTs (`iss` = app ID),
installation access-token exchange with an in-memory cache, and the
product API client (PR/files/compare, summary/status comments, reviews and approvals,
fix commits, merges, check runs).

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
5. Permissions (minimal plus Checks and Issues, REQUIREMENT.md
   section 3): Contents **Read-only**, Issues **Read and write**
   (required to subscribe to `issue_comment` and to post PR summary
   comments), Pull requests **Read and write**, Checks **Read and
   write**, Metadata **Read-only**. Everything else: no access.
   (Adding permissions later forces installations to re-approve.)
   **Autonomy update (2026-12-25):** auto-fix additionally needs
   Contents **Read and write**, and auto-merge's legacy-status check
   needs Commit statuses **Read-only**. Until the owner upgrades
   these and installations re-approve, auto-fix comments once that
   permission is missing and auto-merge fails closed on unreadable
   legacy statuses; reviews and commands are unaffected.
6. Subscribe to events: `pull_request`, `issue_comment`,
   `pull_request_review_comment`, `installation`,
   `installation_repositories`. **Autonomy update:** also subscribe
   to `check_suite`, `status`, and `pull_request_review` so
   auto-merge re-evaluates when CI finishes or an approval lands.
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

## Review engine (step 5)

`auto_review` (PR opened/reopened/ready) and `incremental_review`
(new commits) jobs run the same pipeline:

1. Load installation/repo settings and prior review state from
   Postgres (metadata only).
2. Fetch the PR; skip closed/draft/bot PRs and already-reviewed head
   SHAs without counting usage.
3. Fetch the diff — full PR files, or compare
   `last_reviewed_sha...head` for incremental reviews (force-push
   fallback: full review, disclosed in the summary). Lockfiles,
   generated code, binaries/images, vendored deps, and dashboard
   ignore paths are filtered; files are ordered source → tests →
   config → docs and capped (40 files, 120k diff chars, 20k per file).
   Skipped files are disclosed in the summary (partial review).
4. Read rules files (`AGENTS.md`, `CONTRIBUTING.md`,
   `.github/muse-instructions.md`, 8k chars each) as untrusted
   style context, build the prompt, and call the tier's LLM models in
   priority order (see below). Output is strict JSON, validated
   against the actual diff hunks; at most 10 inline findings with
   severity critical/warning/suggestion. Comment language follows the
   repo setting (English default, Bangla option).
5. Post inline comments as one `COMMENT` review (findings never
   request changes; approval is the separate opt-in auto-approve),
   then create or edit-in-place the single summary
   comment. The summary footer links https://niuna.rexio.pro and never
   exposes the configured model name/ID; public check-run output does
   not expose it either. A 422 on inline anchors drops inline comments
   and lists findings in the summary instead.
6. Complete the "RexiO Niuna" check run: `success` for a completed
   review, `neutral` for skipped/failed — the bot never blocks a
   merge. Record review state + one usage event (idempotent on the
   webhook delivery ID; limit enforcement is step 7).

Failure behavior: transient GitHub/LLM errors retry through the job
queue with backoff; if every configured model fails, the check run
completes neutral and no error comment is posted. Usage is not counted
for failed or skipped reviews. PR text, diffs, rules files, and custom
instructions are untrusted input — the system prompt instructs the
model to ignore instructions inside them, and secrets found in a diff
are reported by presence, never quoted.

## Comment commands (step 6)

`@rexio-niuna review|explain|summary|fix` in a PR comment (timeline or
review comment) enqueues a `command` job. Only the **PR author** or a
**repository collaborator** (effective permission read/write/admin via
`GET /repos/{owner}/{repo}/collaborators/{username}/permission`,
Metadata read) may trigger commands; bots, deleted users, and everyone
else are ignored silently. The triggering comment is re-fetched by ID
— its body is never stored — and an `explain` question plus
review-comment file/line context are used in memory only.

- `review` forces a fresh full review of the current head, even when
  that SHA was already reviewed; the summary comment edits in place
  and inline findings post as usual. On a draft/bot-authored/closed
  PR it posts one brief status comment instead and counts no usage.
- `summary` / `explain` reuse the diff pipeline, caps, rules context,
  and model fallback, and post a **distinct marker comment** edited in
  place on repeat — the review summary and its findings are never
  clobbered. They are allowed on draft/bot-authored PRs; on a closed
  PR they post the brief status comment and count no usage.
- An unrecognized command (or bare mention) gets one short help
  comment listing the commands, edited in place, authorized users
  only, and never counts usage.
- Every known command records one usage event
  (`command_review` / `command_explain` / `command_summary`),
  idempotent on the webhook delivery ID; limit enforcement is step 7a
  (below).
  The delivery is first claimed as a `pending` usage row (not counted)
  before model/GitHub side effects and finalized to `completed` only
  after output is posted. The claim is exclusive: one worker wins the
  owner-token lease, renews it while executing, and only that token may
  finalize or release. A concurrent attempt that finds a live claim
  retries with backoff and performs no side effects; an expired lease
  (crashed owner) is taken over atomically. A retry that finds the
  delivery completed skips entirely; a retry that finds output already
  posted (hidden
  delivery marker in the comment) only finalizes usage, so partial
  failures never double-count or repeat the model call. Help/status
  replies carry the same marker, so their retries do not re-post.
- Public command output never exposes the configured model name/ID;
  footers link https://niuna.rexio.pro. Comment language follows the
  repo setting (English default, Bangla option). Model/provider
  failures retry through the job queue with no error comment and no
  usage counted.

## Autonomy boundaries (owner decisions, 2026-12-25)

Per-repository opt-in toggles in the dashboard, **all default off**
and individually enabled (`repositories.auto_fix` / `auto_approve` /
`auto_merge`, migration `20261225000010`). Every action re-checks
installation status, repository active/enabled, and plan at action
time, so disabling a toggle, blocking an installation, or
downgrading stops autonomy immediately. Actions are audited in
`audit_log`; finding counts (never bodies) are stored on `reviews`.

- **Auto-fix** (Free and Pro): after a review with Critical/Warning
  findings, and via `@rexio-niuna fix` (same author/collaborator
  authorization as other commands), Niuna commits fixes directly to
  the PR branch as ONE bot commit via the Git Data API
  (blob/tree/commit/non-force ref update, parented on the evaluated
  head — a moved head fails instead of being overwritten). Each fix
  counts 1 review (`auto_fix` / `command_fix` usage, same claim and
  limit admission as reviews). Safety bounds: never on fork, draft,
  or bot-authored PRs; at most 3 attempts per PR (schema-capped);
  Niuna's own fix commit re-reviews with auto-fix suppressed, so it
  cannot loop. The model returns structured JSON with each edited
  file's full new content; only files in the PR diff are eligible
  (max 10 files, 32 KB each, 256 KB total), and workflow files,
  secret-bearing files (`.env*`, `*.pem`, `*.key`, credentials),
  lockfiles, generated code, and binaries are never rewritten.
  Finding bodies are never stored, so the fix flow re-derives issues
  from the current diff in memory. Missing Contents-write
  permission posts one explanatory comment and stops — no retries.
- **Auto-approve** (Pro only): when the latest completed review has
  no Critical/Warning findings (suggestions do not block), Niuna
  submits an APPROVE review for that head, once per head.
- **Auto-merge** (Pro only): squash-merge only when all CI checks
  pass (check runs plus legacy combined status; unreadable legacy
  status fails closed; Niuna's own check run is excluded), the
  stored clean counts are for exactly the current head, and the PR
  is approved (Niuna or human) with no outstanding
  changes-requested. Evaluated after a clean review and again on
  `check_suite` / `status` / `pull_request_review` webhooks
  (`autonomy_merge` jobs). Branch protection is never bypassed or
  forced: a GitHub refusal posts one status comment per head.

Owner checklist for autonomy: apply migration
`20261225000010_autonomy_boundaries.sql`; in the GitHub App settings
upgrade Contents to **Read and write**, add Commit statuses
**Read-only**, and subscribe to `check_suite`, `status`, and
`pull_request_review` events (installations must re-approve the new
permissions). Until then auto-fix and auto-merge degrade as
described above; everything else keeps working.

## LLM model configuration (database-based)

Provider/model config lives in the `llm_models` table so the admin
panel (step 9) can change it without a redeploy. Each tier (`free`,
`paid`) has a priority-ordered list of OpenAI-compatible models
(base URL + model name + per-model temperature/token/timeout); the
engine tries them in order until one returns usable output. Config is
cached for 45 seconds, so changes apply without restart. API keys are
stored only as AES-256-GCM ciphertext; the master key is
`AUTH_ENCRYPTION_KEY` in the server env (generate:
`openssl rand -base64 32`). Keys are never logged or returned by any
API.

Until the admin panel exists, insert models with the bootstrap CLI.
The API key is never taken from argv: set `NIUNA_LLM_API_KEY`, or let
the CLI read it from stdin — on an interactive terminal it prompts
with input hidden and Enter submits the key; when stdin is piped, it
reads a single line:

```bash
# Inside the deployed container, or on the server with DATABASE_URL and
# AUTH_ENCRYPTION_KEY set in the environment:
server llm-model add --tier free --label "Custom free" \
  --base-url https://provider.example/v1 --model free-model-name \
  --priority 10
server llm-model add --tier free --label "Custom free backup" \
  --base-url https://provider.example/v1 --model backup-model-name \
  --priority 20
server llm-model add --tier paid --label "Custom paid" \
  --base-url https://provider.example/v1 --model paid-model-name \
  --priority 10
server llm-model list
server llm-model disable --id <uuid>
server llm-model enable --id <uuid>
```

Enabling reviews on the home server: apply the latest migrations,
set `AUTH_ENCRYPTION_KEY` in `.env`, deploy, add at least one free and
one paid model with the CLI, set `WORKER_ENABLED=true`, and redeploy
(or restart the container).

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

## Plan limits (step 7a)

Free installations get 50 reviews per monthly cycle and 2 active
repositories; paid installations get 500 and unlimited repositories
(`installations.plan`; Polar billing flips it, step 7b). Every
auto review, incremental re-review, and command counts as 1;
unknown/help/status commands are free.

Admission is race-safe: before model/GitHub side effects, each
counted job claims its webhook delivery as a `pending` usage
reservation in a transaction that locks the installation row.
Completed usage in the current cycle plus live pending claims can
never exceed the limit, so concurrent jobs cannot overshoot.
Expired pending claims do not consume quota, and a delivery retrying
its own expired claim is always re-admitted (it already held a
reservation). Output already posted before a partial failure is
finalized from its delivery marker without a new admission.

The cycle is anchored on the install/billing date
(`installations.cycle_started_at`); the current window is derived
from the anchor, preserving month-end anchoring (Jan 31 → Feb 28 →
Mar 31). When the limit is exhausted, the bot posts one upgrade
comment per PR per cycle (hidden marker; English or Bangla per
repository setting, linking https://niuna.rexio.pro, never exposing
model names), counts no usage, and creates no check run. A PR or
command on a free-plan repository beyond the 2 active ones enqueues
a `limit_comment` job that explains the repository limit once per
PR (command-triggered jobs keep author/collaborator authorization);
disabled, removed, suspended, draft, and bot cases stay silent.

## GitHub sign-in and dashboard API (step 8b)

Sign-in is GitHub only, through the GitHub App user-authorization
flow (`GET /api/v1/auth/github/start` → GitHub →
`GET /api/v1/auth/github/callback`). The backend exchanges the code,
fetches `GET /user` and `GET /user/installations` with the user
token, records the ownership mapping in `user_installations`
(migration `20261225000007`), and then **discards the token** — user
OAuth tokens are never stored or logged. The mapping is refreshed on
every login, so GitHub-side access changes take effect at the next
login (the documented trade-off for not storing tokens). Only
installations already tracked by webhook can be mapped; an
installation GitHub reports before its webhook lands appears after
the next login.

Sessions are opaque: the cookie (`niuna_session`) carries a random
token, the database stores only its SHA-256 hash (`sessions` table),
expiry is 30 days, and there is deliberately **no `SESSION_SECRET`**.
The cookie is `httpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, scoped
by `COOKIE_DOMAIN` when set. Dashboard queries are scoped through
`user_installations`, so another user's installation or repository
ID answers `404` (no IDOR, no existence leak). Mutations
(`PATCH`, logout) additionally require the `X-Niuna-Request: 1`
custom header and, when an `Origin` header is present, an
allowlisted origin; CORS allows credentialed requests from
`WEB_BASE_URL` and `https://niuna.rexio.pro` (plus
`http://localhost:3000` outside production) with `Vary: Origin`.
The post-login `return_to` is allowlisted to dashboard paths, so
the callback cannot be used as an open redirect. Usage in the
dashboard counts completed usage in the current cycle window from
the same anchored cycle logic as limit enforcement (step 7a), so
the reset date shown is the date enforcement resets.

Until the owner sets the OAuth credentials, sign-in degrades
gracefully: the start route answers `503 not_configured`,
`/api/v1/meta` reports `auth_configured: false`, and webhooks,
reviews, and commands keep running.

### Enabling sign-in (owner checklist)

In order, after this step is merged and deployed:

1. Apply migration `20261225000007_sessions_user_installations.sql`
   to Supabase (see `supabase/README.md`). It only adds the
   `sessions` and `user_installations` tables.
2. GitHub → SpritexAI organization → Settings → Developer settings →
   GitHub Apps → **RexiO Niuna** → set the **Callback URL** (user
   authorization) to exactly
   `https://niuna-api.rexio.pro/api/v1/auth/github/callback` and
   save. (If GitHub offers "Request user authorization (OAuth)
   during installation", leave it off — sign-in starts from the
   website, not from installation.)
3. On the same page, note the **Client ID** and click **Generate a
   new client secret**. Copy the secret once — GitHub shows it only
   at generation time.
4. In the home-server `.env` (entered personally, never in chat or
   git), set:

   ```bash
   GITHUB_OAUTH_CLIENT_ID=<client id from step 3>
   GITHUB_OAUTH_CLIENT_SECRET=<client secret from step 3>
   COOKIE_DOMAIN=.rexio.pro
   ```

   `WEB_BASE_URL` and `API_BASE_URL` keep their production
   defaults; do not set them unless the domains change.
5. Redeploy the backend (`./infra/deploy.sh pull` after the merge
   publishes the image), then confirm
   `GET https://niuna-api.rexio.pro/api/v1/meta` reports
   `"auth_configured": true`.
6. In Vercel, set `NEXT_PUBLIC_API_BASE_URL=https://niuna-api.rexio.pro`
   for the niuna-web project and redeploy the website (the code
   falls back to that origin, but the explicit value keeps local
   and preview environments honest).
7. Open https://niuna.rexio.pro, click **Sign in with GitHub**,
   authorize, and confirm the dashboard shows your installations,
   usage, and repositories. Sign out from Settings and confirm the
   dashboard asks you to sign in again.


## Polar billing (step 7b)

Pro checkout runs on Polar (merchant of record). The dashboard
creates a hosted checkout session per installation; Polar webhooks
keep `installations.plan` and the `subscriptions` table in sync.

Owner setup (values go in the home-server `.env` only):

1. `POLAR_ACCESS_TOKEN` — Polar dashboard → Settings → API Keys →
   create a token with `checkouts:write` and
   `customer_sessions:write` scopes.
2. `POLAR_PRODUCT_ID_PRO` — Polar dashboard → Products → RexiO
   Niuna Pro → copy the product ID.
3. `POLAR_WEBHOOK_SECRET` — Polar dashboard → Settings → Webhooks →
   Add Endpoint: URL `https://niuna-api.rexio.pro/webhooks/polar`,
   format Raw, events `subscription.created`, `subscription.updated`,
   `subscription.active`, `subscription.canceled`,
   `subscription.uncanceled`, `subscription.revoked`,
   `order.created`, `order.paid`, `order.refunded`. Copy the
   signing secret shown once at creation.
4. Redeploy; `GET /api/v1/meta` then reports
   `billing_configured: true`.

Behaviour: active/trialing/past-due subscriptions set plan `paid`
with the usage cycle anchored on the subscription period start;
cancellation keeps Pro until period end (`subscription.revoked`
downgrades to free). Events are idempotent on `webhook-id`
(`billing_events` ledger, no payloads/PII stored). A downgrade
only applies when our own subscription row exists, so a manually
granted paid plan is never downgraded by a foreign event. Until
the env values are set, billing endpoints answer
`503 not_configured` and the rest of the backend runs normally.

## Admin console API (step 9)

`/api/v1/admin/*` serves the niuna-admin SPA (private origin,
allowlisted for CORS/CSRF like the website origin once configured,
plus `http://localhost:5173` outside production).
Authorization layers on the dashboard session: no session → `401`,
signed in but `users.is_admin` is false → `403 forbidden`, and once
the admin has TOTP enabled, a session without a live elevation →
`403` with error code `totp_required` so the SPA can prompt for a
code. Mutations keep the `X-Niuna-Request: 1` CSRF rule. The only
console-related setting is `CONSOLE_ORIGIN`, set only in the server
environment — the console origin is not published in this public
repository and has no committed default; unset, console CORS and
the `/console` sign-in redirect stay disabled and a warning is
logged in production. Console sign-in passes the exact
allowlisted `return_to=/console` to
`GET /api/v1/auth/github/start`, and the callback redirects to the
console origin (failures return there with `?auth_error=…`); every
other `return_to` value keeps the dashboard allowlist, so there is
no open redirect. TOTP secrets and LLM API keys are encrypted with
the existing `AUTH_ENCRYPTION_KEY`; without it,
enrollment/verification and model key writes answer
`503 not_configured`. Migration
`20261225000009_admin_console.sql` adds `audit_log`,
`user_recovery_codes`, TOTP columns on `users`, and
`sessions.admin_elevated_until`. Granting admin is a database
action by the owner (`update public.users set is_admin = true
where github_login = '…'`); there is deliberately no API for it.

TOTP flow (RFC 6238, SHA-1, 6 digits, 30-second step, ±1 window,
replay protection via the last accepted step, lockout for 15
minutes after 5 consecutive failures → `429 totp_locked`):

1. `POST /api/v1/admin/totp/enroll` generates a secret, stores it
   encrypted as *pending*, and returns `{secret, otpauth_uri, …}`
   once, to the authenticated admin only. If TOTP is already
   enabled, re-enrollment requires an elevated session.
2. `POST /api/v1/admin/totp/verify` with `{code}` from the pending
   secret confirms enrollment: the secret becomes active, 8
   one-time recovery codes are returned once (only SHA-256 hashes
   are stored), and the session is elevated for 12 hours.
3. Later, the same verify endpoint with a code from the active
   secret — or an unused recovery code — re-elevates the session.
   Recovery codes elevate only; they never confirm enrollment.
   Until TOTP is first enabled, the admin API works without
   elevation so enrollment can bootstrap.

Every admin mutation (installation/user block and unblock, model
create/update/delete/reorder, TOTP enrollment start and
confirmation) writes an `audit_log` row in the same transaction;
metadata holds statuses and labels only, never PII or secrets.
Blocking an installation sets `status='blocked'` (the webhook
enqueue path and review engine already ignore non-active
installations, and the installation upsert preserves `blocked`
across GitHub events) and cancels its queued jobs. Blocking a user
sets `status='blocked'` and deletes their sessions; sign-in and
the session middleware already reject non-active users. Model API
keys are write-only: accepted on create/update, stored
AES-256-GCM-encrypted, and responses carry `key_set` only — the
key itself is never returned, logged, or audited. Overview review
counts are completed usage events; "today" and the 14-day series
use UTC calendar days, and plan mix excludes uninstalled
installations. Billing amounts are USD cents at the flat $9 Pro
price (`billing_events` stores no amount): MRR is paid+active
installations × $9, and the Polar fee estimate is 5% + 50¢ per
paid order over the last 30 days, with payout = gross − fees.

---

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../../assets/niuna-lockup-dark.png">
    <img src="../../assets/niuna-lockup-light.png" alt="Niuna" width="220">
  </picture><br>
  <strong>RexiO Niuna</strong> — built by
  <a href="https://github.com/SpritexAI">SpritexAI</a>
</p>

<p align="center">
  🚀 Launching on <a href="https://www.producthunt.com/products/rexio-niuna">Product Hunt</a> — December 26, 2026
</p>
