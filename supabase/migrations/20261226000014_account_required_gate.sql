-- Account-required gate (owner decision, 2026-12-26): an installation
-- with no linked website account (no user_installations row) gets no
-- review, command, or fix work. PR/command events enqueue a
-- signup_notice job that posts one animated signup comment per PR
-- and consumes no quota. Payloads carry IDs only, as always.
alter table public.jobs
  drop constraint if exists jobs_type_check;
alter table public.jobs
  add constraint jobs_type_check
  check (type in ('auto_review', 'incremental_review', 'command',
                  'limit_comment', 'autonomy_fix', 'autonomy_merge',
                  'signup_notice'));

-- No new tables, so no new RLS policies: jobs keeps its deny-all RLS
-- from migration 20261224000003, and only the Go backend connects.
