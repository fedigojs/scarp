// What a Run pane reports about its process, applied to the run it belongs to. The pane may be
// in a Run tool window, so its reports reach the main window late and can repeat: a report for
// an older start of the run (before a Rerun) changes nothing, and a repeated end does not
// explain the failure twice.

export interface RunState {
  seq: number;
  running: boolean;
  exitCode: number | null;
  sessionId: string | null;
  outputSessionId?: string | null;
}

export function applyRunStart(r: RunState, seq: number, sessionId: string): boolean {
  if (r.seq !== seq) return false;
  r.running = true;
  r.exitCode = null;
  r.sessionId = sessionId;
  r.outputSessionId = sessionId;
  return true;
}

/** Returns true when the failure should be explained (the first report of a failed end). */
export function applyRunExit(r: RunState, seq: number, code: number, output: string): boolean {
  if (r.seq !== seq) return false;
  const wasRunning = r.running;
  r.running = false;
  r.exitCode = code;
  r.sessionId = null;
  return wasRunning && code !== 0 && !!output;
}
