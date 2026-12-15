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
