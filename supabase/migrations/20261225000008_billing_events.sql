-- RexiO Niuna — Polar billing event ledger (roadmap step 7b).
--
-- One row per processed Polar webhook event, keyed by the
-- Standard Webhooks webhook-id, so redeliveries and retries are
-- idempotent. Metadata only: event type and installation link,
-- never the payload (it carries customer PII).

set search_path = public, extensions;

create table public.billing_events (
  id                uuid primary key default gen_random_uuid(),
  provider          text not null
                    check (char_length(provider) between 1 and 50),
  provider_event_id text not null
                    check (char_length(provider_event_id) between 1 and 200),
  event_type        text not null
                    check (char_length(event_type) between 1 and 100),
  installation_id   uuid references public.installations (id)
                    on delete set null,
  created_at        timestamptz not null default now(),
  unique (provider, provider_event_id)
);

comment on table public.billing_events is
  'Processed billing webhook events for idempotency. No payloads, no PII.';

create index billing_events_installation_idx
  on public.billing_events (installation_id, created_at desc);

-- Backend-only access, like every other table (migration 000003).
alter table public.billing_events enable row level security;

-- Provider-side last-modified timestamp of the subscription, used
-- to reject out-of-order webhook deliveries that would restore
-- stale plan state (Polar does not guarantee delivery order).
alter table public.subscriptions
  add column provider_updated_at timestamptz;
