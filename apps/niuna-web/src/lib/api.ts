// Authenticated dashboard API client (roadmap step 8b).
//
// The backend (niuna-api.rexio.pro) owns GitHub sign-in and the
// session cookie; this module only calls it with credentials
// included. No tokens are stored in the browser: the session cookie
// is httpOnly and scoped to .rexio.pro by the backend.
//
// NEXT_PUBLIC_API_BASE_URL overrides the API origin (local
// development); production falls back to the public API origin so
// the deployed site works even before the Vercel env var is set.

export type Plan = "free" | "paid";
export type ReviewLanguage = "en" | "bn";

export interface DashboardUser {
  id: string;
  github_user_id: number;
  login: string;
  display_name: string | null;
  avatar_url: string | null;
  email: string | null;
}

export interface Installation {
  id: string;
  github_installation_id: number;
  account_login: string;
  account_type: "user" | "organization";
  plan: Plan;
  status: string;
  role: "owner" | "member";
  active_repositories: number;
  /** End of an active Pro gift (referral reward, invite, or owner
   *  gift), when the backend reports one; null/absent otherwise. */
  grant_ends_at?: string | null;
}

/**
 * Pro gift state (referral rewards, invite redemption, owner
 * gifts). While active the effective plan is Pro even when the
 * stored plan stays Free — same pattern as the star trial.
 */
export interface GrantState {
  active: boolean;
  ends_at: string | null;
  days_left: number;
}

export interface Usage {
  used: number;
  limit: number;
  cycle_start: string;
  cycle_end: string;
  resets_at: string;
}

export interface RecentReview {
  repository: string;
  pr_number: number;
  status: string;
  last_reviewed_at: string | null;
  updated_at: string;
}

export interface OverviewResponse {
  installation: Installation | null;
  installations: Installation[];
  plan: Plan | null;
  /** Plan actually in effect (paid while a trial/gift is active).
   *  Absent on older backends — fall back to `plan`. */
  effective_plan?: Plan | null;
  /** Absent on older backends — hide the gift banner then. */
  grant?: GrantState | null;
  usage: Usage | null;
  repositories: { active: number; limit: number | null; total: number };
  recent_reviews: RecentReview[];
}

export interface RepositorySettings {
  id: string;
  github_repo_id: number;
  full_name: string;
  is_private: boolean;
  active: boolean;
  enabled: boolean;
  language: ReviewLanguage;
  ignore_paths: string[];
  custom_instructions: string | null;
  installation_id: string;
  // Autonomy boundaries (2026-12-25): per-repository opt-in
  // toggles, all default false. auto_fix is Free and Pro;
  // auto_approve and auto_merge are Pro only.
  auto_fix: boolean;
  auto_approve: boolean;
  auto_merge: boolean;
}

export interface RepositoriesResponse {
  installation: Installation | null;
  installations: Installation[];
  /** Stored plan; a trial or gift does not change it. */
  plan?: Plan | null;
  /** Plan actually in effect (paid while a trial/gift is active).
   *  Absent on older backends — fall back to the stored plan. */
  effective_plan?: Plan | null;
  repositories: RepositorySettings[];
}

export interface Subscription {
  provider: string;
  plan: Plan;
  status: string;
  current_period_start: string | null;
  current_period_end: string | null;
  cancel_at_period_end: boolean;
}

/** Star-for-Pro trial state ("Star Seizmann/niuna, get 7 days of Pro"). */
export interface TrialState {
  eligible: boolean;
  claimed_at: string | null;
  ends_at: string | null;
  active: boolean;
  days_left: number;
}

export interface BillingResponse {
  installation: Installation | null;
  installations: Installation[];
  /** Stored plan; a trial does not change it. */
  plan: Plan | null;
  /** Plan actually in effect (paid while a trial is active).
   *  Absent on older backends — fall back to `plan`. */
  effective_plan?: Plan | null;
  /** Absent on older backends — hide the trial card then. */
  trial?: TrialState | null;
  /** Absent on older backends — hide the gift banner then. */
  grant?: GrantState | null;
  usage: Usage | null;
  subscription: Subscription | null;
  polar_checkout_available: boolean;
  polar_portal_available: boolean;
}

/** One referred installation and its progress to the milestone. */
export interface ReferralEntry {
  login: string;
  reviews_completed: number;
  milestone_reached: boolean;
}

/** Referral program state for Dashboard → Billing. */
export interface ReferralResponse {
  code: string;
  link: string;
  referred_count: number;
  milestones_reached: number;
  reward_days_this_month: number;
  cap_days: number;
  referrals: ReferralEntry[];
}

export interface ClaimTrialResponse {
  trial: {
    claimed_at: string;
    ends_at: string;
    active: true;
    days_left: number;
  };
}

export interface SettingsResponse {
  user: DashboardUser;
  installations: Installation[];
}

export interface RepositoryPatch {
  enabled?: boolean;
  active?: boolean;
  language?: ReviewLanguage;
  ignore_paths?: string[];
  custom_instructions?: string | null;
  // Enabling auto_approve/auto_merge on the free plan answers
  // 403 `pro_feature_required`; disabling always works.
  auto_fix?: boolean;
  auto_approve?: boolean;
  auto_merge?: boolean;
}

/** Error from the backend API, carrying its HTTP status and code. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  /** Repository to star, on a 403 `star_required` trial claim. */
  readonly repoUrl?: string;

  constructor(status: number, code: string, message: string, repoUrl?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.repoUrl = repoUrl;
  }

  get isUnauthorized(): boolean {
    return this.status === 401;
  }

  /** Enabling a Pro-only autonomy toggle on the free plan. */
  get isProFeatureRequired(): boolean {
    return this.status === 403 && this.code === "pro_feature_required";
  }

  /** Trial claim before the repository star is visible. */
  get isStarRequired(): boolean {
    return this.status === 403 && this.code === "star_required";
  }
}

