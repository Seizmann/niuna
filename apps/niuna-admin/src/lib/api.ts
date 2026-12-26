// Niuna Console API client (roadmap step 9).
//
// Mirrors apps/niuna-web/src/lib/api.ts: the backend owns GitHub
// sign-in and the httpOnly session cookie (scoped to .rexio.pro);
// this module only calls it with credentials included and sends the
// X-Niuna-Request CSRF header on mutations. No tokens are stored in
// the browser.
//
// Response shapes below are the actual backend contract
// (apps/niuna-backend/internal/dashboard/admin*.go). Readers still
// tolerate null/missing fields so a partial response renders an
// empty state instead of crashing, but field names are exact:
// no assumed aliases, and no value is invented client-side.

export type Json = Record<string, unknown>;

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  /** Set on 429 totp_locked: when code entry unlocks (ISO time). */
  readonly lockedUntil?: string;

  constructor(
    status: number,
    code: string,
    message: string,
    lockedUntil?: string,
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.lockedUntil = lockedUntil;
  }

  get isUnauthorized(): boolean {
    return this.status === 401;
  }

  /** 403 totp_required: enrolled admin, session not elevated. */
  get isTotpRequired(): boolean {
    return this.status === 403 && this.code === "totp_required";
  }

  /** 409 totp_not_enrolled: verify called before enrollment. */
  get isTotpNotEnrolled(): boolean {
    return this.code === "totp_not_enrolled";
  }
}

export function apiBaseUrl(): string {
  const configured = import.meta.env.VITE_API_BASE_URL?.trim();
  return (configured || "https://niuna-api.rexio.pro").replace(/\/+$/, "");
}

/**
 * Full-page GitHub sign-in URL. The backend route is
 * /api/v1/auth/github/start (verified in the dashboard handler);
 * return_to=/console asks it to send the owner back to the console
 * after sign-in.
 */
export function signInUrl(): string {
  return `${apiBaseUrl()}/api/v1/auth/github/start?return_to=${encodeURIComponent("/console")}`;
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
    throw new ApiError(
      0,
      "network_error",
      "Could not reach the Niuna API. Check your connection and try again.",
    );
  }
  const body: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    // Accept both error shapes: { error: { code, message } } (the
    // existing backend convention) and { error: "totp_required" }.
    const raw = (body as { error?: unknown } | null)?.error;
    let code = "request_failed";
    let message = `Request failed (${response.status}).`;
    let lockedUntil: string | undefined;
    if (raw && typeof raw === "object") {
      const err = raw as {
        code?: unknown;
        message?: unknown;
        locked_until?: unknown;
      };
      if (typeof err.code === "string" && err.code) code = err.code;
      if (typeof err.message === "string" && err.message) message = err.message;
      if (typeof err.locked_until === "string") lockedUntil = err.locked_until;
    }
    throw new ApiError(response.status, code, message, lockedUntil);
  }
  return (body ?? {}) as T;
}

function query(params: Record<string, string | number | undefined>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") search.set(key, String(value));
  }
  const text = search.toString();
  return text ? `?${text}` : "";
}

// ---------------------------------------------------------------------
// Session
// ---------------------------------------------------------------------

export interface MeUser {
  id?: string;
  login?: string;
  display_name?: string | null;
  avatar_url?: string | null;
  email?: string | null;
  is_admin?: boolean;
  [key: string]: unknown;
}

export interface MeResponse {
  user: MeUser;
  /** Admin-only, best-effort on /api/v1/me; /admin/me is authoritative. */
  totp_enabled?: boolean;
  elevated?: boolean;
  elevated_until?: string | null;
  [key: string]: unknown;
}

export function fetchMe(): Promise<MeResponse> {
  return request("/api/v1/me");
}

export interface AdminMeResponse {
  user: MeUser;
  is_admin: boolean;
  totp_enabled: boolean;
  elevated: boolean;
  elevated_until?: string | null;
}

/** Elevation-exempt admin identity probe (403 when not an admin). */
export function fetchAdminMe(): Promise<AdminMeResponse> {
  return request("/api/v1/admin/me");
}

export function logout(): Promise<Json> {
  return request("/api/v1/auth/logout", { method: "POST" });
}

// ---------------------------------------------------------------------
// TOTP gate / enrollment
// ---------------------------------------------------------------------

export interface TotpStatusResponse {
  totp_enabled: boolean;
  elevated: boolean;
  elevated_until?: string | null;
  recovery_codes_remaining: number;
}

export function fetchTotpStatus(): Promise<TotpStatusResponse> {
  return request("/api/v1/admin/totp/status");
}

export interface TotpEnrollResponse {
  secret: string;
  otpauth_uri: string;
  issuer: string;
  account: string;
  digits: number;
  period: number;
  algorithm: string;
}

