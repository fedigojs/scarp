// Resolves a whole conflicted file without a person, the way the 3-way merge window does when
// "Apply Non-Conflicting" and "Resolve Simple" are both pressed: every change made by one side
// (or the same on both) is taken, and a conflict is merged word by word when the two sides
// changed different words. If any real conflict is left, nothing is resolved.

import { buildThreeWayPlan, mergeSimpleConflict, splitLinesPreserve } from "./threeWayDiff";

export type AutoResolveResult =
  | { kind: "resolved"; text: string; simple: number }
  | { kind: "conflicts"; count: number }
  | { kind: "skip"; reason: string };

/** "\n" or "\r\n" when every side uses that one; null when the line endings are mixed. */
function lineEnding(texts: string[]): string | null {
  let crlf = 0;
  let lf = 0;
  for (const t of texts) {
    if (/\r(?!\n)/.test(t)) return null;
    const all = (t.match(/\n/g) ?? []).length;
    const withCr = (t.match(/\r\n/g) ?? []).length;
    if (withCr > 0 && withCr < all) return null;
    if (withCr > 0) crlf++;
    else if (all > 0) lf++;
  }
  if (crlf > 0 && lf > 0) return null;
  return crlf > 0 ? "\r\n" : "\n";
}

/**
 * Merges base, ours and theirs. "resolved" carries the whole file text; "conflicts" says how
 * many conflicts still need a person; "skip" means the file should not be merged this way
 * (mixed line endings, which a line merge would silently rewrite).
 */
export function autoResolveText(base: string, ours: string, theirs: string): AutoResolveResult {
  const eol = lineEnding([base, ours, theirs]);
  if (eol === null) return { kind: "skip", reason: "mixed line endings" };

  const plan = buildThreeWayPlan(base, ours, theirs);
  const out: string[] = [];
  let conflicts = 0;
  let simple = 0;
  for (const r of plan.regions) {
    if (r.kind === "rightOnly") out.push(...r.rightLines);
    else if (r.kind !== "conflict") out.push(...r.leftLines);
    else {
      const merged = mergeSimpleConflict(r);
      if (merged === null) conflicts++;
      else {
        simple++;
        out.push(...merged);
      }
    }
  }
  if (conflicts > 0) return { kind: "conflicts", count: conflicts };

  // The final newline is merged like a line: a side that changed it wins.
  const b = splitLinesPreserve(base).trailingNewline;
  const l = splitLinesPreserve(ours).trailingNewline;
  const r = splitLinesPreserve(theirs).trailingNewline;
  const trailing = l === r ? l : l === b ? r : l;

  const text = out.length === 0 ? "" : out.join(eol) + (trailing ? eol : "");
  return { kind: "resolved", text, simple };
}

/** What the Conflicts dialog can do with one conflicted file. */
export type ConflictVerdict =
  | { kind: "auto"; text: string; simple: number }
  | { kind: "conflicts"; count: number }
  | { kind: "manual"; reason: string };

export interface ConflictFileLike {
  textMerge: boolean;
  editedSinceStop: boolean;
  baseContent: string;
  oursContent: string;
  theirsContent: string;
}

/**
 * Decides whether a conflicted file can be resolved without a person. A file that was edited
 * by hand since git stopped, or has unsaved edits in an editor tab, is never touched: the
 * automatic result would replace that work.
 */
export function classifyConflictFile(
  cf: ConflictFileLike,
  unsavedInEditor: boolean,
): ConflictVerdict {
  if (!cf.textMerge) return { kind: "manual", reason: "deleted on one side, or not a text file" };
  if (unsavedInEditor) return { kind: "manual", reason: "unsaved changes in the editor" };
  if (cf.editedSinceStop) return { kind: "manual", reason: "edited by hand" };
  const r = autoResolveText(cf.baseContent, cf.oursContent, cf.theirsContent);
  if (r.kind === "resolved") return { kind: "auto", text: r.text, simple: r.simple };
  if (r.kind === "conflicts") return r;
  return { kind: "manual", reason: r.reason };
}
