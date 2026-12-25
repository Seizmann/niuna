-- RexiO Niuna — "Star for 7-day Pro trial" (owner decision 2026-12-25).
--
-- A free installation may claim Pro once by starring Seizmann/niuna on
-- GitHub: trial_claimed_at / trial_ends_at record the one-time claim
-- (7 days, no card). installations.plan stays the *stored* (billing)
-- plan; the *effective* plan is paid while trial_ends_at > now() even
-- when plan = 'free'. Unstarring after the claim does not revoke the
-- trial. Trial-window usage never counts against the free allowance
-- after expiry (enforced in the backend usage queries).

set search_path = public, extensions;

alter table public.installations
  add column trial_claimed_at timestamptz,
  add column trial_ends_at timestamptz,
  add constraint installations_trial_window_check check (
    (trial_claimed_at is null and trial_ends_at is null)
    or (trial_claimed_at is not null and trial_ends_at is not null
        and trial_ends_at > trial_claimed_at)
  );

comment on column public.installations.trial_claimed_at is
  'When the one-time star-for-Pro trial was claimed; null = never claimed (once per installation, ever).';
comment on column public.installations.trial_ends_at is
  'When the star trial ends (claim + 7 days). Effective plan is paid while trial_ends_at > now(), regardless of stored plan.';

-- Active trials are counted for the admin overview; partial index
-- keeps it tiny (most installations never claim).
create index installations_trial_ends_idx
  on public.installations (trial_ends_at)
  where trial_ends_at is not null;

-- ---------------------------------------------------------------------------
-- Free-plan active-repository cap: does not apply while a star trial
-- is active (trial_ends_at > now()) or the stored plan is paid. Same
-- guard as migration 20261224000002 otherwise; the backend still locks
-- the installation row when activating.
-- ---------------------------------------------------------------------------
create or replace function public.enforce_free_active_repo_limit()
returns trigger
language plpgsql
as $$
declare
  v_plan text;
  v_trial_ends_at timestamptz;
  v_active_count integer;
begin
  if not new.is_active or new.removed_at is not null then
    return new;
  end if;

  select plan, trial_ends_at into v_plan, v_trial_ends_at
  from public.installations
  where id = new.installation_id;

  -- Paid stored plan, or an active star trial (effective paid):
  -- unlimited active repositories.
  if v_plan is distinct from 'free'
     or (v_trial_ends_at is not null and v_trial_ends_at > now()) then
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
  'Free plan: max 2 active repos per installation, unless stored plan is paid or a star trial is active (trial_ends_at > now()). Backend locks installation row when activating.';
