import { describe, expect, it } from "vitest";
import { applyRunExit, applyRunStart, type RunState } from "../src/lib/state/runEvents";

function run(seq: number): RunState {
  return { seq, running: true, exitCode: null, sessionId: null, outputSessionId: null };
}

describe("Run pane reports", () => {
  it("ignores the end of the process a Rerun replaced", () => {
    // Rerun in a Run tool window: the old pane's "stopped" report reaches the main window
    // after the new process started. The new run must stay running.
    const r = run(2);
    applyRunStart(r, 2, "s2");
    expect(applyRunExit(r, 1, 130, "")).toBe(false);
    expect(r.running).toBe(true);
    expect(r.sessionId).toBe("s2");
  });

  it("keeps the output session after the process ends", () => {
    // Moving Run to another window shows this output again instead of starting the process.
    const r = run(1);
    applyRunStart(r, 1, "s1");
    applyRunExit(r, 1, 0, "");
    expect(r.sessionId).toBeNull();
    expect(r.outputSessionId).toBe("s1");
  });

  it("explains a failure once, though the end is reported again", () => {
    const r = run(1);
    applyRunStart(r, 1, "s1");
    expect(applyRunExit(r, 1, 1, "address already in use")).toBe(true);
    // The pane is shown in another window and reports the end it found there.
    expect(applyRunExit(r, 1, 1, "address already in use")).toBe(false);
  });
});
