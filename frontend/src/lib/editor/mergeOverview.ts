import type { MergeRegionKind } from "./threeWayDiff";

/** What the overview strip needs to know about one change of the 3-way merge. */
export interface OverviewHunk {
  id: number;
  kind: MergeRegionKind;
  /** Live 0-based half-open line range in the Result pane. */
  cStart: number;
  cEnd: number;
  resolved: boolean;
}

export interface OverviewMark {
  id: number;
  kind: "conflict" | "leftOnly" | "rightOnly";
  resolved: boolean;
  /** Position and size along the strip, 0..1 of the Result file. */
  top: number;
  height: number;
  /** 1-based line range in the Result, for the tooltip. */
  fromLine: number;
  toLine: number;
}

/**
 * Marks for the strip next to the Result pane: one per change, placed where the
 * change is in the Result right now (ranges move when a side is taken or the
 * Result is edited, so pass the live ranges).
 */
export function overviewMarks(hunks: readonly OverviewHunk[], resultLines: number): OverviewMark[] {
  const total = Math.max(1, resultLines);
  const marks: OverviewMark[] = [];
  for (const h of hunks) {
    if (h.kind !== "conflict" && h.kind !== "leftOnly" && h.kind !== "rightOnly") continue;
    const start = Math.min(Math.max(0, h.cStart), total);
    const end = Math.min(Math.max(start, h.cEnd), total);
    marks.push({
      id: h.id,
      kind: h.kind,
      resolved: h.resolved,
      top: start / total,
      height: (end - start) / total,
      fromLine: Math.min(start + 1, total),
      toLine: Math.max(Math.min(start + 1, total), end),
    });
  }
  return marks;
}

/** The conflict counter in the toolbar and where a click on it goes. */
export function conflictCounter(
  hunks: readonly Pick<OverviewHunk, "id" | "kind" | "resolved">[],
  activeId: number | null,
): { label: string; unresolved: number; total: number; nextId: number | null } {
  const conflicts = hunks.filter((h) => h.kind === "conflict");
  const open = conflicts.filter((h) => !h.resolved);
  const total = conflicts.length;
  if (open.length === 0) {
    return { label: total > 0 ? "✓ Conflicts resolved" : "", unresolved: 0, total, nextId: null };
  }
  const activeIdx = conflicts.findIndex((h) => h.id === activeId);
  // Next unresolved conflict after the active one, wrapping around.
  const after = activeIdx < 0 ? -1 : activeIdx;
  const next =
    conflicts.slice(after + 1).find((h) => !h.resolved) ??
    conflicts.slice(0, after + 1).find((h) => !h.resolved) ??
    null;
  const label =
    activeIdx >= 0
      ? `Conflict ${activeIdx + 1} of ${total}`
      : `${open.length} conflict${open.length === 1 ? "" : "s"}`;
  return { label, unresolved: open.length, total, nextId: next?.id ?? null };
}
