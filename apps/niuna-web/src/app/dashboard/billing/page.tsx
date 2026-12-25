import type { Metadata } from "next";

import { dashboardData } from "@/lib/mock-data";

export const metadata: Metadata = { title: "Billing" };

export default function BillingPage() {
  const { usage, invoices } = dashboardData;
  return (
    <>
      <p className="limit-note" style={{ marginTop: 0 }} role="note">
        <b>Demo data</b>
        Billing is not connected yet. The plan, payment method, and invoices below are sample
        content for design preview — no charges have been made.
      </p>
      <div className="two-col">
        <section className="panel" aria-labelledby="current-plan">
          <p className="panel-sub" id="current-plan">Current plan</p>
          <div className="current-plan">
            <b>Free</b>
            <span className="status">ACTIVE</span>
          </div>
          <p className="muted">2 repositories · 50 reviews / month</p>
          <div className="usage-line">
            <span>Usage this cycle</span>
            <span className="mono">{usage.used} / {usage.limit}</span>
          </div>
          <div className="progress" role="img" aria-label={`${usage.used} of ${usage.limit} reviews used`}>
            <i style={{ width: `${(usage.used / usage.limit) * 100}%` }} />
          </div>
          <p className="muted mono" style={{ fontSize: 12.5 }}>
            Cycle resets {usage.resets} · counted from install date
          </p>
          <p className="muted" style={{ marginTop: 22 }}>
            No payment method on file. Upgrade anytime; cancel anytime.
          </p>
        </section>

        <section className="go-pro" aria-labelledby="pro-plan">
          <span className="popular">Most popular</span>
          <h2 id="pro-plan">Pro</h2>
          <p className="price">$9 <small>/ month per installation</small></p>
          <ul>
            {["500 reviews / month", "Unlimited repositories", "Stronger review model"].map((f) => (
              <li key={f}><span aria-hidden="true">+</span>{f}</li>
            ))}
          </ul>
          {/* TODO(step-7b): Polar checkout session from the backend. */}
          <button type="button" className="btn btn-primary">
            Upgrade to Pro — secure checkout by Polar
          </button>
        </section>
      </div>

      <div className="two-col">
        <section className="panel" aria-labelledby="manage">
          <h2 id="manage">Manage subscription</h2>
          <p className="panel-sub">Once on Pro, manage everything here</p>
          {[
            ["Payment method", "Card ending in 4242 · via Polar"],
            ["Next billing date", "24 Jan 2027 · $9.00"],
            ["Cancel subscription", "Keeps Pro until cycle end"],
          ].map(([title, detail]) => (
            <button key={title} type="button" className="list-row">
              <span>
                <b>{title}</b>
                <small>{detail}</small>
              </span>
              <span className="chev" aria-hidden="true">›</span>
            </button>
          ))}
        </section>

        <section className="panel" aria-labelledby="invoices">
          <h2 id="invoices">Invoices</h2>
          <p className="panel-sub">Issued by Polar as merchant of record</p>
          {invoices.map((invoice) => (
            <div className="list-row" key={invoice.id}>
              <span>
                <b className="mono">{invoice.id}</b>
                <small>{invoice.date}</small>
              </span>
              <span className="invoice-amount">
                {invoice.amount} <span className="status">PAID</span>
              </span>
            </div>
          ))}
        </section>
      </div>

      <p className="billing-note">
        Prices in USD. VAT / sales tax calculated at checkout by Polar. Refunds follow the policy
        on niuna.rexio.pro/refunds.
      </p>
    </>
  );
}
