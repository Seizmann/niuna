-- RexiO Niuna — Pro grants, referrals, and creator invites
-- (owner decisions 2026-12-26).
--
-- One ledger for every non-billing Pro entitlement: the star trial,
-- referral rewards, admin gifts, and creator invites all become
-- pro_grants rows. installations.plan stays the *stored* (billing)
-- plan; the *effective* plan is paid while the stored plan is paid,
-- a star trial is active, or installations.grant_ends_at > now().
-- grant_ends_at is the denormalized max ends_at over non-revoked
-- grants, maintained by the backend in the same transaction as every
-- grant insert/revoke (internal/grants), so enforcement paths read
-- one column instead of aggregating the ledger.
--
-- Referrals: a user shares https://niuna.rexio.pro/r/<referral_code>;
-- attribution is recorded at GitHub sign-in. When the referred user
-- completes 20 counted reviews the referrer earns 3 Pro days, capped
-- at 30 reward days per calendar month (UTC). One referrer per
-- referred user, ever (unique referred_user_id).
--
-- Creator invites: single-use codes the admin mints for creators;
-- only the SHA-256 hash is stored (code shown once at creation).
-- Redeeming (at sign-in, once the user has a personal installation)
-- grants 30 Pro days.
--
-- METADATA ONLY, like every other table: no code, diffs, or comment
-- bodies. Invite codes are stored hashed, never in plaintext.
--
-- Idempotent where practical (create/add column if not exists),
-- matching migrations 20261224000006 and later. The trial backfill
-- is guarded so re-applying never duplicates a trial grant.

set search_path = public, extensions;

-- ---------------------------------------------------------------------------
-- pro_grants — the entitlement ledger. One row per grant of Pro days
-- that did not come from Polar billing. Grants stack: a new grant
-- starts at max(now(), current grant_ends_at) so overlapping
-- entitlements extend instead of wasting days. Revocation is a
-- timestamp, never a delete, so finance/support can audit history.
-- ---------------------------------------------------------------------------
create table if not exists public.pro_grants (
  id              uuid primary key default gen_random_uuid(),
  installation_id uuid not null
                  references public.installations (id) on delete cascade,
  grant_source text not null
                  check (grant_source in ('trial', 'referral', 'admin_gift',
                                    'creator_invite')),
  starts_at       timestamptz not null,
  ends_at         timestamptz not null,
  revoked_at      timestamptz,
  reason          text
                  check (reason is null
                         or char_length(reason) between 1 and 500),
  created_by      uuid references public.users (id) on delete set null,
  metadata        jsonb not null default '{}'::jsonb
                  check (jsonb_typeof(metadata) = 'object')
                  check (pg_column_size(metadata) <= 4096),
  created_at      timestamptz not null default now(),
  check (ends_at > starts_at)
  -- No revoked_at >= starts_at check: a future-stacked grant
  -- (starts_at ahead of now) must be revocable before it starts.
);

comment on table public.pro_grants is
  'Non-billing Pro entitlement ledger: star trial, referral rewards, admin gifts, creator invites. Effective plan is paid while a non-revoked grant covers now() (via installations.grant_ends_at).';
comment on column public.pro_grants.grant_source is
  'trial | referral | admin_gift | creator_invite.';
comment on column public.pro_grants.created_by is
  'Admin who created the grant (admin_gift / creator_invite); null for trial and referral rewards.';
comment on column public.pro_grants.metadata is
  'Grant context (referral/invite IDs, reward days). Metadata only; never PII or secrets.';

-- Active-grant lookups and the grant_ends_at recompute.
create index if not exists pro_grants_installation_idx
  on public.pro_grants (installation_id, ends_at desc)
  where revoked_at is null;
create index if not exists pro_grants_grant_source_created_idx
  on public.pro_grants (grant_source, created_at desc);

