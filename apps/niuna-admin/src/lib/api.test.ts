import { describe, expect, it, vi } from "vitest";

import {
  ApiError,
  activeTrialsCount,
  canRevokeInvite,
  createInvite,
  fetchAdminOverview,
  fetchInstallations,
  fetchInvites,
  fetchUsers,
  formatMoney,
  giftInstallation,
  grantBadge,
  humanizeAction,
  inviteStatus,
  list,
  money,
  num,
  polarFeeCents,
  reviewLimit,
  revokeInstallationGift,
  revokeInvite,
  setInstallationBlocked,
  signInUrl,
  str,
  trialBadge,
  type Invite,
} from "./api";
import { routeFromHash } from "./route";

function stubFetch(response: Response) {
  const fetchMock = vi.fn(async () => response);
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

describe("signInUrl", () => {
  it("uses the backend GitHub start route and returns to the console", () => {
    expect(signInUrl()).toBe(
      "https://niuna-api.rexio.pro/api/v1/auth/github/start?return_to=%2Fconsole",
    );
  });
});

describe("request", () => {
  it("fetches the admin overview with credentials included", async () => {
    const fetchMock = stubFetch(
      Response.json({ installations: { total: 3 } }),
    );
    await fetchAdminOverview();
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/admin/overview");
    expect(init.credentials).toBe("include");
  });

  it("sends list filters with the backend's q/plan/status params", async () => {
    const fetchMock = stubFetch(Response.json({ items: [], total: 0 }));
    await fetchInstallations({ q: "acme", plan: "paid", page: 2 });
    await fetchUsers({ q: "octo", status: "blocked" });
    const [installationsUrl] = fetchMock.mock.calls[0] as unknown as [string];
    const [usersUrl] = fetchMock.mock.calls[1] as unknown as [string];
    expect(installationsUrl).toContain("q=acme");
    expect(installationsUrl).toContain("plan=paid");
    expect(installationsUrl).toContain("page=2");
    expect(usersUrl).toContain("q=octo");
    expect(usersUrl).toContain("status=blocked");
  });

  it("sends the CSRF header and an empty JSON body on block", async () => {
    const fetchMock = stubFetch(
      Response.json({ installation: { id: "inst-1", status: "blocked" } }),
    );
    await setInstallationBlocked("inst-1", true);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/admin/installations/inst-1/block");
    expect(new Headers(init.headers).get("X-Niuna-Request")).toBe("1");
    expect(init.body).toBe("{}");
  });

  it("parses the object error shape and flags totp_required", async () => {
    stubFetch(
      Response.json(
        {
          error: {
            code: "totp_required",
            message: "verify your authenticator code to continue",
          },
        },
        { status: 403 },
      ),
    );
    const err = await fetchAdminOverview().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).isTotpRequired).toBe(true);
    expect((err as ApiError).isTotpNotEnrolled).toBe(false);
  });

  it("flags totp_not_enrolled (409) separately from totp_required", async () => {
    stubFetch(
      Response.json(
        { error: { code: "totp_not_enrolled", message: "start enrollment" } },
        { status: 409 },
      ),
    );
    const err = await fetchAdminOverview().catch((e: unknown) => e);
    expect((err as ApiError).isTotpNotEnrolled).toBe(true);
    expect((err as ApiError).isTotpRequired).toBe(false);
  });

  it("carries locked_until from a totp_locked error", async () => {
    stubFetch(
      Response.json(
        {
          error: {
            code: "totp_locked",
            message: "too many incorrect codes; try again later",
            locked_until: "2026-12-25T12:15:00Z",
          },
        },
        { status: 429 },
      ),
    );
    const err = await fetchAdminOverview().catch((e: unknown) => e);
    expect((err as ApiError).code).toBe("totp_locked");
    expect((err as ApiError).lockedUntil).toBe("2026-12-25T12:15:00Z");
  });
});

