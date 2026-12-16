import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import { autoResolveText, classifyConflictFile } from "../src/lib/editor/autoResolve";

// The Conflicts dialog writes and stages what autoResolveText returns without showing it to
// anyone first, so a wrong merge here silently ends up in a commit.

const dir = mkdtempSync(join(tmpdir(), "scarp-autoresolve-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

/** git merge-file result, or null when git reports conflicts. */
function gitMerge(base: string, ours: string, theirs: string): string | null {
  const f = (n: string, c: string) => (writeFileSync(join(dir, n), c), join(dir, n));
  try {
    return execFileSync("git", ["merge-file", "-p", f("o", ours), f("b", base), f("t", theirs)], {
      encoding: "utf8",
      stdio: ["pipe", "pipe", "pipe"],
    });
  } catch {
    return null;
  }
}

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

describe("autoResolveText", () => {
  it("merges edits to neighbouring lines that git reports as a conflict", () => {
    const base = '{\n  "a": 1,\n  "b": 2\n}\n';
    const ours = '{\n  "a": 10,\n  "b": 2\n}\n';
    const theirs = '{\n  "a": 1,\n  "b": 20\n}\n';
    expect(gitMerge(base, ours, theirs)).toBeNull();
    expect(autoResolveText(base, ours, theirs)).toEqual({
      kind: "resolved",
      text: '{\n  "a": 10,\n  "b": 20\n}\n',
      simple: 1,
    });
  });

  it("merges different words changed on the same line, keeping other changes", () => {
    const base = "head\nlet a = 1, b = 2;\ntail\n";
    const ours = "HEAD\nlet a = 10, b = 2;\ntail\n";
    const theirs = "head\nlet a = 1, b = 20;\ntail\nmore\n";
    expect(autoResolveText(base, ours, theirs)).toEqual({
      kind: "resolved",
      text: "HEAD\nlet a = 10, b = 20;\ntail\nmore\n",
      simple: 1,
    });
  });

  it("leaves a file with a real conflict alone", () => {
    const r = autoResolveText("a\nx = 1\nb\nc\n", "A\nx = 2\nb\nc\n", "a\nx = 3\nb\nC\n");
    expect(r).toEqual({ kind: "conflicts", count: 1 });
  });

  it("refuses to guess when there is no common base (add/add)", () => {
    expect(autoResolveText("", "a\nleft\n", "a\nright\n")).toEqual({
      kind: "conflicts",
      count: 1,
    });
  });

  it("keeps CRLF line endings", () => {
    const r = autoResolveText("a 1\r\nb\r\n", "a 2\r\nb\r\n", "a 1\r\nb\r\nc\r\n");
    expect(r).toEqual({ kind: "resolved", text: "a 2\r\nb\r\nc\r\n", simple: 0 });
  });

  it("skips files with mixed line endings instead of rewriting them", () => {
    expect(autoResolveText("a\r\nb\n", "A\r\nb\n", "a\r\nB\n").kind).toBe("skip");
    expect(autoResolveText("a\nb\n", "A\nb\n", "a\r\nB\r\n").kind).toBe("skip");
  });

  it("takes the side that changed the final newline", () => {
    expect(autoResolveText("a\nb", "A\nb", "a\nb\n")).toMatchObject({ text: "A\nb\n" });
    expect(autoResolveText("a\nb\n", "a\nb", "a\nB\n")).toMatchObject({ text: "a\nB" });
  });

  it("matches git merge-file whenever git merges cleanly (random cases)", () => {
    const rand = rng(11);
    let compared = 0;
    for (let i = 0; i < 120; i++) {
      const base = Array.from(
        { length: 1 + Math.floor(rand() * 25) },
        (_, k) => `w${k} ${Math.floor(rand() * 4)}`,
      );
      let tag = 0;
      const edit = (side: string) =>
        base.flatMap((l) => {
          const r = rand();
          const out = r < 0.08 ? [] : r < 0.16 ? [`${l} ${side}${tag++}`] : [l];
          return rand() < 0.05 ? [...out, `${side} new ${tag++}`] : out;
        });
      const t = (ls: string[]) => (ls.length ? ls.join("\n") + "\n" : "");
      const [b, o, th] = [t(base), t(edit("O")), t(edit("T"))];
      const git = gitMerge(b, o, th);
      if (git === null) continue;
      const r = autoResolveText(b, o, th);
      expect(r).toMatchObject({ kind: "resolved", text: git });
      compared++;
    }
    expect(compared).toBeGreaterThan(20);
  }, 20000);
});

describe("classifyConflictFile", () => {
  const file = {
    textMerge: true,
    editedSinceStop: false,
    baseContent: "a 1\nx\n",
    oursContent: "a 2\nx\n",
    theirsContent: "a 1\nx\nb\n",
  };

  it("resolves a plain text file nobody has touched", () => {
    expect(classifyConflictFile(file, false)).toMatchObject({ kind: "auto", text: "a 2\nx\nb\n" });
  });

  // Each of these would overwrite or misread something: a deletion or binary merged as text,
  // a file half-resolved by hand, or edits still unsaved in an editor tab.
  it.each([
    ["not mergeable as text", { ...file, textMerge: false }, false],
    ["edited since git stopped", { ...file, editedSinceStop: true }, false],
    ["unsaved in the editor", file, true],
  ])("leaves the file to a person: %s", (_n, cf, unsaved) => {
    expect(classifyConflictFile(cf, unsaved).kind).toBe("manual");
  });
});
