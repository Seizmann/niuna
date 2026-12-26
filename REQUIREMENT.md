# RexiO Niuna — Product Requirements

Status: Draft for Sijan's review, written 2026-12-24 from the
step-by-step discussion recorded in `DISCUSSION.md` (46 decisions),
updated 2026-12-25 with the autonomy-boundaries decisions below,
which supersede the original comment-only scope where noted.

Markers used in this document:

- **DECISION** — decided by Sijan in discussion. Do not change without
  asking him.
- **DEFAULT** — Sam's proposal where discussion did not cover the
  detail. Confirm before or during implementation.
- **OPEN** — explicitly deferred by Sijan or still to verify.

## 1. Product overview

- **DECISION** RexiO Niuna is a public AI code-review bot for GitHub
  pull requests, built as a GitHub App registered under the SpritexAI
  GitHub organization. Expected bot identity: `rexio-niuna[bot]`.
- **DECISION** Anyone can use it. A public website lets people sign in
  and add the bot to their GitHub account or organization.
- **DECISION** (Sijan, 2026-12-26) A free website account is
  required. Installing the GitHub App alone does not start Niuna:
  an installation with no linked website account (no
  `user_installations` row) gets no reviews, commands, or fixes
  and consumes no quota; Niuna posts one animated signup notice
  per PR pointing to niuna.rexio.pro. Any linked account counts,
  so an organization installation is linked once any member signs
  in. The landing primary CTA is account-first ("Get Started"
  signed out, "Dashboard" signed in).
- **DECISION** Target audience: global developers directly.
- **DECISION** (Sijan, 2026-12-25; supersedes the 2026-12-24
  comment-only scope) Scope is PR review plus comment commands, plus
  opt-in autonomy within owner-defined boundaries (section 4,
  "Autonomy boundaries"). It is still not a full agent: it does not
  fix issues on its own or open PRs.
