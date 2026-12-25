-- RexiO Niuna schema assertions.
-- Run after applying all migrations to a real PostgreSQL database:
--   psql -v ON_ERROR_STOP=1 -f supabase/tests/schema_assertions.sql
-- Everything runs inside a transaction that is rolled back, so the
-- database is left untouched.

begin;

-- ---------------------------------------------------------------------------
-- Structure: tables exist, RLS enabled, key indexes/constraints present,
-- and no column can hold code, diffs, or comment bodies.
-- ---------------------------------------------------------------------------
do $$
declare
  t text;
  expected_tables text[] := array[
    'users', 'installations', 'repositories', 'usage_events',
    'reviews', 'subscriptions', 'jobs', 'llm_models',
    'sessions', 'user_installations', 'billing_events',
    'audit_log', 'user_recovery_codes'
  ];
  expected_indexes text[] := array[
    'installations_account_idx', 'installations_trial_ends_idx',
    'repositories_active_idx',
    'usage_events_installation_created_idx',
    'usage_events_installation_status_completed_idx',
    'reviews_repository_idx',
    'subscriptions_provider_subscription_key', 'jobs_claim_idx',
    'llm_models_tier_priority_idx', 'sessions_user_idx',
    'user_installations_installation_idx',
    'billing_events_installation_idx', 'audit_log_created_idx',
    'user_recovery_codes_user_idx'
  ];
  idx text;
