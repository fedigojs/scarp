import { describe, expect, it } from "vitest";
import type { WorktreeInfo } from "../bindings/scarp/internal/git/models";
import { openProjectRootFor, worktreeColor, worktreesByHead } from "../src/lib/git/worktreeView";

function wt(path: string, head: string, extra: Partial<WorktreeInfo> = {}): WorktreeInfo {
  return {
    path,
    head,
    branch: "",
    detached: false,
    bare: false,
    locked: false,
    lockReason: "",
    prunable: false,
    prunableReason: "",
    isMain: false,
    isCurrent: false,
    changes: 0,
    state: "normal",
    ...extra,
  };
}

describe("worktree view", () => {
  // Each project asks git for the list from its own side: only isCurrent differs. A tree must
  // get the same color in both projects' title bars, tabs and logs.
  it("gives a tree the same color whichever project lists it", () => {
    const fromMain = [
      wt("/dev/app", "a", { isMain: true, isCurrent: true }),
      wt("/dev/app-review", "b"),
      wt("/dev/app-agent", "c"),
    ];
    const fromReview = fromMain.map((w) => ({ ...w, isCurrent: w.path === "/dev/app-review" }));
    for (const i of [0, 1, 2]) {
      expect(worktreeColor(fromReview, fromReview[i])).toBe(worktreeColor(fromMain, fromMain[i]));
    }
    expect(worktreeColor(fromMain, fromMain[1])).not.toBe(worktreeColor(fromMain, fromMain[2]));
    expect(worktreeColor(fromMain, fromMain[0])).not.toBe(worktreeColor(fromMain, fromMain[1]));
  });

  // Opening a worktree that already has a tab must switch to it, not open it twice.
  it("finds the open project of a worktree despite a trailing slash", () => {
    const roots = ["/dev/app", "/dev/app-review/"];
    expect(openProjectRootFor(roots, wt("/dev/app-review", "b"))).toBe("/dev/app-review/");
    expect(openProjectRootFor(roots, wt("/dev/app-rev", "b"))).toBeUndefined();
  });

  it("labels commits only when there is more than one tree, skipping missing ones", () => {
    expect(worktreesByHead([wt("/dev/app", "a", { isMain: true })]).size).toBe(0);
    const map = worktreesByHead([
      wt("/dev/app", "a", { isMain: true }),
      wt("/dev/app-review", "a"),
      wt("/dev/gone", "c", { prunable: true }),
    ]);
    expect(map.get("a")?.map((w) => w.path)).toEqual(["/dev/app", "/dev/app-review"]);
    expect(map.has("c")).toBe(false);
  });
});
