import { describe, expect, it } from "vitest";
import {
  buildTree,
  canDebug,
  failedLeaves,
  filterTree,
  indexResults,
  nodeStatus,
  pruneSelection,
  selectionTargets,
  toggleNode,
  type TreeItem,
  type TreeProject,
} from "../src/lib/testrunner/testTree";

const api: TreeProject = {
  id: "python:backend",
  kind: "python",
  dir: "/w/backend",
  relDir: "backend",
  name: "backend",
  runner: "pytest",
};
const web: TreeProject = {
  id: "js:web",
  kind: "js",
  dir: "/w/web",
  relDir: "web",
  name: "web",
  runner: "vitest",
};
const make: TreeProject = {
  id: "custom:cmd-1",
  kind: "custom",
  dir: "/w/ex",
  relDir: "ex",
  name: "Elixir",
  runner: "custom",
  command: "mix test",
};

function py(file: string, suite: string, name: string, line = 1): TreeItem {
  const id = `/w/backend/${file}::${suite ? suite + "::" : ""}${name}`;
  return { id, name, suite, filePath: `/w/backend/${file}`, line, kind: "func", projectId: api.id };
}

function js(file: string, suite: string, name: string): TreeItem {
  const id = `/w/web/${file}::${suite ? suite + " > " : ""}${name}`;
  return { id, name, suite, filePath: `/w/web/${file}`, line: 1, kind: "func", projectId: web.id };
}

const items = [
  py("tests/test_cart.py", "TestCart", "test_add", 3),
  py("tests/test_cart.py", "TestCart", "test_remove", 6),
  py("tests/test_auth.py", "", "test_login"),
  js("src/a.test.ts", "outer > inner", "works"),
  js("src/a.test.ts", "outer", "after"),
];

const tree = () => buildTree([api, web, make], items);

describe("test tree", () => {
  it("groups tests by sub-project, file and nested suites", () => {
    const [b, w, m] = tree();
    expect(b.leaves).toHaveLength(3);
    expect(b.children.map((f) => f.label)).toEqual(["tests/test_auth.py", "tests/test_cart.py"]);
    const a = w.children[0];
    expect(a.children[0].label).toBe("outer");
    expect(a.children[0].children.map((c) => c.label)).toEqual(["inner", "after"]);
    // A custom command has no tests of its own: the sub-project itself is selectable.
    expect(m.leaves).toEqual(["custom:cmd-1"]);
  });

  it("runs a selection as coarse targets: whole sub-project, whole file, single tests", () => {
    const roots = tree();
    const sel = new Set([
      ...roots[1].leaves, // all of web
      items[0].id, // one test of test_cart.py
      items[2].id, // all of test_auth.py
      "custom:cmd-1",
    ]);
    const targets = selectionTargets(roots, sel);
    expect(targets).toEqual([
      { projectId: "python:backend", filePath: "/w/backend/tests/test_auth.py", tests: [] },
      { projectId: "python:backend", filePath: "/w/backend/tests/test_cart.py", tests: [items[0]] },
      { projectId: "js:web", filePath: "", tests: [] },
      { projectId: "custom:cmd-1", filePath: "", tests: [] },
    ]);
  });

  it("never runs unchecked tests", () => {
    const roots = tree();
    const sel = toggleNode(roots[0].children[1].children[0], new Set()); // class TestCart
    const off = toggleNode(
      roots[0].children[1].children[0].children[1], // test_remove
      sel,
    );
    const targets = selectionTargets(roots, off);
    expect(targets).toHaveLength(1);
    expect(targets[0].tests.map((t) => t.name)).toEqual(["test_add"]);
  });

  it("rolls subtests, parameter sets and file errors up into the tree", () => {
    const roots = tree();
    const idx = indexResults([
      { id: items[0].id, filePath: items[0].filePath, status: "passed" },
      // test_remove itself was not reported, only one of its parameter sets
      { id: items[1].id + "[2]", parentId: items[1].id, filePath: "", status: "failed" },
      // the auth file failed to import
      {
        id: "/w/backend/tests/test_auth.py",
        filePath: "/w/backend/tests/test_auth.py",
        status: "failed",
      },
    ]);
    const cart = roots[0].children[1];
    expect(nodeStatus(cart.children[0].children[0], idx)).toBe("passed");
    expect(nodeStatus(cart.children[0].children[1], idx)).toBe("failed");
    expect(nodeStatus(cart, idx)).toBe("failed");
    expect(nodeStatus(roots[0].children[0], idx)).toBe("failed");
    expect(failedLeaves(roots, idx).sort()).toEqual([items[1].id, items[2].id].sort());
    expect(nodeStatus(roots[1], idx)).toBe("none");
  });

  it("forgets checked tests that no longer exist", () => {
    expect([...pruneSelection(tree(), [items[0].id, "/w/backend/gone.py::test_x"])]).toEqual([
      items[0].id,
    ]);
  });

  it("filters by name keeping the path to each match", () => {
    const roots = tree();
    const idx = indexResults([]);
    const f = filterTree(roots, "INNER", false, idx);
    expect(f).toHaveLength(1);
    expect(f[0].children[0].children[0].children[0].label).toBe("inner");
    expect(f[0].children[0].children[0].children).toHaveLength(1); // "after" is gone
    const failed = filterTree(
      roots,
      "",
      true,
      indexResults([{ id: items[3].id, filePath: "", status: "failed" }]),
    );
    expect(failed.map((r) => r.label)).toEqual(["web"]);
  });

  it("offers Debug only where the debugger can run the test (not Django's runner)", () => {
    const roots = tree();
    expect(canDebug(roots[0].children[1].children[0].children[0])).toBe(true); // pytest
    expect(canDebug(roots[1].children[0].children[0].children[1])).toBe(true); // vitest
    const django = buildTree([{ ...api, runner: "django" }], [items[0]]);
    expect(canDebug(django[0].children[0].children[0].children[0])).toBe(false);
    expect(canDebug(roots[0])).toBe(false);
  });
});
