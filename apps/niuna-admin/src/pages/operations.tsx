import { useEffect, useState } from "react";

import {
  Avatar,
  ConfirmBlock,
  EmptyState,
  ErrorState,
  Icon,
  PlanChip,
  SkeletonCards,
  SkeletonRows,
  StatusPill,
  downloadCsv,
  useAsync,
  useToast,
} from "../components/ui";
import {
  ApiError,
  activeTrialsCount,
  asRecord,
  bool,
  fetchAdminBilling,
  fetchAdminOverview,
  fetchInstallation,
  fetchInstallations,
  fetchUsers,
  formatCount,
  formatDate,
  formatMoney,
  formatRelative,
  grantBadge,
  hasActiveGrant,
  humanizeAction,
  list,
  money,
  num,
  pick,
  reviewLimit,
  setInstallationBlocked,
  setUserBlocked,
  str,
  trialBadge,
  type Json,
} from "../lib/api";
import type { Route } from "../lib/route";
import { GiftDialog, RevokeGiftDialog } from "./gift";

// ---------------------------------------------------------------------
// Shared bits
// ---------------------------------------------------------------------

export function Kpi({
  label,
  value,
  sub,
  warn = false,
}: {
  label: string;
  value: string;
  sub?: string;
  warn?: boolean;
}) {
  return (
    <div className="card kpi-card">
      <div className="kpi-label">{label}</div>
      <div className="kpi-value">{value}</div>
      {sub && <div className={warn ? "kpi-sub kpi-sub-warn" : "kpi-sub"}>{sub}</div>}
    </div>
  );
}

export function PageHead({
  title,
  sub,
  children,
}: {
  title: string;
  sub: string;
  children?: React.ReactNode;
}) {
  return (
    <div className="page-head">
      <div>
        <h1>{title}</h1>
        <p className="page-sub">{sub}</p>
      </div>
      {children && <div className="page-head-actions">{children}</div>}
    </div>
  );
}

function Pagination({
  page,
  total,
  pageSize,
  onPage,
}: {
  page: number;
  total: number | undefined;
  pageSize: number;
  onPage: (page: number) => void;
}) {
  const pages = total !== undefined ? Math.max(1, Math.ceil(total / pageSize)) : undefined;
  const from = total === 0 ? 0 : (page - 1) * pageSize + 1;
  return (
    <div className="pagination">
      <span className="mono muted">
        {total !== undefined
          ? `${from}–${Math.min(page * pageSize, total)} of ${formatCount(total)}`
          : `Page ${page}`}
      </span>
      <div className="pagination-btns">
        <button
          type="button"
          className="btn btn-outline btn-small"
          disabled={page <= 1}
          onClick={() => onPage(page - 1)}
        >
          <Icon name="chevronLeft" size={14} /> Previous
        </button>
        <span className="mono muted">
          Page {page}
          {pages !== undefined ? ` of ${pages}` : ""}
        </span>
        <button
          type="button"
          className="btn btn-outline btn-small"
          disabled={pages !== undefined && page >= pages}
          onClick={() => onPage(page + 1)}
        >
          Next <Icon name="chevronRight" size={14} />
        </button>
      </div>
    </div>
  );
}

function pageMeta(data: Json, fallbackCount: number) {
  return {
    total: num(data, "total") ?? fallbackCount,
    pageSize: num(data, "page_size") ?? 25,
  };
}

