import { describe, expect, it } from "vitest";

import type { TrialState } from "./api";
import { trialCardState, trialDaysLabel } from "./trial";

const base: TrialState = {
  eligible: true,
  claimed_at: null,
  ends_at: null,
  active: false,
  days_left: 0,
};

describe("trialCardState", () => {
  it("hides the card when the trial field is absent (old backend)", () => {
    expect(trialCardState("free", undefined)).toBe("hidden");
    expect(trialCardState("free", null)).toBe("hidden");
  });

  it("is eligible for a free installation that never claimed", () => {
    expect(trialCardState("free", base)).toBe("eligible");
  });

  it("is active while the trial runs, even though the stored plan is free", () => {
    expect(
      trialCardState("free", {
        ...base,
        eligible: false,
        claimed_at: "2026-12-25T00:00:00Z",
        ends_at: "2027-01-01T00:00:00Z",
        active: true,
        days_left: 7,
      }),
    ).toBe("active");
  });

  it("is expired after a claimed trial ends", () => {
    expect(
      trialCardState("free", {
        ...base,
        eligible: false,
        claimed_at: "2026-12-01T00:00:00Z",
        ends_at: "2026-12-08T00:00:00Z",
      }),
    ).toBe("expired");
  });

  it("shows the paid state for Pro, whatever the trial history", () => {
    expect(trialCardState("paid", base)).toBe("paid");
    expect(
      trialCardState("paid", { ...base, active: true, days_left: 3 }),
    ).toBe("paid");
  });
});

describe("trialDaysLabel", () => {
  it("pluralizes and clamps", () => {
    expect(trialDaysLabel(7)).toBe("7 days left");
    expect(trialDaysLabel(1)).toBe("1 day left");
    expect(trialDaysLabel(0)).toBe("Ends today");
    expect(trialDaysLabel(-2)).toBe("Ends today");
  });
});
