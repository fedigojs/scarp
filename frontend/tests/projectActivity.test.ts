import { describe, expect, it } from "vitest";
import {
  MARK_MIN_MS,
  projectBusy,
  runFinishMark,
  terminalFinishMark,
  type TermActivity,
} from "../src/lib/state/projectActivity";

function term(over: Partial<TermActivity>): TermActivity {
  return {
    sessionId: "term-1",
    projectKey: "/mono/backend",
    running: false,
    command: "",
    startedAt: 0,
    progressState: 0,
    progress: 0,
    lastCommand: "",
    lastExitCode: 0,
    lastDurationMs: 0,
    lastEndedAt: 0,
    ...over,
  };
}

const ended = (code: number, ms = MARK_MIN_MS + 1) =>
  term({ lastCommand: "pytest", lastExitCode: code, lastDurationMs: ms, lastEndedAt: 5_000 });

describe("project tab activity", () => {
  it("counts only this project's runs and commands (monorepo sub-projects apart)", () => {
    const busy = projectBusy(
      "/mono/backend",
      [
        { projectRoot: "/mono/backend", name: "api", running: true },
        { projectRoot: "/mono/frontend", name: "web", running: true },
        { projectRoot: "/mono/backend", name: "migrate", running: false },
      ],
      [
        term({ running: true, command: "npm install", startedAt: 1 }),
        term({ sessionId: "term-2", projectKey: "/mono/frontend", running: true }),
      ],
    );
    expect(busy.runs).toEqual(["api"]);
    expect(busy.commands.map((c) => c.command)).toEqual(["npm install"]);
  });

  it("shows an error progress over a normal one, and no percent while indeterminate", () => {
    const busy = projectBusy(
      "/mono/backend",
      [],
      [
        term({ running: true, progressState: 1, progress: 40 }),
        term({ sessionId: "term-2", running: true, progressState: 2, progress: 70 }),
      ],
    );
    expect(busy.progress).toEqual({ state: 2, value: 70 });
    const ind = projectBusy("/mono/backend", [], [term({ running: true, progressState: 3 })]);
    expect(ind.progress).toEqual({ state: 3, value: null });
  });

  it("marks a long command that ended in a background project", () => {
    expect(terminalFinishMark(undefined, ended(1), "/other")).toEqual({
      ok: false,
      code: 1,
      label: "pytest",
    });
    expect(terminalFinishMark(undefined, ended(0), "/other")?.ok).toBe(true);
  });

  it("leaves no mark for the open project, quick commands, Ctrl-C or a repeated report", () => {
    expect(terminalFinishMark(undefined, ended(1), "/mono/backend")).toBeNull();
    expect(terminalFinishMark(undefined, ended(1, 2_000), "/other")).toBeNull();
    expect(terminalFinishMark(undefined, ended(130), "/other")).toBeNull();
    // A progress report after the end repeats the same last command: not a second end.
    expect(terminalFinishMark(ended(1), ended(1), "/other")).toBeNull();
    // A terminal whose project is not known yet cannot mark any tab.
    expect(terminalFinishMark(undefined, { ...ended(1), projectKey: "" }, "/other")).toBeNull();
  });

  it("marks a run that ended in a background project, but not one stopped with Stop", () => {
    expect(runFinishMark("/mono/backend", "/other", "api", 1)).toEqual({
      ok: false,
      code: 1,
      label: "api",
    });
    expect(runFinishMark("/mono/backend", "/other", "api", 130)).toBeNull();
    expect(runFinishMark("/mono/backend", "/mono/backend", "api", 1)).toBeNull();
  });
});
