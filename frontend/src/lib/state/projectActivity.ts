// What a project tab shows about the work going on in its project: run configurations that
// run, commands running in its terminals (with their progress, when the program reports it),
// and how the last long command or run ended while the project was in the background.

/** What a shell session is doing, as Go reads it from the session's output. */
export interface TermActivity {
  sessionId: string;
  projectKey: string;
  running: boolean;
  command: string;
  startedAt: number;
  /** 0 none, 1 normal, 2 error, 3 indeterminate, 4 paused. */
  progressState: number;
  progress: number;
  lastCommand: string;
  lastExitCode: number;
  lastDurationMs: number;
  lastEndedAt: number;
}

export interface ProjectBusy {
  runs: string[];
  commands: { command: string; startedAt: number }[];
  /** Progress of a running command that reports it (value is null while indeterminate). */
  progress: { state: number; value: number | null } | null;
}

/** How something that ended in a background project went (✓ / ✗ on its tab). */
export interface ProjectMark {
  ok: boolean;
  code: number;
  label: string;
}

/** A terminal command must take this long to leave a mark: quick ones are not worth one. */
export const MARK_MIN_MS = 10_000;
/** Exit code of a process stopped by the user (Ctrl-C, the Stop button). */
const STOPPED = 130;

interface RunLike {
  projectRoot: string;
  name: string;
  running: boolean;
}

export function projectBusy(
  root: string,
  runs: readonly RunLike[],
  terms: Iterable<TermActivity>,
): ProjectBusy {
  const busy: ProjectBusy = {
    runs: runs.filter((r) => r.running && r.projectRoot === root).map((r) => r.name),
    commands: [],
    progress: null,
  };
  for (const t of terms) {
    if (!t.running || t.projectKey !== root) continue;
    busy.commands.push({ command: t.command || "command", startedAt: t.startedAt });
    if (t.progressState > 0 && (busy.progress === null || t.progressState === 2)) {
      busy.progress = {
        state: t.progressState,
        value: t.progressState === 3 ? null : t.progress,
      };
    }
  }
  return busy;
}

/** The mark a terminal command leaves on its project's tab when it ends, or null. */
export function terminalFinishMark(
  prev: TermActivity | undefined,
  next: TermActivity,
  activeRoot: string | null,
): ProjectMark | null {
  if (next.running || !next.lastEndedAt) return null;
  if (prev && prev.lastEndedAt === next.lastEndedAt) return null; // the same end again
  if (next.projectKey === activeRoot || !next.projectKey) return null;
  if (next.lastDurationMs < MARK_MIN_MS || next.lastExitCode === STOPPED) return null;
  return {
    ok: next.lastExitCode === 0,
    code: next.lastExitCode,
    label: next.lastCommand || "command",
  };
}

/** The mark a run configuration leaves on its project's tab when its process ends, or null. */
export function runFinishMark(
  projectRoot: string,
  activeRoot: string | null,
  name: string,
  code: number,
): ProjectMark | null {
  if (projectRoot === activeRoot || code === STOPPED) return null;
  return { ok: code === 0, code, label: name };
}

export function formatElapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${s % 60}s`;
  return `${Math.floor(m / 60)}h ${m % 60}m`;
}

/** Tooltip lines for a project tab. */
export function busyTooltip(busy: ProjectBusy, mark: ProjectMark | null, now: number): string[] {
  const lines: string[] = [];
  for (const r of busy.runs) lines.push(`Running: ${r}`);
  for (const c of busy.commands) {
    lines.push(`Terminal: ${c.command} (${formatElapsed(now - c.startedAt)})`);
  }
  if (busy.progress?.value != null) lines.push(`Progress: ${busy.progress.value}%`);
  if (mark) {
    lines.push(mark.ok ? `Finished: ${mark.label}` : `Failed: ${mark.label} (exit ${mark.code})`);
  }
  return lines;
}
