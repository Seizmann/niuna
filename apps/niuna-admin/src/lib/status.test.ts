import { describe, expect, it } from "vitest";

import { adminStatus } from "./status";

describe("adminStatus", () => {
  it("names the admin panel", () => {
    expect(adminStatus.title).toBe("RexiO Niuna Admin");
  });
});
