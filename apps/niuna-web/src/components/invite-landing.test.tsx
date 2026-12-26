import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { InviteLanding } from "./invite-landing";

describe("InviteLanding rendering", () => {
  it("offers 30 days of Pro and carries the invite code into sign-in", () => {
    const html = renderToStaticMarkup(
      <InviteLanding kind="invite" code="inv-42" />,
    );
    expect(html).toContain("You&#x27;ve been invited: 30 days of Pro");
    expect(html).toContain("Claim 30 days of Pro with GitHub");
    expect(html).toContain(
      "https://niuna-api.rexio.pro/api/v1/auth/github/start?return_to=%2Fdashboard&amp;invite=inv-42",
    );
  });

  it("carries the referral code into sign-in on /r links", () => {
    const html = renderToStaticMarkup(
      <InviteLanding kind="referral" code="abc123" />,
    );
    expect(html).toContain("A friend referred you");
    expect(html).toContain("Sign in with GitHub");
    expect(html).toContain("return_to=%2Fdashboard&amp;ref=abc123");
    expect(html).not.toContain("30 days of Pro");
  });
});
