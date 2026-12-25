import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

import type { Plan, TrialState } from "@/lib/api";
import { TrialCard } from "./trial-card";

function render(plan: Plan, trial: TrialState | undefined) {
  return renderToStaticMarkup(
    <TrialCard
      plan={plan}
      trial={trial}
      installationId="inst-1"
      checkoutAvailable
      checkoutBusy={false}
      onUpgrade={vi.fn()}
      onClaimed={vi.fn()}
    />,
  );
}

const eligible: TrialState = {
  eligible: true,
  claimed_at: null,
  ends_at: null,
  active: false,
  days_left: 0,
};

describe("TrialCard rendering", () => {
  it("renders nothing without a trial field (old backend)", () => {
    expect(render("free", undefined)).toBe("");
  });

  it("shows the two-step star-then-claim flow when eligible", () => {
    const html = render("free", eligible);
    expect(html).toContain("7 days of Pro, free");
    expect(html).toContain("Star Seizmann/niuna on GitHub");
    expect(html).toContain('href="https://github.com/Seizmann/niuna"');
    expect(html).toContain('target="_blank"');
    expect(html).toContain("Claim 7-day Pro trial");
    expect(html).toContain("No card required");
  });

  it("shows the countdown and upgrade CTA while active", () => {
    const html = render("free", {
      eligible: false,
      claimed_at: "2026-12-25T12:00:00Z",
      ends_at: "2027-01-01T12:00:00Z",
      active: true,
      days_left: 5,
    });
    expect(html).toContain("Pro trial active — 5 days left, ends 1 Jan 2027");
    expect(html).toContain("Trial · 5 days left");
    expect(html).toContain("Upgrade to Pro");
    expect(html).not.toContain("Claim 7-day Pro trial");
  });

  it("shows the ended state with an upgrade CTA after expiry", () => {
    const html = render("free", {
      eligible: false,
      claimed_at: "2026-12-01T12:00:00Z",
      ends_at: "2026-12-08T12:00:00Z",
      active: false,
      days_left: 0,
    });
    expect(html).toContain("Trial ended");
    expect(html).toContain("ended 8 Dec 2026");
    expect(html).toContain("Upgrade to Pro");
  });

  it("acknowledges Pro users instead of offering a trial", () => {
    const html = render("paid", eligible);
    expect(html).toContain("You&#x27;re on Pro");
    expect(html).not.toContain("Claim 7-day Pro trial");
  });
});
