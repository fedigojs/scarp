// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { confirmState } from "../src/lib/state/confirm.svelte";
import {
  canDrop,
  isScratchFile,
  movedPath,
  scratchExtFor,
  scratchFileName,
} from "../src/lib/state/scratchPaths";

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

// A tiny disk behind the backend calls: what a save, move or delete really does to the files.
const ROOT = "/home/me/Scratches";
let disk: Record<string, string> = {};
let writes: Array<[string, string]> = [];
let failTrash = false;
let failWrites = false;

const content = (root: string, path: string) => ({
  path,
  relPath: root === "__scratches__" ? path.replace("/home/me", "~") : path,
  name: path.split("/").pop()!,
  content: disk[path],
  size: disk[path].length,
  modTime: 0,
  isBinary: false,
  language: "plaintext",
});

vi.mock("../bindings/scarp/internal/workspace/service", async (orig) => ({
  ...(await orig<object>()),
  GetScratches: async () => ({
    status: "ready",
    error: "",
    folder: "~/Scratches",
    root: ROOT,
    display: "~/Scratches",
    projectPath: `${ROOT}/acta`,
    projectFolder: "acta",
    bound: false,
    folders: ["acta"],
    suggested: "~/Scratches",
  }),
  ListScratches: async () => [],
  ReadFile: async (root: string, path: string) => {
    if (!(path in disk)) throw new Error("no such file");
    return content(root, path);
  },
  WriteFile: async (root: string, path: string, text: string) => {
    if (failWrites) throw new Error("disk is gone");
    writes.push([root, path]);
    disk[path] = text;
    return content(root, path);
  },
  MoveScratch: async (source: string, dir: string) => {
    const path = `${dir || ROOT}/${source.split("/").pop()}`;
    for (const [p, text] of Object.entries(disk)) {
      const next = movedPath(p, source, path);
      if (!next) continue;
      delete disk[p];
      disk[next] = text;
    }
    return { name: path.split("/").pop(), path, relPath: "", isDir: false, size: 0, modTime: 0 };
  },
  TrashScratch: async (path: string) => {
    if (failTrash) throw new Error("no Trash here");
    delete disk[path];
  },
}));

const { ide } = await import("../src/lib/state/ide.svelte");
type Project = (typeof ide.projects)[number];

function project(root: string): Project {
  return {
    info: { root, name: root.slice(1), isGitRepo: false },
    tabs: [],
    activeTabId: null,
    splitTabId: null,
    expandedDirs: {},
    treeMap: {},
    recentFiles: [],
    lspStatuses: {},
    loaded: true,
  } as unknown as Project;
}

const tabOf = (i: number) => ide.projects[i].tabs[0];
const note = `${ROOT}/acta/note.md`;

beforeEach(async () => {
  disk = { [note]: "v1" };
  writes = [];
  failTrash = failWrites = false;
  ide.projects = [project("/a"), project("/b")];
  ide.activeProjectRoot = "/b";
  await ide.scratches.load();
  await ide.openFile(note);
  ide.activeProjectRoot = "/a";
  await ide.openFile(note);
});

describe("a scratch open in the editor", () => {
  it("is saved as a scratch, and other projects showing it get the new text", async () => {
    ide.updateTabContent(note, "v2");
    await ide.saveAllDirtyTabs(true);
    expect(writes).toEqual([["__scratches__", note]]);
    expect(tabOf(1).content).toBe("v2");
    expect(tabOf(1).dirty).toBe(false);
  });

  it("never loses edits made to it in two projects", async () => {
    tabOf(1).content = "from b";
    tabOf(1).dirty = true;
    ide.updateTabContent(note, "from a");
    await ide.saveActiveTab();
    // The other tab keeps its text and must not silently save over the first one.
    expect(tabOf(1).content).toBe("from b");
    expect(tabOf(1).externalChange).toBe(true);
    await ide.saveAllDirtyTabs(true);
    expect(disk[note]).toBe(ide.projects[0].tabs[0].content);
  });

  it("is saved before a move, and its tabs follow the file", async () => {
    ide.updateTabContent(note, "edited");
    await ide.scratches.move(note, "shared");
    const moved = `${ROOT}/note.md`;
    expect(disk).toEqual({ [moved]: "edited" });
    expect(ide.projects.map((p) => p.tabs.map((t) => t.id))).toEqual([[moved], [moved]]);
    expect(ide.projects[0].activeTabId).toBe(moved);
    // A later save must go to the new place, not bring the old file back.
    ide.updateTabContent(moved, "again");
    await ide.saveAllDirtyTabs(true);
    expect(disk).toEqual({ [moved]: "again" });
  });
});

