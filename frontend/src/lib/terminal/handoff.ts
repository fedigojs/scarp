// Moving the Terminal tool window between the main window and its own native window.
//
// Each window has its own webview, so a terminal cannot be moved as a DOM node. Instead the
// panel's layout (tabs, split tree, which terminal session each pane shows) is written to JSON
// and handed over through Go (ToolWindowService.SetState / TakeState). The sessions keep
// running in the Go terminal service; the receiving window attaches to them and replays their
// recent output (TerminalService.Attach). While a panel is being handed over, its panes are
// unmounted without closing their sessions.

export interface PaneState {
  id: number;
  title: string;
  cwd: string;
  program?: "ssh" | "docker";
  args?: string[];
  run?: { command: string; env: Record<string, string> };
  /** The terminal session the pane shows; the receiving window attaches to it. */
  attach?: string;
}

export type NodeState =
  | { kind: "pane"; pane: PaneState }
  | {
      kind: "split";
      id: number;
      dir: "horizontal" | "vertical";
      ratio: number;
      first: NodeState;
      second: NodeState;
    };

export interface TabState {
  id: number;
  title: string;
  cwd: string;
  root: NodeState;
  focusedPaneId: number;
}

export interface PanelState {
  tabs: TabState[];
  activeId: number;
}

/** The Terminal tool's panels, one per project (key = project root or "__default__"). */
export interface ToolState {
  version: 1;
  panels: Record<string, PanelState>;
}

export const DEFAULT_TERMINAL_KEY = "__default__";

// ---- Snapshot ----

function snapshotNode(node: NodeState, sessionOf: (paneId: number) => string | null): NodeState {
  if (node.kind === "pane") {
    const { attach: _old, ...pane } = node.pane;
    const session = sessionOf(pane.id);
    return {
      kind: "pane",
      pane: {
        ...pane,
        args: pane.args ? [...pane.args] : undefined,
        run: pane.run ? { command: pane.run.command, env: { ...pane.run.env } } : undefined,
        ...(session ? { attach: session } : {}),
      },
    };
  }
  return {
    ...node,
    first: snapshotNode(node.first, sessionOf),
    second: snapshotNode(node.second, sessionOf),
  };
}

/** A plain copy of a panel's tabs with the session each pane shows. */
export function snapshotPanel(
  tabs: TabState[],
  activeId: number,
  sessionOf: (paneId: number) => string | null,
): PanelState {
  return {
    activeId,
    tabs: tabs.map((t) => ({ ...t, root: snapshotNode(t.root, sessionOf) })),
  };
}

// ---- Parse (the JSON comes from another window through Go: check it) ----

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;
const isNum = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v);
const isStr = (v: unknown): v is string => typeof v === "string";

function parsePane(v: unknown): PaneState | null {
  if (!isObj(v) || !isNum(v.id) || !isStr(v.title) || !isStr(v.cwd)) return null;
  const pane: PaneState = { id: v.id, title: v.title, cwd: v.cwd };
  if (v.program === "ssh" || v.program === "docker") pane.program = v.program;
  if (Array.isArray(v.args) && v.args.every(isStr)) pane.args = [...v.args];
  if (isObj(v.run) && isStr(v.run.command)) {
    const env: Record<string, string> = {};
    if (isObj(v.run.env)) {
      for (const [k, val] of Object.entries(v.run.env)) if (isStr(val)) env[k] = val;
    }
    pane.run = { command: v.run.command, env };
  }
  if (isStr(v.attach) && v.attach) pane.attach = v.attach;
  return pane;
}

function parseNode(v: unknown, depth = 0): NodeState | null {
  if (!isObj(v) || depth > 32) return null;
  if (v.kind === "pane") {
    const pane = parsePane(v.pane);
    return pane ? { kind: "pane", pane } : null;
  }
  if (v.kind !== "split" || !isNum(v.id)) return null;
  if (v.dir !== "horizontal" && v.dir !== "vertical") return null;
  const first = parseNode(v.first, depth + 1);
  const second = parseNode(v.second, depth + 1);
  if (!first || !second) return first ?? second;
  const ratio = isNum(v.ratio) ? Math.min(0.9, Math.max(0.1, v.ratio)) : 0.5;
  return { kind: "split", id: v.id, dir: v.dir, ratio, first, second };
}

