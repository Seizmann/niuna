import type { Metadata } from "next";

import { DocPage } from "@/components/doc-page";
import { GITHUB_APP_URL, SITE } from "@/lib/site";

export const metadata: Metadata = {
  title: "Docs",
  description:
    "Install RexiO Niuna on your repositories, run @rexio-niuna commands, tune review settings per repository, and understand plans and limits.",
};

const faqs: Array<{ q: string; a: string }> = [
  {
    q: "Does Niuna approve or block my pull requests?",
    a: "No. Niuna only posts comments. It never approves, requests changes, or pushes code, so it cannot block or merge anything on its own.",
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
    q: "What happens when I hit the monthly review limit?",
    a: "Automatic reviews pause until the next cycle, and commands reply that the limit is reached. Upgrading to Pro raises the limit; usage resets at the start of each billing cycle.",
  },
  {
    q: "Can I use Niuna on a private repository?",
    a: "Yes. Niuna works on private and public repositories alike. The GitHub App only requests the permissions it needs to read pull requests and post comments.",
  },
  {
    q: "How do I stop reviews on one repository but keep the installation?",
    a: "Turn the repository off in Dashboard → Repositories. Reviews and commands stop for that repository immediately; other repositories are unaffected.",
  },
];

export default function DocsPage() {
  return (
    <DocPage
      eyebrow="Documentation"
      title="Docs"
      intro="Everything you need to install RexiO Niuna, run its commands, and tune how it reviews your pull requests."
    >
      <section id="getting-started" aria-labelledby="getting-started-h">
        <h2 id="getting-started-h">Getting started</h2>
        <ol>
          <li>
            <p>
              <a href={GITHUB_APP_URL}>Install the RexiO Niuna GitHub App</a> on your account or
              organization and pick the repositories it should review.
            </p>
          </li>
          <li>
            <p>
              Sign in to the <a href="/dashboard">dashboard</a> with GitHub to see your
              installations, usage, and per-repository settings.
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
            <strong>Comments only.</strong> Niuna never approves, requests changes, or pushes
            code.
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
        </dl>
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
          Your billing cycle starts on the day you install or upgrade and repeats monthly. Plan,
          usage, and billing state live in <a href="/dashboard/billing">Dashboard → Billing</a>;
          paid checkout is added with billing (roadmap 7b) and is not available yet.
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
          {faqs.map(({ q, a }) => (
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
          and we will get back to you.
        </p>
      </section>
    </DocPage>
  );
}
