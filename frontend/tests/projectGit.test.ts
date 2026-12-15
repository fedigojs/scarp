import { describe, expect, it } from "vitest";
import {
  effectiveGit,
  fetchDue,
  fetchUpdatedRefs,
  isOverridden,
  withProjectGit,
} from "../src/lib/git/projectGit";
import type { AppSettings } from "../bindings/scarp/internal/workspace/models";

function settings(over: Partial<AppSettings> = {}): AppSettings {
  return {
    gitAutoFetchMinutes: 5,
    gitBehindNotify: true,
    gitWatchedBranches: "main",
    gitCommitConvention: "",
    gitCommitRequireIssue: false,
    gitCommitIssuePattern: "",
    gitCleanupBases: "main, dev",
    gitCleanupStaleDays: 90,
    gitCleanupExclude: "",
    projectGit: {},
    ...over,
  } as AppSettings;
}

describe("per-project git settings", () => {
  it("uses the project's own value and the global one for the rest", () => {
    const s = settings({
      projectGit: { "/a": { autoFetchMinutes: 0, watchedBranches: "dev", behindNotify: false } },
    });
    const a = effectiveGit(s, "/a");
    expect(a.autoFetchMinutes).toBe(0); // 0 (off) is a real value, not "unset"
    expect(a.watchedBranches).toBe("dev");
    expect(a.behindNotify).toBe(false);
    expect(a.cleanupBases).toBe("main, dev");
    expect(effectiveGit(s, "/b").autoFetchMinutes).toBe(5);
    expect(effectiveGit(s, "").watchedBranches).toBe("main");
  });

  it("follows the global value until the project gets its own", () => {
    let s = settings();
    expect(isOverridden(s, "/a", "commitConvention")).toBe(false);
    s = settings({ gitCommitConvention: "warn" });
    expect(effectiveGit(s, "/a").commitConvention).toBe("warn");
    s = settings({ projectGit: withProjectGit(s.projectGit, "/a", "commitConvention", "") });
    expect(isOverridden(s, "/a", "commitConvention")).toBe(true);
    expect(effectiveGit({ ...s, gitCommitConvention: "block" }, "/a").commitConvention).toBe("");
  });

  it("removes a value and drops an entry left empty, without touching other projects", () => {
    let map = withProjectGit({}, "/a", "autoFetchMinutes", 10);
    map = withProjectGit(map, "/b", "watchedBranches", "dev");
    const before = map;
    map = withProjectGit(map, "/a", "autoFetchMinutes", null);
    expect(map["/a"]).toBeUndefined();
    expect(map["/b"]).toEqual({ watchedBranches: "dev" });
    expect(before["/a"]).toEqual({ autoFetchMinutes: 10 }); // the old map is not changed
  });
});

describe("fetchDue", () => {
  it("waits a full interval and never fetches when off", () => {
    expect(fetchDue(undefined, 5, 1_000_000)).toBe(false);
    expect(fetchDue(0, 5, 4 * 60_000)).toBe(false);
    expect(fetchDue(0, 5, 5 * 60_000)).toBe(true);
    expect(fetchDue(0, 0, 99 * 60_000)).toBe(false);
  });
});

describe("background fetch result", () => {
  // Most background fetches bring nothing; refreshing every open project after each one
  // spawned dozens of git processes every couple of minutes.
  it("reports no new refs when git printed nothing", () => {
    expect(fetchUpdatedRefs("Fetched all remotes")).toBe(false);
    expect(fetchUpdatedRefs("  Fetched all remotes\n")).toBe(false);
  });

  it("counts any git output as possibly new", () => {
    expect(fetchUpdatedRefs("From github.com:a/b\n   abc..def  main -> origin/main")).toBe(true);
    expect(fetchUpdatedRefs(" - [deleted]  (none) -> origin/old")).toBe(true);
    expect(fetchUpdatedRefs(undefined)).toBe(true);
  });
});
