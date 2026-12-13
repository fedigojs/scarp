import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Chunk } from "@codemirror/merge";
import { Text } from "@codemirror/state";
import { afterAll, describe, expect, it } from "vitest";
import { buildChunkPatch } from "../src/lib/editor/chunkPatch";

// The side-by-side diff stages, unstages and reverts one block with a patch from buildChunkPatch,
// applied by `git apply --unidiff-zero` (forward to stage, reversed to revert/unstage). A wrong
// patch fails, or worse, changes other lines. Each case is checked with real git: every block
// applies on its own, and applying all blocks turns one side into the other.

const dir = mkdtempSync(join(tmpdir(), "scarp-chunk-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

function apply(content: string, patch: string, reverse: boolean): string {
  const file = join(dir, "f.txt");
  writeFileSync(file, content);
  execFileSync("git", ["apply", "--unidiff-zero", ...(reverse ? ["-R"] : []), "-"], {
    cwd: dir,
    input: patch,
    stdio: ["pipe", "pipe", "pipe"],
  });
  return readFileSync(file, "utf8");
}

const docOf = (s: string) => Text.of(s.split(/\r?\n/));

function patches(oldC: string, newC: string): string[] {
  const a = docOf(oldC);
  const b = docOf(newC);
  return Chunk.build(a, b).map((c) => buildChunkPatch("f.txt", c, a, oldC, b, newC));
}

const cases: Array<[string, string, string]> = [
  ["change in the middle", "a\nb\nc\nd\ne\n", "a\nB\nc\nd\ne\n"],
  ["two separate blocks", "1\n2\n3\n4\n5\n6\n7\n8\n", "1\nTWO\n3\n4\n5\n6\nSEVEN\n8\n"],
  ["insert at the top", "a\nb\n", "new\na\nb\n"],
  ["insert at the end", "a\nb\n", "a\nb\nc\nd\n"],
  ["insert in the middle", "a\nb\nc\n", "a\nb\nx\ny\nc\n"],
  ["delete the first line", "a\nb\nc\n", "b\nc\n"],
  ["delete the last line", "a\nb\nc\n", "a\nb\n"],
  ["delete everything", "a\nb\n", ""],
  ["new file", "", "a\nb\n"],
  ["change last line without newline", "a\nb", "a\nB"],
  ["add a newline at end of file", "a\nb", "a\nb\n"],
  ["drop the newline at end of file", "a\nb\n", "a\nb"],
  ["append after a line without newline", "a\nb", "a\nb\nc\n"],
  ["CRLF file", "a\r\nb\r\nc\r\n", "a\r\nB\r\nc\r\n"],
];

describe.each(cases)("%s", (_name, oldC, newC) => {
  const ps = patches(oldC, newC);

  it("has at least one block", () => expect(ps.length).toBeGreaterThan(0));

  it("stages each block alone on the old content", () => {
    for (const p of ps) expect(() => apply(oldC, p, false)).not.toThrow();
  });

  it("reverts each block alone on the new content", () => {
    for (const p of ps) expect(() => apply(newC, p, true)).not.toThrow();
  });

  it("all blocks forward give the new content, all reversed give the old", () => {
    let fwd = oldC;
    let back = newC;
    for (const p of [...ps].reverse()) {
      fwd = apply(fwd, p, false);
      back = apply(back, p, true);
    }
    expect(fwd).toBe(newC);
    expect(back).toBe(oldC);
  });
});

it("reverting one block leaves the other block alone", () => {
  const oldC = "1\n2\n3\n4\n5\n6\n7\n8\n";
  const newC = "1\nTWO\n3\n4\n5\n6\nSEVEN\n8\n";
  const [first, second] = patches(oldC, newC);
  expect(apply(newC, first, true)).toBe("1\n2\n3\n4\n5\n6\nSEVEN\n8\n");
  expect(apply(newC, second, true)).toBe("1\nTWO\n3\n4\n5\n6\n7\n8\n");
});