-- ---------------------------------------------------------------------------
-- creator_invites — single-use invite codes. Created before users
-- gains pending_invite_id (the foreign key target). Only the SHA-256
-- hash of the code is stored; the plaintext is shown to the admin
-- exactly once at creation, like TOTP recovery codes.
-- ---------------------------------------------------------------------------
create table if not exists public.creator_invites (
  id                        uuid primary key default gen_random_uuid(),
  code_hash                 text not null unique
                            check (code_hash ~ '^[0-9a-f]{64}$'),
  label                     text not null
                            check (char_length(label) between 1 and 100),
  expires_at                timestamptz not null,
  redeemed_by_user_id       uuid references public.users (id)
                            on delete set null,
  redeemed_installation_id  uuid references public.installations (id)
                            on delete set null,
  redeemed_at               timestamptz,
  revoked_at                timestamptz,
  created_by                uuid references public.users (id)
                            on delete set null,
  created_at                timestamptz not null default now(),
  check (expires_at > created_at),
  -- redeemed_by_user_id may become null if that user is deleted
  -- (on delete set null); redeemed_at is kept as history.
  check (redeemed_by_user_id is null or redeemed_at is not null)
);

comment on table public.creator_invites is
  'Single-use creator invite codes (30 Pro days on redemption). Only SHA-256 hashes are stored; the code is shown once at creation.';
comment on column public.creator_invites.label is
  'Admin-facing label (who/what the invite is for). Never shown to the redeemer.';

create index if not exists creator_invites_created_idx
  on public.creator_invites (created_at desc);

-- ---------------------------------------------------------------------------
-- referrals — one row per referred user, ever. milestone_reached_at
-- is set exactly once when the referred user completes 20 counted
-- reviews; reward_grant_id points at the referrer's reward grant and
-- stays null when the referrer's monthly cap was already full
-- (milestone reached, reward 0 — the finance rule, documented in
-- REQUIREMENT.md section 2).
-- ---------------------------------------------------------------------------
create table if not exists public.referrals (
  id                   uuid primary key default gen_random_uuid(),
  referrer_user_id     uuid not null
                       references public.users (id) on delete cascade,
  referred_user_id     uuid not null unique
                       references public.users (id) on delete cascade,
  milestone_reached_at timestamptz,
  reward_grant_id      uuid references public.pro_grants (id)
                       on delete set null,
  created_at           timestamptz not null default now(),
  check (referrer_user_id <> referred_user_id),
  check (reward_grant_id is null or milestone_reached_at is not null)
);

comment on table public.referrals is
  'Referral attribution recorded at sign-in. One referrer per referred user, ever; self-referral is rejected by check constraint.';

create index if not exists referrals_referrer_idx
  on public.referrals (referrer_user_id, created_at desc);

-- ---------------------------------------------------------------------------
-- users: referral_code (generated lazily by the backend on first
-- referral-dashboard read; nullable + unique) and pending_invite_id
-- (an invite presented at sign-in before the user had a personal
-- installation to grant; redeemed exactly once when one exists).
-- ---------------------------------------------------------------------------
alter table public.users
  add column if not exists referral_code text unique
    check (referral_code is null
           or referral_code ~ '^[A-Z0-9]{8}$'),
  add column if not exists pending_invite_id uuid
    references public.creator_invites (id) on delete set null;

comment on column public.users.referral_code is
  'Public referral code (8 chars) for https://niuna.rexio.pro/r/<code>. Generated lazily by the backend; null until first requested.';
comment on column public.users.pending_invite_id is
  'Creator invite presented at sign-in, awaiting a personal installation to redeem onto. Cleared on redemption or when the invite dies.';

-- ---------------------------------------------------------------------------
-- installations.grant_ends_at — denormalized max ends_at over
-- non-revoked pro_grants. Maintained by the backend in the same
-- transaction as every grant insert/revoke; enforcement (effective
-- plan, repo-cap trigger below) reads this column only.
-- ---------------------------------------------------------------------------
alter table public.installations
  add column if not exists grant_ends_at timestamptz;

