// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

// "Quit Scarp?" after an update: a cancelled quit must be reported to Go, which then drops the
// pending restart. Otherwise an ordinary quit later on would open Scarp again.

const calls: string[] = [];
vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});
vi.mock("../bindings/scarp/internal/lifecycle/service", () => ({
  ConfirmQuit: async () => void calls.push("confirm"),
  CancelQuit: async () => void calls.push("cancel"),
  SetUnsavedFiles: async () => {},
}));
vi.mock("../bindings/scarp/internal/terminal/service", async (orig) => ({
  ...(await orig<object>()),
  BusySessions: async () => [{ id: "term-1", cwd: "/p", processes: ["task"] }],
}));

const { ide } = await import("../src/lib/state/ide.svelte");
type Answers = { askStop: () => Promise<boolean>; settleUnsavedFor: () => Promise<boolean> };

beforeEach(() => {
  calls.length = 0;
  vi.restoreAllMocks();
});

describe("answering Quit Scarp?", () => {
  it.each([
    ["running processes: cancelled", true, false, "cancel"],
    ["unsaved files: cancelled", false, true, "cancel"],
    ["confirmed", true, true, "confirm"],
  ])("%s", async (_name, settled, stop, want) => {
    const answers = ide as unknown as Answers;
    vi.spyOn(answers, "settleUnsavedFor").mockResolvedValue(settled);
    vi.spyOn(answers, "askStop").mockResolvedValue(stop);
    await ide.confirmQuitWithRunningProcesses();
    expect(calls).toEqual([want]);
  });
});
