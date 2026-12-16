import { describe, expect, it } from "vitest";
import { runningPickValues, runToolbarState, type ToolbarRun } from "../src/lib/state/runToolbar";
import { pickValue } from "../src/lib/state/runConfigList";

function run(projectRoot: string, configId: string, running: boolean): ToolbarRun {
  return {
    key: `${projectRoot}\u0000${configId}`,
    configId,
    projectRoot,
    name: configId,
    running,
  };
}

describe("title bar Run widget", () => {
  it("shows Rerun and Stop for the picked configuration while it runs", () => {
    const s = runToolbarState([run("/a", "web", true)], "/a", { root: "/a", id: "web" });
    expect(s.selected?.key).toBe("/a\u0000web");
    expect(s.running).toHaveLength(1);
  });

  it("goes back to Run once the process has ended", () => {
    const s = runToolbarState([run("/a", "web", false)], "/a", { root: "/a", id: "web" });
    expect(s.selected).toBeNull();
    expect(s.running).toHaveLength(0);
  });

  it("does not take a run of another project with the same configuration id", () => {
    // Every project's first configuration is "run-1": only the picked project's run counts.
    const sessions = [run("/mono/backend", "run-1", true)];
    const s = runToolbarState(sessions, "/mono/frontend", { root: "/mono/frontend", id: "run-1" });
    expect(s.selected).toBeNull();
    expect(s.running).toHaveLength(0);
    expect(
      runningPickValues(sessions).has(pickValue({ root: "/mono/frontend", id: "run-1" })),
    ).toBe(false);
  });

  it("shows a running configuration of another open project when it is the pick", () => {
    const sessions = [run("/census", "run-1", true)];
    const s = runToolbarState(sessions, "/bpdoc", { root: "/census", id: "run-1" });
    expect(s.selected?.projectRoot).toBe("/census");
  });

  it("offers Stop for other running configurations when the picked one is idle", () => {
    const sessions = [run("/a", "api", true), run("/a", "web", false), run("/a", "worker", true)];
    const s = runToolbarState(sessions, "/a", { root: "/a", id: "web" });
    expect(s.selected).toBeNull();
    expect(s.running.map((r) => r.configId)).toEqual(["api", "worker"]);
  });
});
