import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import {
  buildThreeWayPlan,
  computeDiffSpans,
  mergeSimpleConflict,
  type MergeRegion,
} from "../src/lib/editor/threeWayDiff";

// The 3-way merge window applies non-conflicting changes automatically and builds the result
// from these regions. If the regions lose, duplicate or misplace lines, the merge silently
// writes a wrong file. Randomized cases are checked against invariants and against
// `git merge-file`.

/** Small deterministic PRNG so failures are reproducible. */
function rng(seed: number) {
  let s = seed >>> 0;
  return () => {
    s = (s + 0x6d2b79f5) >>> 0;
    let t = s;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** Randomly edits lines: change, delete or insert, with a small vocabulary so lines repeat. */
function mutate(lines: string[], rand: () => number, tag: string): string[] {
  const out: string[] = [];
  for (const l of lines) {
    const r = rand();
    if (r < 0.08) continue;
    if (r < 0.16) out.push(`${tag}${Math.floor(rand() * 3)}`);
    else out.push(l);
    if (rand() < 0.06) out.push(`${tag}+${Math.floor(rand() * 3)}`);
  }
  return out;
}

function applySpans(a: string[], b: string[]) {
  const spans = computeDiffSpans(a, b);
  const out: string[] = [];
  let pos = 0;
  for (const s of spans) {
    out.push(...a.slice(pos, s.baseStart), ...b.slice(s.otherStart, s.otherEnd));
    pos = s.baseEnd;
  }
  return [...out, ...a.slice(pos)];
}

describe("computeDiffSpans", () => {
  it("rebuilds the other side from the spans (random cases)", () => {
    const rand = rng(1);
    for (let i = 0; i < 300; i++) {
      const a = Array.from({ length: Math.floor(rand() * 40) }, () => `l${Math.floor(rand() * 6)}`);
      const b = mutate(a, rand, "x");
      expect(applySpans(a, b)).toEqual(b);
    }
  });

  it("rebuilds very large, fully different files (fallback path)", () => {
    const a = Array.from({ length: 5000 }, (_, i) => `a${i}`);
    const b = Array.from({ length: 5000 }, (_, i) => `b${i}`);
    expect(applySpans(a, b)).toEqual(b);
  });
});

const concat = (rs: MergeRegion[], side: "baseLines" | "leftLines" | "rightLines") =>
  rs.flatMap((r) => r[side]);

/** What the merge window produces when every non-conflicting change is taken. */
function autoMerge(rs: MergeRegion[]): string[] {
  return rs.flatMap((r) => (r.kind === "rightOnly" ? r.rightLines : r.leftLines));
}

const dir = mkdtempSync(join(tmpdir(), "scarp-merge-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

/** git merge-file result, or null when git reports conflicts. */
function gitMerge(base: string, left: string, right: string): string | null {
  const f = (n: string, c: string) => (writeFileSync(join(dir, n), c), join(dir, n));
  try {
    return execFileSync("git", ["merge-file", "-p", f("l", left), f("b", base), f("r", right)], {
      encoding: "utf8",
      stdio: ["pipe", "pipe", "pipe"],
    });
  } catch {
    return null;
  }
}

const text = (ls: string[]) => (ls.length ? ls.join("\n") + "\n" : "");

function checkPlan(base: string[], left: string[], right: string[]) {
  const plan = buildThreeWayPlan(text(base), text(left), text(right));
  const rs = plan.regions;
  expect(concat(rs, "baseLines")).toEqual(base);
  expect(concat(rs, "leftLines")).toEqual(left);
  expect(concat(rs, "rightLines")).toEqual(right);
  for (const r of rs) {
    if (r.kind === "equal") expect([r.leftLines, r.rightLines]).toEqual([r.baseLines, r.baseLines]);
    if (r.kind === "leftOnly") expect(r.rightLines).toEqual(r.baseLines);
    if (r.kind === "rightOnly") expect(r.leftLines).toEqual(r.baseLines);
    if (r.kind === "bothSame") expect(r.leftLines).toEqual(r.rightLines);
  }
  const center =
    plan.initialCenterText === "" ? [] : plan.initialCenterText.replace(/\n$/, "").split("\n");
  expect(center.length).toBe(plan.initialCenterRanges.at(-1)?.end ?? 0);
  return rs;
}

describe("buildThreeWayPlan", () => {
  it("keeps every line of every side and classifies regions correctly (random cases)", () => {
    // Small vocabulary: many repeated lines, where diff alignment is ambiguous.
    const rand = rng(7);
    for (let i = 0; i < 1000; i++) {
      const base = Array.from(
        { length: 1 + Math.floor(rand() * 30) },
        () => `l${Math.floor(rand() * 8)}`,
      );
      checkPlan(base, mutate(base, rand, "L"), mutate(base, rand, "R"));
    }
  });

  // Both sides delete one copy of a repeated line (blank lines, closing braces...). Diff may pick
  // a different copy on each side; the merge must still delete only one.
  it.each([
    ["adjacent copies", "a\nx\nx\nb\n", "a\nx\nb\n", "a\nx\nb\n", "a\nx\nb\n"],
    [
      "blank lines",
      "}\n\n\nfunc f() {\n",
      "}\n\nfunc f() {\n",
      "}\n\nfunc f() {\n",
      "}\n\nfunc f() {\n",
    ],
    [
      "copies with other edits around",
      "l5\nl1\nl0\nl7\nl1\nl0\nl0\nl5\n",
      "l5\nl1\nl0\nl7\nl1\nl0\nl5\nL\n",
      "R\nl5\nl1\nl0\nl7\nl1\nl0\nl5\n",
      "R\nl5\nl1\nl0\nl7\nl1\nl0\nl5\nL\n",
    ],
    ["three copies", "a\nl2\nl2\nl2\nb\n", "a\nl2\nl2\nb\n", "a\nl2\nl2\nb\n", "a\nl2\nl2\nb\n"],
  ])("both sides delete one duplicate line: %s", (_n, base, left, right, want) => {
    const rs = buildThreeWayPlan(base, left, right).regions;
    expect(rs.some((r) => r.kind === "conflict")).toBe(false);
    expect(text(autoMerge(rs))).toBe(want);
    expect(gitMerge(base, left, right)).toBe(want);
  });

  it("matches git merge-file when there is no conflict (unique lines)", () => {
    const rand = rng(3);
    for (let i = 0; i < 300; i++) {
      const base = Array.from({ length: 1 + Math.floor(rand() * 30) }, (_, k) => `line ${k}`);
      let tag = 0;
      const edit = (side: string) =>
        base.flatMap((l) => {
          const r = rand();
          const out = r < 0.08 ? [] : r < 0.16 ? [`${side} ${tag++}`] : [l];
          return rand() < 0.06 ? [...out, `${side} new ${tag++}`] : out;
        });
      const left = edit("L");
      const right = edit("R");
      const rs = checkPlan(base, left, right);
      if (rs.some((r) => r.kind === "conflict")) continue;
      const git = gitMerge(text(base), text(left), text(right));
      if (git !== null) expect(text(autoMerge(rs))).toBe(git);
    }
  });

  it("add/add conflict (no base) keeps shared lines equal", () => {
    const plan = buildThreeWayPlan("", "a\nleft\nz\n", "a\nright\nz\n");
    expect(plan.regions.map((r) => r.kind)).toEqual(["equal", "conflict", "equal"]);
  });
});

describe("mergeSimpleConflict", () => {
  const region = (base: string, left: string, right: string): MergeRegion => ({
    id: 0,
    kind: "conflict",
    baseStart: 0,
    baseEnd: 1,
    leftStart: 0,
    leftEnd: 1,
    rightStart: 0,
    rightEnd: 1,
    baseLines: base.split("\n"),
    leftLines: left.split("\n"),
    rightLines: right.split("\n"),
  });

  it("merges different words changed on the same line", () => {
    expect(
      mergeSimpleConflict(region("let a = 1, b = 2;", "let a = 10, b = 2;", "let a = 1, b = 20;")),
    ).toEqual(["let a = 10, b = 20;"]);
  });

  it("refuses when the same word changed differently", () => {
    expect(mergeSimpleConflict(region("x = 1", "x = 2", "x = 3"))).toBeNull();
  });

  it("refuses insertions at the same place (order unknown)", () => {
    expect(mergeSimpleConflict(region("f(a)", "f(a, b)", "f(a, c)"))).toBeNull();
  });

  it("accepts the same change made on both sides", () => {
    expect(mergeSimpleConflict(region("a b c", "a B c", "a B c"))).toEqual(["a B c"]);
  });
});