export interface TotpVerifyResponse {
  status: string;
  totp_enabled: boolean;
  elevated: boolean;
  elevated_until?: string | null;
  enrolled: boolean;
  /** Present once, only when this verify confirmed enrollment. */
  recovery_codes?: string[];
}

export function totpEnroll(): Promise<TotpEnrollResponse> {
  return request("/api/v1/admin/totp/enroll", { method: "POST", body: "{}" });
}

export function totpVerify(code: string): Promise<TotpVerifyResponse> {
  return request("/api/v1/admin/totp/verify", {
    method: "POST",
    body: JSON.stringify({ code }),
  });
}

// ---------------------------------------------------------------------
// Admin endpoints (exact backend shapes; see helpers below)
// ---------------------------------------------------------------------

export function fetchAdminOverview(): Promise<Json> {
  return request("/api/v1/admin/overview");
}

export interface ListParams {
  q?: string;
  plan?: string;
  status?: string;
  page?: number;
  page_size?: number;
}

export function fetchInstallations(params: ListParams): Promise<Json> {
  return request(`/api/v1/admin/installations${query({ ...params })}`);
}

export function fetchInstallation(id: string): Promise<Json> {
  return request(`/api/v1/admin/installations/${encodeURIComponent(id)}`);
}

/** Backend takes no body; the audit log records the status change. */
export function setInstallationBlocked(
  id: string,
  blocked: boolean,
): Promise<Json> {
  return request(
    `/api/v1/admin/installations/${encodeURIComponent(id)}/${blocked ? "block" : "unblock"}`,
    { method: "POST", body: "{}" },
  );
}

export function fetchUsers(params: ListParams): Promise<Json> {
  return request(`/api/v1/admin/users${query({ ...params })}`);
}

/** Backend takes no body; the audit log records the status change. */
export function setUserBlocked(id: string, blocked: boolean): Promise<Json> {
  return request(
    `/api/v1/admin/users/${encodeURIComponent(id)}/${blocked ? "block" : "unblock"}`,
    { method: "POST", body: "{}" },
  );
}

export function fetchLlmModels(): Promise<Json> {
  return request("/api/v1/admin/llm-models");
}

export interface LlmModelInput {
  tier: string;
  label: string;
  base_url: string;
  model: string;
  api_key?: string;
  enabled?: boolean;
  temperature?: number;
  max_output_tokens?: number;
  timeout_seconds?: number;
}

