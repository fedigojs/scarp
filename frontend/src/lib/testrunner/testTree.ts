// The project test tree: sub-project → (folder →) file → suite → test, with checkbox selection
// and the statuses of the latest results. Pure functions, so the panel and the store share one
// model. Folders are optional: with them a Django backend reads backend → tests/access → files.

export interface TreeProject {
  id: string;
  kind: string;
  dir: string;
  relDir: string;
  name: string;
  runner: string;
  command?: string;
}

export interface TreeItem {
  id: string;
  name: string;
  suite: string;
  filePath: string;
  line: number;
  kind: string;
  projectId?: string;
}

export interface TreeResult {
  id: string;
  parentId?: string;
  filePath: string;
  status: string;
}

export type NodeKind = "group" | "project" | "dir" | "file" | "suite" | "test";

export interface TestNode {
  key: string;
  kind: NodeKind;
  label: string;
  children: TestNode[];
  /** Selectable leaves under this node (test IDs; a custom command project is its own leaf). */
  leaves: string[];
  project: TreeProject;
  filePath?: string;
  /** Absolute folder of a dir node. */
  dirPath?: string;
  line?: number;
  item?: TreeItem;
  /** Dim text after the label: why a file is related, where a slow test lives. */
  hint?: string;
}

export type Status = "failed" | "running" | "passed" | "skipped" | "none";

/** Separator of nested describe titles in a JS test's suite (matches the backend). */
const JS_SEP = " > ";

function suiteParts(project: TreeProject, suite: string): string[] {
  if (!suite) return [];
  if (project.kind === "js") return suite.split(JS_SEP);
  if (project.kind === "rust") return suite.split("::");
  return [suite];
}

function relPath(project: TreeProject, file: string): string {
  const dir = project.dir.endsWith("/") ? project.dir : project.dir + "/";
  return file.startsWith(dir) ? file.slice(dir.length) : file;
}

export interface BuildOptions {
  /** Put files in their folders (single-child folder chains merge into one row). */
  folders?: boolean;
}

export function buildTree(
  projects: TreeProject[],
  items: TreeItem[],
  opts: BuildOptions = {},
): TestNode[] {
  const byProject = new Map<string, TreeItem[]>();
  for (const it of items) {
    const pid = it.projectId ?? "";
    let list = byProject.get(pid);
    if (!list) byProject.set(pid, (list = []));
    list.push(it);
  }
  const roots: TestNode[] = [];
  for (const p of projects) {
    const root: TestNode = {
      key: `p:${p.id}`,
      kind: "project",
      label: p.name,
      children: [],
      leaves: [],
      project: p,
    };
    const list = byProject.get(p.id) ?? [];
    if (list.length === 0) {
      if (p.kind !== "custom") continue;
      root.leaves = [p.id];
      roots.push(root);
      continue;
    }
    const files = new Map<string, TestNode>();
    const sorted = [...list].sort((a, b) =>
      a.filePath === b.filePath ? a.line - b.line : a.filePath < b.filePath ? -1 : 1,
    );
    for (const it of sorted) {
      let file = files.get(it.filePath);
      if (!file) {
        file = {
          key: `f:${it.filePath}`,
          kind: "file",
          label: relPath(p, it.filePath),
          children: [],
          leaves: [],
          project: p,
          filePath: it.filePath,
          line: 1,
        };
        files.set(it.filePath, file);
        root.children.push(file);
      }
      let parent = file;
      const path: string[] = [];
      for (const part of suiteParts(p, it.suite)) {
        path.push(part);
        const key = `s:${it.filePath}::${path.join("\u0000")}`;
        let s = parent.children.find((c) => c.key === key);
        if (!s) {
          s = {
            key,
            kind: "suite",
            label: part,
            children: [],
            leaves: [],
            project: p,
            filePath: it.filePath,
            line: it.line,
          };
          parent.children.push(s);
        }
        parent = s;
      }
      parent.children.push({
        key: `t:${it.id}`,
        kind: "test",
        label: it.name,
        children: [],
        leaves: [it.id],
        project: p,
        filePath: it.filePath,
        line: it.line,
        item: it,
      });
    }
    if (opts.folders) {
      root.children = foldersOf(p, root.children);
      // backend → tests → access… reads better as backend (tests/) → access…
      const only = root.children.length === 1 ? root.children[0] : null;
      if (only?.kind === "dir") {
        root.children = only.children;
        root.hint = only.label + "/";
      }
    }
    fillLeaves(root);
    roots.push(root);
  }
  return roots;
}

interface DirTrie {
  dirs: Map<string, DirTrie>;
  files: TestNode[];
}

/**
 * Regroups a sub-project's file nodes into folder nodes. A folder whose only child is a folder
 * merges with it (tests/access), and the labels of files become their bare names.
 */
