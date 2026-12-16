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

/** Git actions whose result shows in the Git window itself (the log, branches, console). */
const GIT_QUIET_ACTIONS = [
  "refreshGit",
  "fetchRepo",
  "selectCommit",
  "selectCommits",
  "setGitLogFilter",
  "loadVisibleCommitCI",
  "togglePinBranch",
  "checkoutBranch",
  "checkoutTag",
  "checkoutRevision",
  "checkoutAndRebase",
  "checkoutFileFromCommit",
  "createBranch",
  "renameBranch",
  "deleteBranch",
  "deleteRemoteBranch",
  "setBranchUpstream",
  "updateBranch",
  "resetBranch",
  "mergeBranch",
  "rebaseOnto",
  "pullRebase",
  "createTag",
  "pushTag",
  "deleteLocalTag",
  "deleteRemoteTag",
  "deleteTagBoth",
  "cherryPickCommit",
  "cherryPickCommits",
  "revertCommit",
  "rewordCommit",
  "squashCommits",
  "dropCommit",
  "dropCommits",
  "undoLastCommit",
  "undoLastOperation",
  "setRerere",
  "stashApply",
  "stashPop",
  "stashDrop",
  "inspectStash",
  "compareRefWithLocal",
  "pruneWorktrees",
  "removeWorktree",
  "revealWorktree",
  "clearGitConsole",
  "revealGitCommandLog",
  "putLocalHistoryLabel",
  "setHistoryMode",
  "refreshBranchPullRequest",
  "refreshPullRequestActivity",
  "pushNotification",
  "createPROnWeb",
  "openCommitOnWeb",
] as const;

