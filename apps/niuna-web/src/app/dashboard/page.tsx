import type { Metadata } from "next";
import Link from "next/link";

import { dashboardData } from "@/lib/mock-data";

export const metadata: Metadata = { title: "Dashboard" };

export default function DashboardOverviewPage() {
  const { usage, recentReviews } = dashboardData;
  return (
    <>
      <div className="stat-grid">
        <div className="stat-card">
          <span className="mono">REVIEWS THIS CYCLE</span>
          <b>{usage.used} / {usage.limit}</b>
          <p>Resets {usage.resets}</p>
          <div className="progress" role="img" aria-label={`${usage.used} of ${usage.limit} reviews used`}>
            <i style={{ width: `${(usage.used / usage.limit) * 100}%` }} />
          </div>
        </div>
        <div className="stat-card">
          <span className="mono">ACTIVE REPOSITORIES</span>
          <b>2 / 2</b>
          <p>Free plan limit reached</p>
          <div className="progress amber" role="img" aria-label="2 of 2 repositories active">
            <i style={{ width: "100%" }} />
          </div>
        </div>
        <div className="stat-card">
          <span className="mono">INLINE COMMENTS</span>
          <b>10 max</b>
          <p>Per review, severity-ranked</p>
        </div>
        <div className="stat-card">
          <span className="mono">CODE STORED</span>
          <b>0 lines</b>
          <p>Metadata only, always</p>
        </div>
      </div>

      <div className="overview-grid">
        <section className="panel" aria-labelledby="recent-reviews">
          <h2 id="recent-reviews">Recent reviews</h2>
          <p className="panel-sub">Metadata only — no code or diffs stored</p>
          <div style={{ marginTop: 12 }}>
            {recentReviews.map((review) => (
              <div className="review-row" key={`${review.repo}-${review.detail}`}>
                <span className="review-dot" aria-hidden="true" />
                <div>
                  <b>{review.repo}</b>
                  <small>{review.detail}</small>
                </div>
                <span className={`status${review.warning ? " warn" : ""}`}>{review.status}</span>
                <span className="review-time">{review.time}</span>
              </div>
            ))}
          </div>
        </section>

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
