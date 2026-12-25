-- RexiO Niuna — dashboard sign-in: opaque sessions and the
-- user-to-installation ownership mapping (roadmap step 8b).
--
-- Sign-in is GitHub only (REQUIREMENT.md section 5). The backend runs
-- the GitHub App user-authorization flow, fetches the user's
-- installations with the short-lived user token, records the ownership
-- mapping below, and then discards the token: user OAuth tokens are
-- never stored. Dashboard access is granted only through this mapping
-- (refreshed on every login), so installation access changes take
-- effect at the next login.
--
-- Sessions are opaque: the browser cookie carries a random token and
-- only its SHA-256 hash is stored here, so a database leak does not
-- leak usable session tokens. No SESSION_SECRET is needed.
--
-- METADATA ONLY, like every other table: no code, diffs, comment
-- bodies, or OAuth tokens anywhere in this migration.
--
-- Idempotent: safe to re-apply (create if not exists / drop trigger
-- if exists), matching the style of migration 20261224000006.

set search_path = public, extensions;

-- ---------------------------------------------------------------------------
-- sessions — one row per signed-in browser session (30-day expiry,
-- enforced by the backend comparing expires_at to now()).
-- ---------------------------------------------------------------------------
create table if not exists public.sessions (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null
             references public.users (id) on delete cascade,
  token_hash text not null unique
             check (token_hash ~ '^[0-9a-f]{64}$'),
  expires_at timestamptz not null,
  created_at timestamptz not null default now(),
  check (expires_at > created_at)
);

comment on table public.sessions is
  'Opaque dashboard sessions. Only the SHA-256 hash of the cookie token is stored.';
comment on column public.sessions.token_hash is
  'SHA-256 hex of the random session token in the browser cookie. Never the token itself.';

create index if not exists sessions_user_idx
  on public.sessions (user_id, expires_at desc);
create index if not exists sessions_expires_idx
  on public.sessions (expires_at);

-- ---------------------------------------------------------------------------
-- user_installations — which installations a signed-in user may see in
-- the dashboard. Written at login from GET /user/installations with
-- the user's own GitHub token (discarded afterwards) and refreshed on
-- every login: rows GitHub no longer reports are deleted. Only
-- installations already tracked in public.installations (via webhook)
-- can be mapped, enforced by the foreign key.
--
-- role is best-effort metadata: 'owner' for the user's own personal
-- installation, 'member' otherwise. GitHub's user-installations list
-- does not report organization roles, so the mapping itself — not the
-- role — is the dashboard authorization boundary in v1.
-- ---------------------------------------------------------------------------
create table if not exists public.user_installations (
  user_id                uuid not null
                         references public.users (id) on delete cascade,
  installation_id        uuid not null
                         references public.installations (id) on delete cascade,
  github_installation_id bigint not null
                         check (github_installation_id > 0),
  account_login          text not null
                         check (char_length(account_login) between 1 and 39),
  account_type           text not null
                         check (account_type in ('user', 'organization')),
  role                   text not null default 'member'
                         check (role in ('owner', 'member')),
  created_at             timestamptz not null default now(),
  updated_at             timestamptz not null default now(),
  primary key (user_id, installation_id)
);

comment on table public.user_installations is
  'Dashboard ownership mapping from GitHub user authorization, refreshed at each login. User OAuth tokens are never stored.';
comment on column public.user_installations.role is
  'Best-effort: owner for the personal installation, member otherwise. The mapping row is the authorization boundary.';

create index if not exists user_installations_installation_idx
  on public.user_installations (installation_id);

drop trigger if exists user_installations_set_updated_at
  on public.user_installations;
create trigger user_installations_set_updated_at
  before update on public.user_installations
  for each row execute function public.set_updated_at();

-- Same deny-all RLS safety net as every other table: only the backend
-- (service role / DATABASE_URL) can read or write.
alter table public.sessions enable row level security;
alter table public.user_installations enable row level security;

-- Revoke table/sequence privileges from Supabase's anon and
-- authenticated roles when they exist (they do not exist in plain
-- PostgreSQL CI). Re-running the blanket revoke also covers the two
-- new tables on databases where migration 20261224000003 ran first.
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
