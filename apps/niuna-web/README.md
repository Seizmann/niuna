<p align="center">
  <img src="../../assets/hero-web.svg" alt="Niuna Web — website, dashboard, and docs" width="100%">
</p>

<p align="center">
  <strong>The public face of RexiO Niuna.</strong><br>
  Landing page, user dashboard, documentation, and legal pages for the
  autonomous GitHub code-review agent — live at
  <a href="https://niuna.rexio.pro">niuna.rexio.pro</a>.
</p>

<p align="center">
  <a href="https://github.com/Seizmann/niuna/actions/workflows/ci.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="../../LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0"></a>
  <img src="https://img.shields.io/badge/Next.js-16-black.svg" alt="Next.js 16">
  <img src="https://img.shields.io/badge/React-19-61dafb.svg" alt="React 19">
</p>

> Part of the [RexiO Niuna](../../README.md) monorepo. Product decisions
> live in [`REQUIREMENT.md`](../../REQUIREMENT.md); this README covers
> only the web app.

## ✨ What's inside

- **Landing page** — hybrid dark/light design with an animated hero
  review loop on desktop, low-animation responsive layout on mobile,
  and `prefers-reduced-motion` respected throughout.
- **Dashboard** (`/dashboard`) — GitHub sign-in only, no passwords.
  Live usage and cycle reset, repository list with search, filters,
  sorting and pagination, per-repository settings drawer (review on/off,
  English/Bangla, ignore paths, custom instructions), and the opt-in
  autonomy toggles — auto-fix, auto-approve, auto-merge — all default
  off, with Pro gating and confirmation dialogs for approve/merge.
  Collapsible sidebar with an icon rail on desktop, bottom navigation
  on mobile.
- **Billing** (`/dashboard/billing`) — real plan and usage state,
  Polar checkout for Pro ($9/month per installation) and the Polar
  customer portal for managing the subscription.
- **Docs and legal** — `/docs`, `/privacy`, `/terms`, and `/refund`,
  written for users and for merchant-of-record review. Support:
  [support@rexio.pro](mailto:support@rexio.pro).
- **SEO + AEO** — per-page metadata and canonical URLs, OpenGraph and
  Twitter cards with a generated 1200×630 social image, `sitemap.xml`,
  `robots.txt`, dashboard `noindex`, a JSON-LD entity graph
  (SpritexAI → RexiO → RexiO Niuna, open source AGPL-3.0 with the
  GitHub repository linked), FAQ structured data mirroring the visible
  FAQ, and `/llms.txt` for answer engines.

## 🏗️ Architecture

```text
src/
  app/          Routes: landing, dashboard, docs, privacy, terms,
                refund, sitemap/robots/manifest, OG image
  components/   Landing sections, dashboard shell, settings drawer
  lib/          Typed API client for the Go backend
```

The web app holds **no secrets**. It talks to the Go backend
(`apps/niuna-backend`) over HTTPS with the shared `.rexio.pro`
session cookie; GitHub OAuth, billing, and all data access happen
server-side in the backend. The only configuration is the public API
origin:

| Variable | Purpose |
| --- | --- |
| `NEXT_PUBLIC_API_BASE_URL` | Backend API origin. Production: `https://niuna-api.rexio.pro`. Defaults to the production origin when unset; set it for local development against a local backend. |

## 🛠️ Development

Prerequisites: Node.js 22+ and pnpm (pinned via `packageManager` in
the root `package.json`). From the repository root:

```bash
pnpm install --frozen-lockfile
pnpm --filter @niuna/niuna-web dev        # local dev server
pnpm --filter @niuna/niuna-web lint
pnpm --filter @niuna/niuna-web typecheck
pnpm --filter @niuna/niuna-web test
pnpm --filter @niuna/niuna-web build
```

For a fully working dashboard locally, run the backend too — see
[`apps/niuna-backend/README.md`](../niuna-backend/README.md) — and
point `NEXT_PUBLIC_API_BASE_URL` at it.

## 🚀 Deployment

Vercel, root directory `apps/niuna-web`, framework preset Next.js,
domain `niuna.rexio.pro`. Environment: `NEXT_PUBLIC_API_BASE_URL`
only — no secrets on Vercel. Merges to `main` deploy automatically.

## 🔒 Security notes

- Sign-in is GitHub OAuth handled by the backend; the session cookie
  is httpOnly and scoped to `.rexio.pro`. No user token is stored in
  the browser.
- Dashboard pages are `noindex`; the sitemap lists only public pages.
- Autonomy toggles are explicit opt-ins with confirmation dialogs;
  the backend re-checks plan and settings before any action.

## 📄 License

[AGPL-3.0](../../LICENSE), same as the rest of RexiO Niuna.

---

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../../assets/niuna-lockup-dark.png">
    <img src="../../assets/niuna-lockup-light.png" alt="Niuna" width="220">
  </picture><br>
  <strong>RexiO Niuna</strong> — built by
  <a href="https://github.com/SpritexAI">SpritexAI</a> ·
  <a href="https://niuna.rexio.pro">niuna.rexio.pro</a>
</p>

<p align="center">
  🚀 Launching on <a href="https://www.producthunt.com/products/rexio-niuna">Product Hunt</a> — December 26, 2026
</p>