export function apiBaseUrl(): string {
  const configured = process.env.NEXT_PUBLIC_API_BASE_URL?.trim();
  return (configured || "https://niuna-api.rexio.pro").replace(/\/+$/, "");
}

/**
 * Full-page GitHub sign-in URL; returnTo must be a dashboard path.
 * Referral (`ref`) and invite (`invite`) codes ride along so the
 * backend can set its attribution cookie before the OAuth round
 * trip; both are optional and omitted when empty.
 */
export function signInUrl(
  returnTo: string = "/dashboard",
  attribution?: { ref?: string | null; invite?: string | null },
): string {
  const params = new URLSearchParams({ return_to: returnTo });
  if (attribution?.ref) params.set("ref", attribution.ref);
  if (attribution?.invite) params.set("invite", attribution.invite);
  return `${apiBaseUrl()}/api/v1/auth/github/start?${params.toString()}`;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const method = init.method ?? "GET";
  const headers = new Headers(init.headers);
  if (method !== "GET") {
    // CSRF: the backend requires this custom header on mutations.
    headers.set("X-Niuna-Request", "1");
    if (init.body !== undefined) {
      headers.set("Content-Type", "application/json");
    }
  }
  let response: Response;
  try {
    response = await fetch(`${apiBaseUrl()}${path}`, {
      ...init,
      headers,
      credentials: "include",
    });
  } catch {
    throw new ApiError(0, "network_error",
      "Could not reach the Niuna API. Check your connection and try again.");
  }
  const body: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    // Two error shapes: { error: { code, message } } (dashboard
    // convention) and { error: "star_required", repo_url } (trial
    // claim). Accept both.
    const raw = (body as { error?: unknown; repo_url?: unknown } | null)?.error;
    const repoUrl = (body as { repo_url?: unknown } | null)?.repo_url;
    const flatMessage = (body as { message?: unknown } | null)?.message;
    if (typeof raw === "string" && raw) {
      throw new ApiError(
        response.status,
        raw,
        typeof flatMessage === "string" && flatMessage
          ? flatMessage
          : `Request failed (${response.status}).`,
        typeof repoUrl === "string" ? repoUrl : undefined,
      );
    }
    const error = raw as { code?: string; message?: string } | undefined;
    throw new ApiError(
      response.status,
      error?.code ?? "request_failed",
      error?.message ?? `Request failed (${response.status}).`,
      typeof repoUrl === "string" ? repoUrl : undefined,
    );
  }
  return body as T;
}

function installationQuery(installationId?: string | null): string {
  return installationId
    ? `?installation_id=${encodeURIComponent(installationId)}`
    : "";
}

export function fetchOverview(installationId?: string | null): Promise<OverviewResponse> {
  return request(`/api/v1/dashboard/overview${installationQuery(installationId)}`);
}

export function fetchRepositories(
  installationId?: string | null,
): Promise<RepositoriesResponse> {
  return request(`/api/v1/dashboard/repositories${installationQuery(installationId)}`);
}

export function patchRepository(
  repositoryId: string,
  patch: RepositoryPatch,
): Promise<{ repository: RepositorySettings }> {
  return request(`/api/v1/dashboard/repositories/${encodeURIComponent(repositoryId)}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
}

export function fetchBilling(installationId?: string | null): Promise<BillingResponse> {
  return request(`/api/v1/dashboard/billing${installationQuery(installationId)}`);
}

/** Referral link, counts and per-referral milestone progress. */
export function fetchReferral(
  installationId?: string | null,
): Promise<ReferralResponse> {
  return request(`/api/v1/dashboard/referral${installationQuery(installationId)}`);
}

/** Create a Polar checkout session; redirect the browser to checkout_url. */
export function createPolarCheckout(
  installationId?: string | null,
): Promise<{ checkout_url: string }> {
  return request(`/api/v1/billing/checkout${installationQuery(installationId)}`, {
    method: "POST",
  });
}

/**
 * Claim the 7-day Pro trial after starring the repository.
 * 403 `star_required` (with repo_url) until the star is visible;
 * 409 `trial_already_claimed` / `already_paid`.
 */
export function claimProTrial(
  installationId?: string | null,
): Promise<ClaimTrialResponse> {
  return request(`/api/v1/billing/trial/claim${installationQuery(installationId)}`, {
    method: "POST",
  });
}

/** Open the Polar customer portal (subscription, invoices, cancel). */
export function createPolarPortal(
  installationId?: string | null,
): Promise<{ portal_url: string }> {
  return request(`/api/v1/billing/portal${installationQuery(installationId)}`, {
    method: "POST",
  });
}

export interface MeResponse {
  user: DashboardUser;
  installations: Installation[];
}

export function fetchMe(): Promise<MeResponse> {
  return request("/api/v1/me");
}

export function fetchSettings(): Promise<SettingsResponse> {
  return request("/api/v1/dashboard/settings");
}

export function logout(): Promise<{ status: string }> {
  return request("/api/v1/auth/logout", { method: "POST" });
}

/** "24 Jan 2027" from an ISO timestamp, in the viewer's timezone. */
export function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

/** Compact relative time ("2h ago") for the recent-reviews list. */
export function formatRelativeTime(iso: string, now: Date = new Date()): string {
  const seconds = Math.max(0, Math.floor((now.getTime() - new Date(iso).getTime()) / 1000));
  if (seconds < 60) return "just now";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days === 1) return "Yesterday";
  if (days < 30) return `${days} days ago`;
  return formatDate(iso);
}

export function planLabel(plan: Plan | null | undefined): string {
  return plan === "paid" ? "Pro" : "Free";
}