comment on column public.installations.grant_ends_at is
  'Max ends_at over non-revoked pro_grants (denormalized, backend-maintained). Effective plan is paid while grant_ends_at > now().';

create index if not exists installations_grant_ends_idx
  on public.installations (grant_ends_at)
  where grant_ends_at is not null;

-- ---------------------------------------------------------------------------
-- Backfill: every installation that already claimed the star trial
-- gets its trial pro_grants row, and grant_ends_at starts at
-- trial_ends_at. Guarded on "no trial grant exists yet" so
-- re-applying this migration never duplicates the row.
-- ---------------------------------------------------------------------------
insert into public.pro_grants
  (installation_id, grant_source, starts_at, ends_at, reason, metadata)
select i.id, 'trial', i.trial_claimed_at, i.trial_ends_at,
       'Star trial (backfilled)',
       jsonb_build_object('backfilled', true)
from public.installations i
where i.trial_claimed_at is not null
  and not exists (
    select 1 from public.pro_grants g
    where g.installation_id = i.id and g.grant_source = 'trial');

update public.installations i
set grant_ends_at = (
  select max(g.ends_at) from public.pro_grants g
  where g.installation_id = i.id and g.revoked_at is null)
where i.grant_ends_at is null
  and exists (
    select 1 from public.pro_grants g
    where g.installation_id = i.id and g.revoked_at is null);

-- ---------------------------------------------------------------------------
-- Free-plan active-repository cap: does not apply while any Pro
-- grant is active (grant_ends_at > now(), which includes an active
-- star trial), a star trial is active, or the stored plan is paid.
-- Same guard as migration 20261225000011 otherwise; the backend
-- still locks the installation row when activating.
-- ---------------------------------------------------------------------------
create or replace function public.enforce_free_active_repo_limit()
returns trigger
language plpgsql
as $$
declare
  v_plan text;
  v_trial_ends_at timestamptz;
  v_grant_ends_at timestamptz;
  v_active_count integer;
begin
  if not new.is_active or new.removed_at is not null then
    return new;
  end if;

  select plan, trial_ends_at, grant_ends_at
    into v_plan, v_trial_ends_at, v_grant_ends_at
  from public.installations
  where id = new.installation_id;

  -- Paid stored plan, active star trial, or any active Pro grant
  -- (referral reward, admin gift, creator invite): unlimited
  -- active repositories.
  if v_plan is distinct from 'free'
     or (v_trial_ends_at is not null and v_trial_ends_at > now())
     or (v_grant_ends_at is not null and v_grant_ends_at > now()) then
    return new;
  end if;

  select count(*) into v_active_count
  from public.repositories
  where installation_id = new.installation_id
    and is_active
    and removed_at is null
    and id <> new.id;

  if v_active_count >= 2 then
    raise exception 'free plan allows at most 2 active repositories per installation'
      using errcode = 'check_violation';
  end if;

  return new;
end;
$$;

comment on function public.enforce_free_active_repo_limit() is
  'Free plan: max 2 active repos per installation, unless stored plan is paid, a star trial is active, or a Pro grant is active (grant_ends_at > now()). Backend locks installation row when activating.';

-- Same deny-all RLS safety net as every other table: only the
-- backend (service role / DATABASE_URL) can read or write.
alter table public.pro_grants enable row level security;
alter table public.referrals enable row level security;
alter table public.creator_invites enable row level security;

-- Revoke table/sequence privileges from Supabase's anon and
-- authenticated roles when they exist (they do not exist in plain
-- PostgreSQL CI), covering the new tables on databases where
-- migration 20261224000003 ran first.
do $$
begin
  if exists (select 1 from pg_roles where rolname = 'anon') then
    execute 'revoke all on all tables in schema public from anon';
    execute 'revoke all on all sequences in schema public from anon';
  end if;

  if exists (select 1 from pg_roles where rolname = 'authenticated') then
    execute 'revoke all on all tables in schema public from authenticated';
    execute 'revoke all on all sequences in schema public from authenticated';
  end if;
end;
$$;
