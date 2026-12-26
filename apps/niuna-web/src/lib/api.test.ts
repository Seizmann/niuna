import { afterEach, describe, expect, it, vi } from "vitest";

import {
  ApiError,
  apiBaseUrl,
  claimProTrial,
  fetchOverview,
  fetchReferral,
  formatRelativeTime,
  logout,
  patchRepository,
  planLabel,
  signInUrl,
} from "./api";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
});

function stubFetch(response: Response) {
  const fetchMock = vi.fn(async () => response);
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

describe("apiBaseUrl and signInUrl", () => {
  it("falls back to the production API origin", () => {
    vi.stubEnv("NEXT_PUBLIC_API_BASE_URL", "");
    expect(apiBaseUrl()).toBe("https://niuna-api.rexio.pro");
    expect(signInUrl()).toBe(
      "https://niuna-api.rexio.pro/api/v1/auth/github/start?return_to=%2Fdashboard",
    );
  });

  it("uses NEXT_PUBLIC_API_BASE_URL without a trailing slash", () => {
    vi.stubEnv("NEXT_PUBLIC_API_BASE_URL", "http://localhost:8080/");
    expect(apiBaseUrl()).toBe("http://localhost:8080");
    expect(signInUrl("/dashboard/billing")).toBe(
      "http://localhost:8080/api/v1/auth/github/start?return_to=%2Fdashboard%2Fbilling",
    );
  });

  it("carries referral and invite codes for the attribution cookie", () => {
    vi.stubEnv("NEXT_PUBLIC_API_BASE_URL", "");
    expect(signInUrl("/dashboard", { ref: "abc123" })).toBe(
      "https://niuna-api.rexio.pro/api/v1/auth/github/start?return_to=%2Fdashboard&ref=abc123",
    );
    expect(signInUrl("/dashboard", { invite: "inv 42/x" })).toBe(
      "https://niuna-api.rexio.pro/api/v1/auth/github/start?return_to=%2Fdashboard&invite=inv+42%2Fx",
    );
    // Empty attribution adds nothing.
    expect(signInUrl("/dashboard", { ref: null, invite: "" })).toBe(
      "https://niuna-api.rexio.pro/api/v1/auth/github/start?return_to=%2Fdashboard",
    );
  });
});

describe("dashboard requests", () => {
  it("fetches the overview with credentials included", async () => {
    const fetchMock = stubFetch(
      Response.json({ installation: null, installations: [] }),
    );
    await fetchOverview("inst-1");
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/dashboard/overview?installation_id=inst-1");
    expect(init.credentials).toBe("include");
  });

  it("sends the CSRF header and JSON body on PATCH", async () => {
    const fetchMock = stubFetch(Response.json({ repository: { id: "repo-1" } }));
    await patchRepository("repo-1", { enabled: false, language: "bn" });
    const [, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    const headers = new Headers(init.headers);
    expect(init.method).toBe("PATCH");
    expect(headers.get("X-Niuna-Request")).toBe("1");
    expect(headers.get("Content-Type")).toBe("application/json");
    expect(JSON.parse(init.body as string)).toEqual({
      enabled: false,
      language: "bn",
    });
  });

  it("sends the autonomy toggles in the PATCH body", async () => {
    const fetchMock = stubFetch(Response.json({ repository: { id: "repo-1" } }));
    await patchRepository("repo-1", {
      auto_fix: true,
      auto_approve: true,
      auto_merge: false,
    });
    const [, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(JSON.parse(init.body as string)).toEqual({
      auto_fix: true,
      auto_approve: true,
      auto_merge: false,
    });
  });

  it("flags the free-plan Pro gating error for the toast", async () => {
    stubFetch(
      Response.json(
        {
          error: {
            code: "pro_feature_required",
            message: "auto-approve and auto-merge are Pro features",
          },
        },
        { status: 403 },
      ),
    );
    const error = await patchRepository("repo-1", { auto_merge: true }).catch(
      (e: unknown) => e,
    );
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(403);
    expect((error as ApiError).isProFeatureRequired).toBe(true);
  });

  it("posts logout with the CSRF header", async () => {
    const fetchMock = stubFetch(Response.json({ status: "signed_out" }));
    await logout();
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/auth/logout");
    expect(new Headers(init.headers).get("X-Niuna-Request")).toBe("1");
  });

  it("maps backend errors to ApiError with status and code", async () => {
    stubFetch(
      Response.json(
        { error: { code: "unauthorized", message: "sign in" } },
        { status: 401 },
      ),
    );
    const error = await fetchOverview().catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(401);
    expect((error as ApiError).code).toBe("unauthorized");
    expect((error as ApiError).isUnauthorized).toBe(true);
  });

  it("maps network failures to ApiError", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => {
      throw new TypeError("fetch failed");
    }));
    const error = await fetchOverview().catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe("network_error");
  });
});

describe("referral", () => {
  it("fetches the referral state with credentials and installation id", async () => {
    const fetchMock = stubFetch(
      Response.json({
        code: "abc123",
        link: "https://niuna.rexio.pro/r/abc123",
        referred_count: 2,
        milestones_reached: 1,
        reward_days_this_month: 10,
        cap_days: 30,
        referrals: [
          { login: "octo", reviews_completed: 20, milestone_reached: true },
        ],
      }),
    );
    const result = await fetchReferral("inst-1");
    expect(result.referred_count).toBe(2);
    expect(result.cap_days).toBe(30);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/dashboard/referral?installation_id=inst-1");
    expect(init.credentials).toBe("include");
  });
});

describe("star trial claim", () => {
  it("posts the claim with the CSRF header and installation id", async () => {
    const fetchMock = stubFetch(
      Response.json({
        trial: {
          claimed_at: "2026-12-25T12:00:00Z",
          ends_at: "2027-01-01T12:00:00Z",
          active: true,
          days_left: 7,
        },
      }),
    );
    const result = await claimProTrial("inst-1");
    expect(result.trial.days_left).toBe(7);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/billing/trial/claim?installation_id=inst-1");
    expect(init.method).toBe("POST");
    expect(new Headers(init.headers).get("X-Niuna-Request")).toBe("1");
  });

  it("maps the flat star_required error with its repo_url", async () => {
    stubFetch(
      Response.json(
        { error: "star_required", repo_url: "https://github.com/Seizmann/niuna" },
        { status: 403 },
      ),
    );
    const error = await claimProTrial().catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe("star_required");
    expect((error as ApiError).isStarRequired).toBe(true);
    expect((error as ApiError).repoUrl).toBe("https://github.com/Seizmann/niuna");
  });

  it("maps flat 409 claim conflicts", async () => {
    stubFetch(Response.json({ error: "trial_already_claimed" }, { status: 409 }));
    const error = await claimProTrial().catch((e: unknown) => e);
    expect((error as ApiError).status).toBe(409);
    expect((error as ApiError).code).toBe("trial_already_claimed");
  });
});

describe("formatting", () => {
  it("formats relative times", () => {
    const now = new Date("2026-12-25T08:00:00Z");
    expect(formatRelativeTime("2026-12-25T07:59:30Z", now)).toBe("just now");
    expect(formatRelativeTime("2026-12-25T06:00:00Z", now)).toBe("2h ago");
    expect(formatRelativeTime("2026-12-24T08:00:00Z", now)).toBe("Yesterday");
    expect(formatRelativeTime("2026-12-23T08:00:00Z", now)).toBe("2 days ago");
  });

  it("labels plans", () => {
    expect(planLabel("paid")).toBe("Pro");
    expect(planLabel("free")).toBe("Free");
    expect(planLabel(null)).toBe("Free");
  });
});
