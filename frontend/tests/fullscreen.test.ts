import { describe, expect, it, vi } from "vitest";

// The title bar follows full screen: the state at start, then the backend's events.

let handler: ((ev: { data?: boolean }) => void) | null = null;
let answer: (v: boolean) => void = () => {};
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (_name: string, fn: (ev: { data?: boolean }) => void) => {
      handler = fn;
      return () => (handler = null);
    },
  },
  Window: { IsFullscreen: () => new Promise<boolean>((r) => (answer = r)) },
}));

const { trackFullscreen } = await import("../src/lib/state/fullscreen");

describe("trackFullscreen", () => {
  it("takes the state at start, then each change", async () => {
    const seen: boolean[] = [];
    const stop = trackFullscreen((v) => seen.push(v));
    answer(true);
    await Promise.resolve();
    handler!({ data: false });
    expect(seen).toEqual([true, false]);
    stop();
    expect(handler).toBeNull();
  });

  it("a late answer to the first question does not undo a change seen meanwhile", async () => {
    const seen: boolean[] = [];
    trackFullscreen((v) => seen.push(v));
    handler!({ data: true });
    answer(false);
    await Promise.resolve();
    await Promise.resolve();
    expect(seen).toEqual([true]);
  });
});
