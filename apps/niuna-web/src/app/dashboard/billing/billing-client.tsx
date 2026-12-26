"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import {
  ErrorPanel,
  NoInstallationPanel,
  SignInPrompt,
  useApiData,
  useDashboard,
} from "@/components/dashboard-provider";
import {
  SkeletonCards,
  StatusPill,
  UsageMeter,
  useToast,
} from "@/components/dashboard-ui";
import {
  AlertIcon,
  CardIcon,
  CheckIcon,
  ChevronRightIcon,
} from "@/components/icons";
import { GrantBanner, ReferralCard } from "@/components/referral-card";
import { TrialCard } from "@/components/trial-card";
import {
  createPolarCheckout,
  createPolarPortal,
  fetchBilling,
  fetchReferral,
  formatDate,
  planLabel,
} from "@/lib/api";
import { activeGrant } from "@/lib/referral";

const PRO_FEATURES = [
  "500 reviews / month",
  "Unlimited repositories",
  "Stronger review model",
  "Opt-in auto-approve + auto-merge",
  "English + Bangla reviews",
  "Cancel anytime",
];

export function BillingClient() {
  const { selected } = useDashboard();
  const toast = useToast();
  const { data, loading, error, reload } = useApiData(
    fetchBilling,
    selected?.id ?? null,
  );
  const referral = useApiData(fetchReferral, selected?.id ?? null);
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
    return <SkeletonCards label="Loading billing" />;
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
  // A running star trial makes the effective plan Pro while the
  // stored plan stays Free; older backends omit both fields.
  const effectivePlan = data.effective_plan ?? plan;
  const trialActive = plan !== "paid" && data.trial?.active === true;
  const grant = activeGrant(data.grant, data.installation);
  const grantActive = plan !== "paid" && grant !== null;
  const currentPlanLabel = grantActive
    ? "Pro gift"
    : trialActive
      ? "Pro trial"
      : planLabel(effectivePlan);
  const checkoutAvailable = data.polar_checkout_available;
  const portalAvailable = data.polar_portal_available;
  const usagePercent =
    usage.limit > 0 ? Math.min(100, Math.round((usage.used / usage.limit) * 100)) : 0;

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
      const message =
        err instanceof Error ? err.message : "Billing request failed. Try again.";
      setActionError(message);
      toast(message, "danger");
    }
  }

  return (
    <>
      {checkoutSuccess ? (
        <p className="notice notice-ok" role="status">
          <CheckIcon size={16} />
          <span>
            <b>Checkout complete — welcome to Pro.</b>{" "}
            {plan === "paid"
              ? "Pro is active on this installation."
              : "Payment received; Pro activates within a few seconds. Refresh if it has not appeared yet."}
          </span>
        </p>
      ) : !checkoutAvailable && plan !== "paid" ? (
        <p className="notice notice-warn" role="note">
          <AlertIcon size={16} />
          <span>
            <b>Polar checkout is not connected yet.</b> Your plan and usage
            below are live. Upgrading opens once Polar checkout is configured
            — no charges have been made.
          </span>
        </p>
      ) : null}
      {actionError ? (
        <p className="notice notice-danger" role="alert">
          <AlertIcon size={16} />
          <span>
            <b>Billing action failed.</b> {actionError}
          </span>
        </p>
      ) : null}

      <GrantBanner grant={grant} />

      <TrialCard
        plan={plan}
        trial={data.trial}
        installationId={selected?.id ?? null}
        checkoutAvailable={checkoutAvailable}
        checkoutBusy={busy === "checkout"}
        onUpgrade={() => void go("checkout")}
        onClaimed={(claimed) => {
          if (claimed) toast("7-day Pro trial active. Enjoy Pro!", "ok");
          reload();
        }}
      />

      <ReferralCard
        data={referral.data}
        loading={referral.loading}
        error={referral.error}
        onRetry={referral.reload}
      />

      <div className="two-col">
        <section className="panel" aria-labelledby="current-plan">
          <div className="card-head">
            <div>
              <h2 id="current-plan">Current plan</h2>
              <p className="panel-sub">
                {data.installation.account_login} ·{" "}
                {data.installation.account_type === "organization"
                  ? "Organization"
                  : "Personal"}{" "}
                installation
              </p>
            </div>
            <span className={`dash-chip ${effectivePlan === "paid" ? "dash-chip-pro" : "dash-chip-free"}`}>
              {currentPlanLabel}
            </span>
          </div>
          <div className="current-plan">
            <b>{currentPlanLabel}</b>
            <StatusPill tone={subscription?.status === "past_due" ? "danger" : "ok"}>
              {subscription ? subscription.status.replaceAll("_", " ") : "Active"}
            </StatusPill>
          </div>
          <p className="muted">
            {effectivePlan === "paid"
              ? "Unlimited repositories · 500 reviews / month"
              : "2 repositories · 50 reviews / month"}
          </p>
          <UsageMeter
            used={usage.used}
            limit={usage.limit}
            label={`${usage.used} of ${usage.limit} reviews used`}
          />
          <p className="muted" style={{ fontSize: 13 }}>
            {usage.used} of {usage.limit} reviews used ({usagePercent}%) ·
            cycle resets {formatDate(usage.resets_at)}
            {trialActive
              ? "."
              : `, counted from the ${plan === "paid" ? "billing date" : "install date"}.`}
          </p>
          <dl className="detail-list">
            <div>
              <dt>Cycle</dt>
              <dd>
                {formatDate(usage.cycle_start)} – {formatDate(usage.cycle_end)}
              </dd>
            </div>
            <div>
              <dt>Subscription</dt>
              <dd>
                {subscription
                  ? `Via ${subscription.provider}`
                  : "No payment method on file"}
              </dd>
            </div>
            {subscription?.current_period_end ? (
              <div>
                <dt>Current period ends</dt>
                <dd>
                  {formatDate(subscription.current_period_end)}
                  {subscription.cancel_at_period_end
                    ? " · cancels at period end"
                    : ""}
                </dd>
              </div>
            ) : null}
          </dl>
        </section>

        <section className="go-pro" aria-labelledby="pro-plan">
          <span className="popular">
            {plan === "paid"
              ? "Pro active"
              : grantActive
                ? "Gift active"
                : trialActive
                  ? "Trial active"
                  : "Most popular"}
          </span>
          <h2 id="pro-plan">Pro</h2>
          <p className="price">
            $9 <small>/ month per installation</small>
          </p>
          <ul>
            {PRO_FEATURES.map((feature) => (
              <li key={feature}>
                <span aria-hidden="true"><CheckIcon size={14} /></span>
                {feature}
              </li>
            ))}
          </ul>
          <button
            type="button"
            className="btn btn-primary"
            disabled={!checkoutAvailable || plan === "paid" || busy !== null}
            title={
              plan === "paid"
                ? "Pro is already active on this installation"
                : !checkoutAvailable
                  ? "Polar checkout is not connected yet"
                  : undefined
            }
            onClick={() => void go("checkout")}
          >
            {plan === "paid"
              ? "Pro is active on this installation"
              : busy === "checkout"
                ? "Opening Polar checkout…"
                : checkoutAvailable
                  ? "Upgrade to Pro — secure checkout by Polar"
                  : "Upgrade to Pro — checkout launching soon"}
          </button>
          <small>Secure checkout by Polar · VAT included · cancel anytime</small>
        </section>
      </div>

      <div className="two-col">
        <section className="panel" aria-labelledby="manage">
          <h2 id="manage">Manage subscription</h2>
          <p className="panel-sub">
            {portalAvailable
              ? "Payment, invoices and cancellation live in the Polar portal"
              : "Available once a Pro subscription exists"}
          </p>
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
            ["Cancel subscription", "Keeps Pro until the cycle ends"],
          ].map(([title, detail]) => (
            <button
              key={title}
              type="button"
              className="list-row"
              disabled={!portalAvailable || busy !== null}
              title={
                !portalAvailable
                  ? "The Polar customer portal opens after your first Pro payment"
                  : undefined
              }
              onClick={() => void go("portal")}
            >
              <span>
                <b>{title}</b>
                <small>{busy === "portal" ? "Opening Polar portal…" : detail}</small>
              </span>
              <span className="chev" aria-hidden="true">
                <ChevronRightIcon size={16} />
              </span>
            </button>
          ))}
        </section>

        <section className="panel" aria-labelledby="invoices">
          <h2 id="invoices">Invoices</h2>
          <p className="panel-sub">Issued by Polar as merchant of record</p>
          <div className="empty-state" style={{ padding: "26px 12px" }}>
            <span className="empty-mark">
              <CardIcon size={24} />
            </span>
            <h3>{subscription ? "Invoices in the Polar portal" : "No invoices yet"}</h3>
            <p>
              {subscription
                ? "Invoices and receipts are available in the Polar customer portal (Manage subscription)."
                : "They will be available in the Polar customer portal after your first Pro payment."}
            </p>
            {subscription && portalAvailable ? (
              <button
                type="button"
                className="btn btn-outline btn-small"
                disabled={busy !== null}
                onClick={() => void go("portal")}
              >
                {busy === "portal" ? "Opening Polar portal…" : "Open Polar portal"}
              </button>
            ) : null}
          </div>
        </section>
      </div>

      <p className="billing-note">
        Prices in USD. VAT / sales tax is calculated at checkout by Polar.
        Refunds follow the policy at <Link href="/refund">niuna.rexio.pro/refund</Link>.
      </p>
    </>
  );
}
