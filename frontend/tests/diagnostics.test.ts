// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { createLogQueue } from "../src/lib/diag/appLog";
import { createInputLatency, describeTarget } from "../src/lib/diag/inputLatency";
import { createStallMonitor } from "../src/lib/diag/stallMonitor";
import { createWorkTracker } from "../src/lib/diag/workTracker";
import type { FrontendEntry } from "../bindings/scarp/internal/applog/models";

function stallRig(active = () => true) {
  let t = 0;
  const stalls: { blocked: number; at: number }[] = [];
  const mon = createStallMonitor({
    now: () => t,
    setTimer: () => 1,
    clearTimer: () => {},
    isActive: active,
    onStall: (blocked, at) => stalls.push({ blocked, at }),
  });
  mon.start();
  return {
    stalls,
    /** The next timer callback runs `ms` after the previous one. */
    tickAfter(ms: number) {
      t += ms;
      mon.tick();
    },
  };
}

describe("stall monitor", () => {
  it("reports a freeze with how long the main thread was blocked", () => {
    const r = stallRig();
    r.tickAfter(100);
    r.tickAfter(100 + 4800);
    expect(r.stalls).toHaveLength(1);
    expect(r.stalls[0].blocked).toBe(4800);
    expect(r.stalls[0].at).toBe(100); // the last tick: the thread was free until then
  });

  it("ignores ordinary timer jitter", () => {
    const r = stallRig();
    for (let i = 0; i < 50; i++) r.tickAfter(100 + 150);
    expect(r.stalls).toEqual([]);
  });

  it("ignores background windows and the first tick after coming back", () => {
    let active = false;
    const r = stallRig(() => active);
    r.tickAfter(5000); // throttled while in the background
    active = true;
    r.tickAfter(5000); // first tick after focus returns: still the throttled gap
    expect(r.stalls).toEqual([]);
    r.tickAfter(1000);
    expect(r.stalls).toHaveLength(1);
  });

  it("does not report a sleeping laptop as a freeze", () => {
    const r = stallRig();
    r.tickAfter(30 * 60 * 1000);
    expect(r.stalls).toEqual([]);
  });
});

describe("input latency", () => {
  function rig() {
    let t = 0;
    const paints: (() => void)[] = [];
    const reports: { totalMs: number; queuedMs: number; target: string }[] = [];
    const lat = createInputLatency({
      now: () => t,
      afterPaint: (fn) => paints.push(fn),
      report: (r) => reports.push(r),
    });
    return {
      lat,
      reports,
      paints,
      set now(v: number) {
        t = v;
      },
    };
  }

  it("reports a click that took seconds to show, including time queued before handling", () => {
    const r = rig();
    r.now = 5000; // handler runs 4.5s after the click happened
    r.lat.observe("click", 500, "editor");
    r.now = 5100;
    r.paints.shift()!();
    expect(r.reports).toEqual([
      expect.objectContaining({ totalMs: 4600, queuedMs: 4500, target: "editor" }),
    ]);
  });

  it("stays quiet for fast input", () => {
    const r = rig();
    r.now = 1000;
    r.lat.observe("click", 990, "tab");
    r.now = 1030;
    r.paints.shift()!();
    expect(r.reports).toEqual([]);
  });

  it("measures one key at a time so fast typing does not queue a frame per key", () => {
    const r = rig();
    r.now = 10;
    for (let i = 0; i < 20; i++) r.lat.observe("key", 10, "editor");
    expect(r.paints).toHaveLength(1);
    r.paints.shift()!();
    r.lat.observe("key", 10, "editor");
    expect(r.paints).toHaveLength(1);
  });

  it("uses the handler time when the event timestamp is on another clock", () => {
    const r = rig();
    r.now = 100;
    r.lat.observe("click", 1_700_000_000_000, "tab"); // epoch ms, not performance.now()
    r.now = 120;
    r.paints.shift()!();
    expect(r.reports).toEqual([]);
  });
});