function UsageBar({ used, limit }: { used?: number; limit?: number }) {
  if (used === undefined || limit === undefined || limit <= 0) {
    return <span className="muted">—</span>;
  }
  const pct = Math.min(100, Math.round((used / limit) * 100));
  const tone = pct >= 100 ? "danger" : pct >= 80 ? "warn" : "ok";
  return (
    <div className="usage">
      <div className="usage-text mono">
        <span>
          {formatCount(used)} / {formatCount(limit)}
        </span>
        <span className={`usage-pct usage-${tone}`}>{pct}%</span>
      </div>
      <div className="usage-track">
        <div className={`usage-fill usage-fill-${tone}`} style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------
// Overview
// ---------------------------------------------------------------------

export function OverviewPage({
  initial,
  navigate,
}: {
  initial: Json | null;
  navigate: (route: Route) => void;
}) {
  // Overview seeds from the gate probe; billing is fetched for the
  // MRR KPI (the overview payload has no revenue fields).
  const { data, error, loading, reload } = useAsync<Json>(
    () => (initial ? Promise.resolve(initial) : fetchAdminOverview()),
    [],
  );
  const [refreshed, setRefreshed] = useState<Json | null>(null);
  const [billing, setBilling] = useState<Json | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const toast = useToast();
  const view = refreshed ?? data;

  useEffect(() => {
    let cancelled = false;
    fetchAdminBilling()
      .then((next) => {
        if (!cancelled) setBilling(next);
      })
      .catch(() => undefined); // MRR falls back to a labelled estimate.
    return () => {
      cancelled = true;
    };
  }, []);

  const refresh = () => {
    setRefreshing(true);
    Promise.allSettled([fetchAdminOverview(), fetchAdminBilling()])
      .then(([overviewResult, billingResult]) => {
        if (overviewResult.status === "fulfilled") {
          setRefreshed(overviewResult.value);
        } else {
          const err: unknown = overviewResult.reason;
          toast(err instanceof ApiError ? err.message : "Refresh failed", "danger");
        }
        if (billingResult.status === "fulfilled") setBilling(billingResult.value);
      })
      .finally(() => setRefreshing(false));
  };

  if (loading && !view) {
    return (
      <>
        <PageHead title="Overview" sub="Loading console data…" />
        <SkeletonCards cards={5} />
        <div className="card">
          <SkeletonRows rows={8} />
        </div>
      </>
    );
  }
  if (error && !view) {
    return (
      <>
        <PageHead title="Overview" sub="Niuna Console" />
        <div className="card">
          <ErrorState error={error} onRetry={reload} />
        </div>
      </>
    );
  }
  const root = view ?? {};
  const installations = asRecord(pick(root, "installations"));
  const users = asRecord(pick(root, "users"));
  const reviews = asRecord(pick(root, "reviews"));
  const plans = asRecord(pick(root, "plans"));
  const health = asRecord(pick(root, "health"));
  const jobs = asRecord(pick(health, "jobs"));

  const installationsTotal = num(installations, "total");
  const installationsActive = num(installations, "active");
  const installationsBlocked = num(installations, "blocked");
  const repositories = num(root, "active_repositories");
  const reviewsToday = num(reviews, "today");
  const reviews30d = num(reviews, "last_30_days");
  const proCount = num(plans, "paid");
  const freeCount = num(plans, "free");
  const usersTotal = num(users, "total");
  // Star-trial KPI only when the backend reports it.
  const activeTrials = activeTrialsCount(root, billing);
  const usersActive = num(users, "active");
  const usersBlocked = num(users, "blocked");

  // MRR is authoritative from billing (paid+active × $9). Until it
  // loads, estimate from the plan count and label it as such.
  const billingMrr = billing ? money(billing, "mrr") : undefined;
  const paidActive = billing ? num(billing, "paid_active_installations") : undefined;
  const mrr =
    billingMrr ?? (proCount !== undefined ? proCount * 9 : undefined);
  const mrrSub =
    billingMrr !== undefined
      ? paidActive !== undefined
        ? `${formatCount(paidActive)} paid active × $9`
        : undefined
      : proCount !== undefined
        ? `est. ${formatCount(proCount)} Pro × $9`
        : undefined;

  const series = list(root, "reviews_series");
  const seriesTotal = series.reduce((sum, day) => sum + (num(day, "count") ?? 0), 0);
  const seriesMax = Math.max(1, ...series.map((day) => num(day, "count") ?? 0));

  // Plan mix excludes uninstalled installations; blocked is a status
  // that overlaps both plans, so it is reported separately below
  // rather than as a donut segment (which would double-count).
  const mixTotal =
    proCount !== undefined || freeCount !== undefined
      ? (proCount ?? 0) + (freeCount ?? 0)
      : undefined;

  const activity = list(root, "recent_activity");
  const recentReviews = list(root, "recent_reviews");
  const database = str(health, "database");
  const jobsQueued = num(jobs, "queued");
  const jobsRunning = num(jobs, "running");
  const jobsFailed = num(jobs, "failed");
  const jobsDead = num(jobs, "dead");
  const healthRows: Array<{ name: string; detail: string; ok: boolean; label: string }> = [
    ...(database !== undefined
      ? [
          {
            name: "Database",
            detail: "Supabase Postgres · overview queries",
            ok: database === "ok",
            label: database === "ok" ? "Operational" : database.replace(/_/g, " "),
          },
        ]
      : []),
    ...(jobsQueued !== undefined
      ? [
          {
            name: "Review jobs",
            detail: `${formatCount(jobsQueued)} queued · ${formatCount(jobsRunning)} running`,
            ok: (jobsDead ?? 0) === 0,
            label:
              (jobsDead ?? 0) > 0
                ? `${formatCount(jobsDead)} dead`
                : (jobsFailed ?? 0) > 0
                  ? `${formatCount(jobsFailed)} failed`
                  : "Operational",
          },
        ]
      : []),
  ];

  const today = new Date().toLocaleDateString("en-GB", {
    weekday: "long",
    day: "numeric",
    month: "long",
    year: "numeric",
  });

  return (
    <>
      <PageHead title="Overview" sub={today}>
        <button
          type="button"
          className="btn btn-outline"
          onClick={refresh}
          disabled={refreshing}
        >
          <Icon name="refresh" size={16} /> {refreshing ? "Refreshing…" : "Refresh"}
        </button>
        <button
          type="button"
          className="btn btn-outline"
          disabled={series.length === 0}
          onClick={() =>
            downloadCsv("niuna-reviews-per-day.csv", [
              ["date", "reviews"],
              ...series.map((day) => [
                str(day, "date") ?? "",
                String(num(day, "count") ?? ""),
              ]),
            ])
          }
        >
          <Icon name="download" size={16} /> Export
        </button>
      </PageHead>

      <div className={`kpi-grid ${activeTrials !== undefined ? "kpi-grid-6" : "kpi-grid-5"}`}>
        <Kpi
          label="Installations"
          value={formatCount(installationsTotal)}
          sub={
            installationsActive !== undefined
              ? `${formatCount(installationsActive)} active · ${formatCount(installationsBlocked)} blocked`
              : undefined
          }
        />
        <Kpi
          label="Active repositories"
          value={formatCount(repositories)}
          sub={
            proCount !== undefined && freeCount !== undefined
              ? `${formatCount(proCount)} Pro · ${formatCount(freeCount)} Free`
              : undefined
          }
        />
        <Kpi
          label="Reviews today"
          value={formatCount(reviewsToday)}
          sub={
            reviews30d !== undefined
              ? `${formatCount(reviews30d)} in last 30 days`
              : undefined
          }
        />
        <Kpi label="MRR" value={formatMoney(mrr)} sub={mrrSub} />
        {activeTrials !== undefined && (
          <Kpi
            label="Active trials"
            value={formatCount(activeTrials)}
            sub="7-day Pro · star to claim"
          />
        )}
        <Kpi
          label="Users"
          value={formatCount(usersTotal)}
          sub={
            usersActive !== undefined
              ? `${formatCount(usersActive)} active · ${formatCount(usersBlocked)} blocked`
              : undefined
          }
          warn={(usersBlocked ?? 0) > 0}
        />
      </div>

      <div className="grid-2-1">
        <section className="card">
          <div className="card-head">
            <div>
              <h2>Reviews per day</h2>
              <p className="card-sub">
                Last {series.length || 14} days · all installations · UTC
              </p>
            </div>
            <div className="legend">
              <span className="legend-dot legend-pro" /> Reviews
            </div>
          </div>
          {series.length === 0 ? (
            <EmptyState
              title="No reviews yet"
              body="Once installations start reviewing pull requests, daily volume will chart here."
            />
          ) : (
            <>
              <div className="chart-total mono">{formatCount(seriesTotal)}</div>
              <div className="bar-chart" role="img" aria-label="Reviews per day chart">
                {series.map((day, i) => {
                  const count = num(day, "count") ?? 0;
                  const label = str(day, "date") ?? "";
                  return (
                    <div
                      key={`${label}-${i}`}
                      className="bar-col"
                      title={`${label}: ${formatCount(count)} reviews`}
                    >
                      <div
                        className="bar-stack"
                        style={{ height: `${(count / seriesMax) * 100}%` }}
                      >
                        <div className="bar-pro" style={{ height: "100%" }} />
                      </div>
                      <span className="bar-label">
                        {label
                          ? new Date(`${label}T00:00:00Z`).toLocaleDateString("en-GB", {
                              day: "numeric",
                              month: "short",
                              timeZone: "UTC",
                            })
                          : ""}
                      </span>
                    </div>
                  );
                })}
              </div>
            </>
          )}
        </section>

        <section className="card">
          <div className="card-head">
            <div>
              <h2>Plan mix</h2>
              <p className="card-sub">Installations by plan · excludes uninstalled</p>
            </div>
          </div>
          {mixTotal === undefined || mixTotal === 0 ? (
            <EmptyState
              title="No installations yet"
              body="Plan mix appears after the first GitHub App installation."
            />
          ) : (
            <>
              <Donut pro={proCount ?? 0} free={freeCount ?? 0} total={mixTotal} />
              <ul className="mix-list">
                <MixRow tone="pro" label="Pro" value={proCount} total={mixTotal} />
                <MixRow tone="free" label="Free" value={freeCount} total={mixTotal} />
              </ul>
              <div className="mix-foot">
                <div>
                  <span>Blocked installations</span>
                  <b className="mono">{formatCount(installationsBlocked)}</b>
                </div>
                <div>
                  <span>Reviews · last 30 days</span>
                  <b className="mono">{formatCount(reviews30d)}</b>
                </div>
              </div>
            </>
          )}
        </section>
      </div>

      <div className="grid-2-1">
        <section className="card">
          <div className="card-head">
            <div>
              <h2>Recent activity</h2>
              <p className="card-sub">Audit log · every owner action is recorded</p>
            </div>
            <button type="button" className="link-btn" onClick={() => navigate("installations")}>
              View installations
            </button>
          </div>
          {activity.length === 0 && recentReviews.length === 0 ? (
            <EmptyState
              title="Nothing yet"
              body="Owner actions and the latest reviews will show up here."
            />
          ) : (
            <ul className="activity-list">
              {activity.slice(0, 6).map((event, i) => {
                const action = str(event, "action") ?? "";
                const metadata = asRecord(pick(event, "metadata"));
                const detail =
                  str(metadata, "label") ??
                  (str(event, "target_type")
                    ? str(event, "target_type")?.replace(/_/g, " ")
                    : undefined);
                const tone = action.includes("blocked") && !action.includes("unblocked")
                  ? "danger"
                  : action.includes("deleted")
                    ? "warn"
                    : "ok";
                return (
                  <li key={str(event, "id") ?? i} className="activity-row">
                    <span className={`activity-icon activity-${tone}`}>
                      <Icon
                        name={tone === "danger" ? "ban" : tone === "warn" ? "alert" : "check"}
                        size={15}
                      />
                    </span>
                    <div className="activity-text">
                      <b>{humanizeAction(action)}</b>
                      <span>{detail ?? ""}</span>
                    </div>
                    <time className="mono muted">
                      {formatRelative(str(event, "created_at"))}
                    </time>
                  </li>
                );
              })}
              {recentReviews.slice(0, 4).map((review, i) => (
                <li key={`review-${i}`} className="activity-row">
                  <span className="activity-icon activity-ok">
                    <Icon name="check" size={15} />
                  </span>
                  <div className="activity-text">
                    <b>
                      Review {str(review, "status")?.replace(/_/g, " ") ?? "updated"}
                    </b>
                    <span>
                      {str(review, "account_login") ?? ""}
                      {str(review, "repository")
                        ? ` · ${str(review, "repository")}`
                        : ""}
                    </span>
                  </div>
                  {num(review, "pr_number") !== undefined && (
                    <code className="ref-chip">#{num(review, "pr_number")}</code>
                  )}
                  <time className="mono muted">
                    {formatRelative(
                      str(review, "last_reviewed_at") ?? str(review, "updated_at"),
                    )}
                  </time>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="card">
          <div className="card-head">
            <h2>System health</h2>
            {healthRows.length > 0 && (
              <span className="pill pill-ok">
                <span className="pill-dot" />
                {healthRows.every((row) => row.ok)
                  ? "All operational"
                  : "Attention needed"}
              </span>
            )}
          </div>
          {healthRows.length === 0 ? (
            <EmptyState
              title="No health data"
              body="The API did not report service health in this response."
            />
          ) : (
            <ul className="health-list">
              {healthRows.map((row) => (
                <li key={row.name} className="health-row">
                  <div>
                    <b>{row.name}</b>
                    <span>{row.detail}</span>
                  </div>
                  <span className={row.ok ? "health-ok" : "health-bad"}>
                    ● {row.label}
                  </span>
                </li>
              ))}
              <li className="health-row">
                <div>
                  <b>Failed jobs</b>
                  <span>All time · dead-lettered separately</span>
                </div>
                <span className={(jobsFailed ?? 0) > 0 ? "health-bad" : "health-ok"}>
                  ● {formatCount(jobsFailed)} failed · {formatCount(jobsDead)} dead
                </span>
              </li>
            </ul>
          )}
        </section>
      </div>
    </>
  );
}

function Donut({ pro, free, total }: { pro: number; free: number; total: number }) {
  const radius = 52;
  const circumference = 2 * Math.PI * radius;
  const segments = [
    { value: pro, color: "#10b981" },
    { value: free, color: "#cfe8da" },
  ];
  let offset = 0;
  return (
    <div className="donut-wrap">
      <svg width="132" height="132" viewBox="0 0 132 132" role="img" aria-label="Plan mix">
        {segments.map((segment, i) => {
          const fraction = total > 0 ? segment.value / total : 0;
          const dash = fraction * circumference;
          const el = (
            <circle
              key={i}
              cx="66"
              cy="66"
              r={radius}
              fill="none"
              stroke={segment.color}
              strokeWidth="15"
              strokeDasharray={`${Math.max(0, dash - 2)} ${circumference - dash + 2}`}
              strokeDashoffset={-offset}
              transform="rotate(-90 66 66)"
            />
          );
          offset += dash;
          return el;
        })}
        <text x="66" y="64" textAnchor="middle" className="donut-total">
          {formatCount(total)}
        </text>
        <text x="66" y="82" textAnchor="middle" className="donut-label">
          TOTAL
        </text>
      </svg>
    </div>
  );
}

function MixRow({
  tone,
  label,
  value,
  total,
}: {
  tone: string;
  label: string;
  value: number | undefined;
  total: number;
}) {
  return (
    <li>
      <span className={`legend-dot legend-${tone}`} /> {label}
      <b className="mono">{formatCount(value)}</b>
      <span className="muted mono">
        {value !== undefined && total > 0 ? `${((value / total) * 100).toFixed(1)}%` : "—"}
      </span>
    </li>
  );
}

// ---------------------------------------------------------------------
// Installations
// ---------------------------------------------------------------------

// Maps to the backend's plan/status enums. There is deliberately
// no "At limit" filter: the list payload has no cycle usage, so
// the backend cannot filter by it honestly (the drawer shows the
// real cycle usage bar from the detail endpoint).
const INSTALLATION_FILTERS = [
  { key: "all", label: "All" },
  { key: "pro", label: "Pro" },
  { key: "free", label: "Free" },
  { key: "blocked", label: "Blocked" },
] as const;

export function InstallationsPage({ initialSearch }: { initialSearch: string }) {
  const [search, setSearch] = useState(initialSearch);
  const [debounced, setDebounced] = useState(initialSearch);
  const [filter, setFilter] = useState<string>("all");
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<Json | null>(null);
  const [confirm, setConfirm] = useState<{ item: Json; block: boolean } | null>(null);
  const [gifting, setGifting] = useState<Json | null>(null);
  const [revokingGift, setRevokingGift] = useState<Json | null>(null);
  const [busy, setBusy] = useState(false);
  const toast = useToast();

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebounced(search.trim());
      setPage(1);
    }, 350);
    return () => window.clearTimeout(timer);
  }, [search]);

  const params = {
    q: debounced || undefined,
    plan: filter === "pro" ? "paid" : filter === "free" ? "free" : undefined,
    status: filter === "blocked" ? "blocked" : undefined,
    page,
  };
  const { data, error, loading, reload } = useAsync<Json>(
    () => fetchInstallations(params),
    [debounced, filter, page],
  );
  const items = data ? list(data, "items") : [];
  const meta = data ? pageMeta(data, items.length) : { total: undefined, pageSize: 25 };

  const applyBlock = () => {
    if (!confirm) return;
    const id = str(confirm.item, "id");
    if (!id) return;
    setBusy(true);
    setInstallationBlocked(id, confirm.block)
      .then(() => {
        toast(
          confirm.block
            ? `Blocked ${str(confirm.item, "account_login") ?? "installation"}`
            : `Unblocked ${str(confirm.item, "account_login") ?? "installation"}`,
        );
        setConfirm(null);
        setSelected(null);
        reload();
      })
      .catch((err: unknown) =>
        toast(err instanceof ApiError ? err.message : "Action failed", "danger"),
      )
      .finally(() => setBusy(false));
  };

  return (
    <>
      <PageHead
        title="Installations"
        sub={
          meta.total !== undefined
            ? `${formatCount(meta.total)} ${filter === "all" && !debounced ? "total" : "matching"}`
            : "GitHub App installations"
        }
      >
        <button
          type="button"
          className="btn btn-outline"
          disabled={items.length === 0}
          onClick={() =>
            downloadCsv("niuna-installations.csv", [
              [
                "account",
                "github_installation_id",
                "plan",
                "status",
                "active_repositories",
                "reviews_last_30_days",
              ],
              ...items.map((item) => [
                str(item, "account_login") ?? "",
                str(item, "github_installation_id") ?? "",
                str(item, "plan") ?? "",
                str(item, "status") ?? "",
                String(num(item, "active_repositories") ?? ""),
                String(num(item, "reviews_last_30_days") ?? ""),
              ]),
            ])
          }
        >
          <Icon name="download" size={16} /> Export CSV
        </button>
      </PageHead>

      <section className="card table-card">
        <div className="table-toolbar">
          <label className="search-box">
            <Icon name="search" size={16} />
            <input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Search account or installation ID…"
              aria-label="Search installations"
            />
          </label>
          <div className="filter-chips" role="tablist" aria-label="Filter installations">
            {INSTALLATION_FILTERS.map((entry) => (
              <button
                key={entry.key}
                type="button"
                role="tab"
                aria-selected={filter === entry.key}
                className={filter === entry.key ? "filter-chip filter-chip-on" : "filter-chip"}
                onClick={() => {
                  setFilter(entry.key);
                  setPage(1);
                }}
              >
                {entry.label}
              </button>
            ))}
          </div>
        </div>

        {loading ? (
          <SkeletonRows rows={8} />
        ) : error ? (
          <ErrorState error={error} onRetry={reload} />
        ) : items.length === 0 ? (
          <EmptyState
            title={debounced || filter !== "all" ? "No matching installations" : "No installations yet"}
            body={
              debounced || filter !== "all"
                ? "Try a different search or filter."
                : "When someone installs RexiO Niuna on GitHub, the installation will appear here."
            }
          />
        ) : (
          <div className="table-scroll">
            <table className="table">
              <thead>
                <tr>
                  <th>Account</th>
                  <th>Plan</th>
                  <th>Reviews · 30d</th>
                  <th className="num-cell">Repos</th>
                  <th>Status</th>
                  <th className="num-cell">Installed</th>
                  <th aria-label="Actions" />
                </tr>
              </thead>
              <tbody>
                {items.map((item, i) => {
                  const login = str(item, "account_login") ?? "unknown";
                  const reviews30d = num(item, "reviews_last_30_days");
                  const limit = reviewLimit(str(item, "plan"));
                  const blocked = (str(item, "status") ?? "") === "blocked";
                  return (
                    <tr key={str(item, "id") ?? i} className="row-clickable" onClick={() => setSelected(item)}>
                      <td>
                        <div className="account-cell">
                          <Avatar name={login} src={str(item, "avatar_url")} />
                          <div>
                            <b>{login}</b>
                            <span className="muted mono">
                              {str(item, "account_type") === "organization" ? "Org" : "User"}
                              {str(item, "github_installation_id")
                                ? ` · #${str(item, "github_installation_id")}`
                                : ""}
                            </span>
                          </div>
                        </div>
                      </td>
                      <td>
                        <span className="plan-cell">
                          <PlanChip plan={str(item, "plan")} />
                          {trialBadge(item) && (
                            <span className="chip chip-trial">{trialBadge(item)}</span>
                          )}
                          {grantBadge(item) && (
                            <span className="chip chip-gift">{grantBadge(item)}</span>
                          )}
                        </span>
                      </td>
                      <td className="usage-cell">
                        {/* List payload has 30-day reviews only; the
                            cycle usage bar lives in the drawer. */}
                        <span className="mono">
                          {formatCount(reviews30d)} reviews · 30d
                        </span>
                        {reviews30d !== undefined && reviews30d >= limit && (
                          <span className="muted"> · at/over {formatCount(limit)} limit pace</span>
                        )}
                      </td>
                      <td className="num-cell mono">
                        {formatCount(num(item, "active_repositories"))}
                        {num(item, "total_repositories") !== undefined &&
                          num(item, "total_repositories") !==
                            num(item, "active_repositories") && (
                            <span className="muted">
                              {" "}
                              / {formatCount(num(item, "total_repositories"))}
                            </span>
                          )}
                      </td>
                      <td>
                        <StatusPill status={str(item, "status")} />
                      </td>
                      <td className="num-cell mono muted">
                        {formatDate(str(item, "installed_at") ?? str(item, "created_at"))}
                      </td>
                      <td className="num-cell">
                        <span className="row-actions">
                          <button
                            type="button"
                            className="btn btn-outline btn-small"
                            onClick={(event) => {
                              event.stopPropagation();
                              setGifting(item);
                            }}
                          >
                            <Icon name="gift" size={14} /> Gift
                          </button>
                          <button
                            type="button"
                            className={blocked ? "btn btn-outline btn-small" : "btn btn-ghost-danger btn-small"}
                            onClick={(event) => {
                              event.stopPropagation();
                              setConfirm({ item, block: !blocked });
                            }}
                          >
                            {blocked ? "Unblock" : "Block"}
                          </button>
                        </span>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} total={meta.total} pageSize={meta.pageSize} onPage={setPage} />
      </section>

      {selected && (
        <InstallationDrawer
          item={selected}
          onClose={() => setSelected(null)}
          onToggleBlock={(item, block) => setConfirm({ item, block })}
          onGift={(item) => setGifting(item)}
          onRevokeGift={(item) => setRevokingGift(item)}
        />
      )}
      {gifting && (
        <GiftDialog
          item={gifting}
          onClose={() => setGifting(null)}
          onDone={() => {
            setGifting(null);
            setSelected(null);
            reload();
          }}
        />
      )}
      {revokingGift && (
        <RevokeGiftDialog
          item={revokingGift}
          onClose={() => setRevokingGift(null)}
          onDone={() => {
            setRevokingGift(null);
            setSelected(null);
            reload();
          }}
        />
      )}
      {confirm && (
        <ConfirmBlock
          title={confirm.block ? "Block installation?" : "Unblock installation?"}
          body={
            confirm.block
              ? `${str(confirm.item, "account_login") ?? "This installation"} will stop receiving reviews immediately. Billing is not changed.`
              : `${str(confirm.item, "account_login") ?? "This installation"} will start receiving reviews again.`
          }
          confirmLabel={confirm.block ? "Block installation" : "Unblock installation"}
          danger={confirm.block}
          busy={busy}
          onCancel={() => setConfirm(null)}
          onConfirm={applyBlock}
        />
      )}
    </>
  );
}

function InstallationDrawer({
  item,
  onClose,
  onToggleBlock,
  onGift,
  onRevokeGift,
}: {
  item: Json;
  onClose: () => void;
  onToggleBlock: (item: Json, block: boolean) => void;
  onGift: (item: Json) => void;
  onRevokeGift: (item: Json) => void;
}) {
  const id = str(item, "id");
  const { data, error, loading, reload } = useAsync<Json>(
    () => (id ? fetchInstallation(id) : Promise.resolve({})),
    [id],
  );
  const detail = data ? asRecord(pick(data, "installation")) : {};
  const merged: Json = { ...item, ...detail };
  const login = str(merged, "account_login") ?? "unknown";
  const usage = data ? asRecord(pick(data, "usage")) : {};
  const repositories = data ? list(data, "repositories") : [];
  const subscription =
    data && pick(data, "subscription") ? asRecord(pick(data, "subscription")) : {};
  const blocked = (str(merged, "status") ?? "") === "blocked";

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <div className="overlay overlay-right" role="presentation" onMouseDown={onClose}>
      <aside
        className="drawer"
        role="dialog"
        aria-modal="true"
        aria-label={`Installation ${login}`}
        onMouseDown={(event) => event.stopPropagation()}
      >
        <div className="drawer-head">
          <div className="account-cell">
            <Avatar name={login} src={str(merged, "avatar_url")} size={42} />
            <div>
              <h2>{login}</h2>
              <span className="muted mono">
                {str(merged, "account_type") === "organization" ? "Organization" : "User"}
                {str(merged, "github_installation_id")
                  ? ` · #${str(merged, "github_installation_id")}`
                  : ""}
              </span>
            </div>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close">
            <Icon name="x" size={18} />
          </button>
        </div>

        <div className="drawer-chips">
          <PlanChip plan={str(merged, "plan")} />
          {trialBadge(merged) && (
            <span className="chip chip-trial">{trialBadge(merged)}</span>
          )}
          {grantBadge(merged) && (
            <span className="chip chip-gift">{grantBadge(merged)}</span>
          )}
          <StatusPill status={str(merged, "status")} />
        </div>

        {loading ? (
          <SkeletonRows rows={6} />
        ) : error ? (
          <ErrorState error={error} onRetry={reload} />
        ) : (
          <>
            <dl className="detail-list">
              <div>
                <dt>Usage this cycle</dt>
                <dd>
                  <UsageBar used={num(usage, "used")} limit={num(usage, "limit")} />
                </dd>
              </div>
              <div>
                <dt>Cycle resets</dt>
                <dd>{formatDate(str(usage, "resets_at") ?? str(usage, "cycle_end"))}</dd>
              </div>
              <div>
                <dt>Reviews · 30d / total</dt>
                <dd>
                  {formatCount(num(usage, "last_30_days"))} /{" "}
                  {formatCount(num(usage, "total"))}
                </dd>
              </div>
              <div>
                <dt>Installed</dt>
                <dd>{formatDate(str(merged, "installed_at") ?? str(merged, "created_at"))}</dd>
              </div>
              {hasActiveGrant(merged) && (
                <div>
                  <dt>Pro gift until</dt>
                  <dd>
                    {formatDate(str(merged, "grant_ends_at"))}
                    {grantBadge(merged) ? ` · ${grantBadge(merged)}` : ""}
                  </dd>
                </div>
              )}
              {str(merged, "uninstalled_at") && (
                <div>
                  <dt>Uninstalled</dt>
                  <dd>{formatDate(str(merged, "uninstalled_at"))}</dd>
                </div>
              )}
              {Object.keys(subscription).length > 0 ? (
                <>
                  <div>
                    <dt>Subscription</dt>
                    <dd>
                      {str(subscription, "provider") ?? "—"} ·{" "}
                      {str(subscription, "status") ?? "—"}
                      {bool(subscription, "cancel_at_period_end")
                        ? " · cancels at period end"
                        : ""}
                    </dd>
                  </div>
                  <div>
                    <dt>Current period ends</dt>
                    <dd>{formatDate(str(subscription, "current_period_end"))}</dd>
                  </div>
                </>
              ) : (
                <div>
                  <dt>Subscription</dt>
                  <dd>None</dd>
                </div>
              )}
            </dl>

            <h3 className="drawer-section">Repositories</h3>
            {repositories.length === 0 ? (
              <p className="muted">No repositories reported for this installation.</p>
            ) : (
              <ul className="repo-list">
                {repositories.map((repo, i) => (
                  <li key={str(repo, "id") ?? i}>
                    <span className="mono">{str(repo, "full_name") ?? "—"}</span>
                    <span className="muted">
                      {bool(repo, "is_private") ? "Private" : "Public"}
                      {str(repo, "language") ? ` · ${str(repo, "language")}` : ""}
                      {bool(repo, "removed") ? " · removed" : ""}
                      {bool(repo, "active") === false ? " · inactive" : ""}
                      {bool(repo, "enabled") === false ? " · disabled" : ""}
                    </span>
                  </li>
                ))}
              </ul>
            )}

          </>
        )}

        <div className="drawer-foot">
          <button
            type="button"
            className="btn btn-outline"
            onClick={() => onGift(merged)}
          >
            <Icon name="gift" size={16} /> Gift Pro days
          </button>
          {hasActiveGrant(merged) && (
            <button
              type="button"
              className="btn btn-ghost-danger"
              onClick={() => onRevokeGift(merged)}
            >
              Revoke Pro gift
            </button>
          )}
          <button
            type="button"
            className={blocked ? "btn btn-primary" : "btn btn-danger"}
            onClick={() => onToggleBlock(merged, !blocked)}
          >
            {blocked ? "Unblock installation" : "Block installation"}
          </button>
        </div>
      </aside>
    </div>
  );
}

// ---------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------

// Backend status enum for users: active | blocked | deleted.
// (No "owner" filter — is_admin is shown per row instead.)
const USER_FILTERS = [
  { key: "all", label: "All" },
  { key: "active", label: "Active" },
  { key: "blocked", label: "Blocked" },
] as const;

export function UsersPage() {
  const [search, setSearch] = useState("");
  const [debounced, setDebounced] = useState("");
  const [filter, setFilter] = useState<string>("all");
  const [page, setPage] = useState(1);
  const [confirm, setConfirm] = useState<{ item: Json; block: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const toast = useToast();

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebounced(search.trim());
      setPage(1);
    }, 350);
    return () => window.clearTimeout(timer);
  }, [search]);

  const { data, error, loading, reload } = useAsync<Json>(
    () =>
      fetchUsers({
        q: debounced || undefined,
        status: filter === "all" ? undefined : filter,
        page,
      }),
    [debounced, filter, page],
  );
  // Global user counts live on the overview payload; the list
  // total is only the filtered count.
  const overview = useAsync<Json>(() => fetchAdminOverview(), []);
  const userCounts = overview.data
    ? asRecord(pick(overview.data, "users"))
    : {};
  const items = data ? list(data, "items") : [];
  const meta = data ? pageMeta(data, items.length) : { total: undefined, pageSize: 25 };

  const applyBlock = () => {
    if (!confirm) return;
    const id = str(confirm.item, "id");
    if (!id) return;
    setBusy(true);
    setUserBlocked(id, confirm.block)
      .then(() => {
        toast(
          confirm.block
            ? `Blocked ${str(confirm.item, "login") ?? "user"}`
            : `Unblocked ${str(confirm.item, "login") ?? "user"}`,
        );
        setConfirm(null);
        reload();
      })
      .catch((err: unknown) =>
        toast(err instanceof ApiError ? err.message : "Action failed", "danger"),
      )
      .finally(() => setBusy(false));
  };

  return (
    <>
      <PageHead
        title="Users"
        sub={
          meta.total !== undefined
            ? `${formatCount(meta.total)} ${filter === "all" && !debounced ? "GitHub users" : "matching users"}`
            : "GitHub users"
        }
      >
        <button
          type="button"
          className="btn btn-outline"
          disabled={items.length === 0}
          onClick={() =>
            downloadCsv("niuna-users.csv", [
              ["login", "display_name", "email", "status", "installations"],
              ...items.map((item) => [
                str(item, "login") ?? "",
                str(item, "display_name") ?? "",
                str(item, "email") ?? "",
                str(item, "status") ?? "",
                String(num(item, "installations_count") ?? ""),
              ]),
            ])
          }
        >
          <Icon name="download" size={16} /> Export CSV
        </button>
      </PageHead>

      <div className="kpi-grid">
        <Kpi label="Total users" value={formatCount(num(userCounts, "total"))} />
        <Kpi label="Active" value={formatCount(num(userCounts, "active"))} />
        <Kpi
          label="Blocked"
          value={formatCount(num(userCounts, "blocked"))}
          warn={(num(userCounts, "blocked") ?? 0) > 0}
        />
        <Kpi
          label="Admins on this page"
          value={formatCount(items.filter((item) => bool(item, "is_admin")).length)}
          sub="is_admin · TOTP in Settings"
        />
      </div>

      <section className="card table-card">
        <div className="table-toolbar">
          <label className="search-box">
            <Icon name="search" size={16} />
            <input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Search login or email…"
              aria-label="Search users"
            />
          </label>
          <div className="filter-chips" role="tablist" aria-label="Filter users">
            {USER_FILTERS.map((entry) => (
              <button
                key={entry.key}
                type="button"
                role="tab"
                aria-selected={filter === entry.key}
                className={filter === entry.key ? "filter-chip filter-chip-on" : "filter-chip"}
                onClick={() => {
                  setFilter(entry.key);
                  setPage(1);
                }}
              >
                {entry.label}
              </button>
            ))}
          </div>
        </div>

        {loading ? (
          <SkeletonRows rows={8} />
        ) : error ? (
          <ErrorState error={error} onRetry={reload} />
        ) : items.length === 0 ? (
          <EmptyState
            title={debounced || filter !== "all" ? "No matching users" : "No users yet"}
            body={
              debounced || filter !== "all"
                ? "Try a different search or filter."
                : "Users appear here after their first GitHub sign-in."
            }
          />
        ) : (
          <div className="table-scroll">
            <table className="table">
              <thead>
                <tr>
                  <th>User</th>
                  <th className="num-cell">Installations</th>
                  <th>Joined</th>
                  <th>Sign-in</th>
                  <th className="num-cell">Last login</th>
                  <th>Status</th>
                  <th aria-label="Actions" />
                </tr>
              </thead>
              <tbody>
                {items.map((item, i) => {
                  const login = str(item, "login") ?? "unknown";
                  const isAdmin = bool(item, "is_admin") === true;
                  const blocked = (str(item, "status") ?? "") === "blocked";
                  return (
                    <tr key={str(item, "id") ?? i}>
                      <td>
                        <div className="account-cell">
                          <Avatar name={login} src={str(item, "avatar_url")} />
                          <div>
                            <b>{login}</b>
                            <span className="muted">
                              {str(item, "display_name") ?? str(item, "email") ?? "—"}
                              {isAdmin ? " · owner" : ""}
                            </span>
                          </div>
                        </div>
                      </td>
                      <td className="num-cell mono">
                        {formatCount(num(item, "installations_count"))}
                      </td>
                      <td className="mono muted">{formatDate(str(item, "created_at"))}</td>
                      <td>
                        <span className="signin-cell">
                          <Icon name="github" size={15} /> GitHub
                          {isAdmin && <span className="chip chip-totp">Admin</span>}
                        </span>
                      </td>
                      <td className="num-cell mono muted">
                        {formatRelative(str(item, "last_login_at"))}
                      </td>
                      <td>
                        <StatusPill status={str(item, "status")} />
                      </td>
                      <td className="num-cell">
                        {!isAdmin && (
                          <button
                            type="button"
                            className={blocked ? "btn btn-outline btn-small" : "btn btn-ghost-danger btn-small"}
                            onClick={() => setConfirm({ item, block: !blocked })}
                          >
                            {blocked ? "Unblock" : "Block"}
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} total={meta.total} pageSize={meta.pageSize} onPage={setPage} />
      </section>

      {confirm && (
        <ConfirmBlock
          title={confirm.block ? "Block user?" : "Unblock user?"}
          body={
            confirm.block
              ? `${str(confirm.item, "login") ?? "This user"} will no longer be able to sign in or use the dashboard. Their installations keep their current plan.`
              : `${str(confirm.item, "login") ?? "This user"} will be able to sign in again.`
          }
          confirmLabel={confirm.block ? "Block user" : "Unblock user"}
          danger={confirm.block}
          busy={busy}
          onCancel={() => setConfirm(null)}
          onConfirm={applyBlock}
        />
      )}
    </>
  );
}

