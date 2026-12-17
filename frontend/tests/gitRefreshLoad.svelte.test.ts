// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

// Background git refreshes on a slow machine: a file written by a dev server, coming back to
// the window, or two refreshes at once must not each run every git view's processes.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

interface Status {
  isRepo: boolean;
  root: string;
  branch: string;
  upstream: string;
  headHash: string;
  ahead: number;
  behind: number;
  detached: boolean;
  state: string;
  changes: { path: string }[] | null;
  hasRemote: boolean;
}

const calls: string[] = [];
let statusFor: () => Promise<Status> = async () => status("h1");
let inStatus = 0;
let maxInStatus = 0;

function status(head: string, changes: { path: string }[] = []): Status {
  return {
    isRepo: true,
    root: "/repo",
    branch: "main",
    upstream: "origin/main",
    headHash: head,
    ahead: 0,
    behind: 0,
    detached: false,
    state: "normal",
    changes,
    hasRemote: true,
  };
}

vi.mock("../bindings/scarp/internal/git/service", async (orig) => {
  const list = (name: string) => async () => {
    calls.push(name);
    return [];
  };
  return {
    ...(await orig<object>()),
    GetStatus: async () => {
      calls.push("GetStatus");
      inStatus++;
      maxInStatus = Math.max(maxInStatus, inStatus);
      try {
        return await statusFor();
      } finally {
        inStatus--;
      }
    },
    GetBranches: list("GetBranches"),
    GetTags: list("GetTags"),
    GetWorktrees: list("GetWorktrees"),
    GetStashList: list("GetStashList"),
    GetAuthors: list("GetAuthors"),
    GetConsoleLog: list("GetConsoleLog"),
    GetLog: list("GetLog"),
    GetCIStatus: async () => null,
    GetFileDiff: async () => {
      calls.push("GetFileDiff");
      return null;
    },
    GetFileGutter: async () => {
      calls.push("GetFileGutter");
      return [];
    },
  };
});

const { ide } = await import("../src/lib/state/ide.svelte");

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function project(root: string) {
  return {
    info: { root, name: root.slice(1), isGitRepo: true },
    treeMap: {},
    expandedDirs: {},
    selectedTreePath: null,
    inlineCreate: null,
    tabs: [],
    activeTabId: null,
    splitTabId: null,
    loaded: true,
    gitStatus: null,
    gitRepos: [],
    gitBranches: [],
    gitTags: [],
    gitWorktrees: [],
    gitStashes: [],
    gitAuthors: [],
    gitLog: [],
    gutterByRelPath: {},
    blameByRelPath: {},
  } as unknown as (typeof ide.projects)[number];
}

function fsWrite(root: string, rel: string) {
  ide.handleFSChange({
    workspaceRoot: root,
    path: `${root}/${rel}`,
    relPath: rel,
    op: "write",
    isDir: false,
  } as Parameters<typeof ide.handleFSChange>[0]);
}

let n = 0;
async function openRepo(): Promise<string> {
  const root = `/repo${++n}`;
  ide.projects.push(project(root));
  ide.activeProjectRoot = root;
  statusFor = async () => status("h1");
  await ide.refreshGitLog(); // the full refresh a project gets when it opens
  calls.length = 0;
  return root;
}

beforeEach(() => {
  calls.length = 0;
  maxInStatus = 0;
  ide.bottomTab = "git";
  ide.bottomVisible = true;
});

describe("git refreshes in the background", () => {
  it("a file written outside the IDE reads git status once, without reloading every view", async () => {
    const root = await openRepo();
    fsWrite(root, "server.log");
    fsWrite(root, "server.log");
    await sleep(500);
    expect(calls.filter((c) => c === "GetStatus")).toHaveLength(1);
    expect(calls).not.toContain("GetBranches");
    expect(calls).not.toContain("GetAuthors");
    expect(calls).not.toContain("GetLog");
  });

  it("files changing in a project that is not in front run no git at all", async () => {
    const root = await openRepo();
    await openRepo(); // now in front
    fsWrite(root, "dist/app.js");
    await sleep(500);
    expect(calls).toEqual([]);
  });

  it("an open file changed on disk still gets its gutter reloaded when git status reads the same", async () => {
    const root = await openRepo();
    const p = ide.projects.find((x) => x.info.root === root)!;
    statusFor = async () => status("h1", [{ path: "a.ts" }]);
    await ide.refreshGitLog();
    p.tabs.push({ id: `${root}/a.ts`, relPath: "a.ts", isBinary: false } as never);
    p.activeTabId = `${root}/a.ts`;
    calls.length = 0;
    fsWrite(root, "a.ts");
    await sleep(500);
    expect(calls).toContain("GetFileGutter");
    expect(calls).not.toContain("GetBranches");
  });

  it("coming back to the window does not reload the Git Log when nothing moved", async () => {
    await openRepo();
    await ide.refreshGitOnFocus();
    expect(calls).toEqual(["GetStatus"]);
  });

  it("coming back after a commit made in a terminal reloads the Git Log", async () => {
    await sleep(2100); // focus refreshes are at most one per 2 s
    await openRepo();
    statusFor = async () => status("h2");
    await ide.refreshGitOnFocus();
    expect(calls).toContain("GetBranches");
    expect(calls).toContain("GetLog");
  });

  it("two refreshes at once run one after the other, and the newer status wins", async () => {
    const root = await openRepo();
    const p = ide.projects.find((x) => x.info.root === root)!;
    let first = true;
    statusFor = async () => {
      if (first) {
        first = false;
        await sleep(150); // the older read finishes last
        return status("old");
      }
      return status("new");
    };
    await Promise.all([ide.refreshGitLog(), ide.refreshGitLog()]);
    expect(maxInStatus).toBe(1);
    expect(p.gitStatus?.headHash).toBe("new");
  });
});
