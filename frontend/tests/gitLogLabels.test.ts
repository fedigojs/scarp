import { describe, expect, it } from "vitest";
import type { CommitRef, WorktreeInfo } from "../bindings/scarp/internal/git/models";
import { branchPinKey, renamePin } from "../src/lib/git/branchPins";
import { logDate, refLabels } from "../src/lib/git/commitRefs";

const ref = (name: string, kind: string): CommitRef => ({ name, kind });

describe("refLabels", () => {
  it("joins a local branch with its remotes but never hides another branch", () => {
    const labels = refLabels([
      ref("origin/dev", "remote"),
      ref("dev", "local"),
      ref("origin/cencus/est", "remote"),
      ref("cencus/est", "head"),
      ref("upstream/feature", "remote"),
      ref("v1.0", "tag"),
    ]);
    expect(labels.map((l) => l.text)).toEqual([
      "origin & cencus/est",
      "origin & dev",
      "upstream/feature",
      "v1.0",
    ]);
    // Every ref is still reachable from some label (the tooltip lists them).
    expect(labels.flatMap((l) => l.refs)).toHaveLength(6);
  });

  it("does not join a remote whose branch only ends with the same name", () => {
    const labels = refLabels([ref("est", "local"), ref("origin/cencus/est", "remote")]);
    expect(labels.map((l) => l.text)).toEqual(["est", "origin/cencus/est"]);
  });
});

describe("logDate", () => {
  it("uses calendar days, across a month boundary", () => {
    const now = new Date(2026, 11, 1, 0, 30); // 1 Dec, 00:30
    expect(logDate(new Date(2026, 11, 1, 0, 5).toISOString(), now)).toBe("Today 00:05");
    expect(logDate(new Date(2026, 10, 30, 23, 50).toISOString(), now)).toBe("Yesterday 23:50");
    expect(logDate(new Date(2026, 10, 29, 23, 50).toISOString(), now)).toBe("29.11.2026, 23:50");
  });
});

describe("branch pins", () => {
  it("moves a pin with the renamed branch and keeps its place", () => {
    const pins = ["refs/heads/a", "refs/remotes/origin/old", "refs/heads/old", "refs/heads/z"];
    expect(renamePin(pins, "old", "new")).toEqual([
      "refs/heads/a",
      "refs/remotes/origin/old",
      "refs/heads/new",
      "refs/heads/z",
    ]);
  });

  it("shares pins between worktrees of one repository", () => {
    const wts = [
      { path: "/dev/app", isMain: true, bare: false },
      { path: "/dev/app-wt", isMain: false, bare: false },
    ] as WorktreeInfo[];
    expect(branchPinKey(wts, "/dev/app-wt")).toBe("/dev/app");
    expect(branchPinKey([], "/dev/mono/backend")).toBe("/dev/mono/backend");
  });
});
