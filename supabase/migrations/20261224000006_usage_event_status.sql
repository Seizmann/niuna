-- RexiO Niuna — command usage claim/finalize state.
--
-- A known command first claims its webhook delivery ID with a pending
-- usage row, then finalizes that row to completed only after its public
-- output has been posted. Retries can therefore distinguish "already
-- completed" (skip model and GitHub side effects) from "claimed but not
-- finalized" (resume/finalize) without double-counting. Pending rows
-- are not counted usage; only completed rows count, by completed_at.

set search_path = public, extensions;

alter table public.usage_events
  add column status text not null default 'completed'
    check (status in ('pending', 'completed')),
  add column completed_at timestamptz default now();

update public.usage_events
set completed_at = created_at
where completed_at is null;

alter table public.usage_events
  add constraint usage_events_status_completed_at_check
  check (
    (status = 'pending' and completed_at is null)
    or (status = 'completed' and completed_at is not null)
  );

comment on column public.usage_events.status is
  'pending = command delivery claimed, output not finalized, not counted; completed = counted usage.';
comment on column public.usage_events.completed_at is
  'When usage was finalized and became countable; null while pending.';

create index usage_events_installation_status_completed_idx
  on public.usage_events (installation_id, status, completed_at desc);