describe("describeTarget", () => {
  it("names the area and never copies text from the page", () => {
    document.body.innerHTML = `<div class="cm-editor"><div class="cm-line"><span id="t">const password = "hunter2"</span></div></div>`;
    const got = describeTarget(document.getElementById("t"));
    expect(got).toBe("editor");
    expect(got).not.toContain("hunter2");
  });

  it("uses the label of a button", () => {
    document.body.innerHTML = `<div role="tab"><button aria-label="Close tab"><svg id="i"></svg></button></div>`;
    expect(describeTarget(document.getElementById("i"))).toBe(`tab "Close tab"`);
  });
});

describe("work tracker", () => {
  it("tells what was running and what finished during a freeze", async () => {
    let t = 0;
    const w = createWorkTracker(() => t);
    const endGit = w.begin("git-refresh");
    t = 100;
    w.run("lsp-diagnostics", () => {
      t = 3900; // a long synchronous batch
    });
    t = 4000;
    for (let i = 0; i < 340; i++) w.event("lsp:diagnostics");
    const snap = w.snapshot(50);
    expect(snap.running).toEqual(["git-refresh 4.0s"]);
    expect(snap.recent).toEqual(["lsp-diagnostics 3.8s"]);
    expect(snap.events).toEqual({ "lsp:diagnostics": 340 });
    endGit();
    expect(w.snapshot(5000)).toEqual({ running: [], recent: [], events: {} });
  });

  it("leaves out jobs too short to matter", () => {
    let t = 0;
    const w = createWorkTracker(() => t);
    w.run("open-file", () => {
      t += 2;
    });
    expect(w.snapshot(0).recent).toEqual([]);
  });

  it("ends a job whose promise rejects", async () => {
    const w = createWorkTracker(() => 0);
    await expect(w.run("git-poll", () => Promise.reject(new Error("boom")))).rejects.toThrow();
    expect(w.snapshot(0).running).toEqual([]);
  });
});

describe("log queue", () => {
  function rig() {
    const sent: FrontendEntry[][] = [];
    const timers: { fn: () => void; ms: number }[] = [];
    const q = createLogQueue({
      send: (e) => {
        sent.push(e);
        return Promise.resolve();
      },
      schedule: (fn, ms) => timers.push({ fn, ms }),
      maxQueue: 5,
    });
    const runTimers = () => {
      while (timers.length) timers.shift()!.fn();
    };
    return { q, sent, timers, runTimers };
  }

  it("batches info entries into one backend call", () => {
    const r = rig();
    r.q.log("info", "toast", "a");
    r.q.log("warn", "ui", "b", { took: "300ms", empty: "" });
    expect(r.timers).toHaveLength(1);
    expect(r.timers[0].ms).toBeGreaterThan(0);
    r.runTimers();
    expect(r.sent).toHaveLength(1);
    expect(r.sent[0].map((e) => e.message)).toEqual(["a", "b"]);
    expect(r.sent[0][1].fields).toEqual([{ key: "took", value: "300ms" }]);
  });

  it("sends errors right away", () => {
    const r = rig();
    r.q.log("info", "toast", "a");
    r.q.log("error", "js", "TypeError");
    expect(r.timers.some((t) => t.ms === 0)).toBe(true);
  });

  it("keeps the newest entries and says how many were dropped when the backend is slow", () => {
    const r = rig();
    for (let i = 0; i < 8; i++) r.q.log("info", "ui", `m${i}`);
    r.runTimers();
    const msgs = r.sent[0].map((e) => e.message);
    expect(msgs[0]).toBe("3 log entries dropped");
    expect(msgs.slice(1)).toEqual(["m3", "m4", "m5", "m6", "m7"]);
  });

  it("logs nothing while turned off", () => {
    const r = rig();
    r.q.setEnabled(false);
    r.q.log("error", "js", "x");
    r.runTimers();
    expect(r.sent).toEqual([]);
  });

  it("never throws when the backend call fails", () => {
    const q = createLogQueue({
      send: () => {
        throw new Error("backend gone");
      },
      schedule: (fn) => fn(),
    });
    const spy = vi.fn(() => q.log("error", "js", "x"));
    expect(spy).not.toThrow();
  });
});
