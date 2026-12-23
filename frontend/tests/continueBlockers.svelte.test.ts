// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

// Continue Rebase while something other than a conflict is in the way: the user must be told
// which file it is, once, and nothing may be staged or removed that they did not agree to.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

const git = vi.hoisted(() => ({
  state: "rebasing",
  unstaged: [] as string[],
  nameClashes: [] as { names: { path: string; inHead: boolean }[] }[],
  staged: [] as string[][],
  kept: [] as string[],
  continued: 0,
}));

vi.mock("../bindings/scarp/internal/git/service", async (orig) => ({
  ...(await orig<object>()),
  GetStatus: async () => ({
    isRepo: true,
    root: "/repo",
    branch: "",
    state: git.state,
    changes: [],
  }),
  ContinueOperation: async () => {
    git.continued++;
    return git.unstaged.length || git.nameClashes.length ? "unstaged" : "ok";
  },
  GetContinueBlockers: async () => ({ unstaged: git.unstaged, nameClashes: git.nameClashes }),
  StageFiles: async (_: string, files: string[]) => {
    git.staged.push(files);
    git.unstaged = git.unstaged.filter((f) => !files.includes(f));
  },
  KeepClashingName: async (_: string, keep: string) => {
    git.kept.push(keep);
    git.nameClashes = [];
  },
}));

const { ide } = await import("../src/lib/state/ide.svelte");
const { confirmState } = await import("../src/lib/state/confirm.svelte");

const balloons = () => ide.notifications.filter((n) => n.balloonVisible);
const notice = () => balloons().find((n) => /Needs All Changes Staged/.test(n.title));

beforeEach(() => {
  Object.assign(git, {
    state: "rebasing",
    unstaged: [],
    nameClashes: [],
    staged: [],
    kept: [],
    continued: 0,
  });
  ide.notifications = [];
  ide.nameClashDialog = null;
  ide.projects = [
    {
      info: { root: "/repo", name: "repo", isGitRepo: true },
      treeMap: {},
      expandedDirs: {},
      tabs: [],
      activeTabId: null,
      loaded: true,
      gitStatus: { isRepo: true, root: "/repo", state: "rebasing", changes: [] },
      gitRepos: [],
      gitBranches: [],
      gitLog: [],
      gutterByRelPath: {},
      blameByRelPath: {},
    } as unknown as (typeof ide.projects)[number],
  ];
  ide.activeProjectRoot = "/repo";
});

describe("Continue Rebase with unstaged files", () => {
  it("names the file, and clicking again does not pile up notices", async () => {
    git.unstaged = ["a.txt"];
    for (let i = 0; i < 3; i++) await ide.continueOperation();
    expect(balloons()).toHaveLength(1);
    expect(notice()?.body).toContain("a.txt");
  });

  it("Stage and Continue stages only the files it named, then continues", async () => {
    git.unstaged = ["a.txt"];
    await ide.continueOperation();
    git.unstaged = ["a.txt", "later.txt"];
    notice()!
      .actions.find((a) => a.label === "Stage and Continue")!
      .run();
    await vi.waitFor(() => expect(git.continued).toBe(2));
    expect(git.staged).toEqual([["a.txt"]]);
    await vi.waitFor(() => expect(notice()?.body).toContain("later.txt"));
  });

  it("stages nothing once the rebase is no longer in progress", async () => {
    git.unstaged = ["a.txt"];
    await ide.continueOperation();
    git.state = "normal";
    await ide.stageAndContinue(ide.projects[0], ["a.txt"]);
    expect(git.staged).toEqual([]);
    expect(git.continued).toBe(1);
    expect(notice()).toBeUndefined();
  });
});

describe("Continue Rebase with one file under two names", () => {
  const clash = {
    names: [
      { path: "NOTE.md", inHead: false },
      { path: "note.md", inHead: true },
    ],
  };

  it("asks which name to keep and removes nothing without a confirmation", async () => {
    git.nameClashes = [clash];
    await ide.continueOperation();
    expect(ide.nameClashDialog?.clashes).toHaveLength(1);
    expect(notice()).toBeUndefined();

    let done = ide.settleNameClashes(["note.md"]);
    expect(confirmState.current?.items).toEqual(["NOTE.md"]);
    confirmState.answer(false);
    await done;
    expect(git.kept).toEqual([]);
    expect(ide.nameClashDialog).not.toBeNull();

    done = ide.settleNameClashes(["note.md"]);
    confirmState.answer(true);
    await done;
    expect(git.kept).toEqual(["note.md"]);
    expect(git.continued).toBe(2);
    expect(ide.nameClashDialog).toBeNull();
  });
});

describe("notifications", () => {
  it("a repeated error replaces the earlier one; a different one is added", () => {
    const fail = (body: string) =>
      ide.pushNotification({ type: "error", title: "Continue Rebase Failed", body });
    fail("hook failed");
    fail("hook failed");
    expect(balloons()).toHaveLength(1);
    fail("other reason");
    expect(balloons()).toHaveLength(2);
  });
});
