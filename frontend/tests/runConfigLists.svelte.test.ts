// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";

// Run configurations of several open projects: each project's list is its own, however the
// answers from disk arrive, and the title bar pick is remembered per project tab.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

const pending = new Map<string, (v: unknown) => void>();
const saved: [string, unknown][] = [];
vi.mock("../bindings/scarp/internal/runconfig/service", async (orig) => ({
  ...(await orig<object>()),
  List: (root: string) => new Promise((res) => pending.set(root, res)),
  Save: async (root: string, configs: unknown) => void saved.push([root, configs]),
}));

const { ide } = await import("../src/lib/state/ide.svelte");

function project(root: string, name: string) {
  return {
    info: { root, name, isGitRepo: false },
    treeMap: {},
    expandedDirs: {},
    selectedTreePath: null,
    inlineCreate: null,
    tabs: [],
    activeTabId: null,
    splitTabId: null,
    loaded: true,
    gitWorktrees: [],
  } as unknown as (typeof ide.projects)[number];
}

const cfg = (id: string, name: string) => ({
  id,
  name,
  command: "x",
  cwd: "",
  env: {},
  envFile: "",
});

describe("run configurations of open projects", () => {
  it("keeps each project's list its own when an older answer arrives last", async () => {
    ide.projects.push(project("/a", "alpha"), project("/b", "beta"));
    ide.activeProjectRoot = "/a";
    const loadA = ide.loadRunConfigs("/a");
    ide.activeProjectRoot = "/b"; // quick switch while /a is still being read
    const loadB = ide.loadRunConfigs("/b");
    pending.get("/b")!([cfg("run-1", "beta dev")]);
    await loadB;
    pending.get("/a")!([cfg("run-1", "alpha dev")]);
    await loadA;
    // Before: the late answer of /a replaced the list shown (and saved) in /b.
    expect(ide.runConfigs.map((c) => c.name)).toEqual(["beta dev"]);

    const save = ide.saveRunConfigs([cfg("run-1", "beta dev")]);
    await Promise.resolve();
    pending.get("/b")!([cfg("run-1", "beta dev")]);
    await save;
    expect(saved.at(-1)?.[0]).toBe("/b");
  });

  it("lists the other projects' configurations and remembers the pick per project", () => {
    ide.activeProjectRoot = "/b";
    expect(ide.runConfigGroups.map((g) => g.name)).toEqual(["beta", "alpha"]);
    ide.selectRun({ root: "/a", id: "run-1" });
    ide.activeProjectRoot = "/a";
    expect(ide.selectedRun).toEqual({ root: "/a", id: "run-1" });
    ide.activeProjectRoot = "/b";
    // Same id in both projects: the pick still names alpha's configuration.
    expect(ide.selectedRun).toEqual({ root: "/a", id: "run-1" });
    expect(ide.selectedRunConfigId).toBe("");
  });

  it("drops a pick whose project was closed", () => {
    ide.activeProjectRoot = "/b";
    ide.projects.splice(
      ide.projects.findIndex((p) => p.info.root === "/a"),
      1,
    );
    expect(ide.selectedRun).toEqual({ root: "/b", id: "run-1" });
  });
});
