# Contributing to RexiO Niuna

Thanks for helping build RexiO Niuna. Read [`REQUIREMENT.md`](REQUIREMENT.md)
(the source of truth) and [`AGENTS.md`](AGENTS.md) (mandatory workflow and
project rules) before starting.

## Workflow rules

1. **One branch per roadmap step/feature.** Every roadmap item in
   `REQUIREMENT.md` section 10 gets its own branch and PR.
2. **One branch = one piece of work.** Never mix two features in one PR.
3. **Never work or push directly on `main`.**
4. **A pull request is required** when the work is done. The PR description
   must state what was built, which roadmap item it completes, which tests
   were run with their exact results, and any risks or incomplete parts.
5. **All CI checks must pass.**
6. **A real human reviews every PR. An agent must never merge its own PR.**
7. **All GitHub writing is professional English only.**
8. **Never commit secrets.** `.env` files are never committed;
   `.env.example` contains names only. Treat every committed file as
   world-readable.
9. **Never claim work is done or verified without actually running the
   tests.** State exactly what was verified.

## Local development

Prerequisites: Node.js 22+, pnpm (version pinned in `package.json`), Go
(version in `apps/niuna-backend/go.mod`), Docker for the backend image.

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

## Code conventions

- Follow the project stack and boundaries in `REQUIREMENT.md`. Do not add a
  new dependency for what the standard library, the platform, or an
  already-installed dependency does.
- Keep changes scoped to the current roadmap item. Do not add unrequested
  features or speculative abstractions.
- Add tests for behaviour you add or fix.
- User code and diffs are never stored, and fork PR code is never executed.

## License

The project code is AGPL-3.0; see [`LICENSE`](LICENSE). By submitting a
contribution you confirm that you have the right to submit it and that your
contribution is licensed to the project under AGPL-3.0.
