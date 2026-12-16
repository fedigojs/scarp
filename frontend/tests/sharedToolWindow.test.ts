import { describe, expect, it } from "vitest";
import { forwardedActions } from "../src/lib/state/toolWindowMirror";
import { windowMoveTarget, withoutTool } from "../src/lib/state/toolWindows";

describe("forwardedActions", () => {
  // Ports forwards Stop to the main window, which sends it to the window showing Run. With
  // both in the shared window, forwarding it would bounce between the windows forever.
  it("keeps Stop local when Run is in the same window", () => {
    expect(forwardedActions(["ports"]).has("stopRunSession")).toBe(true);
    expect(forwardedActions(["ports", "run"]).has("stopRunSession")).toBe(false);
    expect(forwardedActions(["run", "ports"]).has("rerunSession")).toBe(true);
  });

  it("forwards the actions of every tool in the window", () => {
    const both = forwardedActions(["problems", "ci"]);
    expect(both.has("runProjectCheck")).toBe(true);
    expect(both.has("jumpToCommit")).toBe(true);
    expect(forwardedActions(["terminal"]).size).toBe(0);
  });
});

describe("withoutTool", () => {
  it("moves the active tab to the neighbour of the tool that left", () => {
    expect(withoutTool(["terminal", "run", "ports"], "run", "run")).toEqual({
      tools: ["terminal", "ports"],
      active: "ports",
    });
    expect(withoutTool(["terminal", "run"], "run", "run").active).toBe("terminal");
    expect(withoutTool(["run"], "run", "run")).toEqual({ tools: [], active: null });
  });

  it("keeps the active tab when another tool leaves", () => {
    expect(withoutTool(["terminal", "run", "ports"], "terminal", "ports").active).toBe("terminal");
  });
});

describe("windowMoveTarget", () => {
  it("tells a move between windows from a dock back", () => {
    expect(windowMoveTarget("move:shared")).toBe("shared");
    expect(windowMoveTarget("move:own")).toBe("own");
    expect(windowMoveTarget("")).toBeNull();
    expect(windowMoveTarget("bottom")).toBeNull();
  });
});
