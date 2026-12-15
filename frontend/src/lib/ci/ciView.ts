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

/**
 * What the log pane does for a step: nothing yet (it has not started), wait (GitHub holds a
 * job's log back until the whole job has finished, even for its finished steps), follow (a
 * running Woodpecker step streams), or load the log as it is.
 */
export type StepLogPlan = "none" | "wait" | "follow" | "load";

export function stepLogPlan(
  provider: string | undefined,
  step: { state: string },
  job: { state: string } | undefined,
): StepLogPlan {
  if (step.state === "pending" || step.state === "blocked") return "none";
  if (provider === "github") {
    return job && (isOpen(job.state) || job.state === "blocked") ? "wait" : "load";
  }
  return step.state === "running" ? "follow" : "load";
}

/** The step and the job (workflow) it belongs to, in a freshly read pipeline. */
export function findStep<W extends { steps: { id: number }[] | null }>(
  workflows: W[] | null | undefined,
  id: number,
): { step: NonNullable<W["steps"]>[number]; job: W } | null {
  for (const job of workflows ?? []) {
    const step = job.steps?.find((s) => s.id === id);
    if (step) return { step, job };
  }
  return null;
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

/** The id of a GitHub Actions run in a link to it (a CI badge in the Git Log). */
export function githubRunLink(url: string): { fullName: string; id: number } | null {
  const m = /^https:\/\/github\.com\/([^/]+\/[^/]+)\/actions\/runs\/(\d+)(?:\/|$)/i.exec(url ?? "");
  if (!m) return null;
  return { fullName: m[1].toLowerCase(), id: Number(m[2]) };
}

export const PROVIDER_LABEL: Record<string, string> = {
  woodpecker: "Woodpecker",
  github: "GitHub Actions",
};

/** Filter choices: GitHub has no "declined", no tag event and names some events its own way. */
export function statusChoices(provider: string): [string, string][] {
  const all: [string, string][] = [
    ["", "All statuses"],
    ["failure", "Failed"],
    ["running", "Running"],
    ["pending", "Queued"],
    ["blocked", "Awaiting approval"],
    ["success", "Success"],
    ["killed", provider === "github" ? "Cancelled" : "Killed"],
    ["canceled", "Canceled"],
    ["declined", "Declined"],
    ["skipped", "Skipped"],
  ];
  if (provider === "github") return all.filter(([v]) => v !== "canceled" && v !== "declined");
  return all.filter(([v]) => v !== "skipped");
}

export function eventChoices(provider: string): [string, string][] {
  const all: [string, string][] = [
    ["", "All events"],
    ["push", "Push"],
    ["pull_request", "Pull request"],
    ["deployment", "Deployment"],
    ["manual", "Manual"],
    ["tag", "Tag"],
    ["release", "Release"],
    ["cron", "Cron"],
  ];
  return provider === "github" ? all.filter(([v]) => v !== "tag") : all;
}

/** Background steps (a database for the tests) are shown apart from the build's own steps. */
export function isServiceStep(s: { type: string }): boolean {
  return s.type === "service";
}

/** A line that reports a failure: the log's "first error" jumps to the first of them. */
const ERROR_LINE =
  /(^|[^\w])(error|errors|failed|failure|fail|fatal|panic|exception|traceback)\b|^\s*npm ERR!|exit (code|status) [1-9]/i;

export function isErrorLine(text: string): boolean {
  return ERROR_LINE.test(text) && !/\b0 (errors|failed|failures)\b/i.test(text);
}

/** Seconds since the step started as m:ss (h:mm:ss past an hour). */
export function logClock(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

export interface LogPiece {
  text: string;
  /** Set on a file reference: the path relative to the project, and where in the file. */
  path?: string;
  line?: number;
  col?: number;
}

const PATH_LINE =
  /(?<![\w/.~-])((?:\.{1,2}\/|\/)?(?:[\w@.+-]+\/)*[\w@.+-]+\.[A-Za-z0-9]{1,8})(?::(\d+))(?::(\d+))?(?![\w/])|File "([^"]+)", line (\d+)/g;

/**
 * Where a path printed by a CI build is in the project: relative paths are taken as they are,
 * and absolute ones lose the build's checkout folder (/woodpecker/src/host/owner/repo/,
 * /home/runner/work/repo/repo/), found by the repository's name. Null for paths outside it
 * (/usr/lib/…, node_modules of the image).
 */
export function projectPath(path: string, repoName: string): string | null {
  let p = path.replace(/^\.\//, "");
  if (p.startsWith("/")) {
    const parts = p.split("/");
    const at = repoName ? parts.lastIndexOf(repoName) : -1;
    if (at < 0) return null;
    p = parts.slice(at + 1).join("/");
  }
  if (!p || p.startsWith("../") || p.includes("node_modules/")) return null;
  return p;
}

/** Splits a log line into text and file references (path:line[:col], Python's File "x", line n). */
export function logPieces(text: string, repoName: string): LogPiece[] {
  const out: LogPiece[] = [];
  let last = 0;
  PATH_LINE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = PATH_LINE.exec(text)) !== null) {
    const raw = m[1] ?? m[4];
    const line = Number(m[2] ?? m[5]);
    if (/^v?\d+(\.\d+)+$/.test(raw) || /:\/\/\S*$/.test(text.slice(0, m.index))) continue;
    const path = projectPath(raw, repoName);
    if (!path) continue;
    if (m.index > last) out.push({ text: text.slice(last, m.index) });
    out.push({ text: m[0], path, line, col: Number(m[3]) || 1 });
    last = m.index + m[0].length;
  }
  if (last < text.length || !out.length) out.push({ text: text.slice(last) });
  return out;
}
