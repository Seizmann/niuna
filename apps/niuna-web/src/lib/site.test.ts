import { describe, expect, it } from "vitest";

import { LEGAL_LINKS, NAV_LINKS, SITE, SUPPORT_EMAIL } from "./site";

describe("site", () => {
  it("names the product", () => {
    expect(SITE.name).toBe("RexiO Niuna");
  });

  it("states comment-only by default with opt-in autonomy", () => {
    expect(SITE.description).toContain("only comments by default");
    expect(SITE.description).toContain("opt-in");
    expect(SITE.description).not.toContain("never approves");
  });

  it("links Docs from the top nav and legal routes from the footer", () => {
    expect(NAV_LINKS).toContainEqual({ href: "/docs", label: "Docs" });
    expect(LEGAL_LINKS.map((l) => l.href)).toEqual(["/privacy", "/terms", "/refund"]);
  });

  it("uses the support email everywhere", () => {
    expect(SUPPORT_EMAIL).toBe("support@rexio.pro");
  });
});