function foldersOf(p: TreeProject, files: TestNode[]): TestNode[] {
  const top: DirTrie = { dirs: new Map(), files: [] };
  for (const f of files) {
    const parts = f.label.split("/");
    let at = top;
    for (const d of parts.slice(0, -1)) {
      let next = at.dirs.get(d);
      if (!next) at.dirs.set(d, (next = { dirs: new Map(), files: [] }));
      at = next;
    }
    f.label = parts[parts.length - 1];
    at.files.push(f);
  }
  const base = p.dir.endsWith("/") ? p.dir.slice(0, -1) : p.dir;
  const emit = (t: DirTrie, rel: string): TestNode[] => {
    const out: TestNode[] = [];
    const names = [...t.dirs.keys()].sort();
    for (const name of names) {
      let sub = t.dirs.get(name)!;
      let label = name;
      while (sub.files.length === 0 && sub.dirs.size === 1) {
        const [n, only] = [...sub.dirs.entries()][0];
        label += "/" + n;
        sub = only;
      }
      const path = rel ? `${rel}/${label}` : label;
      out.push({
        key: `d:${p.id}:${path}`,
        kind: "dir",
        label,
        children: emit(sub, path),
        leaves: [],
        project: p,
        dirPath: `${base}/${path}`,
      });
    }
    return out.concat(t.files);
  };
  return emit(top, "");
}

/** File nodes under n, through folders. */
export function fileNodes(n: TestNode): TestNode[] {
  if (n.kind === "file") return [n];
  if (n.kind === "suite" || n.kind === "test") return [];
  return n.children.flatMap(fileNodes);
}

function fillLeaves(n: TestNode): string[] {
  if (n.kind === "test") return n.leaves;
  if (n.children.length === 0) return n.leaves;
  n.leaves = n.children.flatMap(fillLeaves);
  return n.leaves;
}

// ---------- statuses ----------

const RANK: Record<Status, number> = { failed: 4, running: 3, passed: 2, skipped: 1, none: 0 };

function worse(a: Status, b: Status): Status {
  return RANK[a] >= RANK[b] ? a : b;
}

function asStatus(s: string | undefined): Status {
  return s === "failed" || s === "running" || s === "passed" || s === "skipped" ? s : "none";
}

/** Index of results for status lookups: by ID, by the tree test they roll up into, by file. */
export interface ResultIndex {
  byId: Map<string, Status>;
  byParent: Map<string, Status>;
  byFile: Map<string, Status>;
}

export function indexResults(results: Iterable<TreeResult>): ResultIndex {
  const idx: ResultIndex = { byId: new Map(), byParent: new Map(), byFile: new Map() };
  for (const r of results) {
    const st = asStatus(r.status);
    idx.byId.set(r.id, st);
    if (r.parentId) idx.byParent.set(r.parentId, worse(idx.byParent.get(r.parentId) ?? "none", st));
    // A result keyed by a bare file path is a file-level result (import error, node --test).
    if (r.id === r.filePath) idx.byFile.set(r.id, worse(idx.byFile.get(r.id) ?? "none", st));
  }
  return idx;
}

export function leafStatus(id: string, idx: ResultIndex): Status {
  const own = idx.byId.get(id);
  const sub = idx.byParent.get(id);
  if (own && sub) return worse(own, sub);
  return own ?? sub ?? "none";
}

/** Status of any node: the worst of its tests, plus file-level results for files. */
export function nodeStatus(n: TestNode, idx: ResultIndex): Status {
  let st: Status = "none";
  if (n.kind === "file" && n.filePath) st = idx.byFile.get(n.filePath) ?? "none";
  if (n.kind === "project" && n.leaves.length === 1 && n.leaves[0] === n.project.id) {
    st = worse(st, leafStatus(n.project.id, idx));
  }
  let seenOnly: Status = "none";
  for (const id of n.leaves) {
    const s = leafStatus(id, idx);
    seenOnly = worse(seenOnly, s);
    if (seenOnly === "failed") break;
  }
  return worse(st, seenOnly);
}

/** Test IDs whose latest result failed (for Run Failed). */
export function failedLeaves(roots: TestNode[], idx: ResultIndex): string[] {
  const out: string[] = [];
  for (const r of roots)
    for (const id of r.leaves) if (leafStatus(id, idx) === "failed") out.push(id);
  // A file that failed to load fails all of its tests.
  for (const r of roots) {
    for (const f of fileNodes(r)) {
      if (f.filePath && idx.byFile.get(f.filePath) === "failed") {
        for (const id of f.leaves) if (!out.includes(id)) out.push(id);
      }
    }
  }
  return out;
}

// ---------- selection ----------

export type CheckState = "all" | "some" | "none";

export function checkState(n: TestNode, selected: ReadonlySet<string>): CheckState {
  let any = false;
  let all = true;
  for (const id of n.leaves) {
    if (selected.has(id)) any = true;
    else all = false;
    if (any && !all) return "some";
  }
  return any && all ? "all" : any ? "some" : "none";
}

