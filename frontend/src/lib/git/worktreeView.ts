import type { WorktreeInfo } from "../../../bindings/scarp/internal/git/models";

export interface WorktreeBadge {
  kind: "here" | "new" | "changes" | "state" | "locked" | "missing";
  text: string;
  title: string;
}

const STATE_LABELS: Record<string, string> = {
  merging: "merging",
  rebasing: "rebasing",
  "cherry-picking": "cherry-pick",
  reverting: "reverting",
};

/** Small pills after a worktree's name, most important first. */
export function worktreeBadges(wt: WorktreeInfo): WorktreeBadge[] {
  const out: WorktreeBadge[] = [];
  if (wt.prunable) {
    out.push({ kind: "missing", text: "missing", title: wt.prunableReason || "Folder not found" });
    return out;
  }
  if (wt.isCurrent) out.push({ kind: "here", text: "here", title: "This project is opened here" });
  if (!wt.isCurrent && wt.newCommits > 0) {
    out.push({
      kind: "new",
      text: `↗${wt.newCommits}`,
      title: `${wt.newCommits} commit${wt.newCommits === 1 ? "" : "s"} not in this tree yet: Bring into This Tree`,
    });
  }
  const state = STATE_LABELS[wt.state];
  if (state) out.push({ kind: "state", text: state, title: `A ${state} is in progress` });
  if (wt.changes > 0) {
    out.push({
      kind: "changes",
      text: `●${wt.changes}`,
      title: `${wt.changes} uncommitted change${wt.changes === 1 ? "" : "s"}`,
    });
  }
  if (wt.locked) {
    out.push({ kind: "locked", text: "locked", title: wt.lockReason || "Locked" });
  }
  return out;
}

/** Hover text for a worktree; `action` replaces the default click hint of the branch tree. */
export function worktreeTooltip(wt: WorktreeInfo, action?: string): string {
  const lines = [wt.path];
  if (wt.bare) lines.push("Bare repository");
  else if (wt.branch) lines.push(`Branch ${wt.branch}`);
  else if (wt.head) lines.push(`Detached at ${wt.head.slice(0, 7)}`);
  if (wt.isMain) lines.push("Main worktree");
  for (const b of worktreeBadges(wt)) if (b.kind !== "here") lines.push(b.title);
  if (action !== undefined) {
    if (action) lines.push(action);
    return lines.join("\n");
  }
  lines.push(
    wt.isCurrent || wt.prunable || wt.bare
      ? "Click to show in log"
      : "Click to show in log, double-click to open as project",
  );
  return lines.join("\n");
}

/** Colors of linked worktrees, in git's listing order; the main tree is always yellow. */
const LINKED_COLORS = [
  "var(--green)",
  "var(--blue)",
  "var(--red)",
  "var(--purple)",
  "var(--cyan)",
  // Last: orange is close to the main tree's yellow.
  "var(--orange)",
];

/**
 * A stable color per worktree. Every project of the same repository gets the same list from
 * git, so a tree has the same color in the title bar, the project tabs and the log.
 */
export function worktreeColor(list: WorktreeInfo[], wt: WorktreeInfo): string {
  if (wt.isMain) return "var(--yellow)";
  const linked = list.filter((w) => !w.isMain);
  const idx = linked.findIndex((w) => samePath(w.path, wt.path));
  return LINKED_COLORS[Math.max(idx, 0) % LINKED_COLORS.length];
}

/** Paths from git and from the project list may differ by a trailing slash. */
export function samePath(a: string, b: string): boolean {
  const norm = (p: string) => (p.length > 1 ? p.replace(/[\\/]+$/, "") : p);
  return norm(a) === norm(b);
}

/** Root of the open project that is this worktree, if any. */
export function openProjectRootFor(roots: string[], wt: WorktreeInfo): string | undefined {
  return roots.find((r) => samePath(r, wt.path));
}

/** Last folder of a path: "~/_dev/scarp-pr-stage2" -> "scarp-pr-stage2". */
export function worktreeName(path: string): string {
  return path.split(/[\\/]/).filter(Boolean).pop() || path;
}

/** Worktrees grouped by the commit they are on, for labels in the log. */
export function worktreesByHead(list: WorktreeInfo[]): Map<string, WorktreeInfo[]> {
  const out = new Map<string, WorktreeInfo[]>();
  if (list.length < 2) return out;
  for (const wt of list) {
    if (wt.bare || wt.prunable || !wt.head) continue;
    const arr = out.get(wt.head) ?? [];
    arr.push(wt);
    out.set(wt.head, arr);
  }
  return out;
}