begin
  foreach t in array expected_tables loop
    if to_regclass('public.' || t) is null then
      raise exception 'missing table public.%', t;
    end if;
    if not (select relrowsecurity from pg_class
            where oid = ('public.' || t)::regclass) then
      raise exception 'RLS not enabled on public.%', t;
    end if;
  end loop;

  foreach idx in array expected_indexes loop
    if to_regclass('public.' || idx) is null then
      raise exception 'missing index public.%', idx;
    end if;
  end loop;

  -- Metadata-only rule: no code/diff/body columns anywhere in the schema.
  if exists (
    select 1 from information_schema.columns
    where table_schema = 'public'
      and column_name in ('code', 'diff', 'patch', 'body', 'comment_body',
                          'review_body', 'file_content', 'source')
  ) then
    raise exception 'forbidden content column found (metadata-only rule)';
  end if;

  -- Repository selection reconciliation state.
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'installations'
                   and column_name = 'repository_selection' and data_type = 'text') then
    raise exception 'installations.repository_selection must be text';
  end if;

  -- Usage claim/finalize state.
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'usage_events'
                   and column_name = 'status' and data_type = 'text'
                   and is_nullable = 'NO') then
    raise exception 'usage_events.status must be non-null text';
  end if;
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'usage_events'
                   and column_name = 'completed_at'
                   and data_type = 'timestamp with time zone') then
    raise exception 'usage_events.completed_at must be timestamptz';
  end if;
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'usage_events'
                   and column_name = 'claim_token' and data_type = 'text') then
    raise exception 'usage_events.claim_token must be text';
  end if;
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'usage_events'
                   and column_name = 'claim_expires_at'
                   and data_type = 'timestamp with time zone') then
    raise exception 'usage_events.claim_expires_at must be timestamptz';
  end if;
  if not exists (select 1 from pg_constraint
                 where conrelid = 'public.usage_events'::regclass
                   and conname = 'usage_events_status_completed_at_check') then
    raise exception 'usage_events claim constraint missing';
  end if;
  -- No legacy row may retain a NULL or otherwise invalid status:
  -- a CHECK alone would let NULL through as unknown, so the
  -- migration backfills NULLs and sets status NOT NULL explicitly.
  if exists (select 1 from public.usage_events
             where status is null
                or status not in ('pending', 'completed')) then
    raise exception 'usage row with null or invalid status';
  end if;
  -- Legacy pending rows must have been reconciled by the migration
  -- into takeover-eligible claims before the constraint validated.
  if exists (select 1 from public.usage_events
             where status = 'pending'
               and (completed_at is not null
                    or claim_token is null
                    or claim_token = ''
                    or claim_expires_at is null)) then
    raise exception 'pending usage row without claim lease';
  end if;
  if exists (select 1 from public.usage_events
             where status = 'completed'
               and (completed_at is null
                    or claim_token is not null
                    or claim_expires_at is not null)) then
    raise exception 'completed usage row with claim fields set';
  end if;

  -- LLM config: API key exists only as bytea ciphertext.
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'llm_models'
                   and column_name = 'api_key_encrypted' and data_type = 'bytea') then
    raise exception 'llm_models.api_key_encrypted must be bytea ciphertext';
  end if;
  if exists (select 1 from information_schema.columns
             where table_schema = 'public' and table_name = 'llm_models'
               and column_name in ('api_key', 'api_key_plaintext', 'key')) then
    raise exception 'llm_models must not have a plaintext key column';
  end if;

  -- Dashboard sign-in (step 8b): session token stored as hash only,
  -- and no OAuth token column anywhere.
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'sessions'
                   and column_name = 'token_hash' and data_type = 'text'
                   and is_nullable = 'NO') then
    raise exception 'sessions.token_hash must be non-null text';
  end if;
  if exists (select 1 from information_schema.columns
             where table_schema = 'public'
               and column_name in ('oauth_token', 'access_token',
                                   'refresh_token', 'session_token')) then
    raise exception 'OAuth/session token plaintext column found';
  end if;
  if not exists (select 1 from pg_constraint
                 where conrelid = 'public.user_installations'::regclass
                   and contype = 'p') then
    raise exception 'user_installations has no primary key';
  end if;

  -- Admin console (step 9): TOTP secret is bytea ciphertext only,
  -- recovery codes are hashes, sessions carry elevation expiry.
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'users'
                   and column_name = 'totp_secret_encrypted'
                   and data_type = 'bytea') then
    raise exception 'users.totp_secret_encrypted must be bytea ciphertext';
  end if;
  if exists (select 1 from information_schema.columns
             where table_schema = 'public' and table_name = 'users'
               and column_name in ('totp_secret', 'totp_plaintext')) then
    raise exception 'users must not have a plaintext TOTP secret column';
  end if;
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'sessions'
                   and column_name = 'admin_elevated_until'
                   and data_type = 'timestamp with time zone') then
    raise exception 'sessions.admin_elevated_until must be timestamptz';
  end if;
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public'
                   and table_name = 'user_recovery_codes'
                   and column_name = 'code_hash' and data_type = 'text'
                   and is_nullable = 'NO') then
    raise exception 'user_recovery_codes.code_hash must be non-null text';
  end if;

  -- Autonomy boundaries (2026-12-25): per-repo toggles default off,
  -- finding counts and the capped fix-attempt counter on reviews.
  if exists (
    select 1 from information_schema.columns
    where table_schema = 'public' and table_name = 'repositories'
      and column_name in ('auto_fix', 'auto_approve', 'auto_merge')
      and (data_type <> 'boolean' or is_nullable <> 'NO'
           or column_default is distinct from 'false')
  ) or (select count(*) from information_schema.columns
        where table_schema = 'public' and table_name = 'repositories'
          and column_name in ('auto_fix', 'auto_approve',
                              'auto_merge')) <> 3 then
    raise exception 'autonomy toggles must be non-null boolean default false';
  end if;
  if (select count(*) from information_schema.columns
      where table_schema = 'public' and table_name = 'reviews'
        and column_name in ('critical_count', 'warning_count',
                            'suggestion_count', 'fix_attempts')
        and data_type = 'integer' and is_nullable = 'NO'
        and column_default = '0') <> 4 then
    raise exception 'review finding counts / fix_attempts must be integer default 0';
  end if;
  if not exists (select 1 from information_schema.columns
                 where table_schema = 'public' and table_name = 'reviews'
                   and column_name = 'last_fix_sha'
                   and data_type = 'text') then
    raise exception 'reviews.last_fix_sha must be text';
  end if;

  -- Star trial (2026-12-25): claim window columns + check.
  if (select count(*) from information_schema.columns
      where table_schema = 'public' and table_name = 'installations'
        and column_name in ('trial_claimed_at', 'trial_ends_at')
        and data_type = 'timestamp with time zone'
        and is_nullable = 'YES') <> 2 then
    raise exception 'installations trial columns must be nullable timestamptz';
  end if;
  if not exists (select 1 from pg_constraint
                 where conrelid = 'public.installations'::regclass
                   and conname = 'installations_trial_window_check') then
    raise exception 'installations trial window check missing';
  end if;

  -- Unique GitHub IDs.
  if not exists (select 1 from pg_constraint
                 where conrelid = 'public.users'::regclass
                   and contype = 'u') then
    raise exception 'users has no unique constraint';
  end if;
  if not exists (select 1 from pg_constraint
                 where conrelid = 'public.installations'::regclass
                   and contype = 'u') then
    raise exception 'installations has no unique constraint';
  end if;
  if not exists (select 1 from pg_constraint
                 where conrelid = 'public.reviews'::regclass
                   and contype = 'u') then
    raise exception 'reviews has no unique constraint (repo + PR)';
  end if;
