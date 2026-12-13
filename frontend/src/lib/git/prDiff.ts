// Pure helpers for GitHub PR unified diffs and ```suggestion code blocks.

export type DiffRowKind = "hunk" | "add" | "del" | "ctx" | "meta";

export interface DiffRow {
  kind: DiffRowKind;
  hunkIndex: number;
  oldLine: number | null;
  newLine: number | null;
  /** GitHub review comment side for commentable lines, or null for hunk/meta rows. */
  side: "LEFT" | "RIGHT" | null;
  /** Line number to send to GitHub's review comment API (newLine for RIGHT, oldLine for LEFT). */
  commentLine: number | null;
  /** Raw diff line including leading +, -, or space. */
  raw: string;
  /** Line content without the leading diff prefix (+, -, space) for code rows. */
  text: string;
}

const HUNK_RE = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/;

/**
 * Parses a GitHub unified diff `patch` string into line-numbered rows so the UI can show
 * old/new line numbers, attach review threads under their exact line, and create single- or
 * multi-line diff comments.
 */
export function parseUnifiedPatch(patch: string): DiffRow[] {
  if (!patch) return [];
  const rawLines = patch.split("\n");
  const out: DiffRow[] = [];
  let oldLn = 0;
  let newLn = 0;
  let hunkIndex = -1;

  for (const raw of rawLines) {
    const m = HUNK_RE.exec(raw);
    if (m) {
      hunkIndex += 1;
      oldLn = parseInt(m[1], 10);
      newLn = parseInt(m[2], 10);
      out.push({
        kind: "hunk",
        hunkIndex,
        oldLine: null,
        newLine: null,
        side: null,
        commentLine: null,
        raw,
        text: raw,
      });
      continue;
    }

    if (raw.startsWith("\\")) {
      out.push({
        kind: "meta",
        hunkIndex,
        oldLine: null,
        newLine: null,
        side: null,
        commentLine: null,
        raw,
        text: raw,
      });
      continue;
    }

    if (hunkIndex < 0) {
      out.push({
        kind: "meta",
        hunkIndex,
        oldLine: null,
        newLine: null,
        side: null,
        commentLine: null,
        raw,
        text: raw,
      });
      continue;
    }

    if (raw.startsWith("+")) {
      const ln = newLn++;
      out.push({
        kind: "add",
        hunkIndex,
        oldLine: null,
        newLine: ln,
        side: "RIGHT",
        commentLine: ln,
        raw,
        text: raw.slice(1),
      });
    } else if (raw.startsWith("-")) {
      const ln = oldLn++;
      out.push({
        kind: "del",
        hunkIndex,
        oldLine: ln,
        newLine: null,
        side: "LEFT",
        commentLine: ln,
        raw,
        text: raw.slice(1),
      });
    } else {
      const o = oldLn++;
      const n = newLn++;
      out.push({
        kind: "ctx",
        hunkIndex,
        oldLine: o,
        newLine: n,
        side: "RIGHT",
        commentLine: n,
        raw,
        text: raw.startsWith(" ") ? raw.slice(1) : raw,
      });
    }
  }
  return out;
}

export type BodySegment =
  { kind: "markdown"; text: string } | { kind: "suggestion"; code: string; index: number };

const FENCE_OPEN_RE = /^ {0,3}(`{3,}|~{3,})\s*([^\s`~]*)\s*$/;

/**
 * Splits a PR comment body into alternating Markdown chunks and GitHub ```suggestion blocks.
 * Supports 3+ backticks or tildes so nested code fences inside a suggestion do not break parsing.
 */
export function splitBodyWithSuggestions(body: string): BodySegment[] {
  if (!body) return [];
  const lines = body.replace(/\r\n/g, "\n").split("\n");
  const segments: BodySegment[] = [];
  let mdBuf: string[] = [];
  let suggestionIdx = 0;

  const flushMd = () => {
    const joined = mdBuf.join("\n");
    if (joined.trim()) {
      segments.push({ kind: "markdown", text: joined });
    }
    mdBuf = [];
  };

  let i = 0;
  while (i < lines.length) {
    const m = FENCE_OPEN_RE.exec(lines[i]);
    if (m) {
      const fence = m[1];
      const fenceChar = fence[0];
      const fenceLen = fence.length;
      const lang = m[2].toLowerCase();

      // Find matching closing fence of at least the same length.
      let closeIdx = -1;
      for (let j = i + 1; j < lines.length; j++) {
        const trimmed = lines[j].trim();
        if (
          trimmed.length >= fenceLen &&
          trimmed[0] === fenceChar &&
          trimmed.split("").every((ch) => ch === fenceChar)
        ) {
          closeIdx = j;
          break;
        }
      }

      if (lang === "suggestion" && closeIdx !== -1) {
        flushMd();
        const code = lines.slice(i + 1, closeIdx).join("\n");
        segments.push({ kind: "suggestion", code, index: suggestionIdx++ });
        i = closeIdx + 1;
        continue;
      }

      // Non-suggestion fenced block: keep verbatim so a ```suggestion inside a 4-backtick outer
      // block isn't misinterpreted.
      if (closeIdx !== -1) {
        mdBuf.push(...lines.slice(i, closeIdx + 1));
        i = closeIdx + 1;
        continue;
      }
    }
    mdBuf.push(lines[i]);
    i += 1;
  }

  flushMd();
  return segments;
}

/** Convenience helper returning only the suggestion code strings in order. */
export function extractSuggestions(body: string): string[] {
  return splitBodyWithSuggestions(body)
    .filter((s): s is Extract<BodySegment, { kind: "suggestion" }> => s.kind === "suggestion")
    .map((s) => s.code);
}
