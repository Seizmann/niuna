-- RexiO Niuna — row level security safety net.
--
-- Only the Go backend connects to this database (via DATABASE_URL /
-- service role, which bypasses RLS). The website and admin never talk to
-- Supabase directly. RLS is therefore enabled on every table with no
-- policies: anon and authenticated roles can read and write nothing.
-- If a future feature ever needs direct client access, add narrow
-- policies in a new migration instead of weakening this default.

set search_path = public, extensions;

alter table public.users          enable row level security;
alter table public.installations  enable row level security;
alter table public.repositories   enable row level security;
alter table public.usage_events   enable row level security;
alter table public.reviews        enable row level security;
alter table public.subscriptions  enable row level security;
alter table public.jobs           enable row level security;

-- Revoke table/sequence privileges from Supabase's anon and authenticated
-- roles when they exist (they do not exist in plain PostgreSQL CI).
do $$
begin
  if exists (select 1 from pg_roles where rolname = 'anon') then
    execute 'revoke all on all tables in schema public from anon';
    execute 'revoke all on all sequences in schema public from anon';
    execute 'alter default privileges in schema public revoke all on tables from anon';
    execute 'alter default privileges in schema public revoke all on sequences from anon';
  end if;

  if exists (select 1 from pg_roles where rolname = 'authenticated') then
    execute 'revoke all on all tables in schema public from authenticated';
    execute 'revoke all on all sequences in schema public from authenticated';
    execute 'alter default privileges in schema public revoke all on tables from authenticated';
    execute 'alter default privileges in schema public revoke all on sequences from authenticated';
  end if;
end;
$$;
