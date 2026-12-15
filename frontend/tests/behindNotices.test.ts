import { describe, expect, it } from "vitest";
import {
  BehindTracker,
  parseWatchedBranches,
  resolveWatchedRefs,
} from "../src/lib/git/behindNotices";
import type { BranchInfo } from "../bindings/scarp/internal/git/models";

function br(name: string, isRemote = false): BranchInfo {
  return {
    name,
    fullName: isRemote ? `refs/remotes/${name}` : `refs/heads/${name}`,
    isCurrent: false,
    isRemote,
    upstream: "",
    ahead: 0,
    behind: 0,
    gone: false,
    mergedIntoHead: false,
    aheadOfHead: 0,
    hash: "abc",
    subject: "",
    commitTime: 0,
  };
}

describe("watched branches setting", () => {
  it("splits on commas and spaces, drops duplicates and option-like names", () => {
    expect(parseWatchedBranches(" main, dev  develop,,main --all")).toEqual([
      "main",
      "dev",
      "develop",
    ]);
    expect(parseWatchedBranches("")).toEqual([]);
  });
});

describe("resolveWatchedRefs", () => {
  const branches = [
    br("main"),
    br("feature"),
    br("origin/main", true),
    br("origin/dev", true),
    br("origin/feature", true),
    br("upstream/dev", true),
    br("staging"),
  ];
  const current = { branch: "feature", upstream: "origin/feature" };

  it("prefers the remote copy, from the current branch's remote", () => {
    expect(resolveWatchedRefs(["main", "dev"], branches, current)).toEqual([
      { name: "main", ref: "origin/main" },
      { name: "dev", ref: "origin/dev" },
    ]);
    expect(
      resolveWatchedRefs(["dev"], branches, { branch: "feature", upstream: "upstream/feature" }),
    ).toEqual([{ name: "dev", ref: "upstream/dev" }]);
  });

  it("falls back to a local branch and takes remote names as written", () => {
    expect(resolveWatchedRefs(["staging", "upstream/dev"], branches, current)).toEqual([
      { name: "staging", ref: "staging" },
      { name: "upstream/dev", ref: "upstream/dev" },
    ]);
  });

  it("leaves out missing branches, the current branch and its own upstream", () => {
    expect(resolveWatchedRefs(["develop", "feature", "origin/feature"], branches, current)).toEqual(
      [],
    );
  });

  it("does not compare with main while on main", () => {
    expect(
      resolveWatchedRefs(["main"], branches, { branch: "main", upstream: "origin/main" }),
    ).toEqual([]);
  });
});

describe("BehindTracker", () => {
  it("reports a count once, again only when it grows, and anew after catching up", () => {
    const t = new BehindTracker();
    expect(t.isNews("k", 0)).toBe(false);
    expect(t.isNews("k", 2)).toBe(true);
    expect(t.isNews("k", 2)).toBe(false);
    expect(t.isNews("k", 1)).toBe(false);
    expect(t.isNews("k", 3)).toBe(true);
    expect(t.isNews("k", 0)).toBe(false);
    expect(t.isNews("k", 1)).toBe(true);
  });

  it("keeps projects apart and forgets a closed one", () => {
    const t = new BehindTracker();
    expect(t.isNews("/a\0x", 2)).toBe(true);
    expect(t.isNews("/b\0x", 2)).toBe(true);
    t.forget("/a\0");
    expect(t.isNews("/a\0x", 2)).toBe(true);
    expect(t.isNews("/b\0x", 2)).toBe(false);
  });
});
