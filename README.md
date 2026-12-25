<p align="center">
  <img src="assets/hero.svg" alt="RexiO Niuna — AI code review for pull requests" width="100%">
</p>

<p align="center">
  <strong>An AI code-review bot for GitHub pull requests.</strong><br>
  Niuna reviews every pull request automatically, posts a summary plus inline
  comments with severity levels, and never approves or requests changes —
  the merge decision stays with humans.
</p>

<p align="center">
  <a href="https://github.com/Seizmann/niuna/actions/workflows/ci.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/Seizmann/niuna/actions/workflows/backend.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/backend.yml/badge.svg" alt="Backend"></a>
  <a href="https://github.com/Seizmann/niuna/actions/workflows/security.yml"><img src="https://github.com/Seizmann/niuna/actions/workflows/security.yml/badge.svg" alt="Security"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0"></a>
</p>

> [!NOTE]
> **Status: in development.** The monorepo foundation and database schema
> are merged and CI is green, but the bot is not publicly installable yet.
> The plan is a beta on
> the maintainer's own repositories first, then a public launch. The full
> specification lives in [`REQUIREMENT.md`](REQUIREMENT.md), with the
> decision log behind it in [`DISCUSSION.md`](DISCUSSION.md).

## ✨ What Niuna does

- **Automatic review on open** — a pull request is reviewed as soon as it is
  opened, or when a draft is marked ready for review.
- **Smart incremental re-review** — new commits are reviewed for what
  changed since the last review, without duplicating old comments.
- **Summary + inline comments** — one summary comment plus inline comments
  with severity levels (Critical, Warning, Suggestion), at most 10 inline
  comments per review so the thread stays readable.
- **Comments only** — Niuna never approves, never requests changes, never
  pushes commits, and never opens pull requests on its own.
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

Commands can be triggered by the **PR author and repository collaborators**
only; everyone else is ignored silently. `review` forces a fresh full
review, while `summary` and `explain` each keep one comment updated in
place. An unrecognized command gets a short help reply. Every review —
automatic, incremental, or command — counts as **1 review** against the
plan limit.

## 🔄 How it works

1. **Install** the RexiO Niuna GitHub App on your account or organization
   and choose repositories. *(Planned — not yet public.)*
2. **Open a pull request.** Niuna reviews it automatically and posts a
   summary comment plus inline comments with severity levels. A neutral
   check run reports progress without ever blocking the merge.
3. **Push fixes.** Only what changed since the last review is re-reviewed,
   and the summary comment is updated in place.
4. **Ask for more** with `@rexio-niuna review`, `explain`, or `summary`
   whenever you need it.

## 💳 Plans

| | Free | Paid |
| --- | --- | --- |
| Price | $0 | **$9/month** per installation |
| Repositories | 2 | Unlimited |
| Reviews | 50 / month | 500 / month |
| Model | Fast, economical model | Stronger model |

- The same limits apply to public and private repositories.
- Billing is flat per account/installation — not per seat, not per repo.
- The monthly cycle runs from the install date (free) or billing date
  (paid), not the calendar month.
- Paid billing will run through the project website (planned); the payment
  provider is still being finalized.
- When a limit is reached, Niuna comments on the PR and stops reviewing
  until the next cycle or an upgrade.

## 🔒 Privacy

- **User code and diffs are never stored.** Only metadata is kept: which PR
  was reviewed, when, usage counts, and plan state.
- **Minimal GitHub App permissions** — nothing beyond what review needs:

  | Permission | Access |
  | --- | --- |
  | Contents | Read |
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
  niuna-backend/   Go backend API (webhooks, review engine, billing)
  niuna-admin/     React + Vite admin SPA
packages/
  config/          Shared TypeScript configuration
assets/
  hero.svg         Animated README banner
  niuna-avatar.png Bot avatar (512×512)
```

| Piece | Stack | Planned home |
| --- | --- | --- |
| Website & dashboard | Next.js | `niuna.rexio.pro` (Vercel) |
| Backend API | Go | `niuna-api.rexio.pro` (maintainer's home server) |
| Admin panel | React + Vite SPA | `niuna-admin.rexio.pro` (Vercel) |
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
  domain `niuna-admin.rexio.pro`, env `VITE_API_BASE_URL`
  (production: `https://niuna-api.rexio.pro`).
- **Backend**: `CONSOLE_ORIGIN` is optional and defaults to
  `https://niuna-admin.rexio.pro`; sign-in from the console uses
  `return_to=/console`, which the backend allowlists exactly and
  redirects back to the console origin after GitHub login.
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
  dashboard, signed webhook plan sync (owner env wiring to go live)
- [x] **8. Website** — 8a landing + dashboard UI per Figma design;
  8b GitHub sign-in + live dashboard data; 8c docs, privacy, terms,
  and refund pages live at /docs, /privacy, /terms, /refund
- [x] **9. Admin app** — Niuna Console: installations, usage,
  revenue, blocking, LLM models, TOTP (implemented; deploy pending)
- [x] **10. Beta** on the maintainer's own repositories — beta in
  progress on the owner's repositories
- [ ] **11. Public launch**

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
  <img src="assets/niuna-avatar.png" alt="RexiO Niuna avatar" width="72"><br>
  <strong>RexiO Niuna</strong> — built by
  <a href="https://github.com/SpritexAI">SpritexAI</a>
</p>
