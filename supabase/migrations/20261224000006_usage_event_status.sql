-- RexiO Niuna — command usage claim/finalize state.
--
-- A known command first claims its webhook delivery ID with a pending
-- usage row, then finalizes that row to completed only after its public
-- output has been posted. The claim is exclusive: claim_token is the
-- owner token and claim_expires_at its lease. Exactly one worker wins
-- the insert (or the atomic takeover of an expired lease); the owner
-- renews the lease while executing, and only the owner token may
-- finalize or release. Retries can therefore distinguish "already
-- completed" (skip model and GitHub side effects), "held by a live
-- worker" (retry with backoff, no side effects), and "lease expired"
-- (take over and resume/finalize) without double-counting or
-- double-posting. Pending rows are not counted usage; only completed
-- rows count, by completed_at.

set search_path = public, extensions;

alter table public.usage_events
  add column if not exists status text not null default 'completed'
    check (status in ('pending', 'completed')),
  add column if not exists completed_at timestamptz default now(),
  add column if not exists claim_token text,
  add column if not exists claim_expires_at timestamptz;

-- Normalize defaults and conditional-column nullability for databases
-- where the columns already existed in a pre-constraint form. In
-- particular, ADD COLUMN IF NOT EXISTS does not make an existing
-- nullable status column NOT NULL, and a CHECK constraint evaluates
-- to unknown (and therefore passes) for a NULL status. The explicit
-- backfill and SET NOT NULL below close that gap. completed_at and
-- the claim fields must remain nullable because their nullability is
-- conditional on status.
alter table public.usage_events
  alter column status set default 'completed',
  alter column completed_at set default now(),
  alter column completed_at drop not null,
  alter column claim_token drop not null,
  alter column claim_expires_at drop not null;

-- Reconcile rows written before the claim columns/constraint existed
-- (for example by an earlier schema that already had pending rows)
-- before adding the constraint, which validates existing rows.
-- A NULL status predates claim tracking, so that usage was already
-- counted: backfill it as completed at its creation time.
-- gen_random_uuid comes from pgcrypto (migration 000001) via the
-- extensions search_path set above.
update public.usage_events
set status = 'completed',
    completed_at = coalesce(completed_at, created_at, now()),
    claim_token = null,
    claim_expires_at = null
where status is null;

-- Legacy pending rows without a usable owner token get a generated
-- token with an already expired lease, so the next worker delivery
-- can atomically take the claim over; output markers prevent
-- duplicate posting/counting. A pending row that already has an
-- owner token keeps its lease expiry when one is recorded.
update public.usage_events
set completed_at = null,
    claim_token = case
      when claim_token is null or claim_token = ''
        then gen_random_uuid()::text
      else claim_token
    end,
    claim_expires_at = case
      when claim_token is null or claim_token = ''
        then now() - interval '1 second'
      else coalesce(claim_expires_at, now() - interval '1 second')
    end
where status = 'pending';

update public.usage_events
set completed_at = coalesce(completed_at, created_at, now()),
    claim_token = null,
    claim_expires_at = null
where status = 'completed';

-- Only now, after every NULL status has been reconciled, make the
-- invariant structural. Re-adding the named constraint (instead of
-- trusting a same-named legacy constraint) guarantees the exact
-- pending/completed nullability rules below.
alter table public.usage_events
  alter column status set not null;

alter table public.usage_events
  drop constraint if exists usage_events_status_completed_at_check;

alter table public.usage_events
  add constraint usage_events_status_completed_at_check
  check (
    (status = 'pending' and completed_at is null
       and claim_token is not null and claim_token <> ''
       and claim_expires_at is not null)
    or (status = 'completed' and completed_at is not null
       and claim_token is null and claim_expires_at is null)
  );

comment on column public.usage_events.status is
  'pending = command delivery claimed, output not finalized, not counted; completed = counted usage.';
comment on column public.usage_events.completed_at is
  'When usage was finalized and became countable; null while pending.';
comment on column public.usage_events.claim_token is
  'Exclusive owner token of a pending command claim; null once completed.';
comment on column public.usage_events.claim_expires_at is
  'Lease expiry of a pending command claim; owner renews while executing, expired leases may be taken over atomically.';

create index if not exists usage_events_installation_status_completed_idx
  on public.usage_events (installation_id, status, completed_at desc);
