/** Central site chrome data: nav links, legal links, support contact. */

export const SUPPORT_EMAIL = "support@rexio.pro";

/** Operator (company) shown in footer and legal pages. */
export const OPERATOR = "SpritexAI";

export const GITHUB_APP_URL = "https://github.com/apps/rexio-niuna";

/** Public source repository; RexiO Niuna is open source under AGPL-3.0. */
export const GITHUB_REPO_URL = "https://github.com/Seizmann/niuna";
export const LICENSE_URL = "https://www.gnu.org/licenses/agpl-3.0.html";

/** Canonical production origin. All absolute SEO URLs derive from this. */
export const SITE_URL = "https://niuna.rexio.pro";

/**
 * Entity relationships behind the product, used by the JSON-LD graph
 * (see `src/lib/seo.ts`) and the footer. RexiO Niuna is a product of
 * SpritexAI and part of the RexiO ecosystem; Mohammad Sijan is its
 * creator and the founder of SpritexAI.
 */
export const ENTITIES = {
  organization: {
    name: "SpritexAI",
    url: "https://github.com/SpritexAI",
    sameAs: ["https://github.com/SpritexAI", "https://github.com/Seizmann/niuna"],
  },
  ecosystem: { name: "RexiO" },
  creator: {
    name: "Mohammad Sijan",
    url: "https://sijan.pro.bd",
    sameAs: ["https://github.com/Seizmann", "https://x.com/fakesijan"],
  },
} as const;

/** Product identity used in root metadata and legal page copy. */
export const SITE = {
  name: "RexiO Niuna",
  description:
    "RexiO Niuna is an open-source AI code-review GitHub App by SpritexAI. It posts a summary with inline findings ranked by severity on every pull request, in English or Bangla. It only comments by default; per-repository opt-in toggles can let it fix, approve, or merge within boundaries you set.",
  status: "in beta",
} as const;

/**
 * Frequently asked questions, rendered verbatim on the landing page and
 * in the docs, and mirrored exactly by the FAQPage structured data.
 * Edit the copy here only, so visible text and schema never drift apart.
 */
export const FAQ_ITEMS: ReadonlyArray<{ q: string; a: string }> = [
  {
    q: "What is RexiO Niuna?",
    a: "RexiO Niuna is an AI code-review GitHub App by SpritexAI, part of the RexiO ecosystem, and open source under AGPL-3.0. It reviews every pull request automatically and posts a summary with inline findings ranked by severity, in English or Bangla.",
  },
  {
    q: "Do I need a Niuna account, or is installing the GitHub App enough?",
    a: "You need a free Niuna account. Sign in at niuna.rexio.pro with GitHub and install the app; the installation links to your account automatically. Until an account is linked, Niuna posts one signup notice on the pull request and runs no reviews, commands, or fixes. For an organization installation, any member signing in links it.",
  },
  {
    q: "Does Niuna approve or block my pull requests?",
    a: "Not by default. Niuna only posts comments unless you opt in per repository: auto-fix commits fixes to the pull request branch (Free and Pro), and on Pro auto-approve and auto-merge act only when a review has no Critical or Warning findings (merge also needs passing CI and an approval). All three toggles default off, Niuna never requests changes, and branch protection is never bypassed.",
  },
  {
    q: "Does Niuna store my source code?",
    a: "No. Diffs are processed transiently in memory to generate a review and are not persisted. Niuna keeps review metadata (repository, pull request, findings summary) so the dashboard can show history and usage.",
  },
  {
    q: "Who can run the commands?",
    a: "The pull request author and repository collaborators with read, write, or admin access. Comments from other bots are ignored.",
  },
  {
    q: "How much does RexiO Niuna cost?",
    a: "The Free plan is $0 for 2 repositories and 50 reviews per month, including opt-in auto-fix. Pro is $9 per month per installation for unlimited repositories and 500 reviews per month, and adds opt-in auto-approve and auto-merge.",
  },
  {
    q: "What happens when I hit the monthly review limit?",
    a: "Automatic reviews pause until the next cycle, and commands reply that the limit is reached. Upgrading to Pro raises the limit; usage resets at the start of each billing cycle.",
  },
  {
    q: "Can I use Niuna on a private repository?",
    a: "Yes. Niuna works on private and public repositories alike. The GitHub App requests the permissions it needs to read pull requests, post comments, and — only where you enable the autonomy toggles — commit fixes, approve, and merge.",
  },
  {
    q: "How do I stop reviews on one repository but keep the installation?",
    a: "Turn the repository off in Dashboard → Repositories. Reviews and commands stop for that repository immediately; other repositories are unaffected.",
  },
];

export const NAV_LINKS = [
  { href: "/docs", label: "Docs" },
  { href: "/#product", label: "Features" },
  { href: "/#pricing", label: "Pricing" },
  { href: "/dashboard", label: "Dashboard" },
] as const;

export const LEGAL_LINKS = [
  { href: "/privacy", label: "Privacy Policy" },
  { href: "/terms", label: "Terms of Service" },
  { href: "/refund", label: "Refund Policy" },
] as const;