describe("Move to Trash", () => {
  const entry = { name: "note.md", path: note, relPath: "acta/note.md", isDir: false } as never;
  async function trash(ok: boolean) {
    const done = ide.scratches.trash(entry);
    await vi.waitFor(() => expect(confirmState.current).not.toBeNull());
    const detail = confirmState.current?.detail;
    confirmState.answer(ok);
    await done;
    return detail;
  }

  it("does nothing when canceled", async () => {
    await trash(false);
    expect(disk[note]).toBe("v1");
    expect(ide.projects[0].tabs).toHaveLength(1);
  });

  it("keeps the file and its tabs when the Trash fails", async () => {
    failTrash = true;
    await trash(true);
    expect(disk[note]).toBe("v1");
    expect(ide.projects[0].tabs).toHaveLength(1);
  });

  it("closes the tabs without saving the file back", async () => {
    ide.updateTabContent(note, "last words");
    await trash(true);
    expect(ide.projects.flatMap((p) => p.tabs)).toEqual([]);
    expect(disk).toEqual({});
  });

  it("warns when unsaved edits would be lost", async () => {
    ide.updateTabContent(note, "unsaved");
    failWrites = true;
    expect(await trash(false)).toMatch(/will be lost/);
  });
});

describe("scratch paths", () => {
  it("treats a scratch folder inside a project as project files", () => {
    expect(isScratchFile(ROOT, "/a", note)).toBe(true);
    expect(isScratchFile(ROOT, "/home/me", note)).toBe(false);
    expect(isScratchFile(ROOT, "/a", `${ROOT}-old/x`)).toBe(false);
    expect(isScratchFile("", "/a", "/x")).toBe(false);
  });

  it("moves only what is in the moved folder", () => {
    expect(movedPath("/s/a/b.md", "/s/a", "/s/c/a")).toBe("/s/c/a/b.md");
    expect(movedPath("/s/ab.md", "/s/a", "/s/c/a")).toBeNull();
  });

  it("offers no drop that would do nothing or put a folder inside itself", () => {
    const can = (source: string, target: string) => canDrop(source, target, "/s", "/s/p");
    expect(can("/s/p/a", "project")).toBe(false);
    expect(can("/s/a", "shared")).toBe(false);
    expect(can("/s/d", "/s/d")).toBe(false);
    expect(can("/s/d", "/s/d/e")).toBe(false);
    expect(can("/s/p", "project")).toBe(false);
    expect(can("/s/d", "/s/dd")).toBe(true);
    expect(can("/s/a", "project")).toBe(true);
    expect(canDrop("/s/a", "project", "/s", "")).toBe(true); // created by the move
  });

  it("builds the file name from the name and the type", () => {
    expect(scratchFileName("", ".py")).toBe("scratch.py");
    expect(scratchFileName("query", ".sql")).toBe("query.sql");
    expect(scratchFileName("init.lua", ".txt")).toBe("init.lua");
    expect(scratchFileName(".env", ".txt")).toBe(".env");
    expect(scratchFileName("a/b", ".txt")).toBe("");
    expect(scratchFileName("noext", "")).toBe("");
    expect(scratchExtFor("App.SVELTE")).toBe(".svelte");
    expect(scratchExtFor("Makefile")).toBe(".txt");
  });
});