describe("field readers", () => {
  it("reads exact backend fields, including *_cents money", () => {
    const root = {
      installations: { total: 12 },
      mrr_cents: 243900,
      items: [{ account_login: "acme" }],
    };
    expect(num(root.installations, "total")).toBe(12);
    expect(money(root, "mrr")).toBe(2439);
    expect(list(root, "items")[0]).toEqual({ account_login: "acme" });
    expect(str({ login: "octo" }, "login")).toBe("octo");
    expect(num({}, "missing")).toBeUndefined();
  });

  it("formats money and missing values", () => {
    expect(formatMoney(2439)).toBe("$2,439");
    expect(formatMoney(8.5)).toBe("$8.50");
    expect(formatMoney(undefined)).toBe("—");
  });
});

describe("domain helpers", () => {
  it("matches the backend Polar fee estimate (5% + 50c, truncated)", () => {
    expect(polarFeeCents(900)).toBe(95);
    expect(polarFeeCents(999)).toBe(99);
    expect(polarFeeCents(0)).toBe(50);
  });

  it("knows the plan review limits", () => {
    expect(reviewLimit("free")).toBe(50);
    expect(reviewLimit("paid")).toBe(500);
    expect(reviewLimit(undefined)).toBe(50);
  });

  it("humanizes audit actions and Polar event types", () => {
    expect(humanizeAction("installation_blocked")).toBe("Installation blocked");
    expect(humanizeAction("llm_models_reordered")).toBe("LLM models reordered");
    expect(humanizeAction("order.paid")).toBe("Order paid");
    expect(humanizeAction(undefined)).toBe("Event");
  });
});

describe("routeFromHash", () => {
  it("maps hashes to routes with an overview fallback", () => {
    expect(routeFromHash("#/installations")).toBe("installations");
    expect(routeFromHash("#/models")).toBe("models");
    expect(routeFromHash("#/invites")).toBe("invites");
    expect(routeFromHash("")).toBe("overview");
    expect(routeFromHash("#/nope")).toBe("overview");
  });
});

describe("star trial helpers", () => {
  const now = new Date("2026-12-25T12:00:00Z");

  it("badges a running trial from trial_active/trial_ends_at", () => {
    expect(
      trialBadge(
        { trial_active: true, trial_ends_at: "2026-12-30T12:00:00Z" },
        now,
      ),
    ).toBe("Trial · 5d left");
    expect(trialBadge({ trial: { active: true, days_left: 7 } }, now)).toBe(
      "Trial · 7d left",
    );
    // trial_ends_at alone (no active flag) still badges while future.
    expect(trialBadge({ trial_ends_at: "2027-01-01T12:00:00Z" }, now)).toBe(
      "Trial · 7d left",
    );
  });

  it("hides the badge when absent or expired (old payloads unchanged)", () => {
    expect(trialBadge({}, now)).toBeUndefined();
    expect(
      trialBadge(
        { trial_active: false, trial_ends_at: "2026-12-01T12:00:00Z" },
        now,
      ),
    ).toBeUndefined();
    expect(trialBadge({ trial_ends_at: "2026-12-01T12:00:00Z" }, now)).toBeUndefined();
  });

  it("reads the active-trials KPI count wherever it is reported", () => {
    expect(activeTrialsCount({ active_trials: 4 })).toBe(4);
    expect(activeTrialsCount({ trials: { active: 2 } })).toBe(2);
    expect(activeTrialsCount({}, { active_trials: 3 })).toBe(3);
    expect(activeTrialsCount({})).toBeUndefined();
    expect(activeTrialsCount({}, null)).toBeUndefined();
  });
});

