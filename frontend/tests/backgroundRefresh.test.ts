import { describe, expect, it } from "vitest";
import {
  appendLogLines,
  createDiagnosticsBatcher,
  createLogLineBatcher,
  LOG_KEEP_LINES,
  LOG_MAX_LINES,
  FULL_GIT_REFRESH_EVERY_MS,
  gitPollRefresh,
  groupFsEvents,
  keepIfSame,
  keepSameItems,
  mergeDiagnostics,
  shouldPollGitStatus,
} from "../src/lib/state/backgroundRefresh";
import type { Diagnostic } from "../bindings/scarp/internal/lsp/models";

const diag = (line: number, message = "x"): Diagnostic =>
  ({
    line,
    col: 1,
    endLine: line,
    endCol: 2,
    severity: "error",
    message,
    source: "",
  }) as Diagnostic;

describe("git polling keeps unchanged data", () => {
  it("returns the previous value when the data is the same", () => {
    const prev = [{ name: "main", current: true }];
    expect(keepIfSame(prev, [{ name: "main", current: true }])).toBe(prev);
  });

  it("takes the new value when anything changed", () => {
    const next = [{ name: "main", current: false }];
    expect(keepIfSame([{ name: "main", current: true }], next)).toBe(next);
    expect(keepIfSame(null, next)).toBe(next);
    expect(keepIfSame(next, null)).toBe(null);
  });

  it("polls only while the window is in front", () => {
    const base = { hidden: false, focused: true, busy: false, remote: false, isRepo: true };
    expect(shouldPollGitStatus(base)).toBe(true);
    expect(shouldPollGitStatus({ ...base, focused: false })).toBe(false);
    expect(shouldPollGitStatus({ ...base, hidden: true })).toBe(false);
    expect(shouldPollGitStatus({ ...base, busy: true })).toBe(false);
    expect(shouldPollGitStatus({ ...base, remote: true })).toBe(false);
    expect(shouldPollGitStatus({ ...base, isRepo: false })).toBe(false);
  });
});

describe("LSP diagnostics bursts", () => {
  it("applies a burst once per project, the latest publish of a file winning", () => {
    const applied: Array<[string, Map<string, Diagnostic[]>]> = [];
    const queued: Array<() => void> = [];
    const b = createDiagnosticsBatcher(
      (root, files) => applied.push([root, files]),
      (flush) => queued.push(flush),
    );
    for (let i = 0; i < 300; i++) {
      b.push({ workspaceRoot: "/p", filePath: `/p/f${i}.py`, diagnostics: [diag(i)] });
    }
    b.push({ workspaceRoot: "/p", filePath: "/p/f0.py", diagnostics: [] });
    b.push({ workspaceRoot: "/q", filePath: "/q/a.ts", diagnostics: null });

    expect(queued).toHaveLength(1);
    expect(applied).toHaveLength(0);
    queued[0]();
    expect(applied.map(([root]) => root)).toEqual(["/p", "/q"]);
    expect(applied[0][1].size).toBe(300);
    expect(applied[0][1].get("/p/f0.py")).toEqual([]);
    expect(applied[1][1].get("/q/a.ts")).toEqual([]);

    b.push({ workspaceRoot: "/p", filePath: "/p/f1.py", diagnostics: [] });
    expect(queued).toHaveLength(2); // a new burst schedules a new flush
  });

  it("keeps the same map when a batch changes nothing", () => {
    const list = [diag(3)];
    const current = { "/p/a.py": list };
    const files = new Map([
      ["/p/clean.py", []],
      ["/p/a.py", [diag(3)]],
    ]);
    const next = mergeDiagnostics(current, files);
    expect(next).toBe(current);
    expect(next["/p/a.py"]).toBe(list);
  });

  it("adds, replaces and clears files in one copy", () => {
    const keep = [diag(1)];
    const current = { "/p/keep.py": keep, "/p/fixed.py": [diag(2)] };
    const next = mergeDiagnostics(
      current,
      new Map([
        ["/p/fixed.py", []],
        ["/p/new.py", [diag(5, "new")]],
      ]),
    );
    expect(next).not.toBe(current);
    expect(Object.keys(next).sort()).toEqual(["/p/keep.py", "/p/new.py"]);
    expect(next["/p/keep.py"]).toBe(keep);
    expect(current["/p/fixed.py"]).toHaveLength(1); // the old map is not modified
  });
});

describe("file watcher bursts", () => {
  it("lists every folder once and keeps all operations of a path", () => {
    const ev = (path: string, op: string, workspaceRoot = "/p") => ({ workspaceRoot, path, op });
    const events = [
      ...Array.from({ length: 500 }, (_, i) => ev(`/p/node_modules/x/f${i}.js`, "create")),
      ev("/p/src/a.ts", "write"),
      ev("/p/src/a.ts", "create"),
      ev("/p/src/b.ts", "remove"),
      ev("/q/readme.md", "write", "/q"),
    ];
    const g = groupFsEvents(events);
    const p = g.get("/p")!;
    expect([...p.dirs].sort()).toEqual(["/p/node_modules/x", "/p/src"]);
    expect(p.ops.size).toBe(502);
    expect([...p.ops.get("/p/src/a.ts")!]).toEqual(["write", "create"]);
    expect([...g.get("/q")!.dirs]).toEqual(["/q"]);
  });
});