export function panesOfNode(node: NodeState): PaneState[] {
  return node.kind === "pane"
    ? [node.pane]
    : [...panesOfNode(node.first), ...panesOfNode(node.second)];
}

function parsePanel(v: unknown): PanelState | null {
  if (!isObj(v) || !Array.isArray(v.tabs)) return null;
  const tabs: TabState[] = [];
  for (const t of v.tabs) {
    if (!isObj(t) || !isNum(t.id) || !isStr(t.title)) continue;
    const root = parseNode(t.root);
    if (!root) continue;
    const panes = panesOfNode(root);
    const focused = panes.some((p) => p.id === t.focusedPaneId)
      ? (t.focusedPaneId as number)
      : panes[0].id;
    tabs.push({
      id: t.id,
      title: t.title,
      cwd: isStr(t.cwd) ? t.cwd : "",
      root,
      focusedPaneId: focused,
    });
  }
  if (tabs.length === 0) return null;
  const activeId = tabs.some((t) => t.id === v.activeId) ? (v.activeId as number) : tabs[0].id;
  return { tabs, activeId };
}

/**
 * Reads a handed-over Terminal state. Panels of projects that are no longer open are left out
 * (their sessions were stopped with the project). Returns null for anything unreadable.
 */
export function parseToolState(json: string, isOpen: (key: string) => boolean): ToolState | null {
  if (!json) return null;
  let raw: unknown;
  try {
    raw = JSON.parse(json);
  } catch {
    return null;
  }
  if (!isObj(raw) || raw.version !== 1 || !isObj(raw.panels)) return null;
  const panels: Record<string, PanelState> = {};
  for (const [key, value] of Object.entries(raw.panels)) {
    if (!isOpen(key)) continue;
    const panel = parsePanel(value);
    if (panel) panels[key] = panel;
  }
  return { version: 1, panels };
}

/** The first free id after every tab, split and pane id in a panel. */
export function nextIdAfter(panel: PanelState): number {
  let max = 0;
  const walk = (n: NodeState) => {
    if (n.kind === "pane") {
      max = Math.max(max, n.pane.id);
      return;
    }
    max = Math.max(max, n.id);
    walk(n.first);
    walk(n.second);
  };
  for (const t of panel.tabs) {
    max = Math.max(max, t.id);
    walk(t.root);
  }
  return max + 1;
}

// ---- What a pane closes when it goes away ----

/**
 * The sessions a terminal pane must close when it is unmounted. During a hand-over nothing is
 * closed: another window takes the session over. Otherwise the running session is stopped, or
 * the output kept for an ended one is dropped.
 */
export function sessionsToClose(p: {
  handingOff: boolean;
  sessionId: string | null;
  lastSessionId: string | null;
}): string[] {
  if (p.handingOff) return [];
  if (p.sessionId) return [p.sessionId];
  return p.lastSessionId ? [p.lastSessionId] : [];
}

// ---- Registry of mounted panels and the hand-over in progress ----

const panels = new Map<string, () => PanelState>();
let handingOff = false;
let pending: ToolState | null = null;

/** A mounted TerminalPanel reports how to snapshot itself. Returns the unregister function. */
export function registerPanel(key: string, snapshot: () => PanelState): () => void {
  panels.set(key, snapshot);
  return () => {
    if (panels.get(key) === snapshot) panels.delete(key);
  };
}

/** The state of every mounted Terminal panel. */
export function snapshotAll(): ToolState {
  const out: ToolState = { version: 1, panels: {} };
  for (const [key, snap] of panels) out.panels[key] = snap();
  return out;
}

/** Runs fn (which unmounts terminal panes) without closing their sessions. */
export function withHandoff(fn: () => void) {
  handingOff = true;
  try {
    fn();
  } finally {
    handingOff = false;
  }
}

export function isHandingOff(): boolean {
  return handingOff;
}

/** Keeps a received state until the panels it describes mount. */
export function setPendingState(state: ToolState | null) {
  pending = state;
}

/** Project keys with a panel waiting to be restored. */
export function pendingKeys(): string[] {
  return pending ? Object.keys(pending.panels) : [];
}

/** The received layout of one project's panel (taken once). */
export function takePendingPanel(key: string): PanelState | null {
  const panel = pending?.panels[key] ?? null;
  if (pending && panel) delete pending.panels[key];
  return panel;
}
