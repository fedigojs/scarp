// What a tool in its own window (see internal/toolwindow) borrows from the main window.
//
// A tool window runs its own copy of the IDE store with no project loaded. The main window
// keeps owning the state these tools show: it sends the listed fields of the active project
// and of the store ("mirror") whenever they change, and the listed actions started in the tool
// window run in the main window ("forward"), where their dialogs, editor tabs and follow-up
// refreshes live. Everything else a tool does (reading through Go services) runs locally.

export interface MirrorSpec {
  /** Fields of the active ProjectSession. */
  project: readonly string[];
  /** Fields of the IDE store. */
  global: readonly string[];
  /** Store methods that run in the main window. */
  forward: readonly string[];
}

/** Actions every tool window sends to the main window. */
const COMMON_FORWARD = ["openFileAt", "openSettings", "showRunSession", "showDockerContainer"];

export const MIRRORS: Record<string, MirrorSpec> = {
  terminal: { project: [], global: [], forward: [] },
  problems: {
    project: ["diagnosticsByFile", "lspStatuses"],
    global: ["projectCheckSummary", "projectCheckBusy"],
    forward: [...COMMON_FORWARD, "runProjectCheck"],
  },
  ports: {
    project: [],
    global: ["runSessions", "portsFocus"],
    forward: [...COMMON_FORWARD, "stopRunSession", "rerunSession"],
  },
  ci: {
    project: ["gitStatus", "gitBranches", "ciStatus", "ciCommits"],
    global: [],
    forward: [...COMMON_FORWARD, "jumpToCommit"],
  },
  activity: { project: [], global: ["activity"], forward: [...COMMON_FORWARD] },
  // Docker reads containers, logs and inspect data through Go itself; the main window only
  // asks it to show a host (Remote SSH "Docker") or a container (Ports "Show Container").
  docker: {
    project: [],
    global: ["dockerHostRequest", "dockerFocus"],
    forward: [...COMMON_FORWARD, "openDockerExecTerminal"],
  },
};

/**
 * Forwarded actions whose result shows in the tool window itself: the main window stays where
 * it is (unless the action opens a dialog there). Every other action shows something in the
 * main window (a file, a commit, Settings), so that window comes forward.
 */
export const QUIET_ACTIONS: ReadonlySet<string> = new Set([
  "runProjectCheck",
  "stopRunSession",
  "rerunSession",
]);

/** Every action a tool window may ask the main window to run. */
export const FORWARDED_ACTIONS: ReadonlySet<string> = new Set(
  Object.values(MIRRORS).flatMap((m) => m.forward),
);

export interface MirrorData {
  /** The project the fields belong to (the active project of the main window). */
  root: string;
  project: Record<string, unknown>;
  global: Record<string, unknown>;
}

function pick(from: object | null | undefined, keys: readonly string[]): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  if (!from) return out;
  for (const k of keys) {
    if (k in from) out[k] = (from as Record<string, unknown>)[k];
  }
  return out;
}

/** The main window's state of a tool, as JSON. */
export function buildMirror(
  tool: string,
  store: object,
  project: { info: { root: string } } | null | undefined,
): string {
  const spec = MIRRORS[tool];
  if (!spec) return "";
  const data: MirrorData = {
    root: project?.info.root ?? "",
    project: pick(project, spec.project),
    global: pick(store, spec.global),
  };
  return JSON.stringify(data);
}

/**
 * Copies a received mirror into the tool window's store. Only the fields the tool's spec lists
 * are written, whatever the JSON holds.
 */
export function applyMirror(
  tool: string,
  json: string,
  store: object,
  projectFor: (root: string) => object | null | undefined,
): boolean {
  const spec = MIRRORS[tool];
  if (!spec || !json) return false;
  let data: MirrorData;
  try {
    data = JSON.parse(json) as MirrorData;
  } catch {
    return false;
  }
  if (!data || typeof data !== "object") return false;
  const target = store as Record<string, unknown>;
  for (const k of spec.global) {
    if (data.global && k in data.global) target[k] = data.global[k];
  }
  const project = projectFor(typeof data.root === "string" ? data.root : "") as
    Record<string, unknown> | null | undefined;
  if (project) {
    for (const k of spec.project) {
      if (data.project && k in data.project) project[k] = data.project[k];
    }
  }
  return true;
}

/**
 * A request the main window sends through the mirror ("show this host"). The mirror arrives
 * again whenever the window opens or another field changes, so each request runs once: only a
 * sequence number not seen yet counts.
 */
export function freshRequest<T extends { seq: number }>(
  req: T | null | undefined,
  lastSeq: number,
): T | null {
  return req && typeof req.seq === "number" && req.seq !== lastSeq ? req : null;
}

/** A forwarded action: what the tool window sends and what the main window may run. */
export interface ForwardedCall {
  call: string;
  args: unknown[];
}

export function parseForwardedCall(payload: string): ForwardedCall | null {
  try {
    const v = JSON.parse(payload) as Partial<ForwardedCall>;
    if (typeof v?.call !== "string" || !FORWARDED_ACTIONS.has(v.call)) return null;
    return { call: v.call, args: Array.isArray(v.args) ? v.args : [] };
  } catch {
    return null;
  }
}
