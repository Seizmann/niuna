# SpritexAI GitHub Bot — Discussion Notes

Process (Sijan, 2026-12-24): discuss and fix everything step by step
together first, then write the final REQUIREMENT.md. Nothing here is
decided unless it is under "Decided by Sijan".

## Decided by Sijan

1. GitHub App under the SpritexAI GitHub organization (not an Actions
   workflow). (2026-12-24)
2. Public product: anyone can use it. Public website where people
   register/sign in and add the bot to their GitHub. Free plan has
   limits. (2026-12-24)
3. Scope: PR review + comment commands. Not a full agent that fixes
   issues and opens PRs on its own. (2026-12-24)
4. Review trigger: automatic review when a PR is opened, plus comment
   commands. Not command-only. (2026-12-24)
5. v1 comment commands: basic set only — `review`, `explain`,
   `summary`. No `fix`/`tests`/`security` commands in v1. (2026-12-24)
6. Re-review on new commits: smart incremental — only review what
   changed since the last review, no duplicate comments. (2026-12-24)
7. Bot name: "RexiO Niuna" (spelling as given by Sijan, 2026-12-24).
   Expected bot identity `rexio-niuna[bot]`, mention
   `@rexio-niuna review`. Name availability on GitHub still to verify
   at registration time.
8. Free-plan limit basis: both repo count and monthly review count.
   Free plan: 2 repositories, 50 reviews/month (starting numbers,
   may adjust after beta cost data). Same limit for public and
   private repositories. (2026-12-24)
9. Paid plan exists from launch, alongside free. Price, paid limits
   and payment route still open. Note: GitHub Marketplace paid plans
   require a verified publisher organization and at least 100
   installations, so launch-day paid likely means own website
   billing. (2026-12-24)
10. Payment route: own website billing (not waiting for GitHub
    Marketplace). Payment provider still open — must verify payout
    to Bangladesh before choosing. (2026-12-24)
11. Paid plan: $9/month, unlimited repositories, 500 reviews/month.
    Flat per-installation pricing was Sam's proposal in the same
    message — confirm billing unit before REQUIREMENT.md.
    (2026-12-24)
12. Website scope: landing page + dashboard + docs. (2026-12-24)
13. Registration/login: GitHub sign-in only, no email/password.
    (2026-12-24)
14. Model strategy: cheap model for free plan, stronger model for
    paid plan. Specific models/provider still open. (2026-12-24)
15. Stack: Go backend + Next.js website. (2026-12-24)
16. Hosting: backend on home server, website on Vercel.
    (2026-12-24)
17. Database: Supabase Postgres. (2026-12-24)
18. Domains: frontend `niuna.rexio.pro` (Vercel), backend API
    `niuna-api.rexio.pro` (home server), admin on a private Vercel
    origin that is not published in this repository (owner
    decision 2026-12-25; earlier drafts named it publicly).
    (2026-12-24)
19. Code: one monorepo (frontend + backend), kept under Seizmann,
    not under the SpritexAI organization. The GitHub App
    registration itself stays under the SpritexAI organization.
    (2026-12-24)
20. Repository visibility: public, open source, AGPL-3.0 license.
    (2026-12-24)
21. Review output: comments only (summary + inline). The bot never
    approves and never requests changes. (2026-12-24)
22. Draft PRs are not reviewed; review starts when the PR is marked
    ready for review. (2026-12-24)
23. Comment language: English, with a Bangla option the user can
    choose. (2026-12-24)
24. Data retention: user code/diffs are not stored; only metadata
    (which PR was reviewed, when, usage counts) is kept.
    (2026-12-24)
25. Launch order: beta on Sijan's own repositories first, then
    public launch. (2026-12-24)
26. When the free limit is exhausted, the bot posts a comment on the
    PR saying the limit is reached (upgrade prompt). (2026-12-24)
27. Comment commands can be triggered by the PR author and repo
    collaborators only, not by anyone. (2026-12-24)