export const MIRRORS: Record<string, MirrorSpec> = {
  terminal: { project: [], global: [], forward: [] },
  problems: {
    project: ["diagnosticsByFile", "lspStatuses"],
    global: ["projectCheckSummary", "projectCheckBusy", "tabRequests"],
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
  activity: { project: [], global: ["activity", "tabRequests"], forward: [...COMMON_FORWARD] },
  // Docker reads containers, logs and inspect data through Go itself; the main window only
  // asks it to show a host (Remote SSH "Docker") or a container (Ports "Show Container").
  // Run configurations keep running in the panes of whichever window shows Run; the main window
  // owns the list (launching needs its trust prompt and unsaved editors) and hears from the
  // panes when a process starts or ends. Tests and Profiler only show the main window's runs.
  run: {
    // gitStatus: the Tests view follows uncommitted changes to refresh its related tests.
    project: ["gitStatus"],
    global: [
      "tabRequests",
      "runSessions",
      "activeRunKey",
      "testRunning",
      "testCommand",
      "testOutputLines",
      "testSummary",
      "testTree",
      "testTreeLoading",
      "testTreeError",
      "testSelected",
      "testResults",
      "testRunnerName",
      "profileRunning",
      "profileReport",
      "testHistory",
      "testRelated",
    ],
    forward: [
      ...COMMON_FORWARD,
      "runStarted",
      "runExited",
      "selectRunSession",
      "closeRunSession",
      "rerunSession",
      "dismissRunHint",
      "openRunConfigs",
      "editRunConfig",
      "convertRunConfigToPython",
      "showPortsPanel",
      "runTestTargets",
      "setTestSelection",
      "loadTestTree",
      "stopTestRun",
      "rerunLastTests",
      "removeTestCommand",
      "saveTestCommand",
      "debugTestItem",
      "runProfile",
      "stopProfile",
      "clearTestHistory",
      "loadRelatedTests",
      "loadRelatedTestsForActiveFile",
      "refreshRelatedTests",
      "closeRelatedTests",
    ],
  },
  // Git shows the main window's repository state; every git action runs in the main window, where
  // its confirmations, conflict dialogs, push dialog and editor tabs live. Reads that only show
  // something here (CI badges, rerere state) and the GitHub pull requests run in the window.
  gitLog: {
    project: [
      // gitRepos: in a monorepo the Git tools work on the repository picked in the main window.
      "gitRepos",
      "gitStatus",
      "ciStatus",
      "ciCommits",
      "gitBranches",
      "gitTags",
      "gitWorktrees",
      "gitLog",
      "gitStashes",
      "gitAuthors",
      "gitLogBranchFilter",
      "selectedCommitHash",
      "selectedCommitHashes",
      "selectedCommitDetail",
      "multiCommitFiles",
      "compareView",
      "activeDiff",
      "fileHistoryPath",
      "fileHistoryEntries",
      "localHistorySnapshots",
    ],
    global: [
      "gitConsole",
      "gitBusy",
      "historyMode",
      "pullRequestFocus",
      "prReviewRequested",
      "tabRequests",
    ],
    forward: [
      ...COMMON_FORWARD,
      ...GIT_QUIET_ACTIONS,
      "openBranchCleanup",
      "openBranchCompare",
      "openBringIn",
      "openCommitDiff",
      "openConflictsDialog",
      "openFileHistoryCommit",
      "openGitFile",
      "openInteractiveRebase",
      "openLocalSnapshotDiff",
      "openMultiCommitDiff",
      "openPatchModal",
      "openPushDialog",
      "openRefWorkingDiff",
      "openReflogModal",
      "openRemotesModal",
      "openStashFileDiff",
      "openStashModal",
      "openWorktree",
      "compareWithWorktree",
      "showStashes",
      "startNewWorktree",
      "reloadTab",
      "pushUpToCommit",
      "restoreLocalSnapshot",
    ],
  },
  docker: {
    project: [],
    global: ["dockerHostRequest", "dockerFocus"],
    forward: [...COMMON_FORWARD, "openDockerExecTerminal"],
  },
};

/**
 * Actions a tool runs in its own window although other tools forward them: Run's panes run
 * their processes in the window that shows Run, so stopping one must happen there.
 */
const LOCAL_ACTIONS: Record<string, readonly string[]> = { run: ["stopRunSession"] };

/**
 * The actions a window showing `tools` forwards to the main window. In the shared Tools Window
 * an action one tool forwards stays local when another tool there runs it itself: otherwise
 * Ports' Stop would go to the main window, which sends it back to Run here, forever.
 */
export function forwardedActions(tools: readonly string[]): Set<string> {
  const local = new Set(tools.flatMap((t) => LOCAL_ACTIONS[t] ?? []));
  return new Set(tools.flatMap((t) => MIRRORS[t]?.forward ?? []).filter((a) => !local.has(a)));
}

/**
 * Forwarded actions whose result shows in the tool window itself: the main window stays where
 * it is (unless the action opens a dialog there). Every other action shows something in the
 * main window (a file, a commit, Settings), so that window comes forward.
 */
export const QUIET_ACTIONS: ReadonlySet<string> = new Set([
  ...GIT_QUIET_ACTIONS,
  "runProjectCheck",
  "stopRunSession",
  "rerunSession",
  "runStarted",
  "runExited",
  "selectRunSession",
  "closeRunSession",
  "dismissRunHint",
  "setTestSelection",
  "loadTestTree",
  "stopTestRun",
  "rerunLastTests",
  "runTestTargets",
  "saveTestCommand",
  "removeTestCommand",
  "runProfile",
  "stopProfile",
]);

/** Forwarded actions whose result shows in another tool (which may be in a window too). */
const RESULT_TOOL: Record<string, string> = {
  openDockerExecTerminal: "terminal",
  showRunSession: "run",
  showDockerContainer: "docker",
};

/**
 * Whether the main window comes forward after running a forwarded action: when it opened a
 * dialog there, or when its result shows there. A result shown by a tool that is in a window
 * (Exec opens its shell in the Terminal's window) leaves the main window where it is.
 */
export function focusMainAfter(
  call: string,
  dialogOpen: boolean,
  inWindow: (tool: string) => boolean,
): boolean {
  if (dialogOpen) return true;
  if (QUIET_ACTIONS.has(call)) return false;
  const tool = RESULT_TOOL[call];
  return !(tool && inWindow(tool));
}

/** Forwarded actions that report a failure by returning its text instead of throwing. */
export const RETURNS_ERROR_TEXT: ReadonlySet<string> = new Set(["saveTestCommand"]);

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

/** How a Map field (e.g. test results) travels: JSON has no maps. */
interface MapValue {
  $map: Array<[unknown, unknown]>;
}

function isMapValue(v: unknown): v is MapValue {
  return !!v && typeof v === "object" && Array.isArray((v as MapValue).$map);
}

function pick(from: object | null | undefined, keys: readonly string[]): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  if (!from) return out;
  for (const k of keys) {
    if (!(k in from)) continue;
    const v = (from as Record<string, unknown>)[k];
    out[k] = v instanceof Map ? ({ $map: [...v.entries()] } satisfies MapValue) : v;
  }
  return out;
}

/** Writes a received field; a map is refilled in place, so a reactive map stays reactive. */
function put(target: Record<string, unknown>, k: string, v: unknown) {
  const cur = target[k];
  if (cur instanceof Map) {
    if (!isMapValue(v)) return;
    cur.clear();
    for (const [key, val] of v.$map) cur.set(key, val);
    return;
  }
  target[k] = v;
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
    if (data.global && k in data.global) put(target, k, data.global[k]);
  }
  const project = projectFor(typeof data.root === "string" ? data.root : "") as
    Record<string, unknown> | null | undefined;
  if (project) {
    for (const k of spec.project) {
      if (data.project && k in data.project) put(project, k, data.project[k]);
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

/** What a tool window sends to run `call` in the main window. Sets travel as lists. */
export function encodeForwardedCall(call: string, args: unknown[]): string {
  return JSON.stringify({ call, args }, (_k, v: unknown) => (v instanceof Set ? [...v] : v));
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
