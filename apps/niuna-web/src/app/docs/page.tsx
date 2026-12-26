import type { Metadata } from "next";

import { DocPage } from "@/components/doc-page";
import { JsonLd } from "@/components/json-ld";
import { docsJsonLd, pageMetadata } from "@/lib/seo";
import { FAQ_ITEMS, GITHUB_APP_URL, GITHUB_REPO_URL } from "@/lib/site";

export const metadata: Metadata = pageMetadata({
  title: "Docs",
  description:
    "Install RexiO Niuna, the AI code-review GitHub App by SpritexAI, run @rexio-niuna commands, tune review settings per repository, and understand plans, limits, and privacy.",
  path: "/docs",
});


export default function DocsPage() {
  return (
    <DocPage
      eyebrow="Documentation"
      title="Docs"
      intro="RexiO Niuna is an AI code-review GitHub App by SpritexAI, part of the RexiO ecosystem. This page covers installing it, running its commands, tuning how it reviews your pull requests, and its plans, limits, and privacy."
    >
      <JsonLd data={docsJsonLd()} />
      <section id="getting-started" aria-labelledby="getting-started-h">
        <h2 id="getting-started-h">Getting started</h2>
        <ol>
          <li>
            <p>
              Create your free account: sign in to the <a href="/dashboard">dashboard</a> with
              GitHub. A website account is required — installing the app alone does not start
              reviews.
            </p>
          </li>
          <li>
            <p>
              <a href={GITHUB_APP_URL}>Install the RexiO Niuna GitHub App</a> on your account or
              organization and pick the repositories it should review. The installation links to
              your account automatically; for an organization, any member signing in links it.
            </p>
          </li>
          <li>
            <p>
              Open a pull request. Niuna posts a summary comment with inline findings ranked by
              severity — automatically, on every new pull request.
            </p>
          </li>
          <li>
            <p>
              Push more commits and Niuna reviews incrementally, commenting only on what changed
              since its last review of that pull request.
            </p>
          </li>
        </ol>
      </section>

      <section id="commands" aria-labelledby="commands-h">
        <h2 id="commands-h">Commands</h2>
        <p>
          Mention <code>@rexio-niuna</code> in a pull request comment. Commands are available to
          the pull request author and collaborators with read, write, or admin access; comments
          from other bots are ignored.
        </p>
        <dl>
          <dt>
            <code>@rexio-niuna review</code>
          </dt>
          <dd>
            Runs a full review of the pull request and posts the summary with inline findings.
          </dd>
          <dt>
            <code>@rexio-niuna summary</code>
          </dt>
          <dd>Posts a short summary of what the pull request changes, without inline findings.</dd>
          <dt>
            <code>@rexio-niuna explain &lt;question&gt;</code>
          </dt>
          <dd>
            Explains the pull request in more depth. Everything after the command on the same
            line is treated as an optional question and answered first.
          </dd>
          <dt>
            <code>@rexio-niuna fix</code>
          </dt>
          <dd>
            Commits fixes for the review findings directly to the pull request branch. Only works
            when auto-fix is enabled for the repository (see Autonomy boundaries below); never on
            fork, draft, or bot pull requests, and at most 3 attempts per pull request. Counts as
            1 review, like every command.
          </dd>
        </dl>
      </section>

      <section id="how-reviews-work" aria-labelledby="how-reviews-work-h">
        <h2 id="how-reviews-work-h">How reviews work</h2>
        <ul>
          <li>
            <strong>Automatic.</strong> Every new pull request in an enabled repository gets a
            review without any command.
          </li>
          <li>
            <strong>Incremental.</strong> New pushes are reviewed against what Niuna already saw,
            so follow-up comments cover only the new changes.
          </li>
          <li>
            <strong>Drafts and bots are skipped.</strong> Draft pull requests and pull requests
            opened by bots are not reviewed.
          </li>
          <li>
            <strong>Forks are reviewed.</strong> Pull requests from forks get the same review as
            same-branch pull requests.
          </li>
          <li>
            <strong>Comment-only by default.</strong> Niuna never requests changes. It approves,
            commits fixes, or merges only where you enable the autonomy toggles below — each one
            defaults off.
          </li>
          <li>
            <strong>Capped inline findings.</strong> At most 10 inline comments per review, ranked
            by severity, so the summary stays actionable.
          </li>
        </ul>
      </section>

      <section id="repository-settings" aria-labelledby="repository-settings-h">
        <h2 id="repository-settings-h">Repository settings</h2>
        <p>
          Each repository has its own settings in the dashboard (Repositories → pick a
          repository):
        </p>
        <dl>
          <dt>Reviews on / off</dt>
          <dd>Disable a repository to stop automatic reviews and commands for it.</dd>
          <dt>Review language</dt>
          <dd>Choose English or Bangla for summaries and inline comments.</dd>
          <dt>Ignored paths</dt>
          <dd>
            Glob patterns for files Niuna should skip, such as lockfiles or generated code.
          </dd>
          <dt>Custom instructions</dt>
          <dd>
            Free-form guidance Niuna follows when reviewing, such as team conventions or areas to
            focus on.
          </dd>
          <dt>Autonomy boundaries</dt>
          <dd>
            The auto-fix, auto-approve, and auto-merge toggles described next. All default off
            and are enabled individually per repository.
          </dd>
        </dl>
      </section>

      <section id="autonomy" aria-labelledby="autonomy-h">
        <h2 id="autonomy-h">Autonomy boundaries</h2>
        <p>
          Niuna only comments by default. In Dashboard → Repositories → a repository, you can opt
          in to three actions, each enabled individually and each defaulting off:
        </p>
        <dl>
          <dt>Auto-fix (Free and Pro)</dt>
          <dd>
            After a review with Critical or Warning findings — or when an authorized user runs{" "}
            <code>@rexio-niuna fix</code> — Niuna commits fixes directly to the pull request
            branch as one bot commit. Each fix counts as 1 review. It never runs on fork, draft,
            or bot pull requests, attempts at most 3 fixes per pull request, and its own fix
            commit cannot retrigger auto-fix.
          </dd>
          <dt>Auto-approve (Pro only)</dt>
          <dd>
            Niuna approves a pull request only when its latest review has no Critical or Warning
            findings. Suggestions do not block approval.
          </dd>
          <dt>Auto-merge (Pro only)</dt>
          <dd>
            Niuna merges a pull request only when all CI checks pass, its latest review has no
            Critical or Warning findings, and the pull request is approved. Branch protection is
            never bypassed: if GitHub refuses the merge, Niuna comments and stops.
          </dd>
        </dl>
        <p>
          Turning a toggle off, disabling the repository, or downgrading to Free stops the
          corresponding action immediately. Enabling auto-approve or auto-merge asks for
          confirmation first, because Niuna will then approve or merge pull requests that meet
          the conditions without a human pressing the button.
        </p>
      </section>

      <section id="plans-and-limits" aria-labelledby="plans-and-limits-h">
        <h2 id="plans-and-limits-h">Plans &amp; limits</h2>
        <table>
          <thead>
            <tr>
              <th scope="col">Plan</th>
              <th scope="col">Price</th>
              <th scope="col">Repositories</th>
              <th scope="col">Reviews / month</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>Free</td>
              <td>$0</td>
              <td>2</td>
              <td>50</td>
            </tr>
            <tr>
              <td>Pro</td>
              <td>$9 / month per installation</td>
              <td>Unlimited</td>
              <td>500</td>
            </tr>
          </tbody>
        </table>
        <p>
          Opt-in auto-fix is included on both plans; opt-in auto-approve and auto-merge are Pro
          features. Your billing cycle starts on the day you install or upgrade and repeats
          monthly. Plan, usage, and billing state live in{" "}
          <a href="/dashboard/billing">Dashboard → Billing</a>.
        </p>
      </section>

      <section id="privacy" aria-labelledby="privacy-h">
        <h2 id="privacy-h">Privacy in short</h2>
        <p>
          Niuna never stores your code. Pull request diffs are processed transiently to generate a
          review and are then discarded; only review metadata is kept. See the full{" "}
          <a href="/privacy">Privacy Policy</a> for what is collected and how deletion works.
        </p>
      </section>

      <section id="faq" aria-labelledby="faq-h" className="doc-faq">
        <h2 id="faq-h">FAQ</h2>
        <dl>
          {FAQ_ITEMS.map(({ q, a }) => (
            <div key={q}>
              <dt>{q}</dt>
              <dd>{a}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section id="support" aria-labelledby="support-h">
        <h2 id="support-h">Support</h2>
        <p>
          Questions, bugs, or feedback? Email <a href="mailto:support@rexio.pro">support@rexio.pro</a>{" "}
          and we will get back to you. RexiO Niuna is open source under AGPL-3.0 — browse or
          contribute to the code at <a href={GITHUB_REPO_URL}>github.com/Seizmann/niuna</a>.
        </p>
      </section>
    </DocPage>
  );
}