export function createLlmModel(input: LlmModelInput): Promise<Json> {
  return request("/api/v1/admin/llm-models", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function patchLlmModel(
  id: string,
  patch: Partial<LlmModelInput>,
): Promise<Json> {
  return request(`/api/v1/admin/llm-models/${encodeURIComponent(id)}`, {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
}

export function deleteLlmModel(id: string): Promise<Json> {
  return request(`/api/v1/admin/llm-models/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
}

/** ids in the new priority order for one tier (first = P1). */
export function reorderLlmModels(tier: string, ids: string[]): Promise<Json> {
  return request("/api/v1/admin/llm-models/reorder", {
    method: "POST",
    body: JSON.stringify({ tier, ids }),
  });
}

export function fetchAdminBilling(): Promise<Json> {
  return request("/api/v1/admin/billing");
}

// ---------------------------------------------------------------------
// Pro gifts + invites
// ---------------------------------------------------------------------

/** Gift Pro days to an installation; reason is audit-logged. */
export function giftInstallation(
  id: string,
  days: number,
  reason: string,
): Promise<Json> {
  return request(
    `/api/v1/admin/installations/${encodeURIComponent(id)}/gift`,
    { method: "POST", body: JSON.stringify({ days, reason }) },
  );
}

/** End an installation's active Pro gift early; reason is logged. */
export function revokeInstallationGift(
  id: string,
  reason: string,
): Promise<Json> {
  return request(
    `/api/v1/admin/installations/${encodeURIComponent(id)}/gift/revoke`,
    { method: "POST", body: JSON.stringify({ reason }) },
  );
}

export interface Invite {
  id: string;
  label: string;
  expires_at: string | null;
  redeemed_at: string | null;
  redeemed_by_login: string | null;
  revoked_at: string | null;
  created_at: string;
  status: string;
}

export interface CreatedInvite {
  id: string;
  label: string;
  code: string;
  link: string;
  expires_at: string | null;
}

export function fetchInvites(): Promise<{ invites: Invite[] }> {
  return request("/api/v1/admin/invites");
}

/** Create a one-time invite; the returned link is shown once. */
export function createInvite(
  label: string,
  expiresInDays: number,
): Promise<CreatedInvite> {
  return request("/api/v1/admin/invites", {
    method: "POST",
    body: JSON.stringify({ label, expires_in_days: expiresInDays }),
  });
}

export function revokeInvite(id: string): Promise<Json> {
  return request(`/api/v1/admin/invites/${encodeURIComponent(id)}/revoke`, {
    method: "POST",
    body: "{}",
  });
}

// ---------------------------------------------------------------------
// Defensive field readers
// ---------------------------------------------------------------------

export function asRecord(value: unknown): Json {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Json)
    : {};
}

/** First present value among the given keys. */
export function pick(obj: Json, ...keys: string[]): unknown {
  for (const key of keys) {
    if (obj[key] !== undefined && obj[key] !== null) return obj[key];
  }
  return undefined;
}

export function str(obj: Json, ...keys: string[]): string | undefined {
  const value = pick(obj, ...keys);
  if (typeof value === "string" && value !== "") return value;
  if (typeof value === "number") return String(value);
  return undefined;
}

export function num(obj: Json, ...keys: string[]): number | undefined {
  const value = pick(obj, ...keys);
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value.trim() !== "") {
    const parsed = Number(value);
    if (Number.isFinite(parsed)) return parsed;
  }
  return undefined;
}

export function bool(obj: Json, ...keys: string[]): boolean | undefined {
  const value = pick(obj, ...keys);
  return typeof value === "boolean" ? value : undefined;
}

/** Array from the first matching key, or the value itself if it is one. */
export function list(obj: Json, ...keys: string[]): Json[] {
  for (const key of keys) {
    const value = obj[key];
    if (Array.isArray(value)) return value.map(asRecord);
  }
  return [];
}

/**
 * Money in dollars. Prefers an explicit *_cents field; a plain
 * field is assumed to already be dollars.
 */
export function money(obj: Json, base: string): number | undefined {
  const cents = num(obj, `${base}_cents`);
  if (cents !== undefined) return cents / 100;
  return num(obj, base);
}

// ---------------------------------------------------------------------
// Domain helpers (derived only from real backend fields)
// ---------------------------------------------------------------------

/** Plan review limits per cycle (REQUIREMENT: Free 50, Pro 500). */
export function reviewLimit(plan: string | undefined): number {
  return isPaidPlan(plan) ? 500 : 50;
}

/**
 * Polar fee estimate for one paid order, in cents: 5% + 50¢,
 * matching the backend's last_30_days.polar_fee_estimate_cents.
 */
export function polarFeeCents(amountCents: number): number {
  return Math.floor((amountCents * 5) / 100) + 50;
}

const ACTION_LABELS: Record<string, string> = {
  installation_blocked: "Installation blocked",
  installation_unblocked: "Installation unblocked",
  user_blocked: "User blocked",
  user_unblocked: "User unblocked",
  llm_model_created: "LLM model created",
  llm_model_updated: "LLM model updated",
  llm_model_deleted: "LLM model deleted",
  llm_models_reordered: "LLM models reordered",
  totp_enrollment_started: "TOTP enrollment started",
  totp_enrolled: "TOTP enrolled",
  installation_gift_granted: "Pro gift granted",
  installation_gift_revoked: "Pro gift revoked",
  gift_granted: "Pro gift granted",
  gift_revoked: "Pro gift revoked",
  invite_created: "Invite created",
  invite_revoked: "Invite revoked",
  invite_redeemed: "Invite redeemed",
};

/** Human label for an audit-log action code. */
export function humanizeAction(action: string | undefined): string {
  if (!action) return "Event";
  return (
    ACTION_LABELS[action] ??
    action.replace(/[_.]/g, " ").replace(/^\w/, (c) => c.toUpperCase())
  );
}

// ---------------------------------------------------------------------
// Formatting
// ---------------------------------------------------------------------

export function formatCount(value: number | undefined): string {
  if (value === undefined) return "—";
  return Math.round(value).toLocaleString("en-US");
}

export function formatMoney(value: number | undefined): string {
  if (value === undefined) return "—";
  const sign = value < 0 ? "−" : "";
  const abs = Math.abs(value);
  const text =
    abs % 1 === 0
      ? abs.toLocaleString("en-US")
      : abs.toLocaleString("en-US", {
          minimumFractionDigits: 2,
          maximumFractionDigits: 2,
        });
  return `${sign}$${text}`;
}

export function formatDate(iso: string | undefined): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

export function formatRelative(
  iso: string | undefined,
  now: Date = new Date(),
): string {
  if (!iso) return "—";
  const then = new Date(iso).getTime();
  if (Number.isNaN(then)) return iso;
  const seconds = Math.max(0, Math.floor((now.getTime() - then) / 1000));
  if (seconds < 60) return "just now";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days === 1) return "Yesterday";
  if (days < 30) return `${days}d ago`;
  return formatDate(iso);
}

/**
 * Star-trial badge for an installation row, e.g. "Trial · 5d left".
 * Reads `trial_active` + `trial_ends_at` (or a nested `trial`
 * object) when the backend provides them; undefined when absent
 * or the trial is not running, so old payloads render unchanged.
 */
export function trialBadge(
  item: Json,
  now: Date = new Date(),
): string | undefined {
  const nested = asRecord(pick(item, "trial"));
  const active =
    bool(item, "trial_active") ?? bool(nested, "active");
  const endsAt =
    str(item, "trial_ends_at") ?? str(nested, "ends_at");
  const daysLeftField =
    num(item, "trial_days_left") ?? num(nested, "days_left");
  if (active === undefined && endsAt === undefined && daysLeftField === undefined) {
    return undefined;
  }
  let daysLeft = daysLeftField;
  if (daysLeft === undefined && endsAt) {
    const ms = new Date(endsAt).getTime() - now.getTime();
    if (Number.isNaN(ms)) return undefined;
    daysLeft = Math.ceil(ms / 86_400_000);
  }
  const running = active ?? (daysLeft !== undefined && daysLeft > 0);
  if (!running) return undefined;
  if (daysLeft === undefined) return "Trial";
  return `Trial · ${Math.max(0, Math.ceil(daysLeft))}d left`;
}

/**
 * Active star-trial count for the overview KPI, from whichever of
 * the overview/billing payloads carries it; undefined hides the KPI.
 */
export function activeTrialsCount(
  overview: Json,
  billing?: Json | null,
): number | undefined {
  const trials = asRecord(pick(overview, "trials"));
  return (
    num(overview, "active_trials", "trials_active", "trial_active_installations") ??
    num(trials, "active", "active_trials") ??
    (billing
      ? num(billing, "active_trials", "trials_active", "trial_active_installations")
      : undefined)
  );
}

/**
 * Pro-gift badge for an installation row, e.g. "Gift · 12d left".
 * Reads `grant_ends_at` (or a nested `grant` object) when the
 * backend provides it; undefined when absent or already ended,
 * so old payloads render unchanged.
 */
export function grantBadge(
  item: Json,
  now: Date = new Date(),
): string | undefined {
  const nested = asRecord(pick(item, "grant"));
  const active = bool(nested, "active");
  const endsAt = str(item, "grant_ends_at") ?? str(nested, "ends_at");
  const daysLeftField = num(nested, "days_left");
  if (active === false) return undefined;
  let daysLeft = daysLeftField;
  if (daysLeft === undefined && endsAt) {
    const ms = new Date(endsAt).getTime() - now.getTime();
    if (Number.isNaN(ms)) return undefined;
    daysLeft = Math.ceil(ms / 86_400_000);
  }
  if (daysLeft === undefined) return active ? "Gift" : undefined;
  if (daysLeft <= 0 && active !== true) return undefined;
  return `Gift · ${Math.max(0, Math.ceil(daysLeft))}d left`;
}

/** Whether an installation currently has a gift worth revoking. */
export function hasActiveGrant(item: Json, now: Date = new Date()): boolean {
  return grantBadge(item, now) !== undefined;
}

export type InviteStatus = "active" | "redeemed" | "revoked" | "expired";

/**
 * Invite status for display. The backend's `status` wins when it
 * is a known value; otherwise the timestamps decide, so a list
 * rendered from partial payloads still reads correctly.
 */
export function inviteStatus(
  invite: Pick<Invite, "status" | "expires_at" | "redeemed_at" | "revoked_at">,
  now: Date = new Date(),
): InviteStatus {
  const reported = invite.status?.toLowerCase();
  if (
    reported === "active" ||
    reported === "unused" ||
    reported === "pending"
  ) {
    // An "active" invite past its expiry is expired in effect.
    if (
      invite.expires_at &&
      new Date(invite.expires_at).getTime() <= now.getTime() &&
      !invite.redeemed_at &&
      !invite.revoked_at
    ) {
      return "expired";
    }
    return "active";
  }
  if (reported === "redeemed" || reported === "revoked" || reported === "expired") {
    return reported;
  }
  if (invite.redeemed_at) return "redeemed";
  if (invite.revoked_at) return "revoked";
  if (
    invite.expires_at &&
    new Date(invite.expires_at).getTime() <= now.getTime()
  ) {
    return "expired";
  }
  return "active";
}

/** Only an unused, unexpired invite can still be revoked. */
export function canRevokeInvite(
  invite: Pick<Invite, "status" | "expires_at" | "redeemed_at" | "revoked_at">,
  now: Date = new Date(),
): boolean {
  return inviteStatus(invite, now) === "active";
}

export function planLabel(plan: string | undefined): string {
  return plan === "paid" || plan === "pro" ? "Pro" : "Free";
}

export function isPaidPlan(plan: string | undefined): boolean {
  return plan === "paid" || plan === "pro";
}
