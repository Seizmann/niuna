# RexiO Niuna

RexiO Niuna is an AI code-review bot for GitHub pull requests, built as a
public GitHub App under the SpritexAI organization.

When a pull request is opened, Niuna reviews it automatically and posts a
summary comment plus inline comments with severity levels. It never approves
and never requests changes — the merge decision stays with humans. New
commits get a smart incremental re-review of only what changed. Comment
commands (`review`, `explain`, `summary`) are available to the PR author and
repository collaborators. Reviews are in English by default, with a Bangla
option.

User code and diffs are never stored; only metadata (which PR was reviewed,
when, usage counts, plan state) is kept.

## Status

In development. This repository currently contains the monorepo foundation
only (roadmap step 1). The full product specification, plans, and roadmap
live in [`REQUIREMENT.md`](REQUIREMENT.md); the decision log behind it is in
[`DISCUSSION.md`](DISCUSSION.md).

## Plans (planned)

- **Free** — 2 repositories, 50 reviews per month.
- **Paid** — $9/month per installation, unlimited repositories, 500 reviews
  per month.

## Repository structure

```text
apps/
  niuna-web/       Next.js website and dashboard (niuna.rexio.pro)
  niuna-backend/   Go backend API (niuna-api.rexio.pro)
  niuna-admin/     React + Vite admin SPA (niuna-admin.rexio.pro)
packages/
  config/          Shared TypeScript configuration
```

## Development

Prerequisites: Node.js 22+, pnpm (version pinned in `package.json`),
Go (version in `apps/niuna-backend/go.mod`), Docker for the backend image.

```bash
pnpm install --frozen-lockfile
pnpm lint
pnpm typecheck
pnpm test
pnpm build
```

Backend:

```bash
cd apps/niuna-backend
gofmt -l .
go vet ./...
go test -race ./...
```

Copy `.env.example` to `.env` for local use; never commit `.env` files.

## Contributing

Read [`AGENTS.md`](AGENTS.md) and [`CONTRIBUTING.md`](CONTRIBUTING.md)
before starting. Every change goes through a branch and a pull request with
human review; nobody merges their own PR.

## License

AGPL-3.0. See [`LICENSE`](LICENSE). Anyone running a modified version as a
network service must offer its source to its users.