/** Clicking a checkbox: a fully checked node unchecks all its tests, otherwise checks all. */
export function toggleNode(n: TestNode, selected: ReadonlySet<string>): Set<string> {
  const next = new Set(selected);
  const on = checkState(n, selected) !== "all";
  for (const id of n.leaves) {
    if (on) next.add(id);
    else next.delete(id);
  }
  return next;
}

/** Drops selected IDs that no longer exist (tests renamed or deleted since last time). */
export function pruneSelection(roots: TestNode[], selected: Iterable<string>): Set<string> {
  const known = new Set(roots.flatMap((r) => r.leaves));
  return new Set([...selected].filter((id) => known.has(id)));
}

export interface RunTarget {
  projectId: string;
  /** "" = the whole sub-project. */
  filePath: string;
  /** Empty = the whole file. */
  tests: TreeItem[];
}

/**
 * Turns selected test IDs into run targets as coarse as possible: a fully selected sub-project
 * runs whole (one plain `go test ./...`, `pytest`…), a fully selected folder of a pytest
 * sub-project runs as that folder (`pytest tests/access`), a fully selected file runs as a file,
 * and only partly selected files list single tests. Runners then don't get huge filters.
 */
export function selectionTargets(roots: TestNode[], selected: ReadonlySet<string>): RunTarget[] {
  const out: RunTarget[] = [];
  const walk = (p: TestNode, n: TestNode) => {
    for (const c of n.children) {
      const cs = checkState(c, selected);
      if (cs === "none") continue;
      if (c.kind === "dir") {
        // Only pytest takes a folder; other runners get the folder's files.
        if (cs === "all" && c.dirPath && p.project.runner === "pytest") {
          out.push({ projectId: p.project.id, filePath: c.dirPath, tests: [] });
        } else walk(p, c);
        continue;
      }
      if (c.kind !== "file" || !c.filePath) continue;
      if (cs === "all") {
        out.push({ projectId: p.project.id, filePath: c.filePath, tests: [] });
        continue;
      }
      const tests: TreeItem[] = [];
      collectItems(c, selected, tests);
      out.push({ projectId: p.project.id, filePath: c.filePath, tests });
    }
  };
  for (const p of roots) {
    const st = checkState(p, selected);
    if (st === "none") continue;
    if (st === "all") {
      out.push({ projectId: p.project.id, filePath: "", tests: [] });
      continue;
    }
    walk(p, p);
  }
  return out;
}

function collectItems(n: TestNode, selected: ReadonlySet<string>, out: TreeItem[]) {
  if (n.kind === "test") {
    if (n.item && selected.has(n.item.id)) out.push(n.item);
    return;
  }
  for (const c of n.children) collectItems(c, selected, out);
}

/** Run targets for one node (the row ▶ button), ignoring the checkboxes. */
export function nodeTargets(roots: TestNode[], n: TestNode): RunTarget[] {
  return selectionTargets(roots, new Set(n.leaves));
}

// ---------- filtering ----------

/**
 * Keeps nodes whose label matches query (case-insensitive) with their ancestors, and every
 * descendant of a matching sub-project, file or suite. failedOnly keeps failed tests only.
 */
export function filterTree(
  roots: TestNode[],
  query: string,
  failedOnly: boolean,
  idx: ResultIndex,
): TestNode[] {
  const q = query.trim().toLowerCase();
  if (!q && !failedOnly) return roots;
  const keep = (n: TestNode, parentMatched: boolean): TestNode | null => {
    const matched = parentMatched || !q || n.label.toLowerCase().includes(q);
    if (n.kind === "test" || n.children.length === 0) {
      if (!matched) return null;
      if (failedOnly && nodeStatus(n, idx) !== "failed") return null;
      return n;
    }
    const children = n.children
      .map((c) => keep(c, matched))
      .filter((c): c is TestNode => c !== null);
    if (children.length === 0) {
      if (n.kind === "file" && failedOnly && matched && nodeStatus(n, idx) === "failed") {
        return { ...n, children: [] };
      }
      return null;
    }
    return { ...n, children };
  };
  return roots.map((r) => keep(r, false)).filter((r): r is TestNode => r !== null);
}

/** Rows to draw: the tree flattened through expanded nodes. */
export function visibleRows(
  roots: TestNode[],
  expanded: ReadonlySet<string>,
  expandAll: boolean,
): { node: TestNode; depth: number }[] {
  const rows: { node: TestNode; depth: number }[] = [];
  const walk = (n: TestNode, depth: number) => {
    rows.push({ node: n, depth });
    if (n.children.length > 0 && (expandAll || expanded.has(n.key))) {
      for (const c of n.children) walk(c, depth + 1);
    }
  };
  for (const r of roots) walk(r, 0);
  return rows;
}

/** Which runners the debugger can drive: one test at a time. */
export function canDebug(n: TestNode): boolean {
  if (n.kind !== "test" || !n.item) return false;
  const { kind, runner } = n.project;
  if (kind === "python") return runner === "pytest";
  return kind === "go" || kind === "js" || kind === "rust";
}
