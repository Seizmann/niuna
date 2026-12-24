-- RexiO Niuna — usage events, reviews, subscriptions, jobs, and the
-- free-plan active-repository limit.
--
-- METADATA ONLY (REQUIREMENT.md section 7, DECISION): no code, diffs, or
-- review comment bodies anywhere. Job payloads carry IDs only.

set search_path = public, extensions;

-- ---------------------------------------------------------------------------
-- usage_events — one row per counted review. Every auto review,
-- incremental re-review, and command counts as 1 (REQUIREMENT.md section 2).
-- Current-cycle usage = count rows for the installation since
-- installations.cycle_started_at. github_delivery_id makes webhook-driven
-- counting idempotent.
-- ---------------------------------------------------------------------------
create table public.usage_events (
  id                 uuid primary key default gen_random_uuid(),
  installation_id    uuid not null
                     references public.installations (id) on delete cascade,
  repository_id      uuid references public.repositories (id) on delete set null,
  kind               text not null
                     check (kind in ('auto_review', 'incremental_review',
                                     'command_review', 'command_explain',
                                     'command_summary')),
  pr_number          integer check (pr_number is null or pr_number > 0),
  github_delivery_id text unique,
  created_at         timestamptz not null default now()
);

comment on table public.usage_events is
  'One row per counted review/command. Metadata only; append-only by convention.';

-- Current-cycle counting per installation.
create index usage_events_installation_created_idx
  on public.usage_events (installation_id, created_at desc);
create index usage_events_repository_idx
  on public.usage_events (repository_id, created_at desc);

-- ---------------------------------------------------------------------------
-- reviews — per-PR review state for incremental re-review and dedupe.
-- Stores SHAs and the summary comment ID, never comment bodies or diffs.
-- ---------------------------------------------------------------------------
create table public.reviews (
  id                    uuid primary key default gen_random_uuid(),
  installation_id       uuid not null
                        references public.installations (id) on delete cascade,
  repository_id         uuid not null
                        references public.repositories (id) on delete cascade,
  pr_number             integer not null check (pr_number > 0),
  head_sha              text not null check (head_sha ~ '^[0-9a-f]{7,64}$'),
  last_reviewed_sha     text check (last_reviewed_sha is null
                                    or last_reviewed_sha ~ '^[0-9a-f]{7,64}$'),
  status                text not null default 'queued'
                        check (status in ('queued', 'running', 'completed',
                                          'failed', 'skipped', 'limit_reached')),
  summary_comment_id    bigint check (summary_comment_id is null
                                      or summary_comment_id > 0),
  limit_comment_posted_at timestamptz,
  last_reviewed_at      timestamptz,
  created_at            timestamptz not null default now(),
  updated_at            timestamptz not null default now(),
  unique (repository_id, pr_number)
);

comment on table public.reviews is
  'Per-PR review state (SHAs, status, summary comment ID). No diffs or bodies.';
comment on column public.reviews.limit_comment_posted_at is
  'When the limit-reached comment was posted; at most once per PR.';

create index reviews_installation_status_idx
  on public.reviews (installation_id, status);
create index reviews_repository_idx
  on public.reviews (repository_id, pr_number);

create trigger reviews_set_updated_at
  before update on public.reviews
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- subscriptions — provider-agnostic billing state (provider choice is OPEN:
-- Paddle vs Polar, REQUIREMENT.md section 2). Flat per installation.
-- ---------------------------------------------------------------------------
create table public.subscriptions (
  id                       uuid primary key default gen_random_uuid(),
  installation_id          uuid not null
                           references public.installations (id) on delete cascade,
  provider                 text not null
                           check (char_length(provider) between 1 and 50),
  provider_customer_id     text,
  provider_subscription_id text,
  plan                     text not null default 'paid'
                           check (plan in ('free', 'paid')),
  status                   text not null default 'active'
                           check (status in ('active', 'past_due', 'paused',
                                             'cancelled', 'expired')),
  current_period_start     timestamptz,
  current_period_end       timestamptz,
  cancel_at_period_end     boolean not null default false,
  cancelled_at             timestamptz,
  created_at               timestamptz not null default now(),
  updated_at               timestamptz not null default now(),
  check (current_period_end is null or current_period_start is null
         or current_period_end > current_period_start)
);

comment on table public.subscriptions is
  'Provider-agnostic subscription state per installation. No card data.';

create unique index subscriptions_provider_subscription_key
  on public.subscriptions (provider, provider_subscription_id)
  where provider_subscription_id is not null;
create index subscriptions_installation_status_idx
  on public.subscriptions (installation_id, status);

create trigger subscriptions_set_updated_at
  before update on public.subscriptions
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- jobs — Postgres-backed async queue (REQUIREMENT.md section 7; no Redis).
-- Payload carries IDs only, never code/diffs/comment bodies. Workers claim
-- with SELECT ... FOR UPDATE SKIP LOCKED on the partial index below.
-- ---------------------------------------------------------------------------
create table public.jobs (
  id              uuid primary key default gen_random_uuid(),
  type            text not null
                  check (type in ('auto_review', 'incremental_review',
                                  'command', 'limit_comment')),
  installation_id uuid references public.installations (id) on delete cascade,
  repository_id   uuid references public.repositories (id) on delete cascade,
  payload         jsonb not null default '{}'::jsonb
                  check (jsonb_typeof(payload) = 'object')
                  check (pg_column_size(payload) <= 8192),
  dedupe_key      text unique,
  status          text not null default 'queued'
                  check (status in ('queued', 'running', 'completed',
                                    'failed', 'dead')),
  attempts        integer not null default 0 check (attempts >= 0),
  max_attempts    integer not null default 5 check (max_attempts > 0),
  run_after       timestamptz not null default now(),
  locked_at       timestamptz,
  locked_by       text,
  last_error      text check (last_error is null
                              or char_length(last_error) <= 2000),
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now()
);

comment on table public.jobs is
  'Postgres-backed job queue. Payload contains IDs only, never user code.';
comment on column public.jobs.dedupe_key is
  'Idempotency key (e.g. webhook delivery + job type); unique when present.';

-- Job claiming: oldest due queued job first.
create index jobs_claim_idx
  on public.jobs (run_after, created_at)
  where status = 'queued';
create index jobs_locked_idx
  on public.jobs (locked_at)
  where status = 'running';
create index jobs_installation_idx
  on public.jobs (installation_id, created_at desc);

create trigger jobs_set_updated_at
  before update on public.jobs
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- Free-plan limit: at most 2 active repositories per free installation
-- (REQUIREMENT.md section 2, DECISION). The backend must lock the
-- installation row (SELECT ... FOR UPDATE) when activating a repo so
-- concurrent activations cannot race past this trigger.
-- ---------------------------------------------------------------------------
create or replace function public.enforce_free_active_repo_limit()
returns trigger
language plpgsql
as $$
declare
  v_plan text;
  v_active_count integer;
begin
  if not new.is_active or new.removed_at is not null then
    return new;
  end if;

  select plan into v_plan
  from public.installations
  where id = new.installation_id;

  if v_plan is distinct from 'free' then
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
  'Free plan: max 2 active repos per installation. Backend locks installation row when activating.';

create trigger repositories_free_active_limit
  before insert or update of is_active, installation_id, removed_at
  on public.repositories
  for each row execute function public.enforce_free_active_repo_limit();