28. Payment provider: decision deferred. Checked 2026-12-24: Stripe
    does not support Bangladesh merchants; Lemon Squeezy closed to
    new sellers 2026-11-16 and stops processing 2027-03-31.
    Remaining candidates: Paddle and Polar (both merchant of
    record, 5% + 50c, payout to Bangladesh). (2026-12-24)
29. Models are config-driven: free/paid model choice can be changed
    via configuration without code changes. Specific models still
    open. (2026-12-24)
30. GitHub App permissions: minimal plus Checks — Contents read,
    Pull requests read/write, Checks write, Metadata read.
    (2026-12-24)
31. Repository name: `Seizmann/niuna`. (2026-12-24)
32. Paid billing unit confirmed: $9 flat per account/installation,
    not per seat and not per repo. (2026-12-24)
33. Large PRs: partial review of the most important files, with the
    skipped part disclosed in the comment. (2026-12-24)
34. Per-repo settings live in the dashboard, not a repo config file.
    (2026-12-24)
35. Admin panel for Sijan is in v1. (2026-12-24)
36. Who implements (Sam directly vs another coding agent vs Sijan):
    Sijan will decide later. (2026-12-24)
37. Monorepo structure like VaboBD: pnpm workspace with
    `apps/niuna-web` (frontend), `apps/niuna-backend` (backend),
    `apps/niuna-admin` (admin app, separate from the web dashboard).
    Admin is a React + Vite SPA like VaboBD's admin. Shared
    `packages/` like VaboBD. (2026-12-24)
38. GitHub workflow: exactly the VaboBD ruleset — branch protection
    on main, strict CI, all changes merge only via pull requests
    (1 approval, required checks, branch up to date, conversation
    resolution, squash only, no force push/delete). (2026-12-24)
39. Limit counting: every auto review, incremental re-review, and
    command (`review`/`explain`/`summary`) counts as 1 review
    against the monthly limit. (2026-12-24)
40. Limit reset: monthly cycle counted from install/billing date,
    not calendar month. (2026-12-24)
41. Free repo limit enforcement: bot works on at most 2 repos; on a
    third repo it does not review and comments that the limit is
    reached. Note: GitHub controls repo selection at install time,
    so this is enforced backend-side, not by blocking installation.
    (2026-12-24)
42. Review context: diff plus repo rules files (AGENTS.md etc.).
    (2026-12-24)
43. Dashboard per-repo settings in v1: on/off, language, ignore
    paths, and custom instructions. (2026-12-24)
44. Target audience: global developers directly, not Bangladesh
    first. (2026-12-24)
45. Bot-authored PRs (Dependabot etc.) are skipped; fork PRs are
    reviewed. (2026-12-24)
46. Comment format: summary + inline comments with severity levels,
    at most 10 inline comments per review. (2026-12-24)

## Decided by Sijan — autonomy boundaries (2026-12-25)

These decisions supersede the comment-only scope of items 3, 5, 21,
30, 39, and 43 where noted. The default behavior is unchanged:
Niuna only comments unless a repository owner opts in.

47. Autonomy boundaries: per-repository toggles `auto_fix`,
    `auto_approve`, and `auto_merge` in the dashboard, **all
    default off** and individually enabled. Comment-only remains
    the default; this supersedes item 21 ("never approves") and
    the no-fix/no-push part of item 3. (2026-12-25)
48. Auto-fix: commits fixes directly to the PR branch, both
    automatically after a review with Critical/Warning findings
    and via the new `@rexio-niuna fix` command (superseding the
    no-`fix`-command part of item 5). Available on Free and Pro.
    Each fix counts as 1 review (extending item 39). (2026-12-25)
49. Auto-approve: Pro only, and only when the latest review has no
    Critical or Warning findings. (2026-12-25)
50. Auto-merge: Pro only, and only when all CI checks pass, the
    latest review has no Critical or Warning findings, and the PR
    is approved. Branch protection is never bypassed. (2026-12-25)