describe("git status poll picks the smallest refresh", () => {
  const base = {
    isRepo: true,
    branch: "main",
    upstream: "origin/main",
    headHash: "abc",
    ahead: 0,
    behind: 0,
    detached: false,
    state: "normal",
    changes: [] as { path: string }[],
  };
  const now = 1_000_000;

  it("does nothing when the status is the same", () => {
    expect(gitPollRefresh(base, { ...base }, now - 1000, now)).toBe("none");
  });

  // Editing files used to reload branches, tags, worktrees, stashes and authors on every
  // poll, a dozen git processes each time, while the user was clicking around.
  it("reloads only the status when just the changed files differ", () => {
    const edited = { ...base, changes: [{ path: "a.ts" }] };
    expect(gitPollRefresh(base, edited, now - 1000, now)).toBe("status");
  });

  it("reloads everything when the branch, HEAD or upstream moved", () => {
    expect(gitPollRefresh(base, { ...base, headHash: "def" }, now - 1000, now)).toBe("full");
    expect(gitPollRefresh(base, { ...base, branch: "dev" }, now - 1000, now)).toBe("full");
    expect(gitPollRefresh(base, { ...base, behind: 2 }, now - 1000, now)).toBe("full");
    expect(gitPollRefresh(base, { ...base, state: "merging" }, now - 1000, now)).toBe("full");
  });

  it("still reloads everything once the last full reload is old", () => {
    const edited = { ...base, changes: [{ path: "a.ts" }] };
    expect(gitPollRefresh(base, edited, now - FULL_GIT_REFRESH_EVERY_MS, now)).toBe("full");
    expect(gitPollRefresh(base, edited, undefined, now)).toBe("full");
    expect(gitPollRefresh(null, edited, now - 1000, now)).toBe("full");
  });
});

describe("streamed log lines arrive in batches", () => {
  // `docker logs -f` sends one event per line; applying each one copied and re-rendered the
  // whole log, and a burst of a few hundred lines froze the UI for most of a second.
  it("applies a burst of lines once, in order", () => {
    const applied: [string, string[]][] = [];
    let pending: (() => void) | null = null;
    let scheduled = 0;
    const b = createLogLineBatcher(
      (id, lines) => applied.push([id, lines]),
      (flush) => {
        scheduled++;
        pending = flush;
      },
    );
    for (let i = 0; i < 200; i++) b.push("s1", `line ${i}`);
    expect(applied).toHaveLength(0);
    expect(scheduled).toBe(1);
    pending!();
    expect(applied).toHaveLength(1);
    expect(applied[0][0]).toBe("s1");
    expect(applied[0][1]).toHaveLength(200);
    expect(applied[0][1][0]).toBe("line 0");
    expect(applied[0][1][199]).toBe("line 199");
  });

  it("flushes on demand and starts a new batch afterwards", () => {
    const applied: string[][] = [];
    let scheduled = 0;
    const b = createLogLineBatcher(
      (_id, lines) => applied.push(lines),
      () => scheduled++,
    );
    b.push("s1", "a");
    b.flush();
    b.push("s1", "b");
    expect(applied).toEqual([["a"]]);
    expect(scheduled).toBe(2);
  });

  it("keeps the newest lines once the log is too long", () => {
    const full = Array.from({ length: LOG_MAX_LINES }, (_, i) => `l${i}`);
    const next = appendLogLines(full, ["new"]);
    expect(next).toHaveLength(LOG_KEEP_LINES);
    expect(next[next.length - 1]).toBe("new");
    const short = ["a"];
    expect(appendLogLines(short, [])).toBe(short);
    expect(appendLogLines(short, ["b", "c"])).toEqual(["a", "b", "c"]);
  });
});

describe("git log refresh keeps unchanged commits", () => {
  const c = (hash: string, subject = "s") => ({ hash, subject, lanes: [0] });
  const key = (x: { hash: string }) => x.hash;

  // The Git log replaced its whole array on every refresh, so all its rows (each with a graph
  // drawing) re-rendered and froze the window for up to most of a second.
  it("returns the previous list when nothing changed", () => {
    const prev = [c("a"), c("b"), c("c")];
    expect(keepSameItems(prev, [c("a"), c("b"), c("c")], key)).toBe(prev);
  });

  it("reuses the unchanged commits when one arrives on top", () => {
    const prev = [c("a"), c("b")];
    const next = keepSameItems(prev, [c("new"), c("a"), c("b")], key);
    expect(next).not.toBe(prev);
    expect(next.map((x) => x.hash)).toEqual(["new", "a", "b"]);
    expect(next[1]).toBe(prev[0]);
    expect(next[2]).toBe(prev[1]);
  });

  it("takes changed commits, dropped ones and a new order", () => {
    const prev = [c("a"), c("b"), c("c")];
    const edited = keepSameItems(prev, [c("a"), c("b", "amended"), c("c")], key);
    expect(edited[1].subject).toBe("amended");
    expect(edited[0]).toBe(prev[0]);
    expect(keepSameItems(prev, [c("a"), c("c")], key).map((x) => x.hash)).toEqual(["a", "c"]);
    const reordered = keepSameItems(prev, [c("c"), c("b"), c("a")], key);
    expect(reordered).not.toBe(prev);
    expect(reordered[0]).toBe(prev[2]);
  });
});
