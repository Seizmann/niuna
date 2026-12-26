import { describe, expect, it } from "vitest";

import type { Installation } from "./api";
import {
  activeGrant,
  grantDaysLabel,
  milestoneProgress,
  referralLink,
} from "./referral";

const installation: Installation = {
  id: "inst-1",
  github_installation_id: 42,
  account_login: "octo",
  account_type: "user",
  plan: "free",
  status: "active",
  role: "owner",
  active_repositories: 1,
};

describe("milestoneProgress", () => {
  it("clamps reviews to the 20-review milestone", () => {
    expect(milestoneProgress(0)).toBe(0);
    expect(milestoneProgress(12)).toBe(12);
    expect(milestoneProgress(20)).toBe(20);
    expect(milestoneProgress(57)).toBe(20);
    expect(milestoneProgress(-3)).toBe(0);
    expect(milestoneProgress(Number.NaN)).toBe(0);
  });
});

describe("referralLink", () => {
  it("prefers the backend link and falls back to the code", () => {
    expect(
      referralLink({ code: "abc", link: "https://niuna.rexio.pro/r/abc" }),
    ).toBe("https://niuna.rexio.pro/r/abc");
    expect(referralLink({ code: "a b", link: "" })).toBe(
      "https://niuna.rexio.pro/r/a%20b",
    );
  });
});

describe("grantDaysLabel", () => {
  it("labels remaining gift days", () => {
    expect(grantDaysLabel(0)).toBe("Ends today");
    expect(grantDaysLabel(1)).toBe("1 day left");
    expect(grantDaysLabel(12)).toBe("12 days left");
  });
});

describe("activeGrant", () => {
  const now = new Date("2026-12-26T12:00:00Z");

  it("returns the payload grant only while active", () => {
    const grant = { active: true, ends_at: "2027-01-25T12:00:00Z", days_left: 30 };
    expect(activeGrant(grant, installation, now)).toBe(grant);
    expect(
      activeGrant({ ...grant, active: false }, installation, now),
    ).toBeNull();
  });

  it("falls back to a future installation.grant_ends_at", () => {
    const withGrant = { ...installation, grant_ends_at: "2027-01-05T12:00:00Z" };
    expect(activeGrant(undefined, withGrant, now)).toEqual({
      active: true,
      ends_at: "2027-01-05T12:00:00Z",
      days_left: 10,
    });
    expect(
      activeGrant(null, { ...installation, grant_ends_at: "2026-12-01T12:00:00Z" }, now),
    ).toBeNull();
    expect(activeGrant(undefined, installation, now)).toBeNull();
    expect(activeGrant(undefined, null, now)).toBeNull();
  });
});
