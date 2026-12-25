-- RexiO Niuna — admin console backend (roadmap step 9).
--
-- Adds: the admin audit log, TOTP two-factor state for admin users
-- (REQUIREMENT.md section 6: admin access restricted to the owner,
-- with TOTP like VaboBD's admin), hashed one-time recovery codes, and
-- per-session admin elevation.
--
-- Secrets: the TOTP secret is stored only as AES-256-GCM ciphertext
-- (nonce prepended, same secretbox format as llm_models API keys; the
-- master key is AUTH_ENCRYPTION_KEY in the server environment).
-- Recovery codes are stored only as SHA-256 hashes. The audit log
-- holds action metadata only — never PII, secrets, code, or diffs.
--
-- Idempotent: safe to re-apply (create/add column if not exists),
-- matching the style of migrations 20261224000006 and 20261225000007.

set search_path = public, extensions;

-- ---------------------------------------------------------------------------
-- audit_log — one row per admin mutation (block/unblock, model config
-- changes, TOTP enrollment). actor_user_id is set null if the admin
-- user row is ever deleted so history survives.
-- ---------------------------------------------------------------------------
create table if not exists public.audit_log (
  id            uuid primary key default gen_random_uuid(),
  actor_user_id uuid references public.users (id) on delete set null,
  action        text not null
                check (char_length(action) between 1 and 100),
  target_type   text not null
                check (char_length(target_type) between 1 and 50),
  target_id     text
                check (target_id is null
                       or char_length(target_id) between 1 and 200),
  metadata      jsonb not null default '{}'::jsonb
                check (jsonb_typeof(metadata) = 'object')
                check (pg_column_size(metadata) <= 4096),
  created_at    timestamptz not null default now()
);

comment on table public.audit_log is
  'Admin mutation audit trail. Action metadata only; never PII or secrets.';

create index if not exists audit_log_created_idx
  on public.audit_log (created_at desc);
create index if not exists audit_log_actor_created_idx
  on public.audit_log (actor_user_id, created_at desc);

-- ---------------------------------------------------------------------------
-- TOTP state on users. The pending secret is an enrollment that has
-- been generated but not yet confirmed with a valid code; confirming
-- promotes it to the active secret. Keeping them separate means an
-- abandoned re-enrollment never disables the working authenticator.
-- last_used_step is the RFC 6238 time step of the last accepted code
-- (replay protection). Failed verifications count toward a lockout.
-- ---------------------------------------------------------------------------
alter table public.users
  add column if not exists totp_secret_encrypted bytea
    check (totp_secret_encrypted is null
           or octet_length(totp_secret_encrypted) > 28),
  add column if not exists totp_pending_secret_encrypted bytea
    check (totp_pending_secret_encrypted is null
           or octet_length(totp_pending_secret_encrypted) > 28),
  add column if not exists totp_enabled_at timestamptz,
  add column if not exists totp_last_used_step bigint
    check (totp_last_used_step is null or totp_last_used_step >= 0),
  add column if not exists totp_failed_attempts integer not null default 0
    check (totp_failed_attempts >= 0),
  add column if not exists totp_locked_until timestamptz;

comment on column public.users.totp_secret_encrypted is
  'Active TOTP secret as AES-256-GCM ciphertext (nonce prepended). Never plaintext, never returned by APIs after enrollment.';
comment on column public.users.totp_pending_secret_encrypted is
  'Unconfirmed TOTP enrollment secret as AES-256-GCM ciphertext; promoted on first valid code.';
comment on column public.users.totp_last_used_step is
  'RFC 6238 time step of the last accepted TOTP code; codes at or before it are replays.';

-- ---------------------------------------------------------------------------
-- user_recovery_codes — one-time TOTP recovery codes, SHA-256 hashed.
-- Generated (8) when enrollment is confirmed; each is usable once.
-- ---------------------------------------------------------------------------
create table if not exists public.user_recovery_codes (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null
             references public.users (id) on delete cascade,
  code_hash  text not null unique
             check (code_hash ~ '^[0-9a-f]{64}$'),
  used_at    timestamptz,
  created_at timestamptz not null default now()
);

comment on table public.user_recovery_codes is
  'One-time admin TOTP recovery codes. Only SHA-256 hashes are stored.';

create index if not exists user_recovery_codes_user_idx
  on public.user_recovery_codes (user_id)
  where used_at is null;

-- ---------------------------------------------------------------------------
-- Session elevation: after a successful TOTP verification the session
-- is admin-elevated until this timestamp. Null = not elevated. Admin
-- API routes (other than TOTP enrollment/verification) require a
-- live elevation once TOTP is enabled for the admin.
-- ---------------------------------------------------------------------------
alter table public.sessions
  add column if not exists admin_elevated_until timestamptz;

comment on column public.sessions.admin_elevated_until is
  'Admin TOTP elevation expiry for this session; null when not elevated.';

-- Same deny-all RLS safety net as every other table: only the backend
-- (service role / DATABASE_URL) can read or write.
alter table public.audit_log enable row level security;
alter table public.user_recovery_codes enable row level security;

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
