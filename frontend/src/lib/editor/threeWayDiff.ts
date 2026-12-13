// True 3-way line diff & alignment engine for the 3-Way Merge Window.
// Computes minimal Myers/LCS diffs for (base -> left) and (base -> right),
// merges overlapping base intervals into ordered MergeRegion segments, and
// gracefully handles add/add conflicts (when base is empty).

export type MergeRegionKind = "equal" | "leftOnly" | "rightOnly" | "bothSame" | "conflict";

export interface MergeRegion {
  id: number;
  kind: MergeRegionKind;
  // 0-based half-open line indices [start, end)
  baseStart: number;
  baseEnd: number;
  leftStart: number;
  leftEnd: number;
  rightStart: number;
  rightEnd: number;
  baseLines: string[];
  leftLines: string[];
  rightLines: string[];
}

export interface ThreeWayPlan {
  leftLines: string[];
  rightLines: string[];
  baseLines: string[];
  regions: MergeRegion[];
  /** Initial center document text (base lines for unresolved hunks, shared lines for equal/bothSame). */
  initialCenterText: string;
  /** Initial 0-based half-open center line ranges per region index. */
  initialCenterRanges: Array<{ start: number; end: number }>;
  hasTrailingNewline: boolean;
}

interface EditSpan {
  baseStart: number;
  baseEnd: number;
  otherStart: number;
  otherEnd: number;
}

export function splitLinesPreserve(text: string): { lines: string[]; trailingNewline: boolean } {
  if (text === "") return { lines: [], trailingNewline: false };
  const normalized = text.replace(/\r\n/g, "\n");
  const trailingNewline = normalized.endsWith("\n");
  const trimmed = trailingNewline ? normalized.slice(0, -1) : normalized;
  return {
    lines: trimmed === "" ? [""] : trimmed.split("\n"),
    trailingNewline,
  };
}

/**
 * Myers O(ND) shortest edit script on string arrays — fast even on large files (thousands of lines).
 * Returns ordered non-overlapping changed spans (baseStart..baseEnd -> otherStart..otherEnd).
 */
export function computeDiffSpans(a: string[], b: string[]): EditSpan[] {
  // Trim common prefix & suffix first for speed.
  let prefix = 0;
  const minLen = Math.min(a.length, b.length);
  while (prefix < minLen && a[prefix] === b[prefix]) prefix++;

  let aEnd = a.length;
  let bEnd = b.length;
  while (aEnd > prefix && bEnd > prefix && a[aEnd - 1] === b[bEnd - 1]) {
    aEnd--;
    bEnd--;
  }

  if (prefix === aEnd && prefix === bEnd) return [];
  if (prefix === aEnd || prefix === bEnd) {
    return [{ baseStart: prefix, baseEnd: aEnd, otherStart: prefix, otherEnd: bEnd }];
  }

  const subA = a.slice(prefix, aEnd);
  const subB = b.slice(prefix, bEnd);
  const ops = myersDiff(subA, subB);

  const spans: EditSpan[] = [];
  let ai = prefix;
  let bi = prefix;
  let cur: EditSpan | null = null;

  for (const op of ops) {
    if (op === 0) {
      if (cur) {
        spans.push(cur);
        cur = null;
      }
      ai++;
      bi++;
    } else if (op === -1) {
      if (!cur) cur = { baseStart: ai, baseEnd: ai, otherStart: bi, otherEnd: bi };
      ai++;
      cur.baseEnd = ai;
    } else {
      if (!cur) cur = { baseStart: ai, baseEnd: ai, otherStart: bi, otherEnd: bi };
      bi++;
      cur.otherEnd = bi;
    }
  }
  if (cur) spans.push(cur);
  slideToEnd(a, b, spans);
  return spans;
}

/**
 * Moves pure insertions and deletions inside a run of identical lines to the last possible
 * position. Myers may pick any line of such a run; without a fixed rule, base->left and
 * base->right can delete "the same" duplicate line at different places, and the 3-way merge
 * then removes both.
 */
function slideToEnd(a: string[], b: string[], spans: EditSpan[]) {
  for (let i = 0; i < spans.length; i++) {
    const sp = spans[i];
    const next = spans[i + 1];
    // Keep at least one equal line before the next span.
    const aLimit = next ? next.baseStart - 1 : a.length;
    const bLimit = next ? next.otherStart - 1 : b.length;
    const del = sp.otherStart === sp.otherEnd && sp.baseStart < sp.baseEnd;
    const ins = sp.baseStart === sp.baseEnd && sp.otherStart < sp.otherEnd;
    if (!del && !ins) continue;
    while (sp.baseEnd < aLimit && sp.otherEnd < bLimit) {
      const moved = del ? a[sp.baseStart] === a[sp.baseEnd] : b[sp.otherStart] === b[sp.otherEnd];
      if (!moved) break;
      sp.baseStart++;
      sp.baseEnd++;
      sp.otherStart++;
      sp.otherEnd++;
    }
  }
}

