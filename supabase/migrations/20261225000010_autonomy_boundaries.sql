-- RexiO Niuna — autonomy boundaries (owner decisions, 2026-12-25).
--
-- Per-repository opt-in toggles, all default OFF and individually
-- enabled from the dashboard:
--   auto_fix     — commit fixes for review findings directly to the
--                  PR branch (Free and Pro; each fix counts 1 review).
--   auto_approve — Pro only; approve when the latest review has no
--                  Critical or Warning findings.
--   auto_merge   — Pro only; squash-merge when all CI checks pass,
--                  the latest review is clean, and the PR is approved.
-- Plan gating for auto_approve/auto_merge is enforced by the backend
-- (dashboard settings API and the review engine); the columns only
-- record the owner's choice, so a downgrade keeps the setting but it
-- stops taking effect until the plan is paid again.
--
-- METADATA ONLY: finding counts and SHAs are stored, never finding
-- bodies, code, or diffs. Autonomy actions are audited in audit_log
-- (migration 20261225000009); actor_user_id is null for bot actions.
--
-- Idempotent: safe to re-apply, matching recent migrations.

set search_path = public, extensions;

alter table public.repositories
  add column if not exists auto_fix boolean not null default false,
  add column if not exists auto_approve boolean not null default false,
  add column if not exists auto_merge boolean not null default false;

comment on column public.repositories.auto_fix is
  'Opt-in: Niuna commits fixes for review findings to the PR branch. Default off; Free and Pro; each fix counts 1 review.';
comment on column public.repositories.auto_approve is
  'Opt-in: Niuna approves PRs whose latest review has no Critical/Warning findings. Default off; Pro only (backend-enforced).';
comment on column public.repositories.auto_merge is
  'Opt-in: Niuna squash-merges PRs when CI passes, the latest review is clean, and the PR is approved. Default off; Pro only (backend-enforced).';

-- Per-PR autonomy state on the existing review row: the latest
-- review's finding counts (for the head SHA in last_reviewed_sha),
-- the auto-fix attempt counter (hard cap 3 per PR), and the last
-- Niuna fix commit (loop prevention and partial-failure recovery).
alter table public.reviews
  add column if not exists critical_count integer not null default 0
    check (critical_count >= 0),
  add column if not exists warning_count integer not null default 0
    check (warning_count >= 0),
  add column if not exists suggestion_count integer not null default 0
    check (suggestion_count >= 0),
  add column if not exists fix_attempts integer not null default 0
    check (fix_attempts between 0 and 3),
  add column if not exists last_fix_sha text
    check (last_fix_sha is null or last_fix_sha ~ '^[0-9a-f]{7,64}$');

comment on column public.reviews.critical_count is
  'Critical findings in the latest completed review of last_reviewed_sha. Counts only; bodies are never stored.';
comment on column public.reviews.warning_count is
  'Warning findings in the latest completed review of last_reviewed_sha.';
comment on column public.reviews.fix_attempts is
  'Auto-fix commits attempted for this PR; hard cap 3 (schema-enforced).';
comment on column public.reviews.last_fix_sha is
  'Head SHA of the most recent Niuna auto-fix commit on this PR.';

-- Fix usage kinds: every fix (automatic or command-triggered) counts
-- as 1 review against the monthly limit, like reviews and commands.
alter table public.usage_events
  drop constraint if exists usage_events_kind_check;
alter table public.usage_events
  add constraint usage_events_kind_check
  check (kind in ('auto_review', 'incremental_review',
                  'command_review', 'command_explain',
                  'command_summary', 'auto_fix', 'command_fix'));

-- Autonomy job types: autonomy_fix runs one fix flow after a review
-- with findings; autonomy_merge re-evaluates merge conditions when
-- checks or approvals change. Payloads carry IDs only, as always.
alter table public.jobs
  drop constraint if exists jobs_type_check;
alter table public.jobs
  add constraint jobs_type_check
  check (type in ('auto_review', 'incremental_review', 'command',
                  'limit_comment', 'autonomy_fix', 'autonomy_merge'));

-- No new tables, so no new RLS policies: repositories/reviews keep
-- their deny-all RLS from migration 20261224000003, and only the Go
-- backend connects.
