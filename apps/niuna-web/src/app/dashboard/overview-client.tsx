"use client";

import Link from "next/link";

import {
  LoadingPanel,
  NoInstallationPanel,
  useDashboard,
} from "@/components/dashboard-provider";
import { formatDate, formatRelativeTime } from "@/lib/api";

export function OverviewClient() {
  const { overview, loading } = useDashboard();
  if (loading && !overview) {
    return <LoadingPanel />;
  }
  if (!overview || !overview.installation || !overview.usage) {
    return <NoInstallationPanel />;
  }
  const { usage, repositories, recent_reviews: recentReviews, plan } = overview;
  const repoLimit = repositories.limit;
  const repoPercent =
    repoLimit === null
      ? 0
      : Math.min(100, (repositories.active / repoLimit) * 100);

  return (
    <>
      <div className="stat-grid">
        <div className="stat-card">
          <span className="mono">Reviews this cycle</span>
          <b>{usage.used} / {usage.limit}</b>
          <p>Resets {formatDate(usage.resets_at)}</p>
          <div
            className="progress"
            role="img"
            aria-label={`${usage.used} of ${usage.limit} reviews used`}
          >
            <i style={{ width: `${Math.min(100, (usage.used / usage.limit) * 100)}%` }} />
          </div>
        </div>
        <div className="stat-card">
          <span className="mono">Active repositories</span>
          <b>
            {repositories.active}
            {repoLimit === null ? "" : ` / ${repoLimit}`}
          </b>
          <p>
            {repoLimit === null
              ? "Unlimited on the Pro plan"
              : repositories.active >= repoLimit
                ? "Free plan limit reached"
                : `${repoLimit - repositories.active} slot${repoLimit - repositories.active === 1 ? "" : "s"} left on the Free plan`}
          </p>
          {repoLimit === null ? null : (
            <div
              className="progress amber"
              role="img"
              aria-label={`${repositories.active} of ${repoLimit} repositories active`}
            >
              <i style={{ width: `${repoPercent}%` }} />
            </div>
          )}
        </div>
        <div className="stat-card">
          <span className="mono">Inline comments</span>
          <b>10 max</b>
          <p>Per review, severity-ranked</p>
        </div>
        <div className="stat-card">
          <span className="mono">Code stored</span>
          <b>0 lines</b>
          <p>Metadata only, always</p>
        </div>
      </div>

      <div className="overview-grid">
        <section className="panel" aria-labelledby="recent-reviews">
          <h2 id="recent-reviews">Recent reviews</h2>
          <p className="panel-sub">Metadata only — no code or diffs stored</p>
          <div style={{ marginTop: 12 }}>
            {recentReviews.length === 0 ? (
              <p className="muted">
                No reviews yet. Open a pull request on an active repository and
                Niuna will post its first review.
              </p>
            ) : (
              recentReviews.map((review) => (
                <div
                  className="review-row"
                  key={`${review.repository}-${review.pr_number}`}
                >
                  <span className="review-dot" aria-hidden="true" />
                  <div>
                    <b>{review.repository}</b>
                    <small>PR #{review.pr_number}</small>
                  </div>
                  <span
                    className={`status${review.status === "completed" ? "" : " warn"}`}
                  >
                    {review.status.replaceAll("_", " ")}
                  </span>
                  <span className="review-time">
                    {formatRelativeTime(review.last_reviewed_at ?? review.updated_at)}
                  </span>
                </div>
              ))
            )}
          </div>
        </section>

        {plan === "paid" ? (
          <aside className="go-pro" aria-labelledby="pro-active">
            <span className="popular">Pro active</span>
            <h2 id="pro-active">You are on Pro</h2>
            <p className="price">$9 <small>/ month per installation</small></p>
            <ul>
              {["500 reviews / month", "Unlimited repositories", "Stronger review model", "English + Bangla reviews", "Cancel anytime"].map((f) => (
                <li key={f}><span aria-hidden="true">+</span>{f}</li>
              ))}
            </ul>
            <Link className="btn btn-primary" href="/dashboard/billing">Manage billing</Link>
            <small>Secure checkout by Polar · VAT included</small>
          </aside>
        ) : (
          <aside className="go-pro" aria-labelledby="go-pro">
            <span className="popular">Most popular</span>
            <h2 id="go-pro">Go Pro</h2>
            <p className="price">$9 <small>/ month per installation</small></p>
            <ul>
              {["500 reviews / month", "Unlimited repositories", "Stronger review model", "English + Bangla reviews", "Cancel anytime"].map((f) => (
                <li key={f}><span aria-hidden="true">+</span>{f}</li>
              ))}
            </ul>
            <Link className="btn btn-primary" href="/dashboard/billing">Upgrade to Pro</Link>
            <small>Secure checkout by Polar · VAT included</small>
          </aside>
        )}
      </div>

      <section className="panel" aria-labelledby="talk">
        <h2 id="talk">Talk to Niuna in the PR</h2>
        <p className="muted" style={{ marginTop: 6 }}>
          PR author and collaborators only · each command counts as 1 review
        </p>
        <div className="cmd-strip">
          <div><p className="mono">@rexio-niuna review</p><p>Force a fresh full review</p></div>
          <div><p className="mono">@rexio-niuna summary</p><p>Concise PR summary</p></div>
          <div><p className="mono">@rexio-niuna explain</p><p>Plain-language explanation</p></div>
        </div>
      </section>
    </>
  );
}
