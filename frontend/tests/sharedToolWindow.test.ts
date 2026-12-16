import { describe, expect, it } from "vitest";
import { focusMainAfter, forwardedActions } from "../src/lib/state/toolWindowMirror";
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

describe("focusMainAfter", () => {
  const none = () => false;
  it("leaves the main window behind when the result shows in a tool window", () => {
    // Docker's Exec in a window opens the shell in the Terminal's window.
    expect(focusMainAfter("openDockerExecTerminal", false, (t) => t === "terminal")).toBe(false);
    expect(focusMainAfter("openDockerExecTerminal", false, none)).toBe(true);
    expect(focusMainAfter("showRunSession", false, (t) => t === "run")).toBe(false);
  });

  it("brings the main window forward for its own results and dialogs", () => {
    expect(focusMainAfter("openFileAt", false, () => true)).toBe(true);
    expect(focusMainAfter("runProjectCheck", false, none)).toBe(false);
    expect(focusMainAfter("runProjectCheck", true, none)).toBe(true);
  });
});
