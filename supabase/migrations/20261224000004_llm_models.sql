-- RexiO Niuna — database-based LLM provider/model configuration.
--
-- DECISION (Sijan, 2026-12-24): provider/model configuration lives in
-- the database, not environment variables, so the admin panel (step 9)
-- can change it without a redeploy. Both tiers support multiple models
-- in priority order; the review engine tries the next model when one
-- fails. The provider is OpenAI-compatible (base_url + /chat/completions).
--
-- API keys are stored only as AES-256-GCM ciphertext
-- (api_key_encrypted). The master key is AUTH_ENCRYPTION_KEY in the
-- server environment; plaintext keys never reach the database, logs,
-- job payloads, or any API response.

set search_path = public, extensions;

create table public.llm_models (
  id                uuid primary key default gen_random_uuid(),
  tier              text not null check (tier in ('free', 'paid')),
  label             text not null check (char_length(label) between 1 and 100),
  base_url          text not null check (base_url ~ '^https?://[^[:space:]]+$'),
  model             text not null check (char_length(model) between 1 and 200),
  api_key_encrypted bytea not null check (octet_length(api_key_encrypted) > 28),
  priority          integer not null default 100 check (priority >= 0),
  enabled           boolean not null default true,
  temperature       numeric(3,2) not null default 0.20
                    check (temperature >= 0 and temperature <= 2),
  max_output_tokens integer not null default 4096
                    check (max_output_tokens between 256 and 65536),
  timeout_seconds   integer not null default 180
                    check (timeout_seconds between 10 and 600),
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now()
);

comment on table public.llm_models is
  'LLM provider/model config per tier, priority-ordered with fallback. API keys AES-256-GCM encrypted; master key in server env only.';
comment on column public.llm_models.api_key_encrypted is
  'AES-256-GCM ciphertext (nonce prepended). Never plaintext, never returned by APIs.';
comment on column public.llm_models.priority is
  'Lower runs first within the tier; on failure the next enabled model is tried.';

create index llm_models_tier_priority_idx
  on public.llm_models (tier, enabled, priority, created_at);

create trigger llm_models_set_updated_at
  before update on public.llm_models
  for each row execute function public.set_updated_at();

-- Same deny-all RLS safety net as every other table: only the backend
-- (service role / DATABASE_URL) can read or write.
alter table public.llm_models enable row level security;

-- Record which model produced a review (name only, never the key), for
-- cost/quality visibility in the admin panel later.
alter table public.reviews
  add column model_name text check (model_name is null or char_length(model_name) <= 200);
alter table public.usage_events
  add column model_name text check (model_name is null or char_length(model_name) <= 200);
