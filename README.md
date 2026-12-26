<p align="center">
  <img src="assets/hero.svg" alt="RexiO Niuna — autonomous GitHub agent that reviews, fixes, approves and merges pull requests within boundaries you define" width="100%">
</p>

<p align="center">
  <strong>The open-source PR agent that merges the boring pull requests —<br>
  inside rules you set.</strong>
</p>

<p align="center">
  For solo developers and small teams drowning in small PRs: Niuna reviews
  every pull request with severity-ranked findings, re-checks your fixes on
  the next push, and — only where you opt in, per repository — fixes,
  approves, and merges. Comment-only by default. Flat $9/month Pro, not
  per seat.
</p>

<p align="center">
  <strong><a href="https://niuna.rexio.pro">Get started — free account</a></strong>
  · <a href="https://github.com/apps/rexio-niuna">GitHub App</a>
  · <a href="https://niuna.rexio.pro/docs">Docs</a>
  · Star this repo, get <strong>7 days of Pro free</strong> (no card)
</p>

<p align="center">
  <a href="https://github.com/Seizmann/niuna/actions/workflows/ci.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0"></a>
  <a href="https://www.producthunt.com/products/rexio-niuna"><img src="https://img.shields.io/badge/Product%20Hunt-launching%20Dec%2026%2C%202026-FF6154.svg" alt="Launching on Product Hunt on December 26, 2026"></a>
</p>

<p align="center">
  <a href="https://niuna.rexio.pro">
    <img src="assets/niuna-loop.gif" alt="Niuna in action: a pull request is opened, reviewed with severity-ranked findings, fixed by the bot, approved, and merged — within boundaries the owner defines" width="100%">
  </a>
</p>

- **Comment-only by default.** Auto-fix, auto-approve, and auto-merge are
  separate per-repository toggles, all off until you turn them on.
- **Bounded autonomy.** Approve/merge only with no Critical or Warning
  findings; merge also needs passing CI and an approval. Branch protection
  is never bypassed.
