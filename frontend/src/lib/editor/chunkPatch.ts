// Builds a zero-context unified diff for one changed block (chunk) of a
// side-by-side diff, so a single block can be staged, unstaged or reverted
// with `git apply --unidiff-zero`, leaving the neighbouring blocks alone.

import type { Text } from "@codemirror/state";

export interface ChunkRange {
  fromA: number;
  toA: number;
  fromB: number;
  toB: number;
}

/** Splits file content into Git lines, each keeping its own line ending. */
function gitLines(content: string): string[] {
  if (content === "") return [];
  return content.split(/(?<=\n)/);
}

/**
 * Picks the Git lines that the chunk covers on one side. `doc` is that side's
 * CodeMirror document (built from `content`), `from`/`to` are the chunk's
 * positions in it. CodeMirror shows a trailing newline as an extra empty line;
 * that line is not a Git line, so it simply yields nothing.
 */
function sideLines(
  doc: Text,
  content: string,
  from: number,
  to: number,
): { start: number; lines: string[] } {
  const start = doc.lineAt(from).number;
  if (from === to) return { start, lines: [] };
  const last = to > doc.length ? doc.lines : doc.lineAt(to).number - 1;
  return { start, lines: gitLines(content).slice(start - 1, last) };
}

function body(prefix: string, lines: string[]): string {
  let out = "";
  for (const l of lines) {
    if (l.endsWith("\n")) out += prefix + l;
    else out += `${prefix}${l}\n\\ No newline at end of file\n`;
  }
  return out;
}

/**
 * Returns a patch that turns the chunk's A lines into its B lines. Apply it
 * forward to the A side (stage) or reversed to the B side (revert, unstage).
 */
export function buildChunkPatch(
  relPath: string,
  chunk: ChunkRange,
  docA: Text,
  contentA: string,
  docB: Text,
  contentB: string,
): string {
  const a = sideLines(docA, contentA, chunk.fromA, chunk.toA);
  const b = sideLines(docB, contentB, chunk.fromB, chunk.toB);
  // With zero lines, Git's hunk header names the line the change follows.
  const startA = a.lines.length ? a.start : a.start - 1;
  const startB = b.lines.length ? b.start : b.start - 1;
  return (
    `diff --git a/${relPath} b/${relPath}\n` +
    `--- a/${relPath}\n` +
    `+++ b/${relPath}\n` +
    `@@ -${startA},${a.lines.length} +${startB},${b.lines.length} @@\n` +
    body("-", a.lines) +
    body("+", b.lines)
  );
}

/** A chunk as 1-based line ranges, the shape the backend takes for a commit's block. */
export interface ChunkLines {
  oldStart: number;
  oldLines: number;
  newStart: number;
  newLines: number;
}

/**
 * The Git lines a chunk covers on each side. For a side with no lines, start is the line
 * the block sits before (one past the last line at the end of the file).
 */
export function chunkLines(
  chunk: ChunkRange,
  docA: Text,
  contentA: string,
  docB: Text,
  contentB: string,
): ChunkLines {
  const a = sideLines(docA, contentA, chunk.fromA, chunk.toA);
  const b = sideLines(docB, contentB, chunk.fromB, chunk.toB);
  return {
    oldStart: a.start,
    oldLines: a.lines.length,
    newStart: b.start,
    newLines: b.lines.length,
  };
}
