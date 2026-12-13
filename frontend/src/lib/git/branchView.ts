import type { BranchInfo } from "../../../bindings/scarp/internal/git/models";

/** A branch whose last commit is younger than this counts as fresh. */
export const FRESH_SECONDS = 24 * 60 * 60;
/** A branch whose last commit is older than this is drawn dimmed. */
export const STALE_SECONDS = 30 * 24 * 60 * 60;

/** Seconds since the branch tip was committed, or -1 when unknown. */
export function branchAge(b: BranchInfo, nowSec: number): number {
  if (!b.commitTime) return -1;
  return Math.max(0, nowSec - b.commitTime);
}

/** Compact age label: "now", "5m", "3h", "2d", "4w", "7mo", "1y". */
export function shortAge(seconds: number): string {
  if (seconds < 0) return "";
  if (seconds < 60) return "now";
  const m = Math.floor(seconds / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h`;
  const d = Math.floor(h / 24);
  if (d < 14) return `${d}d`;
  if (d < 60) return `${Math.floor(d / 7)}w`;
  if (d < 365) return `${Math.floor(d / 30)}mo`;
  return `${Math.floor(d / 365)}y`;
}

/** Long age for tooltips: "3 hours ago". */
export function longAge(seconds: number): string {
  if (seconds < 0) return "";
  if (seconds < 60) return "just now";
  const units: [number, string][] = [
    [365 * 86400, "year"],
    [30 * 86400, "month"],
    [7 * 86400, "week"],
    [86400, "day"],
    [3600, "hour"],
    [60, "minute"],
  ];
  for (const [size, name] of units) {
    if (seconds >= size) {
      const n = Math.floor(seconds / size);
      return `${n} ${name}${n === 1 ? "" : "s"} ago`;
    }
  }
  return "just now";
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}

/**
 * Multi-line tooltip that spells out everything the row shows with symbols,
 * so the badges never have to be guessed.
 */
export function branchTooltip(
  b: BranchInfo,
  currentBranch: string,
  nowSec: number,
  trackedBy?: BranchInfo,
): string {
  const lines: string[] = [];
  lines.push(b.isCurrent ? `${b.name} (current branch)` : b.name);

  if (!b.isRemote) {
    if (b.gone) {
      lines.push(`Upstream ${b.upstream || "branch"} was deleted on the remote`);
    } else if (b.upstream) {
      const parts: string[] = [];
      if (b.ahead > 0) parts.push(`${plural(b.ahead, "commit")} to push`);
      if (b.behind > 0) parts.push(`${plural(b.behind, "commit")} to pull`);
      lines.push(
        `Tracks ${b.upstream}: ${parts.length > 0 ? parts.join(", ") : "up to date"}` +
          (b.ahead > 0 && b.behind > 0 ? " (diverged)" : ""),
      );
    } else {
      lines.push("Local only: no upstream branch");
    }
    if (!b.isCurrent) {
      lines.push(
        b.mergedIntoHead
          ? `Fully merged into ${currentBranch}`
          : `${plural(b.aheadOfHead, "commit")} not in ${currentBranch}`,
      );
    }
  } else if (trackedBy) {
    lines.push(
      trackedBy.behind > 0
        ? `${plural(trackedBy.behind, "new commit")} not yet in local ${trackedBy.name}`
        : `Tracked by local ${trackedBy.name}`,
    );
  }

  const age = branchAge(b, nowSec);
  if (age >= 0 || b.subject) {
    lines.push(`Last commit ${longAge(age)}${b.subject ? `: ${b.subject}` : ""}`.trim());
  }
  lines.push("");
  lines.push("Click: jump to its last commit · Double-click: show only this branch");
  lines.push(b.isCurrent ? "Right-click: more actions" : "Right-click: check out and more");
  return lines.join("\n");
}
