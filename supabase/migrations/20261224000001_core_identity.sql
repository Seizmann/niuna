-- RexiO Niuna — core identity: users, installations, repositories.
--
-- METADATA ONLY (REQUIREMENT.md section 7, DECISION): user code, diffs,
-- and review comment bodies are never stored. No table in this schema has
-- a column that can hold them. The only free-text user content stored is
-- the dashboard custom instruction, length-capped below.
--
-- Supabase is used as the PostgreSQL database only. Only the Go backend
-- connects (via DATABASE_URL); RLS is enabled as a deny-all safety net in
-- migration 20261224000003.

set search_path = public, extensions;

create extension if not exists pgcrypto;

-- Keep updated_at honest on mutable tables.
create or replace function public.set_updated_at()
returns trigger
language plpgsql
as $$
begin
  new.updated_at := now();
  return new;
end;
$$;

-- ---------------------------------------------------------------------------
-- users — people who sign in with GitHub (dashboard/admin). GitHub sign-in
-- only; there is no email/password account (REQUIREMENT.md section 5).
-- ---------------------------------------------------------------------------
create table public.users (
  id             uuid primary key default gen_random_uuid(),
  github_user_id bigint not null unique check (github_user_id > 0),
  github_login   text not null check (char_length(github_login) between 1 and 39),
  display_name   text,
  avatar_url     text,
  email          text,
  is_admin       boolean not null default false,
  status         text not null default 'active'
                 check (status in ('active', 'blocked', 'deleted')),
  last_login_at  timestamptz,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now()
);

comment on table public.users is
  'Dashboard/admin users identified by GitHub account. Metadata only.';
comment on column public.users.is_admin is
  'Admin panel access (project owner). Checked by the backend, never by RLS.';

create trigger users_set_updated_at
  before update on public.users
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- installations — one row per GitHub App installation (personal account or
-- organization). Each installation has its own plan and usage cycle
-- (REQUIREMENT.md section 2). The monthly cycle is counted from
-- cycle_started_at (install date on free, billing date on paid).
-- ---------------------------------------------------------------------------
create table public.installations (
  id                     uuid primary key default gen_random_uuid(),
  github_installation_id bigint not null unique
                         check (github_installation_id > 0),
  account_github_id      bigint not null check (account_github_id > 0),
  account_login          text not null
                         check (char_length(account_login) between 1 and 39),
  account_type           text not null
                         check (account_type in ('user', 'organization')),
  owner_user_id          uuid references public.users (id) on delete set null,
  plan                   text not null default 'free'
                         check (plan in ('free', 'paid')),
  status                 text not null default 'active'
                         check (status in ('active', 'suspended', 'blocked', 'uninstalled')),
  cycle_started_at       timestamptz not null default now(),
  installed_at           timestamptz not null default now(),
  uninstalled_at         timestamptz,
  created_at             timestamptz not null default now(),
  updated_at             timestamptz not null default now(),
  check (status <> 'uninstalled' or uninstalled_at is not null)
);

comment on table public.installations is
  'GitHub App installations with plan and usage-cycle state. Metadata only.';
comment on column public.installations.cycle_started_at is
  'Start of the current monthly usage cycle (install or billing date).';

create index installations_account_idx
  on public.installations (account_github_id);
create index installations_owner_idx
  on public.installations (owner_user_id);
create index installations_status_idx
  on public.installations (status);

create trigger installations_set_updated_at
  before update on public.installations
  for each row execute function public.set_updated_at();

-- ---------------------------------------------------------------------------
-- repositories — repos the App is installed on, with per-repo dashboard
-- settings (REQUIREMENT.md section 5: on/off, language, ignore paths,
-- custom instructions). is_active marks the repos the bot works on; on the
-- free plan at most 2 may be active (enforced by trigger in migration
-- 20261224000002, with backend row locking for concurrency).
-- ---------------------------------------------------------------------------
create table public.repositories (
  id                  uuid primary key default gen_random_uuid(),
  installation_id     uuid not null
                      references public.installations (id) on delete cascade,
  github_repo_id      bigint not null check (github_repo_id > 0),
  full_name           text not null
                      check (full_name ~ '^[^/[:space:]]+/[^/[:space:]]+$'),
  is_private          boolean not null default false,
  is_active           boolean not null default false,
  is_enabled          boolean not null default true,
  language            text not null default 'en'
                      check (language in ('en', 'bn')),
  ignore_paths        text[] not null default '{}'
                      check (cardinality(ignore_paths) <= 100),
  custom_instructions text check (custom_instructions is null
                                  or char_length(custom_instructions) <= 2000),
  removed_at          timestamptz,
  created_at          timestamptz not null default now(),
  updated_at          timestamptz not null default now(),
  unique (installation_id, github_repo_id)
);

comment on table public.repositories is
  'Installed repositories and per-repo settings. Metadata only; no code.';
comment on column public.repositories.is_active is
  'Bot works on this repo. Free plan: at most 2 active per installation.';
comment on column public.repositories.custom_instructions is
  'Dashboard custom instruction, length-capped, untrusted input at review time.';

-- Active repos per installation (free-limit checks and dashboard listing).
create index repositories_active_idx
  on public.repositories (installation_id)
  where is_active and removed_at is null;
create index repositories_github_repo_idx
  on public.repositories (github_repo_id);

create trigger repositories_set_updated_at
  before update on public.repositories
  for each row execute function public.set_updated_at();
