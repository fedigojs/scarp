/** How a Woodpecker state is drawn: its colour class and glyph. */
export type CIKind = "ok" | "fail" | "run" | "queued" | "wait" | "off";

export function ciKind(state: string): CIKind {
  switch (state) {
    case "success":
      return "ok";
    case "failure":
    case "error":
    case "killed":
      return "fail";
    case "running":
      return "run";
    case "pending":
      return "queued";
    case "blocked":
      return "wait";
    default: // canceled declined skipped created
      return "off";
  }
}

export const CI_GLYPH: Record<CIKind, string> = {
  ok: "✓",
  fail: "!",
  run: "●",
  queued: "○",
  wait: "⏸",
  off: "–",
};

export const CI_STATE_LABEL: Record<string, string> = {
  success: "Success",
  failure: "Failed",
  error: "Error",
  killed: "Killed",
  running: "Running",
  pending: "Queued",
  blocked: "Awaiting approval",
  declined: "Declined",
  canceled: "Canceled",
  skipped: "Skipped",
  created: "Created",
};

/** "45s", "3m 05s", "1h 02m"; "" before it started. Times are Unix seconds. */
export function ciDuration(started: number, finished: number, nowSec: number): string {
  if (!started) return "";
  const end = finished || nowSec;
  const s = Math.max(0, Math.round(end - started));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, "0")}s`;
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, "0")}m`;
}

/** "just now", "5 min ago", "3 h ago", "2 d ago". */
export function ciAgo(sec: number, nowSec: number): string {
  if (!sec) return "";
  const d = Math.max(0, nowSec - sec);
  if (d < 60) return "just now";
  if (d < 3600) return `${Math.floor(d / 60)} min ago`;
  if (d < 86400) return `${Math.floor(d / 3600)} h ago`;
  return `${Math.floor(d / 86400)} d ago`;
}

/** The repository id and pipeline number in a Woodpecker link (…/repos/2/pipeline/1157/1). */
export function woodpeckerLink(
  url: string,
): { origin: string; repoId: number; number: number } | null {
  const m = /^(https?:\/\/[^/]+)\/repos\/(\d+)\/pipeline\/(\d+)(?:\/|$)/.exec(url ?? "");
  if (!m) return null;
  return { origin: m[1].toLowerCase(), repoId: Number(m[2]), number: Number(m[3]) };
}

/** Pipelines still moving: the list and the open pipeline are refreshed while any is. */
export function isOpen(state: string): boolean {
  return state === "running" || state === "pending";
}

/** Terminal colour and cursor codes, which build tools print and a plain log view cannot show. */
const ANSI = /\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07]*(?:\x07|\x1b\\)/g;

export function stripAnsi(s: string): string {
  return s.replace(ANSI, "");
}

/** Filters of the pipeline list. Status, event and branch go to the server; the rest is local. */
export interface CIFilters {
  /** "" all, or one Woodpecker state: failure running pending blocked success … */
  status: string;
  /** "" all, or one event: push pull_request deployment manual tag cron. */
  event: string;
  /** "" all branches, CURRENT_BRANCH for the checked-out one, or a branch name. */
  branch: string;
  /** Text in the number, title, commit, author or branch. */
  query: string;
  /** Only pipelines whose author is the token's user. */
  mine: boolean;
  /** Hide pipelines waiting for approval (they pile up on repositories that require it). */
  hideBlocked: boolean;
}

export const CURRENT_BRANCH = "@current";

export const DEFAULT_CI_FILTERS: CIFilters = {
  status: "",
  event: "",
  branch: "",
  query: "",
  mine: false,
  hideBlocked: false,
};

interface PipelineLike {
  number: number;
  status: string;
  message: string;
  commit: string;
  author: string;
  branch: string;
  deployTo: string;
}

/** The local filters (query, mine, hideBlocked) over pipelines the server already narrowed. */
export function filterPipelines<P extends PipelineLike>(
  list: readonly P[],
  f: CIFilters,
  login: string,
): P[] {
  const q = f.query.trim().toLowerCase().replace(/^#/, "");
  return list.filter((p) => {
    if (f.hideBlocked && f.status !== "blocked" && p.status === "blocked") return false;
    if (f.mine && login && p.author.toLowerCase() !== login.toLowerCase()) return false;
    if (!q) return true;
    return (
      String(p.number) === q ||
      p.message.toLowerCase().includes(q) ||
      p.commit.toLowerCase().startsWith(q) ||
      p.author.toLowerCase().includes(q) ||
      p.branch.toLowerCase().includes(q) ||
      p.deployTo.toLowerCase().includes(q)
    );
  });
}

/**
 * Puts a fresh first page in front of the pages loaded before, so a refresh does not throw away
 * what "Load more" brought in. Pipelines already on the fresh page win (their state changed).
 */
export function mergeFirstPage<P extends { number: number }>(
  fresh: readonly P[],
  loaded: readonly P[],
): P[] {
  if (!fresh.length) return [];
  const oldest = Math.min(...fresh.map((p) => p.number));
  return [...fresh, ...loaded.filter((p) => p.number < oldest)];
}

/** How many filters differ from the defaults (the query not counted: it is always visible). */
export function activeFilterCount(f: CIFilters): number {
  return (
    (f.status ? 1 : 0) +
    (f.event ? 1 : 0) +
    (f.branch ? 1 : 0) +
    (f.mine ? 1 : 0) +
    (f.hideBlocked ? 1 : 0)
  );
}
