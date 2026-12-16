// Other views of the test tree: tests grouped by status, a group of the tests related to a
// change, and moving between failed tests. They are built from the file tree, so checking,
// running and statuses work the same way in every view.

import { fileNodes, leafStatus, type ResultIndex, type Status, type TestNode } from "./testTree";
import type { TestHistory } from "./testHistory";

/** A test slower than this (ms) is listed under Slow. */
export const SLOW_MS = 1000;
const SLOW_LIMIT = 100;

function rekey(n: TestNode, prefix: string): TestNode {
  return { ...n, key: `${prefix}/${n.key}`, children: n.children.map((c) => rekey(c, prefix)) };
}

/** A copy of n with only the tests in keep, or null when none is left. */
function keepLeaves(n: TestNode, keep: ReadonlySet<string>, prefix: string): TestNode | null {
  if (n.kind === "test") return keep.has(n.leaves[0]) ? rekey(n, prefix) : null;
  const children = n.children
    .map((c) => keepLeaves(c, keep, prefix))
    .filter((c): c is TestNode => c !== null);
  if (children.length === 0) return null;
  return {
    ...n,
    key: `${prefix}/${n.key}`,
    children,
    leaves: children.flatMap((c) => c.leaves),
  };
}

/** File label that also names the sub-project when there are several. */
function fileLabel(f: TestNode, many: boolean): string {
  const rel = f.filePath && f.project.dir ? f.filePath.slice(f.project.dir.length + 1) : f.label;
  return many ? `${f.project.name}/${rel}` : rel;
}

function group(key: string, label: string, children: TestNode[], hint = ""): TestNode {
  return {
    key,
    kind: "group",
    label,
    children,
    leaves: children.flatMap((c) => c.leaves),
    project: children[0].project,
    hint,
  };
}

function filesWith(roots: TestNode[], keep: ReadonlySet<string>, prefix: string): TestNode[] {
  const many = roots.length > 1;
  const out: TestNode[] = [];
  for (const r of roots) {
    for (const f of fileNodes(r)) {
      const c = keepLeaves(f, keep, prefix);
      if (c) out.push({ ...c, label: fileLabel(f, many) });
    }
  }
  return out;
}

export interface StatusView {
  idx: ResultIndex;
  history: TestHistory | null;
  /** Duration of a test this session, if it ran. */
  durationOf: (id: string) => number;
}

/**
 * Tests by their latest status: Failed, Slow (the slowest first), Not Run, Passed, Skipped.
 * A slow test is listed under Slow as well as under its status.
 */
export function statusGroups(roots: TestNode[], v: StatusView): TestNode[] {
  const by: Record<Status, Set<string>> = {
    failed: new Set(),
    running: new Set(),
    passed: new Set(),
    skipped: new Set(),
    none: new Set(),
  };
  const slow: { id: string; ms: number }[] = [];
  for (const r of roots) {
    for (const id of r.leaves) {
      if (id === r.project.id) continue; // a custom command project has no tests to list
      by[leafStatus(id, v.idx)].add(id);
      const ms = v.durationOf(id) || v.history?.tests[id]?.d || 0;
      if (ms >= SLOW_MS) slow.push({ id, ms });
    }
  }
  const out: TestNode[] = [];
  const add = (key: string, label: string, ids: Set<string>) => {
    if (ids.size === 0) return;
    const files = filesWith(roots, ids, key);
    if (files.length) out.push(group(key, label, files, `${ids.size}`));
  };
  add("g:running", "Running", by.running);
  add("g:failed", "Failed", by.failed);
  if (slow.length > 0) {
    slow.sort((a, b) => b.ms - a.ms);
    const top = slow.slice(0, SLOW_LIMIT);
    const tests = new Map<string, TestNode>();
    for (const r of roots) collectTests(r, tests);
    const many = roots.length > 1;
    const children: TestNode[] = [];
    for (const { id, ms } of top) {
      const t = tests.get(id);
      if (!t) continue;
      const where = t.filePath ? t.filePath.slice(t.project.dir.length + 1) : "";
      children.push({
        ...rekey(t, "g:slow"),
        hint: `${formatMs(ms)} · ${many ? t.project.name + "/" : ""}${where}`,
      });
    }
    if (children.length) {
      const more = slow.length > top.length ? ` of ${slow.length}` : "";
      out.push(
        group("g:slow", `Slow (over ${formatMs(SLOW_MS)})`, children, `${children.length}${more}`),
      );
    }
  }
  add("g:none", "Not Run", by.none);
  add("g:passed", "Passed", by.passed);
  add("g:skipped", "Skipped", by.skipped);
  return out;
}

function collectTests(n: TestNode, out: Map<string, TestNode>) {
  if (n.kind === "test") out.set(n.leaves[0], n);
  else for (const c of n.children) collectTests(c, out);
}

export function formatMs(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`;
  const m = Math.floor(ms / 60_000);
  return `${m} min ${Math.round((ms % 60_000) / 1000)} s`;
}

export interface RelatedFile {
  file: string;
  reasons: string[] | null;
}

/**
 * One group with the test files related to a change, each with its reasons as a hint. Null when
 * no test file in the tree is related.
 */
export function relatedGroup(
  roots: TestNode[],
  related: RelatedFile[],
  label: string,
): TestNode | null {
  const reasons = new Map(related.map((r) => [r.file, r.reasons ?? []]));
  const many = roots.length > 1;
  const files: TestNode[] = [];
  for (const r of roots) {
    for (const f of fileNodes(r)) {
      const why = f.filePath ? reasons.get(f.filePath) : undefined;
      if (!why) continue;
      files.push({ ...rekey(f, "g:related"), label: fileLabel(f, many), hint: why.join(", ") });
    }
  }
  if (files.length === 0) return null;
  return group("g:related", label, files, `${files.length} file${files.length === 1 ? "" : "s"}`);
}

/** Keys of n's ancestors in roots (outermost first), for revealing a node; null if absent. */
export function ancestorsOf(roots: TestNode[], key: string): string[] | null {
  const path: string[] = [];
  const walk = (n: TestNode): boolean => {
    if (n.key === key) return true;
    path.push(n.key);
    for (const c of n.children) if (walk(c)) return true;
    path.pop();
    return false;
  };
  for (const r of roots) if (walk(r)) return path;
  return null;
}

/**
 * The next (dir 1) or previous (dir -1) failed test after the node with key from, in tree order,
 * wrapping around. Searches the whole tree, not only expanded rows.
 */
export function nextFailed(
  roots: TestNode[],
  from: string | null,
  dir: 1 | -1,
  idx: ResultIndex,
): TestNode | null {
  const order: TestNode[] = [];
  // exact: from is a failed test at order[exact]; pos: from is another node, and the failed
  // tests after it start at order[pos].
  let exact = -1;
  let pos = -1;
  const walk = (n: TestNode) => {
    const failed = n.kind === "test" && leafStatus(n.leaves[0], idx) === "failed";
    if (n.key === from) {
      if (failed) exact = order.length;
      else pos = order.length;
    }
    if (failed) order.push(n);
    for (const c of n.children) walk(c);
  };
  for (const r of roots) walk(r);
  const len = order.length;
  if (len === 0) return null;
  let i: number;
  if (exact >= 0) i = exact + dir;
  else if (pos >= 0) i = dir === 1 ? pos : pos - 1;
  else i = dir === 1 ? 0 : len - 1;
  return order[((i % len) + len) % len];
}