// Returns array of ops: 0 = equal, -1 = delete from a, +1 = insert from b.
function myersDiff(a: string[], b: string[]): Int8Array {
  const n = a.length;
  const m = b.length;
  const maxD = Math.min(n + m, 4000);

  // Fallback for huge completely divergent files: single replace span.
  if (n + m > 8000 && maxD === 4000) {
    const out = new Int8Array(n + m);
    out.fill(-1, 0, n);
    out.fill(1, n);
    return out;
  }

  const offset = maxD;
  const v = new Int32Array(2 * maxD + 1);
  const trace: Int32Array[] = [];

  let foundD = -1;
  for (let d = 0; d <= maxD; d++) {
    trace.push(v.slice());
    for (let k = -d; k <= d; k += 2) {
      let x: number;
      if (k === -d || (k !== d && v[offset + k - 1] < v[offset + k + 1])) {
        x = v[offset + k + 1];
      } else {
        x = v[offset + k - 1] + 1;
      }
      let y = x - k;
      while (x < n && y < m && a[x] === b[y]) {
        x++;
        y++;
      }
      v[offset + k] = x;
      if (x >= n && y >= m) {
        foundD = d;
        break;
      }
    }
    if (foundD !== -1) break;
  }

  if (foundD === -1) {
    const out = new Int8Array(n + m);
    out.fill(-1, 0, n);
    out.fill(1, n);
    return out;
  }

  // Backtrack from (n, m) to (0, 0).
  const revOps: number[] = [];
  let x = n;
  let y = m;
  for (let d = foundD; d > 0; d--) {
    const prevV = trace[d];
    const k = x - y;
    let prevK: number;
    if (k === -d || (k !== d && prevV[offset + k - 1] < prevV[offset + k + 1])) {
      prevK = k + 1;
    } else {
      prevK = k - 1;
    }
    const prevX = prevV[offset + prevK];
    const prevY = prevX - prevK;

    while (x > prevX && y > prevY) {
      revOps.push(0);
      x--;
      y--;
    }
    if (x === prevX) {
      revOps.push(1);
      y--;
    } else {
      revOps.push(-1);
      x--;
    }
  }
  while (x > 0 && y > 0) {
    revOps.push(0);
    x--;
    y--;
  }
  while (x > 0) {
    revOps.push(-1);
    x--;
  }
  while (y > 0) {
    revOps.push(1);
    y--;
  }

  const out = new Int8Array(revOps.length);
  for (let i = 0; i < revOps.length; i++) {
    out[i] = revOps[revOps.length - 1 - i];
  }
  return out;
}

