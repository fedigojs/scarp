// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest";

// Warn When Short of Memory: the backend reports a minute short of room under the Go memory
// limit; the notification offers the next limit, or says Adaptive has raised it already.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

const { ide } = await import("../src/lib/state/ide.svelte");

const saved: Record<string, unknown>[] = [];
beforeEach(() => {
  saved.length = 0;
  ide.notifications = [];
  vi.spyOn(ide, "saveSettings").mockImplementation(async (patch) => {
    saved.push(patch as Record<string, unknown>);
  });
});

it("offers the next limit and sets it when chosen", async () => {
  ide.onMemoryPressure({ liveMB: 100, limitMB: 128, gcPercent: 27.4, nextMB: 256, raisedToMB: 0 });
  const n = ide.notifications.at(-1)!;
  expect(n.title).toBe("Scarp is short of memory");
  expect(n.body).toContain("100 of 128 MB");
  expect(n.body).toContain("27%");
  const raise = n.actions?.find((a) => a.label === "Raise to 256 MB");
  expect(raise).toBeTruthy();
  raise!.run();
  await Promise.resolve();
  expect(saved).toEqual([{ memoryLimitMB: 256 }]);
});

it("at the top step offers only Settings", () => {
  ide.onMemoryPressure({ liveMB: 900, limitMB: 1024, gcPercent: 15, nextMB: 0, raisedToMB: 0 });
  const n = ide.notifications.at(-1)!;
  expect(n.actions?.map((a) => a.label)).toEqual(["Settings"]);
  expect(n.body).toContain("No Limit");
});

it("after an Adaptive raise only reports it and changes no setting", () => {
  ide.onMemoryPressure({ liveMB: 100, limitMB: 128, gcPercent: 30, nextMB: 256, raisedToMB: 256 });
  const n = ide.notifications.at(-1)!;
  expect(n.title).toBe("Memory limit raised to 256 MB");
  expect(n.actions?.map((a) => a.label)).toEqual(["Settings"]);
  expect(saved).toEqual([]);
});
