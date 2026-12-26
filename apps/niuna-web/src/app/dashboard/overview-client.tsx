"use client";

import Link from "next/link";

import {
  LoadingPanel,
  NoInstallationPanel,
  useDashboard,
} from "@/components/dashboard-provider";
import { EmptyState, StatusPill, UsageMeter } from "@/components/dashboard-ui";
import {
  BookIcon,
  BoltIcon,
  CheckIcon,
  ExternalIcon,
  FolderIcon,
  GithubIcon,
  LayersIcon,
} from "@/components/icons";
import { GrantBanner } from "@/components/referral-card";
import { formatDate, formatRelativeTime, planLabel } from "@/lib/api";
import { activeGrant } from "@/lib/referral";
import { GITHUB_APP_URL } from "@/lib/site";

const PRO_FEATURES = [
  "500 reviews / month",
  "Unlimited repositories",
  "Stronger review model",
  "English + Bangla reviews",
  "Cancel anytime",
];

export function OverviewClient() {
  const { overview, loading } = useDashboard();
  if (loading && !overview) {
    return <LoadingPanel />;
  }
  if (!overview || !overview.installation || !overview.usage) {
    return <NoInstallationPanel />;
  }
  const { usage, repositories, recent_reviews: recentReviews, plan } = overview;
  const grant = activeGrant(overview.grant, overview.installation);
  const grantActive = plan !== "paid" && grant !== null;
  const effectivePlan = overview.effective_plan ?? plan;
  const repoLimit = repositories.limit;
  const remaining = Math.max(0, usage.limit - usage.used);
  const usagePercent =
    usage.limit > 0 ? Math.min(100, Math.round((usage.used / usage.limit) * 100)) : 0;

  return (
    <>
      <GrantBanner grant={grant} />
      <div className="stat-grid">
        <div className="stat-card">
          <span className="kpi-label">Reviews this cycle</span>
          <b className="kpi-value">
            {usage.used}
            <small> / {usage.limit}</small>
          </b>
          <p className="kpi-sub">
            {usagePercent}% used · resets {formatDate(usage.resets_at)}
          </p>
          <UsageMeter
            used={usage.used}
            limit={usage.limit}
            label={`${usage.used} of ${usage.limit} reviews used`}
          />
        </div>
        <div className="stat-card">
          <span className="kpi-label">Active repositories</span>
          <b className="kpi-value">
            {repositories.active}
            {repoLimit === null ? null : <small> / {repoLimit}</small>}
          </b>
          <p
            className={`kpi-sub${
              repoLimit !== null && repositories.active >= repoLimit
                ? " kpi-sub-warn"
                : ""
            }`}
          >
            {repoLimit === null
              ? `Unlimited on Pro · ${repositories.total} connected`
              : repositories.active >= repoLimit
                ? `Free plan limit reached · ${repositories.total} connected`
                : `${repoLimit - repositories.active} slot${repoLimit - repositories.active === 1 ? "" : "s"} left · ${repositories.total} connected`}
          </p>
          {repoLimit === null ? null : (
            <UsageMeter
              used={repositories.active}
              limit={repoLimit}
              label={`${repositories.active} of ${repoLimit} repositories active`}
            />
          )}
        </div>
        <div className="stat-card">
          <span className="kpi-label">Reviews remaining</span>
          <b className="kpi-value">{remaining}</b>
          <p className={`kpi-sub${remaining === 0 ? " kpi-sub-warn" : ""}`}>
            {remaining === 0
              ? `Limit reached · resets ${formatDate(usage.resets_at)}`
              : `Until ${formatDate(usage.cycle_end)} · each command counts as 1`}
          </p>
        </div>
        <div className="stat-card">
          <span className="kpi-label">Current plan</span>
          <b className="kpi-value">
            {grantActive ? "Pro gift" : planLabel(effectivePlan)}
          </b>
          <p className="kpi-sub">
            {grantActive
              ? `Pro gift${grant?.ends_at ? ` until ${formatDate(grant.ends_at)}` : " active"} · unlimited repositories`
              : plan === "paid"
                ? "$9 / month · unlimited repositories"
                : "$0 · 2 repositories · 50 reviews / month"}
          </p>
        </div>
      </div>

      <div className="quick-actions" aria-label="Quick actions">
        <a className="quick-action" href={GITHUB_APP_URL}>
          <span className="qa-icon"><GithubIcon size={18} /></span>
          <span>
            <b>Manage installation</b>
            <small>Repository access on GitHub</small>
          </span>
        </a>
        <Link className="quick-action" href="/dashboard/repositories">
          <span className="qa-icon"><FolderIcon size={18} /></span>
          <span>
            <b>Repository settings</b>
            <small>Language and ignore paths</small>
          </span>
        </Link>
        <Link className="quick-action" href="/docs">
          <span className="qa-icon"><BookIcon size={18} /></span>
          <span>
            <b>Read the docs</b>
            <small>Commands, plans and privacy</small>
          </span>
        </Link>
        <Link className="quick-action" href="/dashboard/billing">
          <span className="qa-icon"><BoltIcon size={18} /></span>
          <span>
            <b>{plan === "paid" ? "Manage billing" : "Upgrade to Pro"}</b>
            <small>{plan === "paid" ? "Subscription and invoices" : "$9/mo · 500 reviews"}</small>
          </span>
        </Link>
      </div>

      <div className="overview-grid">
        <section className="panel" aria-labelledby="recent-reviews">
          <div className="card-head">
            <div>
              <h2 id="recent-reviews">Recent reviews</h2>
              <p className="panel-sub">Metadata only — no code or diffs stored</p>
            </div>
            <Link className="btn btn-outline btn-small" href="/dashboard/repositories">
              Repositories
            </Link>
          </div>
          {recentReviews.length === 0 ? (
            <EmptyState icon={<LayersIcon size={24} />} title="No reviews yet">
              Open a pull request on an active repository and Niuna will post
              its first review automatically.
            </EmptyState>
          ) : (
            <div>
              {recentReviews.map((review) => {
                const done = review.status === "completed";
                return (
                  <div
                    className="review-row"
                    key={`${review.repository}-${review.pr_number}`}
                  >
                    <span
                      className={`review-icon${done ? "" : " review-icon-warn"}`}
                      aria-hidden="true"
                    >
                      <LayersIcon size={16} />
                    </span>
                    <span className="review-text">
                      <b>
                        <a
                          href={`https://github.com/${review.repository}/pull/${review.pr_number}`}
                          target="_blank"
                          rel="noreferrer"
                        >
                          {review.repository}
                        </a>
                      </b>
                      <small>
                        Pull request #{review.pr_number}{" "}
                        <ExternalIcon size={11} />
                      </small>
                    </span>
                    <StatusPill tone={done ? "ok" : "warn"}>
                      {review.status.replaceAll("_", " ")}
                    </StatusPill>
                    <span className="review-time">
                      {formatRelativeTime(
                        review.last_reviewed_at ?? review.updated_at,
                      )}
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        <aside className="go-pro" aria-labelledby="plan-card">
          <span className="popular">{plan === "paid" ? "Pro active" : "Most popular"}</span>
          <h2 id="plan-card">{plan === "paid" ? "You are on Pro" : "Go Pro"}</h2>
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
          <UsageMeter
            used={usage.used}
            limit={usage.limit}
            label={`${usage.used} of ${usage.limit} reviews used this cycle`}
          />
          <p className="kpi-sub" style={{ color: "#8fa89a", fontSize: 13, marginBottom: 16 }}>
            {usage.used} of {usage.limit} reviews used · resets{" "}
            {formatDate(usage.resets_at)}
          </p>
          <Link className="btn btn-primary" href="/dashboard/billing">
            {plan === "paid" ? "Manage billing" : "Upgrade to Pro"}
          </Link>
          <small>Secure checkout by Polar · VAT included</small>
        </aside>
      </div>

      <section className="panel" aria-labelledby="talk">
        <h2 id="talk">Talk to Niuna in the PR</h2>
        <p className="panel-sub">
          PR author and collaborators only · each command counts as 1 review ·
          code is never stored
        </p>
        <div className="cmd-strip">
          <div><p className="mono">@rexio-niuna review</p><p>Force a fresh full review</p></div>
          <div><p className="mono">@rexio-niuna summary</p><p>Concise PR summary</p></div>
          <div><p className="mono">@rexio-niuna explain</p><p>Plain-language explanation</p></div>
          <div><p className="mono">@rexio-niuna fix</p><p>Commit fixes to the PR branch (auto-fix on)</p></div>
        </div>
      </section>
    </>
  );
}
