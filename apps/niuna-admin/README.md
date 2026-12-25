<p align="center">
  <img src="../../assets/hero-admin.svg" alt="Niuna Console — owner-only operations panel" width="100%">
</p>

<p align="center">
  <strong>The owner's control room for RexiO Niuna.</strong><br>
  Installations, users, usage, revenue, and model configuration —
  behind GitHub sign-in plus TOTP, for the project owner only.
</p>

<p align="center">
  <a href="https://github.com/Seizmann/niuna/actions/workflows/ci.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0"></a>
  <img src="https://img.shields.io/badge/React-19-61dafb.svg" alt="React 19">
  <img src="https://img.shields.io/badge/Vite-7-646cff.svg" alt="Vite 7">
</p>

> Part of the [RexiO Niuna](../../README.md) monorepo. This is an
> internal operations tool, not a customer surface. Product decisions
> live in [`REQUIREMENT.md`](../../REQUIREMENT.md).

## ✨ What's inside

- **Overview** — KPI cards (installations, active repositories,
  reviews today, MRR, users), 14-day review volume chart, plan mix,
  recent audit activity, and system health, all from real API data.
- **Installations** — searchable, filterable table with plan chips,
  usage bars, and status (including Blocked and Past due); a detail
  drawer with repositories and Polar customer info; block/unblock
  with confirmation. Blocking stops reviews immediately; data is kept.
- **Users** — account list with installation counts, plan, last
  activity, and block/unblock.
- **LLM Models** — free/paid tier groups in priority order with
  fallback, enabled toggles, and an add/edit form. API keys are
  write-only: the console shows "Key set · encrypted" and a replace
  field, never the key value. Keys are AES-256-GCM encrypted at rest
  in the backend.
- **Billing** — MRR, revenue, Polar fee estimate (5% + 50¢), payout
  estimate, subscriptions breakdown, and a recent orders table
  (Paid / Refunded / Past due).
- **Settings** — TOTP authenticator enrollment and recovery codes.
- **Shell** — collapsible sidebar with icon rail and tooltips,
  sectioned navigation with counts, mobile bottom navigation,
  loading skeletons, empty and error states, and toasts. Dense,
  calm, console-grade UI in the Niuna brand system (Geist/Geist Mono,
  near-black green, emerald accent).

## 🔐 Access model

- GitHub sign-in (same backend OAuth flow as the dashboard), then a
  **TOTP second factor**: after enrollment, admin API calls require
  an elevated session (6-digit code or one-time recovery code,
  12-hour elevation, replay protection, lockout after repeated
  failures).
- Admin rights are granted by a manual database action by the owner
  (`users.is_admin`); there is deliberately no API for it.
- The console holds **no secrets** and talks only to the backend's
  `/api/v1/admin/*` API with the shared `.rexio.pro` session cookie.
- Every sensitive action (block/unblock, model changes) is written
  to the backend audit log in the same transaction.

## 🏗️ Architecture

```text
src/
  pages/        Overview, Installations, Users, LLM Models,
                Billing, Settings, Login
  components/   Sidebar shell, tables, drawer, dialogs, charts
  lib/          Typed admin API client
```

| Variable | Purpose |
| --- | --- |
| `VITE_API_BASE_URL` | Backend API origin. Production: `https://niuna-api.rexio.pro`. |

## 🛠️ Development

Prerequisites: Node.js 22+ and pnpm (pinned via `packageManager` in
the root `package.json`). From the repository root:

```bash
pnpm install --frozen-lockfile
pnpm --filter @niuna/niuna-admin dev        # local dev server
pnpm --filter @niuna/niuna-admin lint
pnpm --filter @niuna/niuna-admin typecheck
pnpm --filter @niuna/niuna-admin test
pnpm --filter @niuna/niuna-admin build
```

A working console needs the backend running with an admin user —
see [`apps/niuna-backend/README.md`](../niuna-backend/README.md)
(admin console API and owner checklist).

## 🚀 Deployment

Vercel, separate project, root directory `apps/niuna-admin`, on a
private domain that is deliberately not published in this
repository, env `VITE_API_BASE_URL` only — no secrets on Vercel.
The backend's `CONSOLE_ORIGIN` must be set to the console origin in
the server environment (no committed default); sign-in uses an
allowlisted `return_to=/console` redirect, so there is no
open-redirect surface.

## 📄 License

[AGPL-3.0](../../LICENSE), same as the rest of RexiO Niuna.

---

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../../assets/niuna-lockup-dark.png">
    <img src="../../assets/niuna-lockup-light.png" alt="Niuna" width="220">
  </picture><br>
  <strong>Niuna Console</strong> — built by
  <a href="https://github.com/SpritexAI">SpritexAI</a>
</p>

<p align="center">
  🚀 Launching on <a href="https://www.producthunt.com/products/rexio-niuna">Product Hunt</a> — December 26, 2026
</p>