end;
$$;

-- ---------------------------------------------------------------------------
-- Smoke: insert/select respecting constraints, cycle counting, job claim
-- shape, and the free-plan 2-active-repo limit.
-- ---------------------------------------------------------------------------
do $$
declare
  v_user uuid;
  v_installation uuid;
  v_repo1 uuid;
  v_repo2 uuid;
  v_repo3 uuid;
  v_count integer;
  v_job uuid;
begin
  insert into public.users (github_user_id, github_login)
  values (1001, 'octocat-test')
  returning id into v_user;

  insert into public.installations
    (github_installation_id, account_github_id, account_login,
     account_type, owner_user_id, repository_selection)
  values (2001, 1001, 'octocat-test', 'user', v_user, 'selected')
  returning id into v_installation;

  -- Invalid repository selection values must be rejected.
  begin
    update public.installations
    set repository_selection = 'some'
    where id = v_installation;
    raise exception 'invalid repository_selection was not rejected';
  exception when check_violation then
    null; -- expected
  end;

  insert into public.repositories
    (installation_id, github_repo_id, full_name, is_active, language)
  values (v_installation, 3001, 'octocat-test/one', true, 'bn')
  returning id into v_repo1;
  insert into public.repositories
    (installation_id, github_repo_id, full_name, is_active)
  values (v_installation, 3002, 'octocat-test/two', true)
  returning id into v_repo2;
  insert into public.repositories
    (installation_id, github_repo_id, full_name, is_active)
  values (v_installation, 3003, 'octocat-test/three', false)
  returning id into v_repo3;

  -- Third active repo on free plan must be rejected by the trigger.
  begin
    update public.repositories set is_active = true where id = v_repo3;
    raise exception 'free-plan active repo limit was not enforced';
  exception when check_violation then
    null; -- expected
  end;

  -- Paid plan lifts the repo limit.
  update public.installations set plan = 'paid' where id = v_installation;
  update public.repositories set is_active = true where id = v_repo3;
  update public.installations set plan = 'free' where id = v_installation;
  update public.repositories set is_active = false where id = v_repo3;

  -- An active star trial (stored plan still free) lifts it too;
  -- an expired trial does not.
  update public.installations
  set trial_claimed_at = now(), trial_ends_at = now() + interval '7 days'
  where id = v_installation;
  update public.repositories set is_active = true where id = v_repo3;
  update public.repositories set is_active = false where id = v_repo3;
  update public.installations
  set trial_claimed_at = now() - interval '8 days',
      trial_ends_at = now() - interval '1 day'
  where id = v_installation;
  begin
    update public.repositories set is_active = true where id = v_repo3;
    raise exception 'expired trial lifted the free-plan repo limit';
  exception when check_violation then
    null; -- expected
  end;
  -- Half-set / inverted trial windows are rejected.
  begin
    update public.installations
    set trial_claimed_at = now(), trial_ends_at = null
    where id = v_installation;
    raise exception 'half-set trial window was not rejected';
  exception when check_violation then
    null; -- expected
  end;
  update public.installations
  set trial_claimed_at = null, trial_ends_at = null
  where id = v_installation;

  -- Usage counting in the current cycle.
  insert into public.usage_events
    (installation_id, repository_id, kind, pr_number, github_delivery_id)
  values
    (v_installation, v_repo1, 'auto_review', 1, 'delivery-1'),
    (v_installation, v_repo1, 'incremental_review', 1, 'delivery-2'),
    (v_installation, v_repo2, 'command_summary', 7, 'delivery-3');

  -- A pending command claim is not counted usage.
  insert into public.usage_events
    (installation_id, repository_id, kind, pr_number, github_delivery_id,
     status, completed_at, claim_token, claim_expires_at)
  values (v_installation, v_repo1, 'command_review', 1, 'delivery-pending',
          'pending', null, 'owner-token', now() + interval '90 seconds');

  -- A pending claim without an owner lease is rejected.
  begin
    insert into public.usage_events
      (installation_id, repository_id, kind, pr_number, github_delivery_id,
       status, completed_at)
    values (v_installation, v_repo1, 'command_review', 1,
            'delivery-pending-no-lease', 'pending', null);
    raise exception 'pending usage without claim lease was not rejected';
  exception when check_violation then
    null; -- expected
  end;

  select count(*) into v_count
  from public.usage_events ue
  join public.installations i on i.id = ue.installation_id
  where ue.installation_id = v_installation
    and ue.status = 'completed'
    and ue.completed_at >= i.cycle_started_at;
  if v_count <> 3 then
    raise exception 'cycle usage count expected 3, got %', v_count;
  end if;

  -- Invalid usage status / inconsistent completion time rejected.
  begin
    insert into public.usage_events
      (installation_id, kind, github_delivery_id, status)
    values (v_installation, 'auto_review', 'delivery-null-status', null);
    raise exception 'null usage status was not rejected';
  exception when not_null_violation then
    null; -- expected
  end;
  begin
    update public.usage_events set status = 'counted'
    where github_delivery_id = 'delivery-pending';
    raise exception 'invalid usage status was not rejected';
  exception when check_violation then
    null; -- expected
  end;
  begin
    update public.usage_events set completed_at = now()
    where github_delivery_id = 'delivery-pending';
    raise exception 'pending usage with completed_at was not rejected';
  exception when check_violation then
    null; -- expected
  end;

  -- Duplicate delivery id must be rejected (idempotent counting).
  begin
    insert into public.usage_events
      (installation_id, kind, github_delivery_id)
    values (v_installation, 'auto_review', 'delivery-1');
    raise exception 'duplicate github_delivery_id was not rejected';
  exception when unique_violation then
    null; -- expected
  end;

  -- Review state upsert shape: unique per repo + PR.
  insert into public.reviews
    (installation_id, repository_id, pr_number, head_sha, status)
  values (v_installation, v_repo1, 1, '0123456789abcdef0123456789abcdef01234567',
          'completed');
  begin
    insert into public.reviews
      (installation_id, repository_id, pr_number, head_sha)
    values (v_installation, v_repo1, 1,
            '0123456789abcdef0123456789abcdef01234567');
    raise exception 'duplicate review row for repo+PR was not rejected';
  exception when unique_violation then
    null; -- expected
  end;

  -- Autonomy defaults: toggles off, counts zero, attempts zero.
  if exists (select 1 from public.repositories
             where id = v_repo1
               and (auto_fix or auto_approve or auto_merge)) then
    raise exception 'autonomy toggles must default to false';
  end if;
  update public.repositories
  set auto_fix = true, auto_approve = true, auto_merge = true
  where id = v_repo1;
  -- Fix attempts are capped at 3 by the schema.
  update public.reviews set fix_attempts = 3,
    critical_count = 1, warning_count = 2, suggestion_count = 0,
    last_fix_sha = '0123456789abcdef0123456789abcdef01234567'
  where repository_id = v_repo1 and pr_number = 1;
  begin
    update public.reviews set fix_attempts = 4
    where repository_id = v_repo1 and pr_number = 1;
    raise exception 'fix_attempts cap was not enforced';
  exception when check_violation then
    null; -- expected
  end;
  -- Fix usage kinds and autonomy job types are accepted.
  insert into public.usage_events
    (installation_id, repository_id, kind, pr_number, github_delivery_id)
  values
    (v_installation, v_repo1, 'auto_fix', 1, 'delivery-auto-fix'),
    (v_installation, v_repo1, 'command_fix', 1, 'delivery-command-fix');
  insert into public.jobs
    (type, installation_id, repository_id, payload, dedupe_key)
  values
    ('autonomy_fix', v_installation, v_repo1,
     jsonb_build_object('pr_number', 1), 'job-autonomy-fix'),
    ('autonomy_merge', v_installation, v_repo1,
     jsonb_build_object('pr_number', 1), 'job-autonomy-merge');
  -- Keep later cascade counts unaffected by the fix usage rows.
  delete from public.usage_events
  where github_delivery_id in ('delivery-auto-fix',
                               'delivery-command-fix');

  -- Subscription + job rows.
  insert into public.subscriptions
    (installation_id, provider, provider_customer_id,
     provider_subscription_id, status,
     current_period_start, current_period_end)
  values (v_installation, 'paddle', 'cus_test', 'sub_test', 'active',
          now(), now() + interval '1 month');

  insert into public.jobs
    (type, installation_id, repository_id, payload, dedupe_key)
  values ('auto_review', v_installation, v_repo1,
          jsonb_build_object('pr_number', 1), 'job-delivery-1')
  returning id into v_job;

  -- Job claiming query shape (oldest due queued job).
  select id into v_job
  from public.jobs
  where status = 'queued' and run_after <= now()
  order by run_after, created_at
  for update skip locked
  limit 1;
  if v_job is null then
    raise exception 'queued job was not claimable';
  end if;

  -- Invalid enum values must be rejected.
  begin
    insert into public.repositories
      (installation_id, github_repo_id, full_name, language)
    values (v_installation, 3004, 'octocat-test/four', 'fr');
    raise exception 'invalid language was not rejected';
  exception when check_violation then
    null; -- expected
  end;

  -- Dashboard sign-in smoke: session + ownership mapping rows, hash
  -- shape enforced, duplicate token hash rejected.
  insert into public.sessions (user_id, token_hash, expires_at)
  values (v_user, repeat('a', 64), now() + interval '30 days');
  begin
    insert into public.sessions (user_id, token_hash, expires_at)
    values (v_user, repeat('a', 64), now() + interval '30 days');
    raise exception 'duplicate session token_hash was not rejected';
  exception when unique_violation then
    null; -- expected
  end;
  begin
    insert into public.sessions (user_id, token_hash, expires_at)
    values (v_user, 'not-a-sha256-hash', now() + interval '30 days');
    raise exception 'non-hash session token was not rejected';
  exception when check_violation then
    null; -- expected
  end;
  insert into public.user_installations
    (user_id, installation_id, github_installation_id, account_login,
     account_type, role)
  values (v_user, v_installation, 2001, 'octocat-test', 'user', 'owner');
  begin
    insert into public.user_installations
      (user_id, installation_id, github_installation_id, account_login,
       account_type, role)
    values (v_user, v_installation, 2001, 'octocat-test', 'user', 'admin');
    raise exception 'invalid user_installations role was not rejected';
  exception when check_violation or unique_violation then
    null; -- expected
  end;

  -- Admin console smoke: audit row, recovery code hash shape,
  -- session elevation column.
  insert into public.audit_log
    (actor_user_id, action, target_type, target_id, metadata)
  values (v_user, 'installation_blocked', 'installation',
          v_installation::text, '{"previous_status":"active"}'::jsonb);
  insert into public.user_recovery_codes (user_id, code_hash)
  values (v_user, repeat('b', 64));
  begin
    insert into public.user_recovery_codes (user_id, code_hash)
    values (v_user, 'not-a-sha256-hash');
    raise exception 'non-hash recovery code was not rejected';
  exception when check_violation then
    null; -- expected
  end;
  update public.sessions
  set admin_elevated_until = now() + interval '12 hours'
  where user_id = v_user;

  -- Cascade: deleting the installation removes its metadata.
  delete from public.installations where id = v_installation;
  select count(*) into v_count from public.repositories
  where installation_id = v_installation;
  if v_count <> 0 then
    raise exception 'repositories did not cascade on installation delete';
  end if;
  select count(*) into v_count from public.user_installations
  where installation_id = v_installation;
  if v_count <> 0 then
    raise exception 'user_installations did not cascade on installation delete';
  end if;
  delete from public.users where id = v_user;
  select count(*) into v_count from public.sessions
  where user_id = v_user;
  if v_count <> 0 then
    raise exception 'sessions did not cascade on user delete';
  end if;
  select count(*) into v_count from public.user_recovery_codes
  where user_id = v_user;
  if v_count <> 0 then
    raise exception 'recovery codes did not cascade on user delete';
  end if;
end;
$$;

rollback;

select 'schema assertions passed' as result;
