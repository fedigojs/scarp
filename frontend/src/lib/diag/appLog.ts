/**
 * Frontend side of the diagnostic log (scarp.log, see internal/applog). Entries are queued and
 * sent to the backend in batches, so logging never adds a backend call per event; errors go out
 * right away. Sending must never throw or log about itself (that would loop).
 */

import type { FrontendEntry } from "../../../bindings/scarp/internal/applog/models";

export type LogLevel = "info" | "warn" | "error";
export type LogFields = Record<string, string | number | boolean | null | undefined>;

export interface LogQueueOptions {
  send: (entries: FrontendEntry[]) => Promise<unknown>;
  schedule: (fn: () => void, ms: number) => unknown;
  /** How long info/warn entries wait for company before a batch is sent. */
  batchMs?: number;
  /** Entries kept while a send is slow; the oldest are dropped past this. */
  maxQueue?: number;
}

export function createLogQueue(opts: LogQueueOptions) {
  const batchMs = opts.batchMs ?? 2000;
  const maxQueue = opts.maxQueue ?? 300;
  let queue: FrontendEntry[] = [];
  let dropped = 0;
  let scheduled = false;
  let urgent = false;
  let enabled = true;

  function flush() {
    scheduled = false;
    urgent = false;
    if (dropped > 0) {
      queue.unshift({
        level: "warn",
        component: "ui",
        message: `${dropped} log entries dropped`,
        fields: [],
      });
      dropped = 0;
    }
    if (queue.length === 0) return;
    const batch = queue;
    queue = [];
    try {
      void opts.send(batch).catch(() => {});
    } catch {
      // the backend is gone (quitting): nothing to do
    }
  }

  function plan(now: boolean) {
    if (now && !urgent) {
      urgent = true;
      scheduled = true;
      opts.schedule(flush, 0);
      return;
    }
    if (!scheduled) {
      scheduled = true;
      opts.schedule(flush, batchMs);
    }
  }

  return {
    log(level: LogLevel, component: string, message: string, fields?: LogFields) {
      if (!enabled) return;
      const list: FrontendEntry["fields"] = [];
      for (const [key, value] of Object.entries(fields ?? {})) {
        if (value === undefined || value === null || value === "") continue;
        list.push({ key, value: String(value) });
      }
      queue.push({ level, component, message, fields: list });
      if (queue.length > maxQueue) {
        dropped += queue.length - maxQueue;
        queue = queue.slice(queue.length - maxQueue);
      }
      plan(level === "error");
    },
    flush,
    setEnabled(on: boolean) {
      enabled = on;
      if (!on) queue = [];
    },
    get enabled() {
      return enabled;
    },
  };
}

export type LogQueue = ReturnType<typeof createLogQueue>;
