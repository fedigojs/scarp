import { describe, expect, it } from "vitest";
import { applyTabOrder, moveTab, projectsToClose, slotAfterGroup } from "../src/lib/state/tabOrder";

const id = (s: string) => s;

describe("tab order", () => {
  // Projects open and close between restarts: the saved order must still apply
  // to the ones that are left, and new ones must not jump in front.
  it("applies a saved order to a changed set of tabs", () => {
    const open = ["/a", "/new1", "/c", "ssh://box/srv", "/new2"];
    const order = ["/c", "/gone", "ssh://box/srv", "/a"];
    expect(applyTabOrder(open, id, order, [])).toEqual([
      "/c",
      "ssh://box/srv",
      "/a",
      "/new1",
      "/new2",
    ]);
  });

  it("puts pinned tabs first, even ones missing from the saved order", () => {
    const open = ["/a", "/b", "/c", "/d"];
    expect(applyTabOrder(open, id, ["/b", "/a"], ["/d", "/a"])).toEqual(["/a", "/d", "/b", "/c"]);
  });

  // A drag must never pin or unpin a tab by moving it across the boundary.
  it("keeps a dragged unpinned tab after the pinned ones", () => {
    const pinned = new Set(["p1", "p2"]);
    const isPinned = (x: string) => pinned.has(x);
    expect(moveTab(["p1", "p2", "a", "b"], "b", 0, isPinned)).toEqual(["p1", "p2", "b", "a"]);
  });

  it("keeps a dragged pinned tab among the pinned ones", () => {
    const pinned = new Set(["p1", "p2"]);
    const isPinned = (x: string) => pinned.has(x);
    expect(moveTab(["p1", "p2", "a", "b"], "p1", 3, isPinned)).toEqual(["p2", "p1", "a", "b"]);
  });

  it("moves a tab to the slot it was dropped on", () => {
    const none = () => false;
    expect(moveTab(["a", "b", "c", "d"], "a", 2, none)).toEqual(["b", "c", "a", "d"]);
    expect(moveTab(["a", "b", "c", "d"], "d", 0, none)).toEqual(["d", "a", "b", "c"]);
  });

  it("never closes a pinned project with Close Other / Close Unpinned", () => {
    const roots = ["/pin", "/a", "/b", "ssh://box/pin"];
    const pinned = ["/pin", "ssh://box/pin"];
    expect(projectsToClose(roots, pinned, "/a")).toEqual(["/b"]);
    expect(projectsToClose(roots, pinned)).toEqual(["/a", "/b"]);
    // Keeping a pinned project closes the unpinned ones only.
    expect(projectsToClose(roots, pinned, "/pin")).toEqual(["/a", "/b"]);
  });
});

describe("slotAfterGroup", () => {
  const pinned = (id: string) => id === "pinned";
  it("puts a new worktree tab right after its repository's last open tree", () => {
    const ids = ["app", "other", "app-review", "third", "app-new"];
    const slot = slotAfterGroup(ids, "app-new", ["app", "app-review"]);
    expect(moveTab(ids, "app-new", slot, pinned)).toEqual([
      "app",
      "other",
      "app-review",
      "app-new",
      "third",
    ]);
  });

  it("stays out of the pinned group when the repository's tab is pinned", () => {
    const ids = ["pinned", "x", "y", "pinned-wt"];
    const slot = slotAfterGroup(ids, "pinned-wt", ["pinned"]);
    expect(moveTab(ids, "pinned-wt", slot, pinned)).toEqual(["pinned", "pinned-wt", "x", "y"]);
  });

  it("reports no slot when no tree of the repository is open", () => {
    expect(slotAfterGroup(["a", "b", "new"], "new", ["zzz"])).toBe(-1);
  });
});
