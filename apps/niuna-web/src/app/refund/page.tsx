import type { Metadata } from "next";

import { DocPage } from "@/components/doc-page";
import { JsonLd } from "@/components/json-ld";
import { legalJsonLd, pageMetadata } from "@/lib/seo";
import { OPERATOR, SITE, SUPPORT_EMAIL } from "@/lib/site";

export const metadata: Metadata = pageMetadata({
  title: "Refund Policy",
  description:
    "How to cancel your RexiO Niuna Pro subscription and when refunds are available. Refunds are processed by Polar, our merchant of record.",
  path: "/refund",
});

export default function RefundPage() {
  return (
    <DocPage
      eyebrow="Legal"
      title="Refund Policy"
      intro="Cancelling, refunds, and billing questions for RexiO Niuna Pro."
      updated="December 25, 2026"
    >
      <JsonLd data={legalJsonLd("Refund Policy", "/refund")} />
      <section id="cancellation" aria-labelledby="cancellation-h">
        <h2 id="cancellation-h">1. Cancelling your subscription</h2>
        <p>
          Cancel
          by emailing <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>. Cancelling stops
          future renewals; you keep Pro features until the end of the period you already paid
          for. Afterwards your installation falls back to the Free plan automatically — nothing
          is deleted by cancelling, and you can subscribe again whenever you like.
        </p>
      </section>

      <section id="refund-window" aria-labelledby="refund-window-h">
        <h2 id="refund-window-h">2. Refund window</h2>
        <p>
          If Pro isn&rsquo;t working for you, tell us within <strong>14 days of a charge</strong>{" "}
          and we will refund that charge in full — no interrogation, once per customer. Renewal
          charges after the first 14 days are refunded at our discretion when you forgot to
          cancel and haven&rsquo;t meaningfully used the plan in that cycle.
        </p>
        <p>
          Reviews you already consumed don&rsquo;t reduce a refund; the service is the same
          whether or not a particular month was busy.
        </p>
      </section>

      <section id="how-to-request" aria-labelledby="how-to-request-h">
        <h2 id="how-to-request-h">3. How to request a refund</h2>
        <ol>
          <li>
            <p>
              Email <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a> with the email or
              receipt from your Polar checkout and the date of the charge.
            </p>
          </li>
          <li>
            <p>
              We confirm eligibility, usually within 2 business days, and Polar — our merchant of
              record — processes the refund to your original payment method.
            </p>
          </li>
          <li>
            <p>
              Refunds typically arrive within 5–10 business days depending on your bank or card
              issuer.
            </p>
          </li>
        </ol>
      </section>

      <section id="polar" aria-labelledby="polar-h">
        <h2 id="polar-h">4. Who processes payments and refunds</h2>
        <p>
          Payments, invoices, taxes, and refunds for Niuna Pro are handled by{" "}
          <strong>Polar</strong>, which sells the subscription as merchant of record. Charges on
          your statement relate to your Polar checkout; we never see or store your card details.
          Disputes filed with your bank before contacting us may delay resolution, so please
          reach out first.
        </p>
      </section>

      <section id="contact" aria-labelledby="contact-h">
        <h2 id="contact-h">5. Contact</h2>
        <p>
          Billing and refund questions: {OPERATOR} —{" "}
          <a href={`mailto:${SUPPORT_EMAIL}`}>{SUPPORT_EMAIL}</a>
        </p>
      </section>
    </DocPage>
  );
}
