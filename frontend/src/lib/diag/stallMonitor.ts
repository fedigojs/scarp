/**
 * Detects UI freezes: a timer that should fire every `intervalMs` fires late by the time the
 * main thread was blocked. Reported only while the window is in front and visible, because
 * background windows get their timers throttled (that is not a freeze), and gaps longer than
 * `maxGapMs` are a sleeping laptop, not a freeze.
 */

export interface StallMonitorOptions {
  now: () => number;
  setTimer: (fn: () => void, ms: number) => unknown;
  clearTimer: (handle: unknown) => void;
  /** Window visible and focused. */
  isActive: () => boolean;
  /** `freeAt`: the last moment the main thread was known to be free. */
  onStall: (blockedMs: number, freeAt: number) => void;
  intervalMs?: number;
  thresholdMs?: number;
  maxGapMs?: number;
}

export function createStallMonitor(opts: StallMonitorOptions) {
  const interval = opts.intervalMs ?? 100;
  const threshold = opts.thresholdMs ?? 200;
  const maxGap = opts.maxGapMs ?? 120_000;
  let handle: unknown = null;
  let last = 0;
  let wasActive = false;

  function tick() {
    const t = opts.now();
    const active = opts.isActive();
    const blocked = t - last - interval;
    if (active && wasActive && blocked >= threshold && blocked < maxGap) {
      opts.onStall(blocked, last);
    }
    wasActive = active;
    last = t;
    handle = opts.setTimer(tick, interval);
  }

  return {
    start() {
      if (handle !== null) return;
      last = opts.now();
      wasActive = opts.isActive();
      handle = opts.setTimer(tick, interval);
    },
    stop() {
      if (handle !== null) opts.clearTimer(handle);
      handle = null;
    },
    /** For tests: run one timer callback. */
    tick,
  };
}
