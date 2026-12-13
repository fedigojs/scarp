// Turns the progress git reports for push, pull and fetch (git:progress events) into one
// percentage and a short line for the background-task balloon. Pure functions: tested in
// tests/gitProgress.test.ts.

export type GitNetOp = "push" | "pull" | "fetch";

export interface GitProgressInput {
  op: string;
  phase: string;
  remote: boolean;
  percent: number; // -1 when the phase has no percentage
}

/** Share of the bar given to the pre-push hook when the repository has one. */
export const HOOK_SHARE = 90;

/** The hook part never reaches its end by the estimate alone: the transfer moves it on. */
const HOOK_ESTIMATE_CAP = 0.97;

// Each phase fills a slice [from, to] of the transfer part of the bar.
const PUSH_SLICES: Record<string, [number, number]> = {
  enumerating: [0, 0.05],
  counting: [0.05, 0.1],
  compressing: [0.1, 0.3],
  writing: [0.3, 0.95],
  resolving: [0.95, 1],
};

const FETCH_SLICES: Record<string, [number, number]> = {
  enumerating: [0, 0.03],
  counting: [0.03, 0.06],
  compressing: [0.06, 0.1],
  receiving: [0.1, 0.85],
  unpacking: [0.1, 0.85],
  resolving: [0.85, 0.95],
  checkout: [0.95, 1],
};

const PHASE_LABELS: Record<string, string> = {
  enumerating: "Enumerating objects",
  counting: "Counting objects",
  compressing: "Compressing objects",
  writing: "Writing objects",
  receiving: "Receiving objects",
  unpacking: "Unpacking objects",
  resolving: "Resolving deltas",
  checkout: "Updating files",
};

/**
 * Overall percentage (0..100) for a transfer event. withHook: the transfer follows a pre-push
 * hook and fills only the last part of the bar. Null for a phase this module does not know.
 */
export function transferPercent(ev: GitProgressInput, withHook: boolean): number | null {
  const slices = ev.op === "push" ? PUSH_SLICES : FETCH_SLICES;
  const slice = slices[ev.phase];
  if (!slice) return null;
  const [from, to] = slice;
  const inPhase = ev.percent >= 0 ? Math.min(100, ev.percent) / 100 : 0;
  const frac = from + (to - from) * inPhase;
  const base = withHook ? HOOK_SHARE : 0;
  return Math.round(base + (100 - base) * frac);
}

export function phaseLabel(ev: GitProgressInput): string {
  const label = PHASE_LABELS[ev.phase] ?? ev.phase;
  const text = ev.remote ? `Remote: ${label.charAt(0).toLowerCase()}${label.slice(1)}` : label;
  return ev.percent >= 0 ? `${text} ${ev.percent}%` : text;
}

/** "45s", "1m 05s". */
export function formatDuration(ms: number): string {
  const total = Math.max(0, Math.round(ms / 1000));
  if (total < 60) return `${total}s`;
  const m = Math.floor(total / 60);
  const s = total % 60;
  return `${m}m ${String(s).padStart(2, "0")}s`;
}

/**
 * Progress while the pre-push hook runs. With an estimate from earlier pushes the bar moves by
 * elapsed time; without one it stays indeterminate and counts seconds.
 */
export function hookProgress(
  elapsedMs: number,
  estimateMs: number | null,
  lastLine: string,
): { percent: number | null; detail: string } {
  const suffix = lastLine ? ` · ${lastLine}` : "";
  if (!estimateMs || estimateMs <= 0) {
    return {
      percent: null,
      detail: `Pre-push hook · ${formatDuration(elapsedMs)}${suffix}`,
    };
  }
  const frac = Math.min(elapsedMs / estimateMs, HOOK_ESTIMATE_CAP);
  const left = estimateMs - elapsedMs;
  const eta = left >= 1500 ? `~${formatDuration(left)} left` : "almost done";
  return {
    percent: Math.round(HOOK_SHARE * frac),
    detail: `Pre-push hook · ${eta}${suffix}`,
  };
}

/** How many past hook durations are kept per repository. */
export const HOOK_HISTORY = 5;

/** Estimate for the next run: the median of the recorded durations (null without history). */
export function estimateFromHistory(durations: number[]): number | null {
  const valid = durations.filter((d) => Number.isFinite(d) && d > 0).sort((a, b) => a - b);
  if (valid.length === 0) return null;
  const mid = Math.floor(valid.length / 2);
  return valid.length % 2 ? valid[mid] : Math.round((valid[mid - 1] + valid[mid]) / 2);
}

export function addToHistory(durations: number[], ms: number): number[] {
  return [...durations, Math.round(ms)].slice(-HOOK_HISTORY);
}
