import type { WorktreeInfo } from "../../../bindings/scarp/internal/git/models";

export interface WorktreeBadge {
  kind: "here" | "changes" | "state" | "locked" | "missing";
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

export function worktreeTooltip(wt: WorktreeInfo): string {
  const lines = [wt.path];
  if (wt.bare) lines.push("Bare repository");
  else if (wt.branch) lines.push(`Branch ${wt.branch}`);
  else if (wt.head) lines.push(`Detached at ${wt.head.slice(0, 7)}`);
  if (wt.isMain) lines.push("Main worktree");
  for (const b of worktreeBadges(wt)) if (b.kind !== "here") lines.push(b.title);
  lines.push(
    wt.isCurrent || wt.prunable || wt.bare
      ? "Click to show in log"
      : "Click to show in log, double-click to open as project",
  );
  return lines.join("\n");
}