function linesEqual(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

function buildPlanFromRegions(
  baseLines: string[],
  leftLines: string[],
  rightLines: string[],
  regions: MergeRegion[],
  hasTrailingNewline: boolean,
): ThreeWayPlan {
  const centerLines: string[] = [];
  const initialCenterRanges: Array<{ start: number; end: number }> = [];

  for (const r of regions) {
    const start = centerLines.length;
    if (r.kind === "equal") {
      centerLines.push(...r.leftLines);
    } else if (r.kind === "bothSame") {
      centerLines.push(...r.leftLines);
    } else {
      // Unresolved hunks start with Base lines (clean 3-way merge behavior: zero conflict markers)
      centerLines.push(...r.baseLines);
    }
    initialCenterRanges.push({ start, end: centerLines.length });
  }

  const initialCenterText =
    centerLines.length === 0 ? "" : centerLines.join("\n") + (hasTrailingNewline ? "\n" : "");

  return {
    leftLines,
    rightLines,
    baseLines,
    regions,
    initialCenterText,
    initialCenterRanges,
    hasTrailingNewline,
  };
}

/**
 * Builds a complete 3-way merge plan aligning Left (ours), Base (ancestor), and Right (theirs).
 */
export function buildThreeWayPlan(
  baseText: string,
  leftText: string,
  rightText: string,
): ThreeWayPlan {
  const baseSplit = splitLinesPreserve(baseText);
  const leftSplit = splitLinesPreserve(leftText);
  const rightSplit = splitLinesPreserve(rightText);
  const hasTrailingNewline =
    leftSplit.trailingNewline || rightSplit.trailingNewline || baseSplit.trailingNewline;

  const baseLines = baseSplit.lines;
  const leftLines = leftSplit.lines;
  const rightLines = rightSplit.lines;

  // Special case: Add/Add conflict (no common ancestor stage :1:, both Left and Right exist).
  // Diff Left directly against Right so matching lines remain equal and differing chunks become clean conflicts!
  if (baseLines.length === 0 && leftLines.length > 0 && rightLines.length > 0) {
    const spans = computeDiffSpans(leftLines, rightLines);
    const regions: MergeRegion[] = [];
    let li = 0;
    let ri = 0;
    let nextId = 0;

    for (const sp of spans) {
      if (sp.baseStart > li) {
        const eqL = leftLines.slice(li, sp.baseStart);
        const eqR = rightLines.slice(ri, sp.otherStart);
        regions.push({
          id: nextId++,
          kind: "equal",
          baseStart: 0,
          baseEnd: 0,
          leftStart: li,
          leftEnd: sp.baseStart,
          rightStart: ri,
          rightEnd: sp.otherStart,
          baseLines: eqL,
          leftLines: eqL,
          rightLines: eqR,
        });
      }
      regions.push({
        id: nextId++,
        kind: "conflict",
        baseStart: 0,
        baseEnd: 0,
        leftStart: sp.baseStart,
        leftEnd: sp.baseEnd,
        rightStart: sp.otherStart,
        rightEnd: sp.otherEnd,
        baseLines: [],
        leftLines: leftLines.slice(sp.baseStart, sp.baseEnd),
        rightLines: rightLines.slice(sp.otherStart, sp.otherEnd),
      });
      li = sp.baseEnd;
      ri = sp.otherEnd;
    }

    if (li < leftLines.length || ri < rightLines.length) {
      const eqL = leftLines.slice(li);
      const eqR = rightLines.slice(ri);
      regions.push({
        id: nextId++,
        kind: "equal",
        baseStart: 0,
        baseEnd: 0,
        leftStart: li,
        leftEnd: leftLines.length,
        rightStart: ri,
        rightEnd: rightLines.length,
        baseLines: eqL,
        leftLines: eqL,
        rightLines: eqR,
      });
    }

    return buildPlanFromRegions(baseLines, leftLines, rightLines, regions, hasTrailingNewline);
  }

  const leftSpans = computeDiffSpans(baseLines, leftLines);
  const rightSpans = computeDiffSpans(baseLines, rightLines);

  const regions: MergeRegion[] = [];
  let nextId = 0;
  let bPos = 0;
  let lPos = 0;
  let rPos = 0;
  let li = 0;
  let ri = 0;

  // Helper to project a base line index into left/right given no pending spans before it.
  const pushEqualUntil = (targetBase: number) => {
    const count = targetBase - bPos;
    if (count <= 0) return;
    regions.push({
      id: nextId++,
      kind: "equal",
      baseStart: bPos,
      baseEnd: targetBase,
      leftStart: lPos,
      leftEnd: lPos + count,
      rightStart: rPos,
      rightEnd: rPos + count,
      baseLines: baseLines.slice(bPos, targetBase),
      leftLines: leftLines.slice(lPos, lPos + count),
      rightLines: rightLines.slice(rPos, rPos + count),
    });
    bPos = targetBase;
    lPos += count;
    rPos += count;
  };

  while (li < leftSpans.length || ri < rightSpans.length) {
    const nextL = li < leftSpans.length ? leftSpans[li] : null;
    const nextR = ri < rightSpans.length ? rightSpans[ri] : null;

    // Pick earliest starting span in base coordinates.
    let chunkBaseStart: number;
    let chunkBaseEnd: number;
    if (nextL && (!nextR || nextL.baseStart <= nextR.baseStart)) {
      chunkBaseStart = nextL.baseStart;
      chunkBaseEnd = nextL.baseEnd;
    } else {
      chunkBaseStart = nextR!.baseStart;
      chunkBaseEnd = nextR!.baseEnd;
    }

    pushEqualUntil(chunkBaseStart);

    // Expand [chunkBaseStart, chunkBaseEnd] to absorb all overlapping or touching spans on either side.
    let touchedLeft = false;
    let touchedRight = false;
    let chunkLeftEnd = lPos;
    let chunkRightEnd = rPos;
    let progressed = true;

    while (progressed) {
      progressed = false;
      while (li < leftSpans.length) {
        const sp = leftSpans[li];
        // Changes that touch count as one region (as in git): two edits right next to each
        // other may be the same edit aligned differently, e.g. both sides deleting one of two
        // identical lines. Same-side spans never touch (an equal line always separates them).
        if (sp.baseStart > chunkBaseEnd) break;
        touchedLeft = true;
        if (sp.baseEnd > chunkBaseEnd) chunkBaseEnd = sp.baseEnd;
        chunkLeftEnd = sp.otherEnd;
        li++;
        progressed = true;
      }
      while (ri < rightSpans.length) {
        const sp = rightSpans[ri];
        // Changes that touch count as one region (as in git): two edits right next to each
        // other may be the same edit aligned differently, e.g. both sides deleting one of two
        // identical lines. Same-side spans never touch (an equal line always separates them).
        if (sp.baseStart > chunkBaseEnd) break;
        touchedRight = true;
        if (sp.baseEnd > chunkBaseEnd) chunkBaseEnd = sp.baseEnd;
        chunkRightEnd = sp.otherEnd;
        ri++;
        progressed = true;
      }
    }

    // Account for any trailing unchanged base lines absorbed inside the merged interval on the other side.
    const lastL = touchedLeft ? leftSpans[li - 1] : null;
    const finalLeftEnd = lastL
      ? lastL.otherEnd + (chunkBaseEnd - lastL.baseEnd)
      : lPos + (chunkBaseEnd - chunkBaseStart);

    const lastR = touchedRight ? rightSpans[ri - 1] : null;
    const finalRightEnd = lastR
      ? lastR.otherEnd + (chunkBaseEnd - lastR.baseEnd)
      : rPos + (chunkBaseEnd - chunkBaseStart);

    const bSlice = baseLines.slice(chunkBaseStart, chunkBaseEnd);
    const lSlice = leftLines.slice(lPos, finalLeftEnd);
    const rSlice = rightLines.slice(rPos, finalRightEnd);

    let kind: MergeRegionKind;
    if (touchedLeft && !touchedRight) {
      kind = "leftOnly";
    } else if (!touchedLeft && touchedRight) {
      kind = "rightOnly";
    } else if (linesEqual(lSlice, rSlice)) {
      kind = "bothSame";
    } else {
      kind = "conflict";
    }

    regions.push({
      id: nextId++,
      kind,
      baseStart: chunkBaseStart,
      baseEnd: chunkBaseEnd,
      leftStart: lPos,
      leftEnd: finalLeftEnd,
      rightStart: rPos,
      rightEnd: finalRightEnd,
      baseLines: bSlice,
      leftLines: lSlice,
      rightLines: rSlice,
    });

    bPos = chunkBaseEnd;
    lPos = finalLeftEnd;
    rPos = finalRightEnd;
    void chunkLeftEnd;
    void chunkRightEnd;
  }

  pushEqualUntil(baseLines.length);

  return buildPlanFromRegions(baseLines, leftLines, rightLines, regions, hasTrailingNewline);
}

/** Words, runs of whitespace and single other characters. */
function tokenize(text: string): string[] {
  return text.match(/\w+|\s+|[^\w\s]/g) ?? [];
}

const MAX_SIMPLE_MERGE_TOKENS = 20000;

/**
 * Tries to resolve a "simple" conflict: both sides changed the same lines, but not the same words. The base,
 * left and right text of the region are merged word by word; if no word was
 * changed differently on both sides, the merged lines are returned. Returns
 * null when the region is a real conflict (or has no common base).
 */
export function mergeSimpleConflict(region: MergeRegion): string[] | null {
  if (region.kind !== "conflict" || region.baseLines.length === 0) return null;
  const join = (lines: string[]) => lines.join("\n");
  const base = tokenize(join(region.baseLines));
  const left = tokenize(join(region.leftLines));
  const right = tokenize(join(region.rightLines));
  if (Math.max(base.length, left.length, right.length) > MAX_SIMPLE_MERGE_TOKENS) return null;

  type Edit = { start: number; end: number; tokens: string[] };
  const edits = (other: string[]): Edit[] =>
    computeDiffSpans(base, other).map((s) => ({
      start: s.baseStart,
      end: s.baseEnd,
      tokens: other.slice(s.otherStart, s.otherEnd),
    }));
  const le = edits(left);
  const re = edits(right);

  // Two edits clash when they overlap in the base, or when either is an
  // insertion that touches the other (the order of the result is unclear).
  const clash = (a: Edit, b: Edit) =>
    (a.start < b.end && b.start < a.end) ||
    ((a.start === a.end || b.start === b.end) && a.start <= b.end && b.start <= a.end);

  const out: string[] = [];
  let pos = 0;
  let i = 0;
  let j = 0;
  while (i < le.length || j < re.length) {
    const l = le[i];
    const r = re[j];
    let take: Edit;
    if (l && r && clash(l, r)) {
      // Identical edits on both sides are fine; anything else is a real conflict.
      if (l.start !== r.start || l.end !== r.end || join(l.tokens) !== join(r.tokens)) return null;
      take = l;
      i++;
      j++;
    } else if (l && (!r || l.start < r.start || (l.start === r.start && l.end <= r.end))) {
      take = l;
      i++;
    } else {
      take = r!;
      j++;
    }
    out.push(...base.slice(pos, take.start), ...take.tokens);
    pos = take.end;
  }
  out.push(...base.slice(pos));
  const text = out.join("");
  return text === "" ? [] : text.split("\n");
}
