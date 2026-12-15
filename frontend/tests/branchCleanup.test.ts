import { describe, expect, it } from "vitest";
import {
  cleanupGroup,
  groupCleanup,
  lossWarning,
  selectedByDefault,
} from "../src/lib/git/branchCleanup";
import type { CleanupBranch } from "../bindings/scarp/internal/git/models";

function b(name: string, over: Partial<CleanupBranch> = {}): CleanupBranch {
  return {
    name,
    hash: "h",
    subject: "",
    author: "",
    commitTime: 100,
    upstream: "",
    mergedInto: "",
    gone: false,
    stale: false,
    unmerged: 0,
    ...over,
  };
}

describe("branch cleanup", () => {
  it("ticks only branches whose deletion loses no commit", () => {
    expect(selectedByDefault(b("m", { mergedInto: "origin/main" }))).toBe(true);
    expect(selectedByDefault(b("g", { gone: true }))).toBe(true);
    expect(selectedByDefault(b("g2", { gone: true, unmerged: 2 }))).toBe(false);
    expect(selectedByDefault(b("s", { stale: true, unmerged: 5 }))).toBe(false);
    expect(selectedByDefault(b("s0", { stale: true }))).toBe(false);
  });

  it("puts a branch that fits several groups under merged", () => {
    expect(cleanupGroup(b("x", { mergedInto: "main", gone: true, stale: true }))).toBe("merged");
    expect(cleanupGroup(b("y", { gone: true, stale: true }))).toBe("gone");
  });

  it("groups in a fixed order, oldest first, and drops empty groups", () => {
    const g = groupCleanup([
      b("s", { stale: true, commitTime: 5 }),
      b("m2", { mergedInto: "main", commitTime: 9 }),
      b("m1", { mergedInto: "main", commitTime: 1 }),
    ]);
    expect(g.map((x) => x.group)).toEqual(["merged", "stale"]);
    expect(g[0].items.map((x) => x.name)).toEqual(["m1", "m2"]);
  });

  it("warns about commits that would be lost, and only then", () => {
    expect(lossWarning([b("m", { mergedInto: "main" })])).toBe("");
    const w = lossWarning([
      b("a", { stale: true, unmerged: 2 }),
      b("c", { gone: true, unmerged: 1 }),
    ]);
    expect(w).toContain("a, c: 3 commits");
  });
});
