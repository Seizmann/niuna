import type { Metadata } from "next";

import { DocPage } from "@/components/doc-page";
import { JsonLd } from "@/components/json-ld";
import { legalJsonLd, pageMetadata } from "@/lib/seo";
import { OPERATOR, SITE, SUPPORT_EMAIL } from "@/lib/site";

export const metadata: Metadata = pageMetadata({
  title: "Terms of Service",
  description:
    "The terms that govern your use of RexiO Niuna: service description, plans and billing through Polar, acceptable use, availability, liability, and termination.",
  path: "/terms",
});

export default function TermsPage() {
  return (
    <DocPage
      eyebrow="Legal"
      title="Terms of Service"
      intro={`These terms govern your use of ${SITE.name}. By installing the GitHub App or using this website, you agree to them.`}
      updated="December 25, 2026"
    >
      <JsonLd data={legalJsonLd("Terms of Service", "/terms")} />
      <section id="service" aria-labelledby="service-h">
        <h2 id="service-h">1. The service</h2>
        <p>
          {SITE.name} (&ldquo;Niuna&rdquo;) is an automated code-review service for GitHub pull
          requests, operated by {OPERATOR} (&ldquo;we&rdquo;).
        </p>
        <p>
          The service reviews pull requests, posts summary and inline comments, and answers
          comment commands. Niuna only comments by default and never requests changes. Per
          repository, you may opt in to autonomy toggles (all default off): auto-fix commits
          fixes directly to a pull request branch, auto-approve approves pull requests whose
          latest review has no Critical or Warning findings, and auto-merge merges pull requests
          that also pass all CI checks and are approved. Branch protection is never bypassed.
          Enabling a toggle is your instruction to Niuna to take that action when its conditions
          are met; you are responsible for the repositories and conditions you enable it on, and
          for reviewing bot commits, approvals, and merges like any other change. Review feedback
          and automated fixes can contain mistakes.
        </p>
      </section>

      <section id="accounts" aria-labelledby="accounts-h">
        <h2 id="accounts-h">2. Accounts and installations</h2>
        <p>
          You use Niuna by installing the RexiO Niuna GitHub App on a personal account or
          organization and signing in to this website with GitHub. You are responsible for the
          repositories you enable, for who in your organization can trigger commands, and for
          keeping your GitHub account secure. Access to Niuna ends when the app is uninstalled or
          your GitHub access to a repository ends.
        </p>
      </section>

      <section id="plans" aria-labelledby="plans-h">
        <h2 id="plans-h">3. Plans, billing, and taxes</h2>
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
        <ul>
          <li>
            Billing is per installation (personal account or organization), not per seat or per
            repository.
          </li>
          <li>
            Paid subscriptions are sold through <strong>Polar</strong>, which acts as merchant of
            record and handles checkout, payment collection, invoices, and applicable taxes.
          </li>
          <li>
            Subscriptions renew monthly from your billing date until cancelled. Cancelling keeps
            Pro until the end of the paid period; afterwards the installation falls back to Free
            limits.
          </li>
          <li>
            Refunds are handled per our <a href="/refund">Refund Policy</a> and processed by
            Polar.
          </li>
        </ul>
      </section>

      <section id="acceptable-use" aria-labelledby="acceptable-use-h">
        <h2 id="acceptable-use-h">4. Acceptable use</h2>
        <ul>
          <li>Don&rsquo;t use Niuna to review content you have no right to access.</li>
          <li>
            Don&rsquo;t attempt to bypass plan limits, abuse the service to attack our
            infrastructure, resell access, or use Niuna to build a competing review product by
            extracting its outputs at scale.
          </li>
          <li>
            Don&rsquo;t use Niuna where it would violate law, GitHub&rsquo;s terms, or the rights
            of others. We may suspend or terminate installations that violate these rules.
          </li>
        </ul>
      </section>

      <section id="availability" aria-labelledby="availability-h">
        <h2 id="availability-h">5. Availability and changes</h2>
        <p>
          Niuna is offered <strong>as is</strong> and is currently in beta. We work to keep it
          available and accurate, but we may change, pause, or discontinue parts of the service,
          adjust plan limits before you renew, or interrupt availability for maintenance, and we
          cannot guarantee uninterrupted or error-free operation. Feature changes are announced on
          this website or in the open-source repository.
        </p>
      </section>

      <section id="liability" aria-labelledby="liability-h">
        <h2 id="liability-h">6. Disclaimers and limitation of liability</h2>
        <p>
          Reviews are generated automatically and may be wrong or incomplete; they are not a
          guarantee of code correctness, security, or license compliance. To the maximum extent
          permitted by law, the service is provided without warranties of any kind, and{" "}
          {OPERATOR}&rsquo;s total liability arising from the service is limited to the amount you
          paid us in the 12 months before the claim. We are not liable for indirect or
          consequential damages, including lost profits or data. Nothing in these terms limits
          liability that cannot be limited by law.
        </p>
      </section>

      <section id="termination" aria-labelledby="termination-h">
        <h2 id="termination-h">7. Termination</h2>
        <p>
          You can stop using Niuna at any time by uninstalling the GitHub App; cancelling a paid
          subscription is described in the <a href="/refund">Refund Policy</a>. We may suspend or
          terminate your access for material breach of these terms or abuse of the service, with
          notice when practicable. On termination, the data-deletion commitments in our{" "}
          <a href="/privacy">Privacy Policy</a> apply.
        </p>
      </section>

      <section id="contact" aria-labelledby="contact-h">
        <h2 id="contact-h">8. Contact</h2>
        <p>
          Questions about these terms: {OPERATOR} —{" "}
          <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>
        </p>
      </section>
    </DocPage>
  );
}
