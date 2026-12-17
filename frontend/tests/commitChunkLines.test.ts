import { Chunk } from "@codemirror/merge";
import { Text } from "@codemirror/state";
import { describe, expect, it } from "vitest";
import { chunkLines, type ChunkLines } from "../src/lib/editor/chunkPatch";

// A commit diff's arrow sends a block as line ranges (chunkLines); the backend cuts those lines
// out of the commit's two versions of the file (internal/git/commitrestore.go). A range off by
// one line restores the wrong lines into the user's file. Each case checks that the ranges,
// cut the way the backend does, turn the new content back into the old one block by block.

const docOf = (s: string) => Text.of(s.split(/\r?\n/));

/** Lines keeping their endings, as the backend's gitLineSlice splits them. */
function gitLines(s: string): string[] {
  return s === "" ? [] : s.split(/(?<=\n)/);
}

function ranges(oldC: string, newC: string): ChunkLines[] {
  const a = docOf(oldC);
  const b = docOf(newC);
  return Chunk.build(a, b).map((c) => chunkLines(c, a, oldC, b, newC));
}

/** Replaces the range's new lines with its old lines in content (a copy of newC's layout). */
function restore(lines: string[], oldL: string[], r: ChunkLines): string[] {
  const out = [...lines];
  out.splice(
    r.newStart - 1,
    r.newLines,
    ...oldL.slice(r.oldStart - 1, r.oldStart - 1 + r.oldLines),
  );
  return out;
}

const cases: Array<[string, string, string]> = [
  ["change in the middle", "a\nb\nc\nd\ne\n", "a\nB\nc\nd\ne\n"],
  ["two separate blocks", "1\n2\n3\n4\n5\n6\n7\n8\n", "1\nTWO\n3\n4\n5\n6\nSEVEN\n8\n"],
  ["lines deleted by the commit", "a\nb\nc\nd\n", "a\nd\n"],
  ["lines added by the commit", "a\nd\n", "a\nb\nc\nd\n"],
  ["first line", "a\nb\nc\n", "A\nb\nc\n"],
  ["file added by the commit", "", "a\nb\n"],
  ["change last line without newline", "a\nb", "a\nB"],
  ["newline added at end of file", "a\nb", "a\nb\n"],
  ["newline dropped at end of file", "a\nb\n", "a\nb"],
  ["appended after a line without newline", "a\nb", "a\nb\nc\n"],
  ["CRLF file", "a\r\nb\r\nc\r\n", "a\r\nB\r\nc\r\n"],
];

describe.each(cases)("%s", (_name, oldC, newC) => {
  const rs = ranges(oldC, newC);
  const oldL = gitLines(oldC);
  const newL = gitLines(newC);

  it("ranges stay inside the file", () => {
    expect(rs.length).toBeGreaterThan(0);
    for (const r of rs) {
      expect(r.oldStart).toBeGreaterThanOrEqual(1);
      expect(r.newStart).toBeGreaterThanOrEqual(1);
      expect(r.oldStart - 1 + r.oldLines).toBeLessThanOrEqual(oldL.length);
      expect(r.newStart - 1 + r.newLines).toBeLessThanOrEqual(newL.length);
      expect(r.oldLines + r.newLines).toBeGreaterThan(0);
    }
  });

  it("restoring every block gives the old content", () => {
    let lines = newL;
    for (const r of [...rs].reverse()) lines = restore(lines, oldL, r);
    expect(lines.join("")).toBe(oldC);
  });
});

it("restoring one block leaves the other as committed", () => {
  const oldC = "1\n2\n3\n4\n5\n6\n7\n8\n";
  const newC = "1\nTWO\n3\n4\n5\n6\nSEVEN\n8\n";
  const [first, second] = ranges(oldC, newC);
  const oldL = gitLines(oldC);
  expect(restore(gitLines(newC), oldL, first).join("")).toBe("1\n2\n3\n4\n5\n6\nSEVEN\n8\n");
  expect(restore(gitLines(newC), oldL, second).join("")).toBe("1\nTWO\n3\n4\n5\n6\n7\n8\n");
});
