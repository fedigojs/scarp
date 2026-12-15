/**
 * Wires the diagnostic log into the running app: JavaScript errors, UI freezes and slow clicks
 * go to scarp.log together with what the app was busy with at that moment.
 */

import * as LogService from "../../../bindings/scarp/internal/applog/service";
import { createLogQueue, type LogFields, type LogLevel } from "./appLog";
import { createInputLatency, describeTarget } from "./inputLatency";
import { createStallMonitor } from "./stallMonitor";
import { createWorkTracker, formatEvents } from "./workTracker";

const now = () => performance.now();

export const appLog = createLogQueue({
  send: (entries) => LogService.WriteFrontend(entries),
  schedule: (fn, ms) => setTimeout(fn, ms),
});

/** Background jobs and backend events, for freeze reports. */
export const work = createWorkTracker(now);

export function logEntry(level: LogLevel, component: string, message: string, fields?: LogFields) {
  appLog.log(level, component, message, fields);
}

function contextFields(since: number): LogFields {
  const snap = work.snapshot(since);
  return {
    running: snap.running.join(", "),
    finished: snap.recent.join(", "),
    events: formatEvents(snap.events),
  };
}

function ms(n: number): string {
  return `${Math.round(n)}ms`;
}

function errorText(value: unknown): { message: string; stack: string } {
  if (value instanceof Error) {
    return { message: `${value.name}: ${value.message}`, stack: value.stack ?? "" };
  }
  return { message: String(value), stack: "" };
}

let installed: (() => void) | null = null;

/** Starts the monitors. Returns a function that stops them. Safe to call again. */
export function installDiagnostics(): () => void {
  if (installed) return installed;
  const unsubs: (() => void)[] = [];

  const onError = (ev: ErrorEvent) => {
    const { message, stack } = errorText(ev.error ?? ev.message);
    logEntry("error", "js", message, {
      source: ev.filename ? `${ev.filename}:${ev.lineno}:${ev.colno}` : "",
      stack,
    });
  };
  const onRejection = (ev: PromiseRejectionEvent) => {
    const { message, stack } = errorText(ev.reason);
    logEntry("error", "js", `unhandled rejection: ${message}`, { stack });
  };
  window.addEventListener("error", onError);
  window.addEventListener("unhandledrejection", onRejection);
  unsubs.push(
    () => window.removeEventListener("error", onError),
    () => window.removeEventListener("unhandledrejection", onRejection),
  );

  const stalls = createStallMonitor({
    now,
    setTimer: (fn, t) => setTimeout(fn, t),
    clearTimer: (h) => clearTimeout(h as ReturnType<typeof setTimeout>),
    isActive: () => !document.hidden && document.hasFocus(),
    onStall: (blocked, freeAt) => {
      logEntry("warn", "ui", `UI froze for ${ms(blocked)}`, contextFields(freeAt));
    },
  });
  stalls.start();
  unsubs.push(() => stalls.stop());

  const input = createInputLatency({
    now,
    afterPaint: (fn) => requestAnimationFrame(() => setTimeout(fn, 0)),
    report: (r) => {
      logEntry(
        "warn",
        "ui",
        `${r.kind === "click" ? "click" : "key press"} on ${r.target} took ${ms(r.totalMs)} to show`,
        { waitedBeforeHandler: ms(r.queuedMs), ...contextFields(r.at - 50) },
      );
    },
  });
  const onPointer = (ev: PointerEvent) => {
    input.observe("click", ev.timeStamp, describeTarget(ev.target as Element | null));
  };
  const onKey = (ev: KeyboardEvent) => {
    input.observe("key", ev.timeStamp, describeTarget(ev.target as Element | null));
  };
  window.addEventListener("pointerdown", onPointer, { capture: true, passive: true });
  window.addEventListener("keydown", onKey, { capture: true, passive: true });
  unsubs.push(
    () => window.removeEventListener("pointerdown", onPointer, { capture: true }),
    () => window.removeEventListener("keydown", onKey, { capture: true }),
  );

  const flushOnHide = () => appLog.flush();
  window.addEventListener("pagehide", flushOnHide);
  unsubs.push(() => window.removeEventListener("pagehide", flushOnHide));

  installed = () => {
    for (const u of unsubs) u();
    installed = null;
  };
  return installed;
}
