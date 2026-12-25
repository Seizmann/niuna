import {
  FAQ_ITEMS,
  GITHUB_APP_URL,
  GITHUB_REPO_URL,
  LICENSE_URL,
  SITE,
  SITE_URL,
  SUPPORT_EMAIL,
} from "@/lib/site";

/**
 * /llms.txt — a plain-text product summary for AI assistants and answer
 * engines, following the llms.txt convention. Built from the same copy
 * as the visible FAQ so it cannot drift from the site.
 */
export const dynamic = "force-static";

export function GET(): Response {
  const body = `# ${SITE.name}

> ${SITE.description}

RexiO Niuna is a product of SpritexAI (https://github.com/SpritexAI) and part of the RexiO ecosystem. It is open source under the AGPL-3.0 license; the source code is at ${GITHUB_REPO_URL}. It was created by Mohammad Sijan (https://sijan.pro.bd), founder of SpritexAI.

## What it does

- Reviews every GitHub pull request automatically when it is opened or marked ready for review; draft and bot-authored pull requests are skipped, fork pull requests are reviewed.
- Posts one summary comment plus up to 10 inline comments ranked by severity (Critical, Warning, Suggestion).
- Re-reviews incrementally on new commits, commenting only on what changed.
- Commands in pull request comments: \`@rexio-niuna review\`, \`@rexio-niuna summary\`, \`@rexio-niuna explain <question>\`. Only the pull request author and repository collaborators can run them.
- Review comments are in English by default, with a Bangla option per repository.
- Comments only: Niuna never approves, requests changes, pushes commits, or opens pull requests. The merge decision stays with humans.
- Privacy: source code and diffs are never stored. Diffs are processed transiently to generate a review; only metadata (repository, pull request, usage, plan state) is kept.

## Plans

- Free: $0 — 2 repositories, 50 reviews per month.
- Pro: $9 per month per installation — unlimited repositories, 500 reviews per month.
- Every automatic review, re-review, and command counts as 1 review. The monthly cycle runs from the install date (Free) or billing date (Pro).

## Links

- Website: ${SITE_URL}/
- Install the GitHub App: ${GITHUB_APP_URL}
- Source code (open source, AGPL-3.0): ${GITHUB_REPO_URL}
- License: ${LICENSE_URL}
- Documentation: ${SITE_URL}/docs
- Privacy Policy: ${SITE_URL}/privacy
- Terms of Service: ${SITE_URL}/terms
- Refund Policy: ${SITE_URL}/refund
- Support: ${SUPPORT_EMAIL}

## FAQ

${FAQ_ITEMS.map(({ q, a }) => `### ${q}\n\n${a}`).join("\n\n")}
`;
  return new Response(body, {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}
