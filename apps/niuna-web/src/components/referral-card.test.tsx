import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

import { ApiError, type ReferralResponse } from "@/lib/api";
import { GrantBanner, ReferralCard } from "./referral-card";

const data: ReferralResponse = {
  code: "abc123",
  link: "https://niuna.rexio.pro/r/abc123",
  referred_count: 3,
  milestones_reached: 1,
  reward_days_this_month: 10,
  cap_days: 30,
  referrals: [
    { login: "octo", reviews_completed: 24, milestone_reached: true },
    { login: "hubot", reviews_completed: 12, milestone_reached: false },
  ],
};

function renderCard(overrides: Partial<Parameters<typeof ReferralCard>[0]> = {}) {
  return renderToStaticMarkup(
    <ReferralCard
      data={data}
      loading={false}
      error={null}
      onRetry={vi.fn()}
      {...overrides}
    />,
  );
}

describe("ReferralCard rendering", () => {
  it("shows the link, counts, cap and per-referral progress", () => {
    const html = renderCard();
    expect(html).toContain("Refer friends, earn Pro days");
    expect(html).toContain('value="https://niuna.rexio.pro/r/abc123"');
    expect(html).toContain("Copy link");
    expect(html).toContain("1 milestone reached");
    expect(html).toContain("Reward days this month");
    expect(html).toContain("10");
    expect(html).toContain("/ 30");
    // Progress clamps at the 20-review milestone.
    expect(html).toContain("@octo");
    expect(html).toContain("20 of 20 reviews completed");
    expect(html).toContain("Milestone reached");
    expect(html).toContain("@hubot");
    expect(html).toContain("12 of 20 reviews completed");
    expect(html).toContain("In progress");
  });

  it("shows the empty state before any referral joins", () => {
    const html = renderCard({
      data: { ...data, referred_count: 0, milestones_reached: 0, referrals: [] },
    });
    expect(html).toContain("No referrals yet");
    expect(html).not.toContain("milestone reached</span>");
  });

  it("keeps billing usable when the referral request fails", () => {
    const html = renderCard({
      data: null,
      error: new ApiError(500, "boom", "Referral service is down."),
    });
    expect(html).toContain("Referrals could not load");
    expect(html).toContain("Try again");
  });
});

describe("GrantBanner rendering", () => {
  it("banners an active Pro gift with its end date", () => {
    const html = renderToStaticMarkup(
      <GrantBanner
        grant={{ active: true, ends_at: "2027-01-25T12:00:00Z", days_left: 30 }}
      />,
    );
    expect(html).toContain("Pro gift until 25 Jan 2027");
    expect(html).toContain("30 days left");
  });

  it("renders nothing without an active grant", () => {
    expect(renderToStaticMarkup(<GrantBanner grant={null} />)).toBe("");
    expect(
      renderToStaticMarkup(
        <GrantBanner grant={{ active: false, ends_at: null, days_left: 0 }} />,
      ),
    ).toBe("");
  });
});