51. Autonomy safety bounds: no auto-fix on fork PRs, at most 3
    fix attempts per PR, loop prevention (Niuna's own fix commit
    does not retrigger auto-fix), and draft/bot-authored PRs
    excluded from all autonomy actions. (2026-12-25)
52. GitHub App permissions upgrade approved: Contents read →
    read and write, plus Commit statuses read, and event
    subscriptions `check_suite`, `status`, and
    `pull_request_review` (extending item 30). Existing
    installations must re-approve the new permissions; until then
    autonomy degrades gracefully and reviews/comments keep
    working. (2026-12-25)
53. Dashboard per-repo settings gain the three autonomy toggles
    (extending item 43), with Pro badge/locked state and an
    upgrade link for approve/merge on the free plan, and a
    confirmation dialog before enabling approve and especially
    merge. (2026-12-25)

## Still open

- Verify "RexiO Niuna" name availability on GitHub at registration.
- Payment provider: Paddle vs Polar (deferred by Sijan).
- Specific free/paid models and provider; monthly LLM budget.
- Who implements the code (deferred by Sijan).

## Gaps found in discussion review (2026-12-24, none decided yet)

Important gaps: all decided 2026-12-24 (items 39–46).

Can be defaults in REQUIREMENT.md, confirm later:
- Ignored files (lockfiles, generated code, binaries, images).
- Error behavior when the LLM/provider fails; retry and queue
  design; webhook idempotency.
- Admin auth (TOTP like VaboBD?), admin feature list, dashboard
  feature list, landing page design direction, bot avatar/logo.
- Privacy/terms pages, LLM subprocessor disclosure, data deletion
  on uninstall, support email/channel.
- Cancel/downgrade/refund/trial/annual plan behavior.
- Beta success criteria before public launch; which own repos.
- Deployment method for backend (Docker/GHCR like VaboBD?), CI check
  list adapted to this stack, database schema, API design.
- Marketplace listing later or not; self-hosting offer or not.
- Feedback mechanism on review comments (useful/not useful).

## Wordmark decision (2026-12-25)

54. **Niuna wordmark**: six options designed in Figma (Identity &
    Branding page); Sijan chose W4 Premium serif — "Niuna." in
    Fraunces with an emerald period, no "RexiO" prefix in the visual
    lockup. Product name in copy/titles remains "RexiO Niuna".
    Applied to website, dashboard, Niuna Console, and all READMEs;
    README footer icon replaced with the transparent lockup (the old
    avatar PNG had an opaque white background).

## Decided by Sijan — star trial (2026-12-25)

55. **Star for 7-day Pro trial**: starring the public
    `Seizmann/niuna` repository grants 7 days of Pro free, no
    card. Once per installation, ever; unstarring afterwards does
    not revoke it. (2026-12-25)
56. **Effective plan**: `installations.plan` stays the stored
    billing plan; while `trial_ends_at > now()` the effective
    plan is paid for every limit/feature (500 reviews, unlimited
    active repositories including the DB trigger, paid model
    tier, Pro autonomy toggles). Billing (checkout already-paid,
    Polar manual-plan protection) reads the stored plan only, so
    a trial user may still buy Pro. (2026-12-25)
57. **Trial usage windows**: during the trial, usage counts in
    `[trial_claimed_at, trial_ends_at)` against the 500 limit;
    after expiry, monthly-cycle counting resumes but trial-window
    usage is excluded — trial usage never eats the free
    allowance. (2026-12-25)
58. **Claim verification**: server-side stargazers pagination
    (per_page=100, Link header, 50-page cap) with the
    installation token, matched by numeric GitHub user ID,
    cached 60 seconds per user (positive and negative).
    (2026-12-25)

## Decided by Sijan — animated status comments (2026-12-25)

59. **One animated status comment per PR**: like CodeRabbit, Niuna
    posts its status comment immediately when a PR opens (and on new
    commits / review commands) with an animated "review in progress"
    banner, before any model work. The final review edits that same
    comment in place — never a duplicate summary. Transitions:
    reviewing → reviewed → fixing → fixed → reviewing …, with a
    failed state when work cannot complete, and approve/merge
    outcomes appended as a status line on the reviewed summary. The
    status comment is the existing summary comment (same stored ID,
    adopted by marker/legacy heading, recreated if deleted); a short
    database claim serializes create-or-edit so concurrent triggers
    cannot create two. (2026-12-25)
