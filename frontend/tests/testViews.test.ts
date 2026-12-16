import { describe, expect, it } from "vitest";
import {
  buildTree,
  failedLeaves,
  indexResults,
  selectionTargets,
  type TreeItem,
  type TreeProject,
} from "../src/lib/testrunner/testTree";
import {
  emptyHistory,
  historyResults,
  parseHistory,
  pruneHistory,
  recordRun,
  testMark,
} from "../src/lib/testrunner/testHistory";
import {
  ancestorsOf,
  nextFailed,
  relatedGroup,
  statusGroups,
} from "../src/lib/testrunner/testViews";

const api: TreeProject = {
  id: "python:backend",
  kind: "python",
  dir: "/w/backend",
  relDir: "backend",
  name: "backend",
  runner: "pytest",
};

function py(file: string, name: string): TreeItem {
  return {
    id: `/w/backend/${file}::${name}`,
    name,
    suite: "",
    filePath: `/w/backend/${file}`,
    line: 1,
    kind: "func",
    projectId: api.id,
  };
}

const items = [
  py("tests/access/test_admin.py", "test_a"),
  py("tests/access/test_admin.py", "test_b"),
  py("tests/access/sub/deep/test_deep.py", "test_d"),
  py("tests/budget/test_budget.py", "test_c"),
];
const folders = () => buildTree([api], items, { folders: true });

describe("test tree by folder", () => {
  it("nests files in their folders, merging single-child chains", () => {
    const [b] = folders();
    // The lone tests/ folder moves into the sub-project row.
    expect(b.hint).toBe("tests/");
    expect(b.children.map((c) => [c.kind, c.label])).toEqual([
      ["dir", "access"],
      ["dir", "budget"],
    ]);
    const access = b.children[0];
    expect(access.children.map((c) => [c.kind, c.label])).toEqual([
      ["dir", "sub/deep"],
      ["file", "test_admin.py"],
    ]);
    expect(access.dirPath).toBe("/w/backend/tests/access");
    expect(access.leaves).toHaveLength(3);
  });

  it("runs a fully checked pytest folder as that folder, other runners by file", () => {
    const roots = folders();
    const access = new Set(roots[0].children[0].leaves);
    expect(selectionTargets(roots, access)).toEqual([
      { projectId: api.id, filePath: "/w/backend/tests/access", tests: [] },
    ]);
    // Django's runner gets the folder's files, not the folder.
    const django = buildTree([{ ...api, runner: "django" }], items, { folders: true });
    expect(selectionTargets(django, access).map((t) => t.filePath)).toEqual([
      "/w/backend/tests/access/sub/deep/test_deep.py",
      "/w/backend/tests/access/test_admin.py",
    ]);
    // A partly checked folder still lists single tests.
    expect(selectionTargets(roots, new Set([items[0].id]))).toEqual([
      { projectId: api.id, filePath: items[0].filePath, tests: [items[0]] },
    ]);
  });

  it("fails every test of a file that failed to import, through folders", () => {
    const roots = folders();
    const idx = indexResults([
      { id: items[3].filePath, filePath: items[3].filePath, status: "failed" },
    ]);
    expect(failedLeaves(roots, idx)).toEqual([items[3].id]);
  });
});

