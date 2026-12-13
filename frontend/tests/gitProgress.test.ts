import { describe, expect, it } from "vitest";
import {
  HOOK_SHARE,
  addToHistory,
  estimateFromHistory,
  formatDuration,
  hookProgress,
  phaseLabel,
  transferPercent,
} from "../src/lib/state/gitProgress";

const ev = (op: string, phase: string, percent: number, remote = false) => ({
  op,
  phase,
  percent,
  remote,
});

describe("transferPercent", () => {
  it("walks a push from 0 to 100 through its phases", () => {
    const steps = [
      ev("push", "enumerating", 100),
      ev("push", "counting", 50),
      ev("push", "compressing", 100),
      ev("push", "writing", 0),
      ev("push", "writing", 50),
      ev("push", "writing", 100),
      ev("push", "resolving", 100, true),
    ].map((e) => transferPercent(e, false) as number);
    for (let i = 1; i < steps.length; i++) expect(steps[i]).toBeGreaterThanOrEqual(steps[i - 1]);
    expect(steps.at(-1)).toBe(100);
    expect(transferPercent(ev("push", "writing", 50), false)).toBe(63);
  });

  it("keeps a push after a hook in the last part of the bar", () => {
    expect(transferPercent(ev("push", "enumerating", -1), true)).toBe(HOOK_SHARE);
    expect(transferPercent(ev("push", "writing", 100), true)).toBeLessThanOrEqual(100);
    expect(transferPercent(ev("push", "resolving", 100, true), true)).toBe(100);
  });

  it("gives receiving most of a fetch and pull", () => {
    expect(transferPercent(ev("fetch", "receiving", 0), false)).toBe(10);
    expect(transferPercent(ev("pull", "receiving", 100), false)).toBe(85);
    expect(transferPercent(ev("pull", "checkout", 100), false)).toBe(100);
  });

  it("ignores phases it does not know", () => {
    expect(transferPercent(ev("push", "receiving", 50), false)).toBeNull();
    expect(transferPercent(ev("fetch", "something", 50), false)).toBeNull();
  });
});

describe("phaseLabel", () => {
  it("names the phase, who reports it and the percentage", () => {
    expect(phaseLabel(ev("push", "writing", 45))).toBe("Writing objects 45%");
    expect(phaseLabel(ev("push", "resolving", 10, true))).toBe("Remote: resolving deltas 10%");
    expect(phaseLabel(ev("fetch", "enumerating", -1))).toBe("Enumerating objects");
  });
});

describe("hookProgress", () => {
  it("stays indeterminate and counts seconds without history", () => {
    expect(hookProgress(12_000, null, "")).toEqual({
      percent: null,
      detail: "Pre-push hook · 12s",
    });
  });

  it("moves by elapsed time against the estimate and shows the time left", () => {
    const p = hookProgress(20_000, 40_000, "go test");
    expect(p.percent).toBe(HOOK_SHARE / 2);
    expect(p.detail).toBe("Pre-push hook · ~20s left · go test");
  });

  it("never fills the hook part by time alone when the hook runs long", () => {
    const p = hookProgress(90_000, 40_000, "");
    expect(p.percent).toBeLessThan(HOOK_SHARE);
    expect(p.detail).toBe("Pre-push hook · almost done");
  });
});

describe("hook history", () => {
  it("estimates with the median of the last runs", () => {
    expect(estimateFromHistory([])).toBeNull();
    expect(estimateFromHistory([30_000])).toBe(30_000);
    expect(estimateFromHistory([30_000, 200_000, 40_000])).toBe(40_000);
    expect(estimateFromHistory([30_000, 40_000])).toBe(35_000);
  });

  it("keeps only the last five runs", () => {
    let h: number[] = [];
    for (let i = 1; i <= 7; i++) h = addToHistory(h, i * 1000);
    expect(h).toEqual([3000, 4000, 5000, 6000, 7000]);
  });
});

describe("formatDuration", () => {
  it("formats seconds and minutes", () => {
    expect(formatDuration(400)).toBe("0s");
    expect(formatDuration(45_000)).toBe("45s");
    expect(formatDuration(65_000)).toBe("1m 05s");
  });
});
