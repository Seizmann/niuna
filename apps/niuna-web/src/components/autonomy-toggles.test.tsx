import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

import { AutonomyToggles } from "./autonomy-toggles";
import { AUTONOMY_DEFAULTS } from "@/lib/autonomy";

function render(plan: "free" | "paid", settings = AUTONOMY_DEFAULTS) {
  return renderToStaticMarkup(
    <AutonomyToggles plan={plan} settings={settings} onChange={vi.fn()} />,
  );
}

describe("AutonomyToggles rendering", () => {
  it("renders all three toggles off by default", () => {
    const html = render("paid");
    for (const label of ["Auto-fix", "Auto-approve", "Auto-merge"]) {
      expect(html).toContain(`aria-label="${label}"`);
    }
    expect(html.match(/aria-checked="false"/g)).toHaveLength(3);
    expect(html).toContain("only comments by default");
  });

  it("reflects enabled settings", () => {
    const html = render("paid", {
      auto_fix: true,
      auto_approve: true,
      auto_merge: false,
    });
    expect(html.match(/aria-checked="true"/g)).toHaveLength(2);
    expect(html.match(/aria-checked="false"/g)).toHaveLength(1);
  });

  it("badges approve/merge as Pro and locks them on the free plan", () => {
    const html = render("free");
    expect(html.match(/dash-chip-pro/g)).toHaveLength(2);
    // Both Pro toggles disabled; auto-fix stays usable on free.
    expect(html.match(/disabled=""/g)).toHaveLength(2);
    expect(html).toContain("Pro feature");
    expect(html).toContain('href="/dashboard/billing"');
    expect(html).toContain("Upgrade to Pro");
  });

  it("does not lock or upsell on Pro", () => {
    const html = render("paid");
    expect(html).not.toContain("disabled=");
    expect(html).not.toContain("Upgrade to Pro");
    // Pro badges still explain the plan split.
    expect(html.match(/dash-chip-pro/g)).toHaveLength(2);
  });

  it("keeps a downgraded Pro toggle switchable off on free", () => {
    const html = render("free", {
      auto_fix: false,
      auto_approve: false,
      auto_merge: true,
    });
    // Only auto-approve is locked; auto-merge can be turned off.
    expect(html.match(/disabled=""/g)).toHaveLength(1);
    expect(html).toContain("currently on");
  });
});
