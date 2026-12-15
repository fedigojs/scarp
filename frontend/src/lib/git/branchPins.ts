import type { BranchInfo, WorktreeInfo } from "../../../bindings/scarp/internal/git/models";

/**
 * Pins are kept per repository under its main working tree, so every worktree
 * of one repository shows the same pinned branches. A sub-project of a monorepo
 * with its own git repository gets its own key.
 */
export function branchPinKey(worktrees: WorktreeInfo[], gitRoot: string): string {
  return worktrees.find((w) => w.isMain && !w.bare)?.path || gitRoot || "";
}

export function togglePin(pins: string[], fullName: string): string[] {
  return pins.includes(fullName) ? pins.filter((r) => r !== fullName) : [...pins, fullName];
}

/** After a local branch rename the pin moves to the new name and keeps its place. */
export function renamePin(pins: string[], oldName: string, newName: string): string[] {
  const from = `refs/heads/${oldName}`;
  const to = `refs/heads/${newName}`;
  if (!pins.includes(from)) return pins;
  const out = pins.map((r) => (r === from ? to : r));
  return out.filter((r, i) => out.indexOf(r) === i);
}

/** Pinned branches that still exist, in the order they were pinned. */
export function pinnedBranchList(branches: BranchInfo[], pins: string[]): BranchInfo[] {
  const byRef = new Map(branches.map((b) => [b.fullName, b] as const));
  return pins.map((r) => byRef.get(r)).filter((b): b is BranchInfo => !!b);
}
