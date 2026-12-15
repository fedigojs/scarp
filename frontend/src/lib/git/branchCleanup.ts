// Clean Up Branches dialog: which branches to offer and which to tick by default.

import type { CleanupBranch } from "../../../bindings/scarp/internal/git/models";

export type CleanupGroup = "merged" | "gone" | "stale";

/** The group a branch is listed under; a branch that fits several goes to the safest one. */
export function cleanupGroup(b: CleanupBranch): CleanupGroup {
  if (b.mergedInto) return "merged";
  if (b.gone) return "gone";
  return "stale";
}

/**
 * Ticked when the dialog opens: only branches whose deletion loses no commit. A branch with
 * commits that are in no base branch is listed but left for the user to tick.
 */
export function selectedByDefault(b: CleanupBranch): boolean {
  return !!b.mergedInto || (b.gone && b.unmerged === 0);
}

export const GROUP_TITLES: Record<CleanupGroup, string> = {
  merged: "Merged",
  gone: "Remote Branch Deleted",
  stale: "No Recent Commits",
};

/** Branches grouped in a fixed order, oldest first inside a group. */
export function groupCleanup(
  list: CleanupBranch[],
): { group: CleanupGroup; items: CleanupBranch[] }[] {
  const order: CleanupGroup[] = ["merged", "gone", "stale"];
  return order
    .map((group) => ({
      group,
      items: list
        .filter((b) => cleanupGroup(b) === group)
        .sort((a, b) => a.commitTime - b.commitTime),
    }))
    .filter((g) => g.items.length > 0);
}

/** "3 commits are in no base branch and will be lost unless restored" style warning, or "". */
export function lossWarning(selected: CleanupBranch[]): string {
  const risky = selected.filter((b) => !b.mergedInto && b.unmerged > 0);
  if (risky.length === 0) return "";
  const commits = risky.reduce((n, b) => n + b.unmerged, 0);
  return `${risky.map((b) => b.name).join(", ")}: ${commits} commit${commits === 1 ? "" : "s"} in no base branch. They can be brought back with Restore right after, or from the Reflog.`;
}
