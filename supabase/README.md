<p align="center">
  <img src="../assets/hero.svg" alt="RexiO Niuna — database schema" width="100%">
</p>

# Database — Supabase Postgres

<p align="center">
  <a href="https://github.com/Seizmann/niuna/actions/workflows/ci.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="../LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0"></a>
</p>

RexiO Niuna stores **metadata only**. User code, diffs, and review
comment bodies are never stored, and no table has a column that could
hold them (REQUIREMENT.md section 7). The only free-text user content
in the schema is the per-repository custom instruction, capped at
2,000 characters.

Only the Go backend connects to this database, via `DATABASE_URL`.
The website and admin never talk to Supabase directly. Row level
security is enabled on every table with no policies, so the `anon`
and `authenticated` roles can read and write nothing; the backend's
service-role/`DATABASE_URL` connection bypasses RLS.

## Tables

| Table | Purpose |
| --- | --- |
| `users` | Dashboard/admin users identified by GitHub account. |
| `installations` | One row per GitHub App installation, with plan (`free`/`paid`), status, last known repository selection (`all`/`selected`, null when unknown), and the current usage-cycle start. |
| `repositories` | Installed repos plus per-repo settings: active flag, on/off, language (`en`/`bn`), ignore paths, custom instructions, and the opt-in autonomy toggles `auto_fix` / `auto_approve` / `auto_merge` (all default off). |
| `usage_events` | One row per review/command delivery. Command deliveries are first claimed `pending` (not counted) under an exclusive owner-token lease (`claim_token`/`claim_expires_at`, renewed while executing, atomically takeable after expiry), then finalized `completed` by the owner only after output is posted; current-cycle usage counts completed rows by `completed_at` from `installations.cycle_started_at`. |
| `reviews` | Per-PR review state (head/last-reviewed SHA, status, summary comment ID) for incremental re-review and dedupe. |
| `subscriptions` | Billing state per installation, synced from Polar webhooks. No card data. |
| `jobs` | Postgres-backed async queue (no Redis). Payloads carry IDs only. Workers claim with `FOR UPDATE SKIP LOCKED`. |
| `sessions` | Opaque dashboard/console sessions (hashed tokens, TOTP elevation timestamp). |
| `user_installations` | Which GitHub installations a signed-in user can access; refreshed at login. |
| `billing_events` | Idempotent ledger of Polar webhook events (IDs and state only, no payloads or PII). |
| `audit_log` | Admin action audit trail (block/unblock, model changes), written in the same transaction as the action. |
| `user_recovery_codes` | Hashed, single-use TOTP recovery codes for the console. |
| `llm_models` | LLM provider/model config per tier (free/paid), priority-ordered with fallback. API keys stored only as AES-256-GCM ciphertext; master key `AUTH_ENCRYPTION_KEY` lives in server env. Managed from Niuna Console (step 9); CLI bootstrap also available. |

Rules encoded in the schema:

- GitHub IDs are unique (`users.github_user_id`,
  `installations.github_installation_id`, repo ID per installation,
  one `reviews` row per repo + PR, one `usage_events` row per webhook
  delivery ID).
- Free plan: at most **2 active repositories** per installation,
  enforced by the `repositories_free_active_limit` trigger. The
  backend must lock the installation row (`SELECT ... FOR UPDATE`)
  when activating a repository so concurrent activations cannot race
  past the trigger.
- Deleting an installation cascades to its repositories, usage,
  reviews, subscriptions, and jobs (uninstall/account-deletion path).
- Enum-like fields use check constraints; mutable tables maintain
  `updated_at` via the `set_updated_at()` trigger.

## Migrations

Forward-only, timestamped SQL files in `migrations/`, applied in
filename order:

```text
20261224000001_core_identity.sql
20261224000002_activity_billing_jobs.sql
20261224000003_row_level_security.sql
20261224000004_llm_models.sql
20261224000005_installation_repository_selection.sql
20261224000006_usage_event_status.sql
20261225000007_sessions_user_installations.sql
20261225000008_billing_events.sql
20261225000009_admin_console.sql
20261225000010_autonomy_boundaries.sql
```

In production, merges to `main` apply new migrations automatically
through the Supabase GitHub integration; manual application is only
needed for local or fresh databases.

Apply to any PostgreSQL 16+ database (including the Supabase
project's direct connection) with:

```bash
for file in supabase/migrations/*.sql; do
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f "$file"
done
```

Never edit a migration that has been applied anywhere; add a new
timestamped file instead. There is no seed data.

## Tests

`tests/schema_assertions.sql` verifies table/RLS/index presence, the
metadata-only rule, constraint behavior, cycle counting, job
claiming, the free-plan repo limit, and cascade deletes. It runs in
a rolled-back transaction and leaves the database untouched:

```bash
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 \
  -f supabase/tests/schema_assertions.sql
```

CI runs both on every pull request: **Apply migrations to an empty
PostgreSQL database** and **Integration tests against real
PostgreSQL** (ephemeral `postgres:16-alpine` service containers).

---

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../assets/niuna-lockup-dark.png">
    <img src="../assets/niuna-lockup-light.png" alt="Niuna" width="220">
  </picture><br>
  <strong>RexiO Niuna</strong> — built by
  <a href="https://github.com/SpritexAI">SpritexAI</a>
</p>
