import { describe, expect, it } from "vitest";

import { dashboardData } from "./mock-data";

describe("dashboardData", () => {
  it("keeps the free plan at two active repositories", () => {
    expect(dashboardData.repositories.filter((r) => r.active)).toHaveLength(2);
  });

  it("usage stays within the free limit", () => {
    expect(dashboardData.usage.used).toBeLessThanOrEqual(dashboardData.usage.limit);
  });
});
