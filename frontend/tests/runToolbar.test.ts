import { describe, expect, it } from "vitest";
import { runningConfigIds, runToolbarState, type ToolbarRun } from "../src/lib/state/runToolbar";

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
  it("shows Rerun and Stop for the selected configuration while it runs", () => {
    const s = runToolbarState([run("/a", "web", true)], "/a", "web");
    expect(s.selected?.key).toBe("/a\u0000web");
    expect(s.running).toHaveLength(1);
  });

  it("goes back to Run once the process has ended", () => {
    const s = runToolbarState([run("/a", "web", false)], "/a", "web");
    expect(s.selected).toBeNull();
    expect(s.running).toHaveLength(0);
  });

  it("does not take a run of another project with the same configuration id", () => {
    // Monorepo: sub-projects open as separate project tabs often share config names/ids.
    const sessions = [run("/mono/backend", "dev", true)];
    const s = runToolbarState(sessions, "/mono/frontend", "dev");
    expect(s.selected).toBeNull();
    expect(s.running).toHaveLength(0);
    expect(runningConfigIds(sessions, "/mono/frontend").size).toBe(0);
  });

  it("offers Stop for other running configurations when the selected one is idle", () => {
    const sessions = [run("/a", "api", true), run("/a", "web", false), run("/a", "worker", true)];
    const s = runToolbarState(sessions, "/a", "web");
    expect(s.selected).toBeNull();
    expect(s.running.map((r) => r.configId)).toEqual(["api", "worker"]);
    expect([...runningConfigIds(sessions, "/a")].sort()).toEqual(["api", "worker"]);
  });
});
