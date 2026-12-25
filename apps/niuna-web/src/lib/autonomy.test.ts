import { describe, expect, it } from "vitest";

import {
  AUTONOMY_DEFAULTS,
  AUTONOMY_TOGGLES,
  autonomyToggle,
  autonomyToggleAction,
  isAutonomyLocked,
} from "./autonomy";

describe("autonomy defaults and catalogue", () => {
  it("defaults every toggle off (comment-only by default)", () => {
    expect(AUTONOMY_DEFAULTS).toEqual({
      auto_fix: false,
      auto_approve: false,
      auto_merge: false,
    });
  });

  it("marks auto-fix free and approve/merge Pro only", () => {
    expect(autonomyToggle("auto_fix").proOnly).toBe(false);
    expect(autonomyToggle("auto_approve").proOnly).toBe(true);
    expect(autonomyToggle("auto_merge").proOnly).toBe(true);
    expect(AUTONOMY_TOGGLES.map((toggle) => toggle.key)).toEqual([
      "auto_fix",
      "auto_approve",
      "auto_merge",
    ]);
  });

  it("describes the conditions and safety bounds", () => {
    expect(autonomyToggle("auto_fix").description).toContain(
      "counts as 1 review",
    );
    expect(autonomyToggle("auto_fix").description).toContain(
      "at most 3 attempts",
    );
    expect(autonomyToggle("auto_approve").description).toContain(
      "no Critical or Warning",
    );
    expect(autonomyToggle("auto_merge").description).toContain(
      "all CI checks pass",
    );
    expect(autonomyToggle("auto_merge").description).toContain(
      "Branch protection is never bypassed",
    );
  });
});

describe("Pro gating", () => {
  it("locks approve/merge on the free plan while off", () => {
    expect(isAutonomyLocked("free", "auto_approve", false)).toBe(true);
    expect(isAutonomyLocked("free", "auto_merge", false)).toBe(true);
    expect(autonomyToggleAction("free", "auto_approve", false)).toEqual({
      type: "locked",
    });
    expect(autonomyToggleAction("free", "auto_merge", false)).toEqual({
      type: "locked",
    });
  });

  it("never locks auto-fix, and never locks Pro", () => {
    expect(isAutonomyLocked("free", "auto_fix", false)).toBe(false);
    expect(isAutonomyLocked("paid", "auto_approve", false)).toBe(false);
    expect(isAutonomyLocked("paid", "auto_merge", false)).toBe(false);
  });

  it("still lets a downgraded repository turn a Pro toggle off", () => {
    expect(isAutonomyLocked("free", "auto_merge", true)).toBe(false);
    expect(autonomyToggleAction("free", "auto_merge", true)).toEqual({
      type: "set",
      value: false,
    });
  });
});

describe("confirmation before enabling", () => {
  it("asks before enabling approve and merge on Pro", () => {
    expect(autonomyToggleAction("paid", "auto_approve", false)).toEqual({
      type: "confirm",
      value: true,
    });
    expect(autonomyToggleAction("paid", "auto_merge", false)).toEqual({
      type: "confirm",
      value: true,
    });
  });

  it("explains the consequence in the confirm copy", () => {
    expect(autonomyToggle("auto_approve").confirmBody).toContain(
      "will approve pull requests",
    );
    expect(autonomyToggle("auto_merge").confirmBody).toContain(
      "will merge pull requests",
    );
    expect(autonomyToggle("auto_merge").confirmBody).toContain(
      "no human needs to press the merge button",
    );
  });

  it("does not ask for auto-fix or for disabling", () => {
    expect(autonomyToggleAction("free", "auto_fix", false)).toEqual({
      type: "set",
      value: true,
    });
    expect(autonomyToggleAction("paid", "auto_approve", true)).toEqual({
      type: "set",
      value: false,
    });
    expect(autonomyToggleAction("paid", "auto_merge", true)).toEqual({
      type: "set",
      value: false,
    });
  });
});