- **DECISION** (Sijan, 2026-12-25; supersedes "the bot only
  comments" from 2026-12-24) The bot only comments **by default**.
  Per repository, the owner may individually enable three autonomy
  toggles — auto-fix, auto-approve, auto-merge — all default off.
  Only with the relevant toggle on may Niuna commit fixes to a PR
  branch, approve a PR, or merge a PR, and only under the conditions
  in section 4. It never requests changes, and branch protection is
  never bypassed.
- **DECISION** Comment language is English by default, with a Bangla
  option the user can choose.
  - **DEFAULT** Bangla comments use Bangla script and keep technical
    terms in English.
- **DECISION** User code and diffs are never stored. Only metadata is
  kept (which PR was reviewed, when, usage counts, plan state).
- **DECISION** Launch order: beta on Sijan's own repositories first,
  then public launch.
- **DECISION** Bot avatar/logo: B2 Solid Bubble, chosen by Sijan
  2026-12-24, uploaded at registration.
- **DECISION** Wordmark: "Niuna." in Fraunces serif with an emerald
  period (W4 Premium serif, chosen by Sijan 2026-12-25 from six
  options). The visual lockup drops the "RexiO" prefix; the product
  name in copy, titles, and the GitHub App stays "RexiO Niuna".
  Transparent lockup/wordmark assets live in `assets/`.
- **DECISION** The name "RexiO Niuna" was available; the App is
  registered under SpritexAI (slug `rexio-niuna`, ID 6379903),
  verified live 2026-12-24.

### Non-goals for v1

- **DECISION** No `tests` or `security` commands in v1. (The `fix`
  command was added 2026-12-25 with auto-fix; see section 4.)
- **DECISION** (Sijan, 2026-12-25; supersedes "no auto-approve,
  auto-merge, or commit pushing") Auto-approve, auto-merge, and
  commit pushing exist only as the per-repository opt-in toggles of
  section 4, all default off. There is no autonomy without the
  repository owner enabling it.
- **DEFAULT** No GitHub Enterprise Server support in v1; github.com
  only.
- **OPEN** GitHub Marketplace listing and a self-hosting offer are
  later decisions, not v1.

## 2. Plans, limits, and billing

### Free plan

- **DECISION** 2 repositories, 50 reviews per month.
- **DECISION** (Sijan, 2026-12-25) Opt-in auto-fix is included on
  the free plan.
- **DECISION** The same limit applies to public and private
  repositories.
- **DECISION** The bot works on at most 2 repositories. On a third
  repository it does not review and posts a comment saying the limit
  is reached. GitHub controls repository selection at install time,
  so this is enforced in the backend, not by blocking installation.
  - **DEFAULT** The first 2 repositories that receive a review become
    the active ones until the user changes the installation or
    upgrades. The dashboard shows which repositories are active.

### Paid plan

- **DECISION** $9/month, unlimited repositories, 500 reviews per
  month.
- **DECISION** (Sijan, 2026-12-25) Opt-in auto-approve and
  auto-merge are Pro-only features. Enabling either on the free
  plan is refused (`403 pro_feature_required`); disabling always
  works, including after a downgrade.
- **DECISION** Billing is flat per account/installation — not per
  seat and not per repository.
- **DECISION** The paid plan exists from launch, alongside free.
- **DECISION** Payment is taken on our own website, not through
  GitHub Marketplace. (Marketplace paid plans require a verified
  publisher organization and at least 100 installations.)
- **DECISION** (Sijan, 2026-12-25) Payment provider: **Polar**
  (merchant of record, Bangladesh payout, $10 minimum manual payout).
  Paddle was rejected for its $100 minimum monthly payout; Stripe
  does not support Bangladesh merchants; Lemon Squeezy closed to new
  sellers on 2026-11-16. Polar organization SpritexAI was approved
  2026-12-25 (identity verified, payout connected) with the
  "RexiO Niuna Pro" $9/month product created.
- **DEFAULT (implemented step 7b)** Checkout is a Polar hosted
  session created per installation from the dashboard
  (`POST /api/v1/billing/checkout`, ownership-checked); checkout
  metadata (`github_installation_id`, `installation_id`, `user_id`)
  maps webhook events back to the installation, and
  `external_customer_id` is the installation UUID so the Polar
  customer portal (`POST /api/v1/billing/portal`) opens per
  installation. `POST /webhooks/polar` verifies the Standard
  Webhooks signature (both Polar key derivations), is idempotent
  on `webhook-id` via the `billing_events` ledger (no payloads or
  PII stored), and syncs `subscriptions` + `installations.plan`:
  active/trialing/past_due → paid with the cycle anchored on the
  subscription period start; `subscription.canceled` keeps Pro to
  period end; `subscription.revoked` → free with a fresh cycle.
  A downgrade only applies when our own subscription row exists,
  so manually-granted paid plans (owner/beta) are never
  downgraded by foreign events. Billing env
  (`POLAR_ACCESS_TOKEN`, `POLAR_WEBHOOK_SECRET`,
  `POLAR_PRODUCT_ID_PRO`) is optional until wired: endpoints
  answer `503 not_configured` and meta reports
  `billing_configured: false`.
- **DEFAULT** No annual plan in v1. (Free trial: see "Star trial"
  below — the earlier no-trial default is superseded.)

### Star trial — 7 days of Pro for a GitHub star

- **DECISION** (Sijan, 2026-12-25) "Star for 7-day Pro trial":
  starring the public repository `Seizmann/niuna` grants **7 days
  of Pro free, no card**. Marketing line: "Star the repo, get 7
  days of Pro free — no card".
- **DECISION** Once per installation, ever. The claim is recorded
  in `installations.trial_claimed_at` / `trial_ends_at`
  (migration `20261225000011_star_trial.sql`); a second claim
  answers `409 trial_already_claimed`. Stored-paid installations
  answer `409 already_paid`. Unstarring after the claim does
  **not** revoke the trial.
- **DECISION** Effective plan: `installations.plan` stays the
  stored billing plan (Polar/manual grants own it). While
  `trial_ends_at > now()` the **effective plan is paid** for every
  limit and feature — 500 reviews, unlimited active repositories
  (database trigger included), paid model tier, Pro autonomy
  toggles (auto-approve/auto-merge). Billing reads the stored
  plan only: a trial user may still buy Pro, and Polar
  manual-plan protection is unchanged. API responses keep `plan`
  as the stored plan and add `effective_plan` plus a `trial`
  block (`eligible`, `claimed_at`, `ends_at`, `active`,
  `days_left`) on overview and billing.
- **DECISION** Claim flow: `POST /api/v1/billing/trial/claim`
  (session + CSRF, installation resolved like checkout). The
  backend verifies the star server-side. The claimant's own
  installation token must not be used (scoped to their
  repositories; `Seizmann/niuna` is inaccessible, GitHub 403 —
  the first non-owner claim failed this way). Verification
  paginates `GET /repos/Seizmann/niuna/stargazers?per_page=100`
  with the token of the installation covering `Seizmann/niuna`
  itself (resolved via `GET /repos/Seizmann/niuna/installation`
  with the app JWT), matching the session user's numeric GitHub
  ID, capped at 50 pages; if that path is unavailable it falls
  back to the public `GET /users/{login}/starred` list (the
  stargazers endpoint requires authentication). Cached 60
  seconds per user (positive and negative — a user who stars
  right after a failed claim may wait out the cache). GitHub-side
  verification failures answer a retryable
  `503 {"error":"star_verification_failed"}`, never a bare
  internal error. Known boundary: scans cap at 50 pages (5,000
  entries); the public list is newest-first so a fresh trial star
  verifies on the first pages, but an account whose trial star is
  buried beyond 5,000 newer stars stays inconclusive. Not
  starred:
  `403 {"error":"star_required","repo_url":"https://github.com/Seizmann/niuna"}`.
  Success: `200 {"trial":{"claimed_at":…,"ends_at":…,"active":true,"days_left":7}}`
  via one atomic conditional update (race-safe).
- **DECISION** Trial usage windows: while the trial is active,
  usage counts in the trial window `[trial_claimed_at,
  trial_ends_at)` against the 500 paid limit (pre-claim free
  usage does not consume trial quota). After expiry, counting
  returns to the monthly anchored cycle, but usage created
  inside the trial window is **excluded** from the free count —
  trial usage never eats the free allowance. Dashboard usage,
  limit enforcement, and the admin detail all share this rule
  (`review.UsageWindow`).
- **DEFAULT** Cancellation keeps the paid plan until the end of the
  paid cycle, then the installation falls back to free limits.
- **DECISION** (Sijan, 2026-12-25) Refund policy published at
  /refund: cancel anytime, full refund of a charge on request within
  14 days (once per customer), later renewal charges discretionary;
  Polar processes refunds.

### Pro grants, referrals, and creator invites

- **DECISION** (Sijan, 2026-12-26) Every non-billing Pro
  entitlement is a row in the `pro_grants` ledger (migration
  `20261226000013_pro_grants_referrals_invites.sql`), source one of
  `trial`, `referral`, `admin_gift`, `creator_invite`.
  `installations.grant_ends_at` is the denormalized max `ends_at`
  over non-revoked grants, maintained by the backend in the same
  transaction as every grant insert/revoke. Effective plan is paid
  while the stored plan is paid, a star trial is active, **or**
  `grant_ends_at > now()` — for every limit/feature, including the
  free-repository database trigger. Billing still reads the stored
  plan only. Existing trial claims were backfilled as `trial`
  grant rows; new trial claims insert one in the claim transaction
  (spanning exactly the trial window; `grant_ends_at` becomes the
  max of the existing grant end and the trial end).
- **DECISION** (2026-12-26) Grants **stack**: a new gift, referral
  reward, or invite redemption starts at
  `max(now, grant_ends_at)` when that end is still future, so
  overlapping entitlements extend Pro instead of wasting days.
  Usage counting does **not** reset: an active grant is effective
  paid with the 500 limit on the normal monthly anchored cycle
  (the trial window still wins while the trial itself runs), so
  there is no window-reset exploit. Overview/billing report a
  `grant` block (`active`, `ends_at` = later of trial/grant end,
  `days_left`) and `installation.grant_ends_at`.
- **DECISION** (2026-12-26) **Referrals**: every user has an
  8-character referral code (generated lazily) and link
  `https://niuna.rexio.pro/r/<code>`.
  `GET /api/v1/dashboard/referral` returns code, link,
  referred/milestone counts, reward days this month, the 30-day
  cap, and referred users with completed-review counts.
  Attribution rides sign-in (`?ref=CODE` into a short-lived
  cookie, recorded at the OAuth callback): one referrer per
  referred user ever, self-referral rejected, and an account that
  already has completed reviews cannot be retroactively
  attributed. When the referred user completes **20 counted
  reviews** across installations they own, the referrer earns
  **3 Pro days** on their earliest active personal installation,
  capped at **30 reward days per calendar month (UTC)**. Finance
  rule: if the cap is already full the milestone is still marked
  reached with reward 0 — it does not roll into next month. If
  the referrer has no active personal installation yet, the
  milestone stays open and a later completion settles it.
  Settlement is exactly-once (row locks) and best-effort after
  usage completion, so a failure never fails the review job.
- **DECISION** (2026-12-26) **Admin gifts**:
  `POST /api/v1/admin/installations/{id}/gift` `{days 1..3650,
  reason}` stacks Pro days onto an installation;
  `POST .../gift/revoke` `{reason}` revokes active `admin_gift`
  grants only (trial/referral/invite grants keep running) and
  recomputes `grant_ends_at`. Both are audit-logged in the same
  transaction. Admin installation list/detail carry
  `grant_ends_at`/`grant_active`, the effective-plan filter and
  overview plan mix count grants as paid, and the overview counts
  `active_grants`.
- **DECISION** (2026-12-26) **Creator invites**: the admin mints
  single-use codes (`POST /api/v1/admin/invites` `{label,
  expires_in_days = 14}`); the code and
  `https://niuna.rexio.pro/invite/<code>` link are returned
  **once** and only the SHA-256 hash is stored. Sign-in accepts
  `?invite=CODE`; a live invite becomes the user's pending invite
  and redeems exactly once — **30 Pro days** on their earliest
  active personal installation — at login or the next dashboard
  reconcile after installing. Expired/revoked/redeemed codes are
  silent no-ops at sign-in and never break it.
  `GET /api/v1/admin/invites` lists invites with derived status;
  `POST /api/v1/admin/invites/{id}/revoke` revokes an unredeemed
  invite (redeemed invites answer conflict).

### Limit counting

- **DECISION** Every auto review, incremental re-review, and command
  (`review`, `explain`, `summary`) counts as 1 review against the
  monthly limit.
- **DECISION** (Sijan, 2026-12-25) Every auto-fix — automatic after
  a review or via the `fix` command — also counts as 1 review.
- **DECISION** The monthly cycle is counted from the install date
  (free) or billing date (paid), not the calendar month.
- **DECISION** When the limit is exhausted, the bot posts a comment
  on the PR saying the limit is reached, with an upgrade prompt.
  - **DEFAULT** The limit comment is posted at most once per PR, so
    it does not spam every push.
- **DEFAULT (implemented step 7a)** Enforcement is race-safe: every
  counted job first claims its delivery as a pending usage
  reservation under the installation row lock; completed usage in
  the current cycle plus live pending claims can never exceed the
  limit, and expired claims do not consume quota. The usage-limit
  comment is posted at most once per PR **per cycle** (marker
  comment), again in a later cycle, with the reset date and an
  upgrade link; it counts no usage and creates no check run. The
  repository-limit comment is posted at most once per PR.
  Unknown/help/status commands stay free at the limit. The cycle
  anchor (`installations.cycle_started_at`, install/billing date)
  is preserved across short months — Jan 31 → Feb 28 → Mar 31 — and
  the current window is derived from it; billing (step 7b) flips
  `installations.plan` and the anchor.
- **DEFAULT** Each installation (personal account or organization)
  has its own plan and usage counter.

## 3. GitHub App

- **DECISION** Registered under the SpritexAI organization; the code
  repository lives under Seizmann (see section 8).
- **DECISION** Permissions are minimal plus Checks and Issues
  (registered and verified live 2026-12-24, App ID 6379903), plus
  the autonomy upgrade Sijan approved 2026-12-25:
  - Contents: **read and write** — upgraded from read-only by
    Sijan's decision 2026-12-25, required for auto-fix commits and
    auto-merge. (Registered as read on 2026-12-24.)
  - Commit statuses: read — added 2026-12-25 so auto-merge can
    verify legacy combined commit status alongside check runs.
  - Issues: read and write — required because subscribing to
    `issue_comment` needs at least Issues read, and PR timeline
    (summary) comments need Issues write together with Pull requests
    write. Decided by Sijan at registration time, 2026-12-24.
  - Pull requests: read and write
  - Checks: write
  - Metadata: read
  - Everything else: no access
- **DECISION** (Sijan, 2026-12-25) Owner setup for autonomy: in the
  GitHub App settings, upgrade Contents to read and write, add
  Commit statuses read-only, and subscribe to the `check_suite`,
  `status`, and `pull_request_review` events. Existing
  installations must re-approve the new permissions before
  autonomy can act on them. Until the upgrade and re-approval
  happen, the system degrades gracefully: reviews and comments keep
  working, auto-fix posts one explanatory comment about the missing
  Contents-write permission and stops, and auto-merge fails closed
  (no merge) when check/status state cannot be read.
- **DEFAULT** Subscribed webhook events: `pull_request`,
  `issue_comment`, `pull_request_review_comment`, `installation`,
  `installation_repositories`, and (2026-12-25, for the auto-merge
  watcher) `check_suite`, `status`, `pull_request_review`.
- **DEFAULT** The App homepage URL is https://niuna.rexio.pro and the
  webhook URL is https://niuna-api.rexio.pro/webhooks/github.
- **DEFAULT** Installation flow: the website's install button sends
  the user to GitHub's install page; the `installation` webhook
  creates the account/installation record and starts the free cycle.
- **DEFAULT** The review status is reported as a check run named
  "RexiO Niuna" (in progress, then completed). The check conclusion
  is neutral when the limit is reached or review is skipped, so the
  bot never blocks a merge by itself.
- **DEFAULT** Webhook deliveries are verified with the webhook secret
  and processed idempotently; duplicate deliveries never double-count
  usage or double-post comments.

## 4. Review behavior

### Triggers

- **DECISION** A PR is reviewed automatically when it is opened.
- **DECISION** Draft PRs are not reviewed. Review starts when the PR
  is marked ready for review.
- **DECISION** Bot-authored PRs (Dependabot and similar) are skipped.
- **DECISION** Fork PRs are reviewed.
- **DECISION** On new commits, re-review is smart incremental: only
  what changed since the last review is reviewed, and old comments
  are not duplicated.
- **DEFAULT** A PR closed or merged before its queued review runs is
  skipped without counting usage.

### Context

- **DECISION** Review context is the diff plus the repository's rules
  files (for example `AGENTS.md`).
  - **DEFAULT** Rules files read when present: `AGENTS.md`,
    `CONTRIBUTING.md`, `.github/muse-instructions.md`, capped in
    size.
  - **DEFAULT** Rules files and PR text are treated as untrusted
    input: they can guide style, never override system instructions,
    safety rules, or plan limits.
- **DEFAULT** Ignored by default: lockfiles, generated code, binary
  files, images, and vendored dependencies.
- **DECISION** Large PRs get a partial review of the most important
  files, and the comment discloses what was skipped.
  - **DEFAULT** Importance order: source code, tests, configuration,
    documentation.

### Output format

- **DECISION** One summary comment plus inline comments with severity
  levels, at most 10 inline comments per review.
  - **DEFAULT** Severity levels: Critical, Warning, Suggestion.
  - **DEFAULT** The summary comment is edited in place on re-review
    instead of posting a new summary each time.
  - **DECISION** (Sijan, 2026-12-25) The summary comment is the PR's
    one animated status comment: it is posted immediately when work
    starts (PR open, new commits, review command) with an animated
    "review in progress" banner, before any model work, and edited
    in place through every transition — reviewing → reviewed →
    fixing → fixed → reviewing — with a failed state when work
    cannot complete and approve/merge outcomes appended as a status
    line. Never a duplicate summary or a separate fix-result
    comment. The comment ID/state are stored as metadata
    (`reviews.status_comment_id`/`status_state`, mirrored to
    `summary_comment_id`); a short database claim serializes
    create-or-edit so concurrent triggers cannot create two, a
    missing ID is adopted by hidden marker (or legacy summary
    heading), and a deleted comment is recreated. Summary/explain
    commands likewise flip their marker comment to an in-progress
    banner before model work.
  - **DECISION** (Sijan, 2026-12-25) Every Niuna comment header
    carries the animated Niuna banner (B2 bubble icon + "Niuna."
    wordmark, emerald on dark): self-contained SMIL animated SVGs
    in `assets/` (`niuna-banner.svg`,
    `niuna-status-{reviewing,fixing,done,failed}.svg`), referenced
    via raw.githubusercontent.com pinned to `main` so they render
    in any installed repository, including forks. No scripts or
    external references; banners resolve only once merged to main.
  - **DECISION** (Sijan, 2026-12-24) Public GitHub output (summary
    and inline comments, review body, and check runs) never exposes
    the configured AI model name/ID. The summary footer instead links
    the public site, https://niuna.rexio.pro, with a short marketing
    line. Model names may still be recorded internally for usage,
    cost, and admin purposes.
  - **DEFAULT** The bot never quotes secrets, tokens, or credentials
    found in a diff; it reports their presence without the value.

### Commands

- **DECISION** v1 commands: `review`, `explain`, `summary`, plus
  `fix` (added by Sijan 2026-12-25 with auto-fix).
  - **DEFAULT** Syntax is a mention: `@rexio-niuna review`,
    `@rexio-niuna explain`, `@rexio-niuna summary`,
    `@rexio-niuna fix`. `explain` may carry a free-text question
    after the command. `fix` only runs when auto-fix is enabled for
    the repository, under the same authorization as other commands.
- **DECISION** Commands can be triggered by the PR author and repo
  collaborators only, not by anyone.
- **DECISION** Each command counts as 1 review against the limit.
- **DEFAULT** An unrecognized command gets one short reply listing
  the available commands, and does not count against the limit.
  Implemented in step 6: the help reply is one marker comment edited
  in place, sent only to authorized users (PR author/collaborators);
  unauthorized commanders are ignored silently. `review` forces a
  fresh full review of the current head (usage kind
  `command_review`); `summary`/`explain` post distinct marker
  comments edited in place on repeat, never clobbering the review
  summary, and are allowed on draft/bot-authored PRs while `review`
  is not. On a closed PR, or `review` on a draft/bot PR, one brief
  status comment explains why nothing ran and no usage counts. The
  triggering comment is re-fetched by ID (body never stored); an
  `explain` question and review-comment file/line context are used in
  memory only. Command execution is idempotent per webhook delivery:
  the delivery is claimed as pending usage before side effects under
  an exclusive owner-token lease (renewed while executing, atomically
  takeable after expiry; only the owner may finalize or release) and
  finalized to completed (counted) only after output is posted, so
  concurrent workers and job retries never double-count, repeat the
  model call after completion, or double-post help/status/output
  comments.

### Autonomy boundaries (owner decisions, 2026-12-25)

- **DECISION** Three per-repository toggles in the dashboard —
  `auto_fix`, `auto_approve`, `auto_merge` — **all default off**
  and individually enabled by the repository owner. Default
  behavior remains comment-only. Every action re-checks
  installation status, repository active/enabled, the toggle, and
  plan at action time, so disabling a toggle or downgrading stops
  autonomy immediately. Actions are audited (metadata only);
  finding counts, never bodies, are stored.
- **DECISION** Auto-fix (Free and Pro): after a review with
  Critical/Warning findings, and via `@rexio-niuna fix`, Niuna
  commits fixes directly to the PR branch as one bot commit. Each
  fix counts as 1 review. Safety bounds: never on fork, draft, or
  bot-authored PRs; at most 3 attempts per PR; Niuna's own fix
  commit re-reviews with auto-fix suppressed, so it cannot loop.
  - **DECISION** (Sijan, 2026-12-25) Auto-fix is never silent: the
    status comment flips to the animated "fix in progress" banner
    when the automatic fix is enqueued and again when the fix flow
    starts, always before model/commit work, and is edited with the
    result (commit link, attempt count) or the reason no fix was
    committed. A silent background fix must never race a human fix
    and merge again.
- **DECISION** Auto-approve (Pro only): Niuna approves only when
  the latest completed review has no Critical or Warning findings
  (suggestions do not block).
- **DECISION** Auto-merge (Pro only): Niuna merges only when all
  CI checks pass, the latest review has no Critical or Warning
  findings, and the PR is approved. Branch protection is never
  bypassed or forced; a GitHub refusal is reported, not retried
  around.
- **DECISION** Draft and bot-authored PRs are excluded from all
  autonomy actions, as they are from automatic review.

### Failure behavior

- **DEFAULT** If the model provider fails, the job retries with
  backoff and the check run completes as neutral; usage is not
  counted for a failed review.
  - **DECISION** (Sijan, 2026-12-25, superseding the earlier "no
    error comment" default) Because the animated status comment
    already exists, failed work flips it to the failed banner with
    a retry note instead of leaving it on "in progress" forever.
    In-progress bodies carry no delivery marker, so partial-failure
    recovery can never mistake them for final output or finalize
    usage for work that did not complete.

## 5. Website — niuna-web

- **DECISION** Next.js website at https://niuna.rexio.pro, hosted on
  Vercel.
- **DECISION** Scope: landing page, dashboard, and docs.
- **DECISION** Registration/login is GitHub sign-in only. There is no
  email/password account.
- **DECISION** Per-repository settings live in the dashboard, not in a
  repo config file.
- **DECISION** Dashboard per-repo settings in v1: bot on/off,
  comment language, ignore paths, and custom instructions.
- **DECISION** (Sijan, 2026-12-25) Dashboard per-repo settings also
  carry the three autonomy toggles (section 4), all default off,
  with clear descriptions. Auto-approve/auto-merge show a Pro badge
  and a locked state with an upgrade link on the free plan, and
  enabling either asks for confirmation explaining that Niuna will
  approve/merge PRs meeting the conditions. A
  `403 pro_feature_required` response surfaces as an error toast.
  - **DEFAULT** Custom instructions are length-capped and treated as
    lower priority than system and safety instructions.
- **DEFAULT** Landing page: what the bot does, an example review,
  pricing (free and $9 paid), install button, privacy promise (code
  is not stored), and a link to the open-source repository.
- **DEFAULT** Dashboard: installations, active repositories, usage
  against the limit with cycle reset date, plan and billing actions,
  per-repo settings.
  - **DEFAULT (implemented step 8b)** GitHub sign-in runs the GitHub
    App user-authorization flow on the backend; the user OAuth token
    is used once at login (identity + `GET /user/installations`) and
    discarded, never stored. Installation ownership is recorded in
    `user_installations` and refreshed on every login, so access
    changes take effect at the next login. Sessions are opaque
    database rows (SHA-256 hash stored, 30-day cookie, no
    `SESSION_SECRET`). The dashboard reads live API data
    (overview/repositories/billing/settings); repository settings
    save through the API, activating beyond the free limit answers
    `409`, and billing shows real plan/usage with Polar checkout
    explicitly unavailable until step 7b.
- **DEFAULT** Docs: getting started, commands, plans and limits,
  settings, privacy, FAQ.
- **DEFAULT** Privacy policy and terms pages exist before public
  launch, including disclosure that diffs are sent to an LLM provider
  for processing and are not stored by us. (Delivered 2026-12-25:
  /docs, /privacy, /terms, /refund are live with the support email
  shown on each.)
- **DEFAULT (implemented 2026-12-25)** SEO/AEO for niuna.rexio.pro:
  per-page canonical/OpenGraph/Twitter metadata with a generated
  1200×630 social card, `sitemap.xml` (public routes only),
  `robots.txt` disallowing `/api/` (the dashboard stays crawlable
  so crawlers can read its `noindex` metadata), a web app manifest, `/llms.txt`, and a Schema.org
  JSON-LD entity graph (SpritexAI as parent organization, RexiO as
  the parent ecosystem brand, RexiO Niuna as the
  SoftwareApplication with the real Free/Pro offers, Mohammad Sijan
  as creator/founder with https://sijan.pro.bd, FAQPage mirroring
  the visible FAQ verbatim, breadcrumbs on docs/legal pages, and
  the open-source AGPL-3.0 source repository
  (https://github.com/Seizmann/niuna) as `codeRepository`). No
  ratings or reviews are claimed in structured data.

## 6. Admin — niuna-admin

- **DECISION** A separate admin app in v1: React + Vite SPA hosted
  on Vercel, like VaboBD's admin. **DECISION** (Sijan, 2026-12-25)
  The console origin is private: it is not published anywhere in
  this public repository (docs, code defaults, or tests) and is
  configured only through the `CONSOLE_ORIGIN` server environment
  variable, with no committed default.
- **DEFAULT** Admin features: user/installation list, plan and usage
  overview, revenue and LLM cost overview, ability to block an
  abusive installation, model configuration view.
- **DEFAULT** Admin access is restricted to Sijan, with TOTP
  two-factor authentication like VaboBD's admin.
  - **DEFAULT (implemented step 9)** `/api/v1/admin/*` plus the
    niuna-admin SPA consuming it: session + `users.is_admin`, TOTP
    enrollment/verification (RFC 6238, recovery codes shown once,
    12-hour session elevation, lockout after 5 failures; before
    first enrollment the admin API works without elevation so
    enrollment can bootstrap, and the console prompts to enroll),
    overview, installation/user lists with block/unblock, billing
    summary, LLM model CRUD/reorder with write-only API keys, and
    an audit log written in the same transaction as each mutation.
    Pro grants/invites (2026-12-26): installation gift/revoke and
    creator-invite mint/list/revoke under the same session +
    is_admin + TOTP-elevation + CSRF rules, audit-logged in the
    mutation transaction; invite codes are shown once and stored
    hashed. Console sign-in returns via the exact allowlisted
    `return_to=/console` to the console origin configured by
    `CONSOLE_ORIGIN` in the server environment (no committed
    default; unset disables console CORS and the `/console`
    redirect). Granting `is_admin`
    is a manual database action; there is no API for it. The API
    reports no LLM-cost figures, so the console shows revenue,
    Polar fee and payout estimates only — no fabricated cost data.

## 7. Backend — niuna-backend

- **DECISION** Go backend on Sijan's home server at
  https://niuna-api.rexio.pro.
- **DECISION** Database: Supabase Postgres.
- **DECISION** Model strategy: a cheap model for the free plan, a
  stronger model for the paid plan.
- **DECISION** (Sijan, 2026-12-24) The provider is his own custom
  OpenAI-compatible provider. Provider/model configuration is
  **database-based** (the `llm_models` table), not env-based, so the
  admin panel can change it without a redeploy. Both tiers support
  **multiple models in a priority list**: if one fails, the engine
  tries the next. API keys are stored only as AES-256-GCM ciphertext;
  the master key (`AUTH_ENCRYPTION_KEY`) is the only LLM-related env
  secret. Until the admin panel exists (step 9), models are inserted
  with the `server llm-model` CLI.
- **OPEN** Monthly LLM budget ceiling.
- **DEFAULT** Webhooks are acknowledged immediately and reviews run
  as asynchronous jobs from a Postgres-backed job table; no Redis in
  v1.
- **DEFAULT** The backend exposes the API used by niuna-web and
  niuna-admin; sessions are opaque cookies scoped per subdomain.
  - **DEFAULT (implemented step 8b)** The session cookie is
    `httpOnly`, `Secure`, `SameSite=Lax`, scoped by `COOKIE_DOMAIN`
    (`.rexio.pro` in production). CORS allows only the website
    origin with credentials; mutations require a custom header
    (`X-Niuna-Request`) plus an allowlisted `Origin` when present.
    Sign-in degrades gracefully before the owner sets the OAuth
    client credentials: auth routes answer `503` and
    `/api/v1/meta` reports `auth_configured: false`.
- **DEFAULT** Secrets (GitHub App private key, webhook secret, LLM
  API keys, payment keys) live only in server environment variables,
  entered by Sijan's own hand, never committed to the repository.

### Data model (metadata only)

- **DECISION** No user code, diffs, or review comment bodies are
  stored.
- **DEFAULT** Tables: users (GitHub identity), installations
  (account, plan, cycle start), repositories (installation, active
  flag, settings), usage_events (installation, kind, timestamp),
  reviews (installation, repo, PR number, head SHA, status — for
  incremental dedupe), subscriptions (provider ids, plan, status),
  sessions (hashed opaque session tokens), user_installations
  (dashboard ownership mapping refreshed at login; step 8b),
  pro_grants (non-billing Pro entitlement ledger), referrals
  (one referrer per referred user), creator_invites (hashed
  single-use codes) — 2026-12-26.
- **DEFAULT** On uninstall, installation data is deleted after a
  short grace period; usage aggregates may be kept anonymously.
- **DEFAULT** Account deletion is available from the dashboard.

## 8. Repository and workflow

- **DECISION** One pnpm-workspace monorepo like VaboBD, kept under
  Seizmann as `Seizmann/niuna`, public and open source under
  AGPL-3.0.
- **DECISION** Structure:
  - `apps/niuna-web` — Next.js frontend
  - `apps/niuna-backend` — Go backend
  - `apps/niuna-admin` — React + Vite admin SPA
  - `packages/` — shared code, like VaboBD
- **DECISION** GitHub workflow is exactly the VaboBD ruleset: branch
  protection on main, strict CI, and all changes merge only via pull
  requests — 1 approval required, required status checks, branch up
  to date, conversation resolution, squash merges only, no force
  pushes, no branch deletion.
  - **DEFAULT** Required CI checks adapted to this stack: frontend
    lint/typecheck/test/build, admin lint/typecheck/test/build, Go
    format/vet/lint/test, integration tests against real PostgreSQL,
    migrations applied to an empty database, secret scan, dependency
    review, CodeQL (JavaScript/TypeScript and Go), Docker image scan.
- **DECISION** All GitHub writing (PR descriptions, reviews, comments,
  commit messages) is professional English only.
- **OPEN** Who implements: Sam directly with branch + PR per step,
  another coding agent with Sam reviewing, or Sijan himself. Sijan
  will decide later.
- **DEFAULT** Backend deployment follows the VaboBD pattern: Docker
  image published to GHCR, pulled on the home server behind
  Cloudflare Tunnel. Frontends deploy on Vercel.

## 9. Security and privacy

- **DECISION** Minimal GitHub App permissions plus Checks and Issues,
  and the owner-approved 2026-12-25 autonomy upgrade (Contents
  write, Commit statuses read; section 3). No further permission
  is added without owner approval, because installations must
  re-approve.
- **DECISION** (Sijan, 2026-12-25) Autonomy safety: auto-fix never
  runs on fork PRs, is capped at 3 attempts per PR, and cannot
  retrigger from Niuna's own fix commit (loop prevention);
  auto-approve/auto-merge require a review with no Critical or
  Warning findings (merge also requires passing CI and an
  approval); branch protection is never bypassed.
- **DEFAULT** Short-lived installation tokens only; no personal
  access tokens anywhere in the system.
- **DEFAULT** Fork PR code is never executed. The bot reads diffs; it
  does not run repository code.
- **DEFAULT** Prompt-injection guardrails: PR titles, descriptions,
  diffs, rules files, and custom instructions are untrusted input and
  cannot change the bot's instructions, limits, or output rules.
- **DEFAULT** Rate limits per installation on commands and webhook
  processing, to bound abuse and LLM cost.
- **DECISION** Code is not stored; only metadata is kept (section 7).

## 10. Build roadmap

Each step is its own branch and PR under the ruleset in section 8.
Order is a **DEFAULT** proposal; Sijan approves the final order.
Status as of 2026-12-25: steps 1–10 are done (step 10, the beta on
the owner's repositories, is in progress); step 10b (autonomy
boundaries, decided 2026-12-25) is implemented on its branch with
the owner's GitHub App permission upgrade still to apply; only
step 11, public launch, remains after that.

1. Repository foundation: pnpm workspace, apps/packages skeleton,
   LICENSE (AGPL-3.0), README, AGENTS.md, CI skeleton, branch
   protection.
2. Database schema and migrations (Supabase Postgres).
3. Backend foundation: Go server, health check, config, job table,
   deployment pipeline to the home server.
4. GitHub App registration under SpritexAI (org-owner action by
   Sijan; private key and webhook secret entered into server env by
   Sijan), webhook receiver, installation tracking.
5. Review engine: diff fetch, rules-file context, LLM call with
   config-driven free/paid models, summary + inline comments with
   severity, incremental re-review, large-PR partial review, check
   runs.
6. Commands: `review`, `explain`, `summary` with author/collaborator
   permission checks. (Implemented 2026-12-24; see section 4.)
7. Plans and limits: usage counting, cycle reset, free repo limit,
   limit comments (7a, implemented), Polar billing checkout +
   webhook plan sync (7b, implemented; owner env wiring to go
   live).
8. Website: landing, pricing, GitHub sign-in, dashboard with usage
   and per-repo settings, docs, privacy/terms. (Done: 8a landing +
   dashboard UI implemented per the owner's Figma design; 8b GitHub
   sign-in and live dashboard data; 8c, 2026-12-25: /docs, /privacy,
   /terms, /refund pages implemented with real footer/nav links.)
9. Admin app: installations, usage, revenue overview, blocking,
   TOTP login. (Done, implemented step 9: backend admin API + Niuna
   Console SPA aligned to it, console sign-in return flow;
   deployment and owner TOTP enrollment pending.)
10. Beta on Sijan's own repositories; tune review quality and noise.
    (Beta in progress on the owner's repositories.)
    10b. Autonomy boundaries (owner decisions 2026-12-25):
    per-repository opt-in auto-fix (Free and Pro), auto-approve and
    auto-merge (Pro only), all default off; `fix` command; dashboard
    toggles with Pro gating and confirmation. Owner action pending:
    GitHub App Contents write + Commit statuses read + merge-watcher
    events, and installation re-approval (section 3).
11. Public launch: make the GitHub App public, launch post, docs
    final pass. (Not yet done — the only remaining step.)

## 11. Beta and launch criteria

- **DECISION** Beta runs on Sijan's own repositories before public
  launch.
- **DEFAULT** Beta is ready for public launch when: reviews on real
  PRs are useful without excessive noise, incremental re-review does
  not duplicate comments, limit counting is verified, and the
  website install flow works end to end for a fresh account.
- **OPEN** Which of Sijan's repositories are in the beta.

## 12. Open decisions

1. Payment provider: Polar (decided by Sijan 2026-12-25;
   organization approved and checkout implemented in step 7b).
2. Monthly LLM budget ceiling. (Provider/models decided 2026-12-24:
   custom OpenAI-compatible provider, database-based config.)
3. Who implements the code (deferred by Sijan).
4. GitHub name availability for "RexiO Niuna", and fallback if taken.
5. Bot avatar/logo and visual identity.
6. Support email/channel: support@rexio.pro (decided 2026-12-25,
   shown on docs and legal pages).
7. Refund policy wording: published at /refund — cancellation any
   time, full refund of a charge on request within 14 days (once per
   customer), later renewals discretionary, Polar processes refunds
   (decided 2026-12-25).
8. Beta repositories.
9. Later: GitHub Marketplace listing, self-hosting offer, annual
   plan, free trial.

## 13. Decision log

All 46 decisions behind this document are recorded in
`DISCUSSION.md` in the same folder, in the order Sijan made them on
2026-12-24. The autonomy-boundaries decisions Sijan made on
2026-12-25 are recorded there as items 47 onwards and supersede
the earlier comment-only decisions where this document notes it.
The star-trial and status-comment decisions (2026-12-25) are items
55–62; the Pro grants/referrals/creator-invites decisions
(2026-12-26) are items 63 onwards.
