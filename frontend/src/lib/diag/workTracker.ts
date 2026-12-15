/**
 * Remembers what the UI was doing, so a freeze report can say "git refresh was running and 340
 * diagnostics events arrived" instead of just "the UI froze". Labels are fixed names of
 * background jobs; nothing about files or code is recorded.
 */

export interface WorkSnapshot {
  /** Jobs still running, with how long they have been running: "git-refresh 4.1s". */
  running: string[];
  /** Jobs that finished inside the window, longest first: "lsp-diagnostics 3.9s". */
  recent: string[];
  /** Backend events received inside the window, by name. */
  events: Record<string, number>;
}

const RECENT_CAP = 256;
/** Shorter jobs can't explain a freeze; listing them only adds noise. */
const MIN_RECENT_MS = 10;
const EVENT_CAP = 8192;

function secs(ms: number): string {
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${Math.round(ms)}ms`;
}

export function createWorkTracker(now: () => number) {
  const running = new Map<number, { label: string; start: number }>();
  let nextId = 1;
  // ring buffers
  const recent: { label: string; start: number; end: number }[] = [];
  const eventNames: string[] = new Array(EVENT_CAP);
  const eventTimes: number[] = new Array(EVENT_CAP).fill(-Infinity);
  let eventPos = 0;

  function begin(label: string): () => void {
    const id = nextId++;
    running.set(id, { label, start: now() });
    let ended = false;
    return () => {
      if (ended) return;
      ended = true;
      const job = running.get(id);
      running.delete(id);
      if (!job) return;
      recent.push({ label: job.label, start: job.start, end: now() });
      if (recent.length > RECENT_CAP) recent.splice(0, recent.length - RECENT_CAP);
    };
  }

  return {
    begin,
    /** Runs fn (sync or async) as job `label`. */
    run<T>(label: string, fn: () => T): T {
      const end = begin(label);
      let result: T;
      try {
        result = fn();
      } catch (err) {
        end();
        throw err;
      }
      if (result instanceof Promise) {
        return result.finally(end) as T;
      }
      end();
      return result;
    },
    event(name: string) {
      eventNames[eventPos] = name;
      eventTimes[eventPos] = now();
      eventPos = (eventPos + 1) % EVENT_CAP;
    },
    /** What overlapped the window [since, now]. */
    snapshot(since: number): WorkSnapshot {
      const t = now();
      const run: string[] = [];
      for (const job of running.values()) run.push(`${job.label} ${secs(t - job.start)}`);
      const done = recent
        .filter((j) => j.end >= since && j.end - j.start >= MIN_RECENT_MS)
        .sort((a, b) => b.end - b.start - (a.end - a.start))
        .slice(0, 6)
        .map((j) => `${j.label} ${secs(j.end - j.start)}`);
      const events: Record<string, number> = {};
      for (let i = 0; i < EVENT_CAP; i++) {
        if (eventTimes[i] >= since) events[eventNames[i]] = (events[eventNames[i]] ?? 0) + 1;
      }
      return { running: run, recent: done, events };
    },
  };
}

export type WorkTracker = ReturnType<typeof createWorkTracker>;

export function formatEvents(events: Record<string, number>): string {
  return Object.entries(events)
    .sort((a, b) => b[1] - a[1])
    .map(([k, n]) => `${k}×${n}`)
    .join(", ");
}