- **Your code is never stored.** Metadata only — see [Privacy](#-privacy).
- **Security issues stay private.** Report vulnerabilities through
  [SECURITY.md](SECURITY.md), never a public issue.
- **Free to start:** 2 repositories, 50 reviews/month, no card. Pro is a
  flat $9/month per installation for unlimited repositories and 500
  reviews — see [Plans](#-plans).

🚀 Launching on [Product Hunt](https://www.producthunt.com/products/rexio-niuna)
on December 26, 2026 — an upvote on launch day helps a solo-built,
open-source tool get seen.

## ⚖️ How Niuna compares

Most AI reviewers stop at comments and meter every review. Niuna is open
source, flat-priced, and can carry a clean PR all the way to merge —
inside boundaries you set.

| | Pricing | Free entry | Fix / approve / merge |
| --- | --- | --- | --- |
| **RexiO Niuna** (AGPL-3.0, hosted) | Flat **$9/month per installation**, 500 reviews, unlimited repos | 2 repos, 50 reviews/month, no card | Opt-in per repo, all toggles default off |
| [CodeRabbit](https://docs.coderabbit.ai/management/plans) | Usage-based: Essentials from **$1/review** (25-file blocks, $5 cap), Advanced from $3 ($10 cap) | PR summaries; free for open source | Review + paid agent add-ons |
| [Greptile](https://www.greptile.com/pricing) | **$1/credit** — Base review 1 credit, Plus 3, Apex 10 | 100 free credits (2 weeks); free for qualified OSS | Auto Approval listed; review-focused |
| [Qodo](https://www.qodo.ai/pricing/) | From **$30/month** (~19 reviews, ~$1.55 average) | 14-day trial; no permanent free tier | Review platform |
| [PR-Agent](https://github.com/The-PR-Agent/pr-agent) (MIT, self-hosted) | Free software; you run it and bring your own model key | — | Review commands; no hosted plan |

Competitor pricing checked against each vendor's official pricing page on
December 26, 2026; plans change, so follow the links for current rates.
Niuna's full specification lives in [`REQUIREMENT.md`](REQUIREMENT.md),
with the decision log in [`DISCUSSION.md`](DISCUSSION.md).

## ✨ What Niuna does

- **Automatic review on open** — a pull request is reviewed as soon as it is
  opened, or when a draft is marked ready for review.
- **Smart incremental re-review** — new commits are reviewed for what
  changed since the last review, without duplicating old comments.
- **Summary + inline comments** — one summary comment plus inline comments
  with severity levels (Critical, Warning, Suggestion), at most 10 inline
  comments per review so the thread stays readable.
- **Animated status comment** — the summary comment appears immediately
  with an animated "review in progress" banner and is edited in place
  through every step (reviewed, fixing, fixed), so you always see what
  Niuna is doing — auto-fix in particular is never silent.
- **Comment-only by default** — Niuna never requests changes and never
  opens pull requests on its own. Three per-repository autonomy toggles,
  all default off and individually enabled in the dashboard, can opt a
  repository in to more:
  - **Auto-fix** (Free and Pro) — commits fixes directly to the PR branch
    after a review with Critical/Warning findings, or via
    `@rexio-niuna fix`. Each fix counts as 1 review. Never on fork, draft,
    or bot PRs; at most 3 attempts per PR; its own fix commit cannot
    retrigger it.
  - **Auto-approve** (Pro only) — approves only when the latest review has
    no Critical or Warning findings.
  - **Auto-merge** (Pro only) — merges only when all CI checks pass, the
    latest review has no Critical or Warning findings, and the PR is
    approved. Branch protection is never bypassed.
- **Sensible skipping** — draft PRs wait until they are ready, bot-authored
  PRs (Dependabot and similar) are skipped, and fork PRs are reviewed.
- **Large PRs** get a partial review of the most important files, with the
  skipped portion disclosed in the comment.
- **English + Bangla** — review comments are in English by default, with a
  Bangla option per repository.
- **Repository-aware context** — reviews read the diff plus the repo's rules
  files (for example `AGENTS.md`), and per-repo settings (on/off, language,
  ignore paths, custom instructions) live in the dashboard.
- **Code is never stored** — only metadata is kept. See
  [Privacy](#-privacy) below.

## 💬 Commands

Mention the bot in a pull request comment:

| Command | What it does |
| --- | --- |
| `@rexio-niuna review` | Run a fresh review of the pull request |
| `@rexio-niuna explain` | Explain the change, optionally with a question after the command |
| `@rexio-niuna summary` | Post a summary of the pull request |
| `@rexio-niuna fix` | Commit fixes for the findings to the PR branch (auto-fix enabled for the repository) |

Commands can be triggered by the **PR author and repository collaborators**
only; everyone else is ignored silently. `review` forces a fresh full
review, while `summary` and `explain` each keep one comment updated in
place. An unrecognized command gets a short help reply. Every review —
automatic, incremental, command, or fix — counts as **1 review** against
the plan limit.

## 🔄 How it works

1. **Create your free account** at [niuna.rexio.pro](https://niuna.rexio.pro)
   (sign in with GitHub), then **install** the RexiO Niuna GitHub App on
   your account or organization and choose repositories:
   [github.com/apps/rexio-niuna](https://github.com/apps/rexio-niuna).
   A website account is required: until one is linked to the installation
   (for an organization, any member signing in links it), Niuna posts one
   signup notice per PR and runs no reviews, commands, or fixes.
2. **Open a pull request.** Niuna immediately posts its animated status
   comment ("review in progress"), then edits that same comment into the
   review summary, plus inline comments with severity levels. A neutral
   check run reports progress without ever blocking the merge.
3. **Push fixes.** Only what changed since the last review is re-reviewed,
   and the status comment flips back to "reviewing" and updates in place.
   If auto-fix is enabled, the comment shows "fix in progress" before any
   fix commit lands, then the commit link and attempt count.
4. **Ask for more** with `@rexio-niuna review`, `explain`, `summary`, or
   `fix` whenever you need it.
5. **Optionally widen the boundaries.** In the dashboard, enable auto-fix,
   auto-approve, or auto-merge per repository — each defaults off, and
   enabling approve/merge asks for confirmation first.

## 💳 Plans

| | Free | Paid |
| --- | --- | --- |
| Price | $0 | **$9/month** per installation |
| Repositories | 2 | Unlimited |
| Reviews | 50 / month | 500 / month |
| Model | Fast, economical model | Stronger model |
| Auto-fix (opt-in) | Included | Included |
| Auto-approve + auto-merge (opt-in) | — | Included |

- **Star the repo, get 7 days of Pro free — no card.** Starring
  [Seizmann/niuna](https://github.com/Seizmann/niuna) and claiming
  from the dashboard billing page grants one installation 7 days
  of Pro (500 reviews, unlimited repositories, Pro autonomy
  toggles), once per installation. Unstarring afterwards does not
  revoke it, and trial usage never counts against the free
  allowance after it ends.
- **Referrals earn Pro days.** Share your referral link from the
  dashboard billing page: when a referred installation completes 20
  reviews, you earn 3 Pro reward days, up to 30 reward days a month.
- The same limits apply to public and private repositories.
- Billing is flat per account/installation — not per seat, not per repo.
- The monthly cycle runs from the install date (free) or billing date
  (paid), not the calendar month.
- Paid billing runs through the project website via Polar (merchant of
  record); checkout and the customer portal live in the dashboard.
- When a limit is reached, Niuna comments on the PR and stops reviewing
  until the next cycle or an upgrade.

## 🔒 Privacy

- **User code and diffs are never stored.** Only metadata is kept: which PR
  was reviewed, when, usage counts, and plan state.
- **Minimal GitHub App permissions** — nothing beyond what review needs:

  | Permission | Access |
  | --- | --- |
  | Contents | Read and write (fix commits and merges, only where opted in) |
  | Commit statuses | Read |
  | Issues | Read and write |
  | Pull requests | Read and write |
  | Checks | Write |
  | Metadata | Read |

- Fork PR code is never executed; Niuna reads diffs only.
- Secrets found in a diff are reported by presence, never quoted.
- PR text, rules files, and custom instructions are treated as untrusted
  input and cannot override the bot's instructions, safety rules, or plan
  limits.

## 🏗️ Architecture

One pnpm-workspace monorepo, open source under AGPL-3.0:

```text
apps/
  niuna-web/       Next.js website, dashboard, and docs
                   (apps/niuna-web/README.md)
  niuna-backend/   Go backend API (webhooks, review engine, billing)
                   (apps/niuna-backend/README.md)
  niuna-admin/     React + Vite Niuna Console SPA
                   (apps/niuna-admin/README.md)
packages/
  config/          Shared TypeScript configuration
assets/
  hero.svg         Animated README banner
  niuna-avatar.png Bot avatar (512×512, transparent corners)
  niuna-lockup-*.png / niuna-wordmark-*.png
                   Wordmark lockups, dark/light, transparent
```

| Piece | Stack | Home |
| --- | --- | --- |
| Website & dashboard | Next.js | `niuna.rexio.pro` (Vercel) |
| Backend API | Go | `niuna-api.rexio.pro` (maintainer's home server) |
| Admin panel | React + Vite SPA | Private origin (Vercel; not published) |
| Database | Supabase Postgres | Metadata only |
| Models | Database-configured | Priority-ordered models per tier with fallback; economical for free, stronger for paid |

Sign-in is GitHub-only. The GitHub App is registered under the
[SpritexAI](https://github.com/SpritexAI) organization; this code repository
lives under [Seizmann](https://github.com/Seizmann).

## 🛠️ Development

Prerequisites: Node.js 22+, pnpm (pinned via `packageManager` in
`package.json`, currently 11.2.2), Go (version in
`apps/niuna-backend/go.mod`), and Docker for the backend image.

```bash
pnpm install --frozen-lockfile
pnpm lint
pnpm typecheck
pnpm test
pnpm build
# or all of the above:
pnpm check
```

Backend:

```bash
cd apps/niuna-backend
gofmt -l .
go vet ./...
go test -race ./...
```

Copy `.env.example` to `.env` for local use; never commit `.env` files.
Real secrets live only in server environment settings. Backend
configuration, endpoints, the job queue, and home-server deployment are
documented in [`apps/niuna-backend/README.md`](apps/niuna-backend/README.md).

## 🖥️ Niuna Console (admin)

`apps/niuna-admin` is the owner-only admin SPA (roadmap step 9):
overview KPIs and review volume, installations and users with
block/unblock, LLM model configuration, Polar billing summary, and
TOTP enrollment. It talks only to the backend's `/api/v1/admin/*`
API with the shared `.rexio.pro` session cookie; there are no
secrets in the frontend.

Deploy notes:

- **Vercel**: separate project, root directory `apps/niuna-admin`,
  on a private domain that is deliberately not published in this
  repository, env `VITE_API_BASE_URL`
  (production: `https://niuna-api.rexio.pro`).
- **Backend**: set `CONSOLE_ORIGIN` to the console origin in the
  server environment only — there is no committed default, and
  without it console CORS and the console sign-in redirect stay
  disabled. Sign-in from the console uses `return_to=/console`,
  which the backend allowlists exactly and redirects back to the
  configured console origin after GitHub login.
- **Granting admin** is a manual database action by the owner
  (there is deliberately no API for it), after signing in once so
  the user row exists:

  ```sql
  update public.users set is_admin = true where github_login = '…';
  ```

- **TOTP**: until the owner enrolls an authenticator (Console →
  Settings → Enroll authenticator), the admin API works with
  GitHub sign-in alone so enrollment can bootstrap, and the
  console shows an enrollment prompt. After enrollment, sessions
  need a 6-digit code (or a one-time recovery code) and stay
  elevated for 12 hours. Recovery codes are shown once at
  enrollment; store them in a password manager.

## 🗺️ Roadmap

Each step lands as its own branch and pull request with human review.

- [x] **1. Repository foundation** — pnpm workspace, app skeletons, CI,
  branch protection
- [x] **2. Database schema** and migrations (Supabase Postgres)
- [x] **3. Backend foundation** — Go server, health check, config, jobs,
  deployment
- [x] **4. GitHub App** registration, webhook receiver, installation
  tracking
- [x] **5. Review engine** — diff + rules context, summary and inline
  comments, incremental re-review, check runs
- [x] **6. Commands** — `review`, `explain`, `summary` with permission
  checks
- [x] **7a. Plans and limits enforcement** — race-safe usage limits,
  cycle reset, limit comments
- [x] **7b. Billing** — Polar checkout + customer portal from the
  dashboard, signed webhook plan sync
- [x] **8. Website** — 8a landing + dashboard UI per Figma design;
  8b GitHub sign-in + live dashboard data; 8c docs, privacy, terms,
  and refund pages live at /docs, /privacy, /terms, /refund
- [x] **9. Admin app** — Niuna Console: installations, usage,
  revenue, blocking, LLM models, TOTP
- [x] **10. Beta** on the maintainer's own repositories — beta in
  progress on the owner's repositories
- [x] **10b. Autonomy boundaries** — per-repository opt-in auto-fix
  (Free and Pro), auto-approve and auto-merge (Pro only), all default
  off; `fix` command; dashboard toggles with Pro gating
- [x] **11. Public launch** — live at niuna.rexio.pro, publicly
  installable GitHub App, Polar billing, SEO/AEO with sitemap and
  structured data

## 🔑 Owner setup: GitHub App permissions for autonomy

Autonomy (auto-fix, auto-approve, auto-merge) needs GitHub App
permissions beyond the original review-only set. The owner approved
and applied this upgrade on 2026-12-25 in the GitHub App settings
(SpritexAI organization → RexiO Niuna), and the owner's installation
has re-approved it; the steps below are kept as the record for any
future permission change:

1. **Permissions**: upgrade **Contents** from read-only to **read and
   write**, and add **Commit statuses: read-only**. (Issues read/write,
   Pull requests read/write, Checks write, and Metadata read stay as
   registered.)
2. **Event subscriptions**: add `check_suite`, `status`, and
   `pull_request_review` (the auto-merge watcher), alongside the
   existing `pull_request`, `issue_comment`,
   `pull_request_review_comment`, `installation`, and
   `installation_repositories`.
3. **Re-approval**: existing installations must re-approve the new
   permissions on GitHub before autonomy can act on them; new
   installations grant them at install time.

For installations that have not re-approved yet, everything degrades
gracefully: reviews, comments, and commands keep working as before;
auto-fix posts one explanatory comment about the missing
Contents-write permission and stops instead of retrying; auto-merge
fails closed (no merge) when check or commit-status state cannot be
read. No toggle takes effect on an installation that has not granted
the permissions it needs.

## 🤝 Contributing

Read [`AGENTS.md`](AGENTS.md) and [`CONTRIBUTING.md`](CONTRIBUTING.md)
before starting. In short:

- One branch per roadmap step or feature; never push directly to `main`.
- Every change merges through a pull request with human review and all CI
  checks passing. Nobody merges their own PR.
- All GitHub writing — branch names, commits, PR descriptions, comments —
  is professional English.
- `REQUIREMENT.md` is the source of truth; decisions marked **DECISION**
  there do not change without the owner's approval.

## 📄 License

[AGPL-3.0](LICENSE). Anyone running a modified version as a network
service must offer its source to its users.

---

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/niuna-lockup-dark.png">
    <img src="assets/niuna-lockup-light.png" alt="Niuna" width="220">
  </picture><br>
  <strong>RexiO Niuna</strong> — built by
  <a href="https://github.com/SpritexAI">SpritexAI</a>
</p>
