// @vitest-environment jsdom
import { expect, it, vi } from "vitest";

// After a checkout or pull every open tab is read again from disk. Diff tabs are no files:
// their ids ("diff:working:unstaged:<path>") were read as paths, and each logged an error.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

const reads: string[] = [];

vi.mock("../bindings/scarp/internal/workspace/service", async (orig) => ({
  ...(await orig<object>()),
  ReadFile: async (_root: string, path: string) => {
    reads.push(path);
    if (path.startsWith("diff:")) throw new Error(`stat file: stat /repo/${path}: no such file`);
    return { path, content: "fresh", size: 5 };
  },
}));

const { ide } = await import("../src/lib/state/ide.svelte");

it("reloading all tabs reads the files, not the diff tabs", async () => {
  const file = { id: "/repo/a.py", relPath: "a.py", content: "old", dirty: false, version: 1 };
  const diff = {
    id: "diff:working:unstaged:a.py",
    relPath: "a.py",
    content: "",
    version: 1,
    diffTab: { kind: "working", repoRoot: "/repo", relPath: "a.py", staged: false },
  };
  const project = {
    info: { root: "/repo", name: "repo", isGitRepo: true },
    tabs: [file, diff],
  } as unknown as (typeof ide.projects)[number];
  const errors: string[] = [];
  const log = vi.spyOn(ide, "log").mockImplementation((level: string, msg: string) => {
    if (level === "error") errors.push(msg);
  });

  await (ide as unknown as { reloadAllTabsFor(p: unknown): Promise<void> }).reloadAllTabsFor.call(
    Object.assign(Object.create(ide), { indexProjectSymbols: async () => {} }),
    project,
  );
  log.mockRestore();

  expect(reads).toEqual(["/repo/a.py"]);
  expect(project.tabs[0].content).toBe("fresh");
  expect(errors).toEqual([]);
});
