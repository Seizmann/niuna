import type { Metadata } from "next";

import { DocPage } from "@/components/doc-page";
import { JsonLd } from "@/components/json-ld";
import { legalJsonLd, pageMetadata } from "@/lib/seo";
import { OPERATOR, SITE, SUPPORT_EMAIL } from "@/lib/site";

export const metadata: Metadata = pageMetadata({
  title: "Privacy Policy",
  description:
    "What RexiO Niuna collects, what it never stores (your code), how diffs are processed transiently, which subprocessors are involved, and how to request deletion.",
  path: "/privacy",
});

export default function PrivacyPage() {
  return (
    <DocPage
      eyebrow="Legal"
      title="Privacy Policy"
      intro={`How ${SITE.name} handles your data. The short version: your code is processed in memory to write a review and never stored.`}
      updated="December 25, 2026"
    >
      <JsonLd data={legalJsonLd("Privacy Policy", "/privacy")} />
      <section id="who-we-are" aria-labelledby="who-we-are-h">
        <h2 id="who-we-are-h">1. Who we are</h2>
        <p>
          {SITE.name} (&ldquo;Niuna&rdquo;, &ldquo;we&rdquo;) is an autonomous GitHub code-review
          agent operated by {OPERATOR}. It reviews pull requests and posts review comments on
          GitHub. It only comments by default: it commits fixes, approves, or merges a pull
          request only where the repository owner enables the corresponding autonomy toggle in
          the dashboard (all default off), and it never requests changes.
        </p>
        <p>
          For privacy questions or data requests, contact <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>.
        </p>
      </section>

      <section id="what-we-collect" aria-labelledby="what-we-collect-h">
        <h2 id="what-we-collect-h">2. What we collect</h2>
        <ul>
          <li>
            <strong>GitHub account and installation metadata.</strong> Your GitHub login, display
            name, and avatar URL, the email address when GitHub supplies it, your account type
            (personal or organization), the installations of the Niuna GitHub App, and the
            repositories it is enabled on.
          </li>
          <li>
            <strong>Usage events.</strong> That a review or command ran, when, in which
            repository and pull request, and the resulting count against your plan&rsquo;s
            monthly limit.
          </li>
          <li>
            <strong>Review metadata.</strong> For each review we keep which pull request and
            head commit it covered, its status, and its finding counts by severity (never the
            finding text), so re-reviews can be incremental, the dashboard can show history, and
            the opt-in autonomy toggles can check whether a review was clean. Autonomy actions
            (fix commits, approvals, merges) are recorded in an audit log as metadata only.
          </li>
          <li>
            <strong>Settings.</strong> Per-repository preferences you choose in the dashboard:
            reviews on or off, comment language (English or Bangla), ignored paths, custom
            instructions, and the autonomy toggles (auto-fix, auto-approve, auto-merge).
          </li>
          <li>
            <strong>Billing metadata.</strong> If you subscribe to the Pro plan, our payment
            processor Polar keeps your customer and subscription record; we store the
            subscription status needed to apply your plan.
          </li>
        </ul>
      </section>

      <section id="what-we-never-store" aria-labelledby="what-we-never-store-h">
        <h2 id="what-we-never-store-h">3. What we never store</h2>
        <ul>
          <li>
            <strong>Your source code and diffs.</strong> Repository contents and pull-request
            diffs are fetched to generate a review and are not persisted anywhere by us.
          </li>
          <li>
            <strong>Review comment bodies.</strong> Once a review is posted to GitHub, the text
            of its findings lives in your repository, not in our database.
          </li>
          <li>
            <strong>Your comment text.</strong> Commands such as <code>@rexio-niuna review</code>{" "}
            are read when the webhook arrives and are not stored afterwards.
          </li>
          <li>
            <strong>Secrets found in a diff.</strong> If Niuna detects what looks like a
            credential, it reports its presence without quoting the value.
          </li>
        </ul>
      </section>

      <section id="diff-processing" aria-labelledby="diff-processing-h">
        <h2 id="diff-processing-h">4. How diffs are processed</h2>
        <p>
          To write a review, Niuna fetches the pull request diff through the GitHub API using a
          short-lived installation token, keeps it in memory together with your repository&rsquo;s
          rules files, and sends it to an external large-language-model provider that generates
          the review text. The diff and the generated review are discarded once the review is
          posted. The provider processes diffs only to produce your review; it does not use them
          for its own model training under our commercial terms.
        </p>
        <p>
          Fork pull requests are reviewed the same way. Niuna only reads diffs and never executes
          repository code — its own or yours.
        </p>
      </section>

      <section id="subprocessors" aria-labelledby="subprocessors-h">
        <h2 id="subprocessors-h">5. Service providers (subprocessors)</h2>
        <table>
          <thead>
            <tr>
              <th scope="col">Provider</th>
              <th scope="col">Role</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>GitHub</td>
              <td>
                Source of pull requests, diffs, and permissions; destination of review comments
                and, where the owner enables them, fix commits, approvals, and merges.
              </td>
            </tr>
            <tr>
              <td>LLM provider</td>
              <td>
                Processes diffs transiently to generate review text. We do not name specific
                models publicly; the provider may change as we improve review quality.
              </td>
            </tr>
            <tr>
              <td>Supabase</td>
              <td>Hosts the Postgres database that stores only the metadata listed above.</td>
            </tr>
            <tr>
              <td>Vercel</td>
              <td>Hosts this website and the dashboard.</td>
            </tr>
            <tr>
              <td>Polar</td>
              <td>
                Merchant of record for payments: checkout, subscriptions, invoices, tax
                handling, and refunds.
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <section id="cookies" aria-labelledby="cookies-h">
        <h2 id="cookies-h">6. Cookies and sessions</h2>
        <p>
          We use a single essential cookie: an opaque session cookie set when you sign in with
          GitHub, so the dashboard can recognize you. It is <code>httpOnly</code>,{" "}
          <code>Secure</code>, and expires after 30 days or when you sign out. We use no
          advertising or analytics tracking cookies.
        </p>
      </section>

      <section id="retention" aria-labelledby="retention-h">
        <h2 id="retention-h">7. Retention and deletion</h2>
        <ul>
          <li>
            <strong>Uninstalling the app.</strong> When you remove the Niuna GitHub App, your
            installation&rsquo;s data is deleted after a short grace period; anonymous usage
            aggregates may be retained.
          </li>
          <li>
            <strong>Deletion requests.</strong> Email{" "}
            <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a> from the account associated
            with your installation and we will delete your remaining personal data and confirm
            it.
          </li>
          <li>
            <strong>Billing records.</strong> Invoices and payment records are kept by Polar as
            required by tax and accounting law, independent of Niuna account deletion.
          </li>
        </ul>
      </section>

      <section id="rights" aria-labelledby="rights-h">
        <h2 id="rights-h">8. Your rights</h2>
        <p>
          Depending on where you live, you may have the right to access, correct, export, or
          delete your personal data, and to object to or restrict its processing. Because we
          keep only the metadata listed in section 2, a deletion request removes everything we
          hold about you. To exercise any right, email{" "}
          <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>; we respond within 30 days.
        </p>
      </section>

      <section id="changes" aria-labelledby="changes-h">
        <h2 id="changes-h">9. Changes to this policy</h2>
        <p>
          If this policy changes materially, we update the date above and, for significant
          changes, announce them on the website before they take effect.
        </p>
      </section>

      <section id="contact" aria-labelledby="contact-h">
        <h2 id="contact-h">10. Contact</h2>
        <p>
          {OPERATOR} — <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>
        </p>
      </section>
    </DocPage>
  );
}