describe("pro gifts", () => {
  it("posts gift days and reason with the CSRF header", async () => {
    const fetchMock = stubFetch(Response.json({ installation: { id: "inst-1" } }));
    await giftInstallation("inst-1", 30, "Launch-week thank-you");
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/admin/installations/inst-1/gift");
    expect(init.method).toBe("POST");
    expect(new Headers(init.headers).get("X-Niuna-Request")).toBe("1");
    expect(JSON.parse(init.body as string)).toEqual({
      days: 30,
      reason: "Launch-week thank-you",
    });
  });

  it("posts the revoke reason to gift/revoke", async () => {
    const fetchMock = stubFetch(Response.json({ installation: { id: "inst-1" } }));
    await revokeInstallationGift("inst-1", "Wrong installation");
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/admin/installations/inst-1/gift/revoke");
    expect(JSON.parse(init.body as string)).toEqual({ reason: "Wrong installation" });
  });

  it("badges an active gift from grant_ends_at or a nested grant", () => {
    const now = new Date("2026-12-26T12:00:00Z");
    expect(grantBadge({ grant_ends_at: "2027-01-07T12:00:00Z" }, now)).toBe(
      "Gift · 12d left",
    );
    expect(
      grantBadge({ grant: { active: true, ends_at: null, days_left: 30 } }, now),
    ).toBe("Gift · 30d left");
    expect(grantBadge({}, now)).toBeUndefined();
    expect(grantBadge({ grant_ends_at: "2026-12-01T12:00:00Z" }, now)).toBeUndefined();
    expect(
      grantBadge({ grant: { active: false, ends_at: "2027-01-07T12:00:00Z" } }, now),
    ).toBeUndefined();
  });
});

describe("invites", () => {
  const base: Invite = {
    id: "inv-1",
    label: "Meetup speaker",
    expires_at: "2027-01-25T12:00:00Z",
    redeemed_at: null,
    redeemed_by_login: null,
    revoked_at: null,
    created_at: "2026-12-26T12:00:00Z",
    status: "active",
  };
  const now = new Date("2026-12-26T12:00:00Z");

  it("lists, creates and revokes invites on the admin endpoints", async () => {
    const fetchMock = stubFetch(Response.json({ invites: [base] }));
    const listed = await fetchInvites();
    expect(listed.invites[0]?.label).toBe("Meetup speaker");

    stubFetch(
      Response.json({
        id: "inv-2",
        label: "Meetup speaker",
        code: "code-2",
        link: "https://niuna.rexio.pro/invite/code-2",
        expires_at: "2027-01-25T12:00:00Z",
      }),
    );
    const created = await createInvite("Meetup speaker", 30);
    expect(created.link).toContain("/invite/code-2");

    const revokeMock = stubFetch(Response.json({ status: "revoked" }));
    await revokeInvite("inv-1");
    const [revokeUrl, revokeInit] = revokeMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ];
    expect(revokeUrl).toContain("/api/v1/admin/invites/inv-1/revoke");
    expect(new Headers(revokeInit.headers).get("X-Niuna-Request")).toBe("1");
    expect(fetchMock).toHaveBeenCalled();
  });

  it("sends label and expires_in_days on create", async () => {
    const fetchMock = stubFetch(
      Response.json({ id: "inv-2", label: "L", code: "c", link: "l", expires_at: null }),
    );
    await createInvite("L", 7);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/admin/invites");
    expect(JSON.parse(init.body as string)).toEqual({
      label: "L",
      expires_in_days: 7,
    });
  });

  it("derives status and revokability from status and timestamps", () => {
    expect(inviteStatus(base, now)).toBe("active");
    expect(canRevokeInvite(base, now)).toBe(true);
    expect(
      inviteStatus({ ...base, status: "redeemed", redeemed_at: "2026-12-26T13:00:00Z" }, now),
    ).toBe("redeemed");
    expect(canRevokeInvite({ ...base, status: "redeemed" }, now)).toBe(false);
    expect(inviteStatus({ ...base, status: "", revoked_at: "2026-12-26T13:00:00Z" }, now)).toBe(
      "revoked",
    );
    // Reported active but past expiry reads as expired and cannot revoke.
    const stale = { ...base, expires_at: "2026-12-20T12:00:00Z" };
    expect(inviteStatus(stale, now)).toBe("expired");
    expect(canRevokeInvite(stale, now)).toBe(false);
  });
});