describe("test views", () => {
  const idx = indexResults([
    { id: items[0].id, filePath: "", status: "failed" },
    { id: items[1].id, filePath: "", status: "passed" },
    { id: items[3].id, filePath: "", status: "failed" },
  ]);

  it("groups tests by status, with the slow ones apart and slowest first", () => {
    const roots = folders();
    const groups = statusGroups(roots, {
      idx,
      history: null,
      durationOf: (id) => (id === items[1].id ? 2500 : id === items[0].id ? 1200 : 5),
    });
    expect(groups.map((g) => [g.label, g.leaves.length])).toEqual([
      ["Failed", 2],
      ["Slow (over 1.0 s)", 2],
      ["Not Run", 1],
      ["Passed", 1],
    ]);
    const failedFiles = groups[0].children.map((f) => f.label);
    expect(failedFiles).toEqual(["tests/access/test_admin.py", "tests/budget/test_budget.py"]);
    expect(groups[1].children.map((t) => t.label)).toEqual(["test_b", "test_a"]);
    expect(groups[1].children[0].hint).toBe("2.5 s · tests/access/test_admin.py");
    // The same test in two groups gets two rows with their own keys.
    const keys = new Set(groups.flatMap((g) => g.children.map((c) => c.key)));
    expect(keys.size).toBe(groups.reduce((n, g) => n + g.children.length, 0));
  });

  it("shows related test files with why they are related", () => {
    const roots = folders();
    const g = relatedGroup(
      roots,
      [
        { file: items[3].filePath, reasons: ["imports budget.models", "app budget"] },
        { file: "/w/backend/not/in/tree.py", reasons: ["changed"] },
      ],
      "Affected",
    );
    expect(g?.children.map((f) => [f.label, f.hint])).toEqual([
      ["tests/budget/test_budget.py", "imports budget.models, app budget"],
    ]);
    expect(g?.leaves).toEqual([items[3].id]);
    expect(relatedGroup(roots, [], "Affected")).toBeNull();
  });

  it("moves between failed tests in tree order, wrapping around", () => {
    const roots = folders();
    const a = nextFailed(roots, null, 1, idx);
    expect(a?.leaves).toEqual([items[0].id]);
    const c = nextFailed(roots, a!.key, 1, idx);
    expect(c?.leaves).toEqual([items[3].id]);
    expect(nextFailed(roots, c!.key, 1, idx)?.key).toBe(a!.key);
    expect(nextFailed(roots, a!.key, -1, idx)?.key).toBe(c!.key);
    // From a passed test or a folder: the next failure after it.
    const budget = roots[0].children[1];
    expect(nextFailed(roots, budget.key, 1, idx)?.key).toBe(c!.key);
    expect(nextFailed(roots, budget.key, -1, idx)?.key).toBe(a!.key);
    expect(ancestorsOf(roots, c!.key)).toEqual([roots[0].key, budget.key, budget.children[0].key]);
    expect(nextFailed(roots, null, 1, indexResults([]))).toBeNull();
  });
});

describe("test history", () => {
  const run = (h: ReturnType<typeof emptyHistory>, status: string, at: number) =>
    recordRun(h, [{ id: "t", status, durationMs: 10 }], at, 10).history;

  it("marks a new failure, a failing streak and a flaky test", () => {
    let h = run(emptyHistory(), "passed", 1);
    const r = recordRun(h, [{ id: "t", status: "failed", durationMs: 3 }], 2, 3);
    expect(r.newFailures).toEqual(["t"]);
    h = r.history;
    expect(testMark(h.tests.t)).toEqual({ mark: "new", count: 1 });
    h = run(h, "failed", 3);
    expect(testMark(h.tests.t)).toEqual({ mark: "streak", count: 2 });
    h = run(run(h, "passed", 4), "failed", 5);
    expect(testMark(h.tests.t)).toEqual({ mark: "flaky", count: 3 });
    expect(h.tests.t.lp).toBe(4);
    expect(h.runs.map((x) => x.newFailures)).toEqual([0, 1, 0, 0, 1]);
  });

  it("rolls parameter sets into their test and ignores running ones", () => {
    const { history } = recordRun(
      emptyHistory(),
      [
        { id: "t[1]", parentId: "t", status: "passed", durationMs: 4 },
        { id: "t[2]", parentId: "t", status: "failed", durationMs: 6 },
        { id: "u", status: "running", durationMs: 0 },
      ],
      1,
      10,
    );
    expect(history.tests).toEqual({ t: { s: "F", d: 10, lp: undefined } });
    expect(history.runs[0]).toMatchObject({ passed: 0, failed: 1, newFailures: 0 });
    expect(historyResults(history)).toEqual([{ id: "t", filePath: "", status: "failed" }]);
  });

  it("keeps the last 10 statuses and 30 runs, and survives bad storage", () => {
    let h = emptyHistory();
    for (let i = 0; i < 40; i++) h = run(h, "passed", i);
    expect(h.tests.t.s).toBe("PPPPPPPPPP");
    expect(h.runs).toHaveLength(30);
    expect(parseHistory(JSON.stringify(h))).toEqual(h);
    expect(parseHistory("{oops")).toEqual(emptyHistory());
    expect(parseHistory('{"tests":{"x":{"s":1}},"runs":[null,{"at":1}]}')).toEqual({
      tests: {},
      runs: [{ at: 1 }],
    });
    expect(pruneHistory(h, new Set())).toEqual({ tests: {}, runs: h.runs });
    expect(pruneHistory(h, new Set(["t"]))).toBe(h);
  });
});
