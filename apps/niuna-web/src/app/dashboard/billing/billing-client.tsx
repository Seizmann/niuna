"use client";

import {
  ErrorPanel,
  LoadingPanel,
  NoInstallationPanel,
  SignInPrompt,
  useApiData,
  useDashboard,
} from "@/components/dashboard-provider";
import { useEffect, useState } from "react";

import {
  createPolarCheckout,
  createPolarPortal,
  fetchBilling,
  formatDate,
  planLabel,
} from "@/lib/api";

export function BillingClient() {
  const { selected } = useDashboard();
  const { data, loading, error, reload } = useApiData(
    fetchBilling,
    selected?.id ?? null,
  );
  const [busy, setBusy] = useState<"checkout" | "portal" | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  // Polar redirects back with ?checkout=success; the plan itself
  // flips via webhook, which can lag the redirect by a few seconds.
  const [checkoutSuccess] = useState(
    () =>
      typeof window !== "undefined" &&
      new URLSearchParams(window.location.search).get("checkout") === "success",
  );
  useEffect(() => {
    if (checkoutSuccess) reload();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (loading && !data) {
    return <LoadingPanel label="Loading billing…" />;
  }
  if (error?.isUnauthorized) {
    return <SignInPrompt returnTo="/dashboard/billing" />;
  }
  if (error) {
    return <ErrorPanel error={error} onRetry={reload} />;
  }
  if (!data?.installation || !data.usage || !data.plan) {
    return <NoInstallationPanel />;
  }
  const { plan, usage, subscription } = data;
  const checkoutAvailable = data.polar_checkout_available;
  const portalAvailable = data.polar_portal_available;
  async function go(kind: "checkout" | "portal") {
    setBusy(kind);
    setActionError(null);
    try {
      const url =
        kind === "checkout"
          ? (await createPolarCheckout(selected?.id ?? null)).checkout_url
          : (await createPolarPortal(selected?.id ?? null)).portal_url;
      window.location.assign(url);
    } catch (err) {
      setBusy(null);
      setActionError(
        err instanceof Error ? err.message : "Billing request failed. Try again.",
      );
    }
  }

  return (
    <>
      {checkoutSuccess ? (
        <p className="limit-note" style={{ marginTop: 0 }} role="status">
          <b>Checkout complete — welcome to Pro</b>
          {plan === "paid"
            ? "Pro is active on this installation."
            : "Payment received; Pro activates within a few seconds. Refresh if it has not appeared yet."}
        </p>
      ) : !checkoutAvailable ? (
        <p className="limit-note" style={{ marginTop: 0 }} role="note">
          <b>Polar checkout is not connected yet</b>
          Your plan and usage below are live. Upgrading opens once Polar
          checkout is configured — no charges have been made.
        </p>
      ) : null}
      {actionError ? (
        <p className="limit-note" role="alert">
          <b>Billing action failed</b>
          {actionError}
        </p>
      ) : null}
      <div className="two-col">
        <section className="panel" aria-labelledby="current-plan">
          <p className="panel-sub" id="current-plan">Current plan</p>
          <div className="current-plan">
            <b>{planLabel(plan)}</b>
            <span className="status">
              {subscription ? subscription.status : "Active"}
            </span>
          </div>
          <p className="muted">
            {plan === "paid"
              ? "Unlimited repositories · 500 reviews / month"
              : "2 repositories · 50 reviews / month"}
          </p>
          <div className="usage-line">
            <span>Usage this cycle</span>
            <span className="mono">{usage.used} / {usage.limit}</span>
          </div>
          <div
            className="progress"
            role="img"
            aria-label={`${usage.used} of ${usage.limit} reviews used`}
          >
            <i style={{ width: `${Math.min(100, (usage.used / usage.limit) * 100)}%` }} />
          </div>
          <p className="muted mono" style={{ fontSize: 12.5 }}>
            Cycle resets {formatDate(usage.resets_at)} · counted from{" "}
            {plan === "paid" ? "billing date" : "install date"}
          </p>
          <p className="muted" style={{ marginTop: 22 }}>
            {subscription
              ? `Subscription via ${subscription.provider}${
                  subscription.current_period_end
                    ? ` · current period ends ${formatDate(subscription.current_period_end)}`
                    : ""
                }${subscription.cancel_at_period_end ? " · cancels at period end" : ""}.`
              : "No payment method on file. Upgrade anytime; cancel anytime."}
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
          <button
            type="button"
            className="btn btn-primary"
            disabled={!checkoutAvailable || plan === "paid" || busy !== null}
            onClick={() => go("checkout")}
          >
            {plan === "paid"
              ? "Pro is active on this installation"
              : busy === "checkout"
                ? "Opening Polar checkout…"
                : checkoutAvailable
                  ? "Upgrade to Pro — secure checkout by Polar"
                  : "Upgrade to Pro — checkout launching soon"}
          </button>
        </section>
      </div>

      <div className="two-col">
        <section className="panel" aria-labelledby="manage">
          <h2 id="manage">Manage subscription</h2>
          <p className="panel-sub">Once on Pro, manage everything here</p>
          {[
            [
              "Payment method",
              subscription
                ? "Managed by Polar in the customer portal"
                : "No payment method on file",
            ],
            [
              "Next billing date",
              subscription?.current_period_end
                ? `${formatDate(subscription.current_period_end)} · $9.00`
                : "Available after upgrading to Pro",
            ],
            ["Cancel subscription", "Keeps Pro until cycle end"],
          ].map(([title, detail]) => (
            <button
              key={title}
              type="button"
              className="list-row"
              disabled={!portalAvailable || busy !== null}
              onClick={() => go("portal")}
            >
              <span>
                <b>{title}</b>
                <small>{busy === "portal" ? "Opening Polar portal…" : detail}</small>
              </span>
              <span className="chev" aria-hidden="true">›</span>
            </button>
          ))}
        </section>

        <section className="panel" aria-labelledby="invoices">
          <h2 id="invoices">Invoices</h2>
          <p className="panel-sub">Issued by Polar as merchant of record</p>
          <p className="muted">
            {subscription
              ? "Invoices and receipts are available in the Polar customer portal (Manage subscription above)."
              : "No invoices yet. They will be available in the Polar customer portal after your first Pro payment."}
          </p>
        </section>
      </div>

      <p className="billing-note">
        Prices in USD. VAT / sales tax calculated at checkout by Polar. Refunds follow the policy
        at niuna.rexio.pro/refund.
      </p>
    </>
  );
}
