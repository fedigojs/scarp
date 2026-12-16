// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fitPanel, type ProjectPanel } from "../src/lib/state/projectPanels";

// Each project tab keeps its own tool panels: Git open in one project and the Terminal in
// another, instead of one choice that every project shares.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});
const saved: [string, string][] = [];
vi.mock("../bindings/scarp/internal/workspace/service", async (orig) => ({
  ...(await orig<object>()),
  SaveProjectPanel: async (root: string, json: string) => void saved.push([root, json]),
}));

const { ide } = await import("../src/lib/state/ide.svelte");

function show(tab: Parameters<(t: typeof ide.bottomTab) => void>[0]) {
  ide.bottomTab = tab;
  ide.bottomVisible = true;
}

beforeEach(() => {
  saved.length = 0;
});

describe("tool panels per project", () => {
  it("switching projects shows each one's own bottom tool and tab", () => {
    ide.activeProjectRoot = "/a";
    show("console"); // Git, Console tab
    ide.activeProjectRoot = "/b"; // never shown before: starts like /a
    expect(ide.isTabVisible("console")).toBe(true);
    show("terminal");

    ide.activeProjectRoot = "/a";
    expect(ide.bottomTool).toBe("gitLog");
    expect(ide.isTabVisible("console")).toBe(true);
    expect(ide.isToolVisible("terminal")).toBe(false);

    ide.activeProjectRoot = "/b";
    expect(ide.bottomTool).toBe("terminal");
    expect(ide.isToolVisible("terminal")).toBe(true);
  });

  it("a hidden panel stays hidden in its project only", () => {
    ide.activeProjectRoot = "/c";
    show("problems");
    ide.activeProjectRoot = "/d";
    ide.bottomVisible = false;
    ide.activeProjectRoot = "/c";
    expect(ide.isToolVisible("problems")).toBe(true);
    ide.activeProjectRoot = "/d";
    expect(ide.bottomVisible).toBe(false);
  });

  it("saves the panels of the project switched away from", () => {
    ide.activeProjectRoot = "/e";
    show("run");
    ide.activeProjectRoot = "/f";
    const last = saved.filter(([r]) => r === "/e").pop();
    expect(last).toBeTruthy();
    expect(JSON.parse(last![1])).toMatchObject({ focusTab: "run", areaOpen: { bottom: true } });
  });

  it("restores panels read from disk at startup", () => {
    (ide as unknown as { panels: { load(v: Record<string, string>): void } }).panels.load({
      "/disk": JSON.stringify({
        focusTab: "docker",
        toolTabs: { docker: "docker" },
        areaTool: { bottom: "docker", left: null, right: null },
        areaOpen: { bottom: true, left: false, right: false },
        floats: [],
      }),
    });
    ide.activeProjectRoot = "/disk";
    expect(ide.bottomTool).toBe("docker");
    expect(ide.isToolVisible("docker")).toBe(true);
  });

  it("a tool moved to another dock since is not pulled back into the bottom panel", () => {
    ide.activeProjectRoot = "/g";
    show("ports");
    ide.activeProjectRoot = "/h";
    ide.moveToolTo("ports", "right");
    ide.activeProjectRoot = "/g";
    expect(ide.areaOpen.bottom).toBe(false);
    expect(ide.toolDocks.ports.mode).toBe("right");
    ide.moveToolTo("ports", "bottom");
  });

  it("a tool in its own window keeps its window and tab whatever the project", () => {
    ide.activeProjectRoot = "/i";
    ide.toolDocks.gitLog.mode = "window";
    ide.toolWindowOpen = ["gitLog"];
    ide.toolTabs.gitLog = "prs";
    ide.activeProjectRoot = "/j";
    ide.toolTabs.gitLog = "history";
    ide.activeProjectRoot = "/i";
    expect(ide.toolWindowOpen).toEqual(["gitLog"]);
    expect(ide.toolTabs.gitLog).toBe("history");
    ide.toolDocks.gitLog.mode = "bottom";
    ide.toolWindowOpen = [];
  });

  it("a tool window's own store does not swap panels when it follows the main window", () => {
    ide.activeProjectRoot = "/k";
    show("terminal");
    saved.length = 0;
    ide.isToolWindow = true;
    try {
      ide.activeProjectRoot = "/l";
      show("ci");
      ide.activeProjectRoot = "/k";
      expect(ide.bottomTool).toBe("ci");
      expect(saved).toEqual([]);
    } finally {
      ide.isToolWindow = false;
    }
  });
});

describe("fitPanel", () => {
  const current: ProjectPanel = {
    focusTab: "terminal",
    toolTabs: {
      terminal: "terminal",
      run: "run",
      debug: "debug",
      gitLog: "git",
      docker: "docker",
      database: "database",
      problems: "problems",
      ports: "ports",
      ci: "ci",
      activity: "activity",
    },
    areaTool: { bottom: "terminal", left: null, right: null },
    areaOpen: { bottom: true, left: false, right: false },
    floats: [],
  };
  const modes = Object.fromEntries(
    Object.keys(current.toolTabs).map((t) => [t, "bottom"]),
  ) as Parameters<typeof fitPanel>[1];

  it("ignores tools, tabs and areas it does not know (an older or damaged file)", () => {
    const got = fitPanel(
      {
        focusTab: "nope",
        toolTabs: { gitLog: "terminal", run: "tests", ghost: "x" },
        areaTool: { bottom: "ghost", top: "run" },
        areaOpen: { bottom: true },
        floats: ["run", "ghost"],
      },
      modes,
      current,
    );
    expect(got.focusTab).toBe("terminal");
    expect(got.toolTabs.gitLog).toBe("git");
    expect(got.toolTabs.run).toBe("tests");
    expect(got.areaOpen.bottom).toBe(false);
    expect(got.floats).toEqual([]);
    expect(Object.keys(got.areaTool).sort()).toEqual(["bottom", "left", "right"]);
  });

  it("does not share objects with the state it started from", () => {
    const got = fitPanel({}, modes, current);
    got.toolTabs.gitLog = "prs";
    got.areaOpen.bottom = false;
    expect(current.toolTabs.gitLog).toBe("git");
    expect(current.areaOpen.bottom).toBe(true);
  });
});