60. **Animated banner on every Niuna comment**: every comment header
    (summary/status, inline, summary/explain/help/status replies,
    limit/upgrade, fix, approval) carries the animated Niuna banner —
    B2 bubble icon + "Niuna." Fraunces wordmark with emerald period
    on the dark brand background. Assets are self-contained SMIL
    animated SVGs in `assets/` (`niuna-banner.svg`,
    `niuna-status-{reviewing,fixing,done,failed}.svg`, each <6 KB,
    no scripts or external references), referenced via
    raw.githubusercontent.com pinned to `main`, so they render in any
    installed repository including forks. They only resolve once
    merged to main; alt text shows until then. (2026-12-25)
61. **Auto-fix is never silent**: a silent background fix once raced
    a human fix and merge. The status comment flips to the animated
    "fix in progress" banner when the automatic fix is enqueued and
    again when the fix flow starts — always before model/commit
    work — and is edited with the result (commit link, attempt
    count) or the reason no fix was committed (no safe fix,
    permission, head moved, cap, limit, toggle turned off). The fix
    result no longer posts a separate comment. (2026-12-25)
62. **Failure state supersedes "no error comment"**: because the
    status comment already exists, a failed review/fix/command flips
    it to the failed banner with a retry note instead of leaving it
    on "in progress" forever. Usage still never counts for failed
    work, and in-progress bodies carry no delivery marker so
    partial-failure recovery can never mistake them for final
    output. (2026-12-25)

## Decided by Sijan — Pro grants, referrals, creator invites (2026-12-26)

63. **Pro grants ledger**: every non-billing Pro entitlement (star
    trial, referral reward, admin gift, creator invite) is a
    `pro_grants` row; `installations.grant_ends_at` denormalizes
    the max non-revoked end. Effective plan is paid while stored
    paid, trial active, or `grant_ends_at > now()` everywhere,
    including the repo-cap trigger. Existing trials backfilled.
    Grants stack from `max(now, grant_ends_at)`; usage counting
    stays on the monthly anchored cycle (no window reset), with
    the trial window unchanged while the trial runs. (2026-12-26)
64. **Referrals**: 8-character code + `https://niuna.rexio.pro/r/<code>`
    link, attribution at GitHub sign-in via `?ref=`. One referrer
    per referred user ever, no self-referral, no retroactive
    attribution of already-active accounts. Referred user
    completing 20 counted reviews earns the referrer 3 Pro days
    (earliest active personal installation), capped at 30 reward
    days per UTC calendar month; cap-full marks the milestone
    with reward 0 (no rollover), and a referrer without an active
    personal installation settles on a later completion.
    (2026-12-26)
65. **Admin gifts**: admin can stack 1–3650 Pro days onto an
    installation with a required reason, and revoke active admin
    gifts (other sources keep running); both audit-logged.
    (2026-12-26)
66. **Creator invites**: admin mints single-use codes (label,
    default 14-day expiry), shown once, stored as SHA-256 hash
    only; `https://niuna.rexio.pro/invite/<code>` sign-in makes it
    pending and it redeems exactly once for 30 Pro days on the
    user's earliest active personal installation (login or
    dashboard reconcile). Dead codes never break sign-in.
    (2026-12-26)
67. **Account-required gate**: installing the GitHub App alone
    does not start Niuna. An installation with no linked website
    account (no `user_installations` row) gets no reviews,
    commands, or fixes and consumes no quota; Niuna posts one
    animated signup notice per PR pointing to niuna.rexio.pro.
    Any linked account counts, so an organization installation is
    linked once any member signs in. Landing primary CTA is
    account-first: "Get Started" signed out, "Dashboard" signed
    in. (2026-12-26)
