-- RexiO Niuna — animated status comments (owner decision, 2026-12-25).
--
-- One status comment per PR: posted as soon as work starts
-- (reviewing/fixing animated banner) and edited in place through
-- every transition (reviewed, fixed, failed, approve/merge status
-- line). The status comment is the same comment as the review
-- summary, so status_comment_id is backfilled from
-- summary_comment_id and the backend keeps both in sync.
--
-- status_state/status_head_sha record the last transition (metadata
-- only — never comment bodies). status_claim_token +
-- status_claim_expires_at serialize the create-or-edit step under a
-- short lease so concurrent triggers (synchronize, command, fix)
-- cannot create two status comments; an expired claim is taken over
-- and the comment is adopted by its hidden marker.
--
-- Idempotent: safe to re-apply, matching recent migrations. No new
-- tables, so the migration CI table count is unchanged and no new
-- RLS policies are needed (reviews keeps its deny-all RLS).

set search_path = public, extensions;

alter table public.reviews
  add column if not exists status_comment_id bigint
    check (status_comment_id is null or status_comment_id > 0),
  add column if not exists status_state text
    check (status_state is null or status_state in
      ('reviewing', 'reviewed', 'fixing', 'fixed', 'failed',
       'approved', 'merged', 'merge_refused')),
  add column if not exists status_head_sha text
    check (status_head_sha is null
           or status_head_sha ~ '^[0-9a-f]{7,64}$'),
  add column if not exists status_claim_token text,
  add column if not exists status_claim_expires_at timestamptz;

-- The status comment is the summary comment: adopt the existing ID
-- so the first transition edits it instead of posting a second one.
update public.reviews
set status_comment_id = summary_comment_id
where status_comment_id is null and summary_comment_id is not null;

comment on column public.reviews.status_comment_id is
  'GitHub ID of the one animated status comment for this PR (same comment as summary_comment_id; kept in sync by the backend).';
comment on column public.reviews.status_state is
  'Last status-comment transition: reviewing, reviewed, fixing, fixed, failed, approved, merged, or merge_refused. Metadata only.';
comment on column public.reviews.status_head_sha is
  'Head SHA the last status transition described.';
comment on column public.reviews.status_claim_token is
  'Owner token for the short lease serializing status-comment create-or-edit; null when unclaimed.';
comment on column public.reviews.status_claim_expires_at is
  'Status claim lease expiry; an expired claim may be taken over by the next trigger.';
