import { describe, expect, it } from "vitest";
import {
  nextIdAfter,
  parseToolState,
  registerPanel,
  sessionsToClose,
  snapshotAll,
  snapshotPanel,
  withHandoff,
  isHandingOff,
  type TabState,
} from "../src/lib/terminal/handoff";
import { dockAfterToolWindow } from "../src/lib/state/toolWindows";

const tabs: TabState[] = [
  {
    id: 10,
    title: "Local (scarp)",
    cwd: "/p/scarp",
    focusedPaneId: 12,
    root: {
      kind: "split",
      id: 13,
      dir: "horizontal",
      ratio: 0.4,
      first: { kind: "pane", pane: { id: 11, title: "Local", cwd: "/p/scarp" } },
      second: {
        kind: "pane",
        pane: { id: 12, title: "ssh: box", cwd: "box", program: "ssh", args: ["box"] },
      },
    },
  },
  {
    id: 14,
    title: "Local (scarp)",
    cwd: "/p/scarp",
    focusedPaneId: 15,
    root: { kind: "pane", pane: { id: 15, title: "Local", cwd: "/p/scarp/api", attach: "old" } },
  },
];

describe("terminal hand-over between windows", () => {
  it("keeps every tab, split and session through the trip", () => {
    const sessions: Record<number, string | null> = { 11: "term-1", 12: "term-2", 15: null };
    const snap = snapshotPanel(tabs, 14, (id) => sessions[id] ?? null);
    const json = JSON.stringify({ version: 1, panels: { "/p/scarp": snap } });

    const back = parseToolState(json, () => true)!;
    const panel = back.panels["/p/scarp"];
    expect(panel.activeId).toBe(14);
    const split = panel.tabs[0].root;
    if (split.kind !== "split") throw new Error("split lost");
    expect(split.ratio).toBe(0.4);
    expect(split.first).toEqual({
      kind: "pane",
      pane: { id: 11, title: "Local", cwd: "/p/scarp", attach: "term-1" },
    });
    expect(split.second.kind === "pane" && split.second.pane.attach).toBe("term-2");
    expect(split.second.kind === "pane" && split.second.pane.args).toEqual(["box"]);
    // A pane with no session (it never started) gets a new one, not a stale id.
    const lone = panel.tabs[1].root;
    expect(lone.kind === "pane" && lone.pane.attach).toBeUndefined();
    // New panes after the trip must not reuse an id (panes are keyed by id).
    expect(nextIdAfter(panel)).toBe(16);
  });

  it("drops panels of projects closed meanwhile and anything unreadable", () => {
    const snap = snapshotPanel(tabs, 10, () => "term-9");
    const json = JSON.stringify({
      version: 1,
      panels: { "/p/open": snap, "/p/closed": snap, "/p/junk": { tabs: [{ id: 1 }] } },
    });
    const st = parseToolState(json, (k) => k !== "/p/closed")!;
    expect(Object.keys(st.panels)).toEqual(["/p/open"]);
    expect(parseToolState("{not json", () => true)).toBeNull();
    expect(parseToolState(JSON.stringify({ version: 2, panels: {} }), () => true)).toBeNull();
    expect(parseToolState("", () => true)).toBeNull();
  });

  it("repairs a split with a broken side and a focus on a missing pane", () => {
    const json = JSON.stringify({
      version: 1,
      panels: {
        k: {
          activeId: 99,
          tabs: [
            {
              id: 1,
              title: "t",
              cwd: "",
              focusedPaneId: 42,
              root: {
                kind: "split",
                id: 2,
                dir: "vertical",
                ratio: 7,
                first: { kind: "pane", pane: { id: 3, title: "a", cwd: "/" } },
                second: { kind: "pane", pane: { title: "no id" } },
              },
            },
          ],
        },
      },
    });
    const panel = parseToolState(json, () => true)!.panels.k;
    expect(panel.activeId).toBe(1);
    expect(panel.tabs[0].root).toEqual({ kind: "pane", pane: { id: 3, title: "a", cwd: "/" } });
    expect(panel.tabs[0].focusedPaneId).toBe(3);
  });

  it("never closes a session while its pane moves to the other window", () => {
    const live = { sessionId: "term-1", lastSessionId: null };
    expect(sessionsToClose({ ...live, handingOff: true })).toEqual([]);
    expect(sessionsToClose({ ...live, handingOff: false })).toEqual(["term-1"]);
    // An ended run keeps its output in Go until its pane is really closed.
    const ended = { sessionId: null, lastSessionId: "term-2" };
    expect(sessionsToClose({ ...ended, handingOff: true })).toEqual([]);
    expect(sessionsToClose({ ...ended, handingOff: false })).toEqual(["term-2"]);

    expect(isHandingOff()).toBe(false);
    let seen = false;
    expect(() =>
      withHandoff(() => {
        seen = isHandingOff();
        throw new Error("unmount failed");
      }),
    ).toThrow();
    expect(seen).toBe(true);
    expect(isHandingOff()).toBe(false); // a failure must not leave every later close disabled
  });

  it("snapshots every mounted panel and forgets unmounted ones", () => {
    const off = registerPanel("/p/a", () => snapshotPanel(tabs, 10, () => null));
    expect(Object.keys(snapshotAll().panels)).toContain("/p/a");
    off();
    expect(Object.keys(snapshotAll().panels)).not.toContain("/p/a");
  });
});

describe("where the tool goes when its window closes", () => {
  it("goes where it was docked, unless a place was picked", () => {
    expect(dockAfterToolWindow("", "right")).toBe("right");
    expect(dockAfterToolWindow("bottom", "right")).toBe("bottom");
    expect(dockAfterToolWindow("window", "left")).toBe("left");
    expect(dockAfterToolWindow("float", "bottom")).toBe("bottom");
  });
});
