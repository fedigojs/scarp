// Tool window stripes: every tool window button sits on one of
// four stripes (left top / left bottom / right top / right bottom) and can be
// dragged between them. Panel tools (Project, Search, Commit, Remote) open in
// the side pane of the stripe's side; bottom tools (Terminal, Run, Debug, Git,
// Docker, Database, Problems, Ports, CI, Activity) open in the bottom panel, which then
// shows only that tool's own tabs.

export type ToolWindowId =
  | "project"
  | "search"
  | "commit"
  | "remote"
  | "terminal"
  | "run"
  | "debug"
  | "gitLog"
  | "docker"
  | "database"
  | "problems"
  | "ports"
  | "ci"
  | "activity";

/** A tab of the bottom panel. Each one belongs to exactly one bottom tool. */
export type BottomTab =
  | "run"
  | "git"
  | "console"
  | "problems"
  | "tests"
  | "debug"
  | "profiler"
  | "history"
  | "terminal"
  | "docker"
  | "todo"
  | "prs"
  | "database"
  | "activity"
  | "logs"
  | "ports"
  | "ci";

/** Tools that open in the bottom panel. */
export type BottomTool =
  | "terminal"
  | "run"
  | "debug"
  | "gitLog"
  | "docker"
  | "database"
  | "problems"
  | "ports"
  | "ci"
  | "activity";

/** The tabs of each bottom tool, in the order they are shown. */
export const BOTTOM_TOOL_TABS: Record<BottomTool, BottomTab[]> = {
  terminal: ["terminal"],
  run: ["run", "tests", "profiler"],
  debug: ["debug"],
  gitLog: ["git", "console", "history", "prs"],
  docker: ["docker"],
  database: ["database"],
  problems: ["problems", "todo"],
  ports: ["ports"],
  ci: ["ci"],
  activity: ["activity", "logs"],
};

export const BOTTOM_TAB_LABELS: Record<BottomTab, string> = {
  run: "Output",
  git: "Log",
  console: "Console",
  history: "File History",
  prs: "Pull Requests",
  tests: "Tests",
  debug: "Debug",
  profiler: "Profiler",
  docker: "Docker",
  database: "Database",
  problems: "Problems",
  todo: "TODO",
  terminal: "Terminal",
  activity: "Activity",
  logs: "Logs",
  ports: "Ports",
  ci: "CI",
};

/** Short names shown in the bottom panel header. */
export const BOTTOM_TOOL_NAMES: Record<BottomTool, string> = {
  terminal: "Terminal",
  run: "Run",
  debug: "Debug",
  gitLog: "Git",
  docker: "Docker",
  database: "Database",
  problems: "Problems",
  ports: "Ports",
  ci: "CI",
  activity: "Activity",
};

export function isBottomTool(id: ToolWindowId): id is BottomTool {
  return id in BOTTOM_TOOL_TABS;
}

/** The bottom tool a tab belongs to. */
export function toolOfBottomTab(tab: BottomTab): BottomTool {
  const tools = Object.keys(BOTTOM_TOOL_TABS) as BottomTool[];
  return tools.find((t) => BOTTOM_TOOL_TABS[t].includes(tab)) ?? "terminal";
}

export type StripeId = "leftTop" | "leftBottom" | "rightTop" | "rightBottom";
export type Side = "left" | "right";

export type ToolLayout = Record<StripeId, ToolWindowId[]>;

/** Content shown in a side pane; matches SidebarTool in ide.svelte.ts. */
export type SidePaneTool = "files" | "search" | "git" | "remote";

export const STRIPES: StripeId[] = ["leftTop", "leftBottom", "rightTop", "rightBottom"];

export const STRIPE_LABELS: Record<StripeId, string> = {
  leftTop: "Left Top",
  leftBottom: "Left Bottom",
  rightTop: "Right Top",
  rightBottom: "Right Bottom",
};

export const TOOL_TITLES: Record<ToolWindowId, string> = {
  project: "Project Files (Cmd+1)",
  search: "Search in Project (Cmd+Shift+F)",
  commit: "Commit / Git Changes (Cmd+K)",
  remote: "Remote SSH (~/.ssh/config & Remote Files)",
  terminal: "Terminal (Cmd+`)",
  run: "Run: Output of Run Configurations, Tests, Profiler (Cmd+4)",
  debug: "Debug (Cmd+5)",
  gitLog: "Git: Log, Console, File History, Pull Requests (Cmd+9)",
  docker: "Docker: Containers & Images, Local or Remote SSH (Cmd+8)",
  database: "Database: PostgreSQL, MySQL, SQLite (Cmd+7)",
  problems: "Problems & TODO (Cmd+6)",
  ports: "Ports: Listening TCP Ports and the Processes Behind Them",
  ci: "CI: Woodpecker Pipelines, Steps and Logs of This Project",
  activity: "Activity Log and Logs (from Notifications, View → Activity Log or View → Logs)",
};

/** The side-pane content of a panel tool; bottom tools are absent. */
export const SIDE_PANE_TOOL: Partial<Record<ToolWindowId, SidePaneTool>> = {
  project: "files",
  search: "search",
  commit: "git",
  remote: "remote",
};

export const DEFAULT_TOOL_LAYOUT: ToolLayout = {
  leftTop: ["project", "search", "commit", "remote"],
  // Activity is not on a stripe: it opens from the Notifications drawer and View menu.
  leftBottom: [
    "terminal",
    "run",
    "debug",
    "gitLog",
    "docker",
    "database",
    "problems",
    "ports",
    "ci",
  ],
  rightTop: [],
  rightBottom: [],
};

/** Ids that older versions stored, and the tool that replaced each. */
const LEGACY_TOOL_IDS: Record<string, ToolWindowId> = { services: "docker" };

const ALL_TOOLS = new Set<ToolWindowId>(STRIPES.flatMap((s) => DEFAULT_TOOL_LAYOUT[s]));

export function stripeSide(stripe: StripeId): Side {
  return stripe.startsWith("left") ? "left" : "right";
}

export function toolForSidePane(tool: SidePaneTool): ToolWindowId {
  const id = (Object.keys(SIDE_PANE_TOOL) as ToolWindowId[]).find(
    (k) => SIDE_PANE_TOOL[k] === tool,
  );
  return id ?? "project";
}

export function stripeOf(layout: ToolLayout, id: ToolWindowId): StripeId {
  return STRIPES.find((s) => layout[s].includes(id)) ?? "leftTop";
}

/**
 * Cleans a stored layout: unknown and repeated ids are dropped, and a tool the
 * stored layout does not mention (a new one, or an old settings file) goes to
 * its default stripe.
 */
export function normalizeToolLayout(
  raw: { [K in StripeId]?: unknown } | null | undefined,
): ToolLayout {
  const seen = new Set<ToolWindowId>();
  const out: ToolLayout = { leftTop: [], leftBottom: [], rightTop: [], rightBottom: [] };
  for (const stripe of STRIPES) {
    const list = raw?.[stripe];
    if (!Array.isArray(list)) continue;
    for (const v of list) {
      const id = (LEGACY_TOOL_IDS[v as string] ?? v) as ToolWindowId;
      if (ALL_TOOLS.has(id) && !seen.has(id)) {
        seen.add(id);
        out[stripe].push(id);
      }
    }
  }
  for (const stripe of STRIPES) {
    const defaults = DEFAULT_TOOL_LAYOUT[stripe];
    defaults.forEach((id, i) => {
      if (seen.has(id)) return;
      // Place a new tool right after its default neighbour when that one is here.
      const prev = i > 0 ? defaults[i - 1] : null;
      const at = prev ? out[stripe].indexOf(prev) : -1;
      if (at === -1) out[stripe].push(id);
      else out[stripe].splice(at + 1, 0, id);
      seen.add(id);
    });
  }
  return out;
}

/** Returns a new layout with `id` moved to `index` of `stripe`. */
export function moveTool(
  layout: ToolLayout,
  id: ToolWindowId,
  stripe: StripeId,
  index: number,
): ToolLayout {
  const next: ToolLayout = { leftTop: [], leftBottom: [], rightTop: [], rightBottom: [] };
  for (const s of STRIPES) {
    const list = layout[s];
    if (s === stripe) {
      // The index counts positions with the dragged tool still in place.
      const from = list.indexOf(id);
      if (from !== -1 && from < index) index -= 1;
    }
    next[s] = list.filter((t) => t !== id);
  }
  const target = next[stripe];
  target.splice(Math.max(0, Math.min(index, target.length)), 0, id);
  return next;
}

export function sameLayout(a: ToolLayout, b: ToolLayout): boolean {
  return STRIPES.every((s) => a[s].length === b[s].length && a[s].every((t, i) => b[s][i] === t));
}

/** Tools that can open in their own native window (see internal/toolwindow Supported). */
export const WINDOW_TOOLS: readonly BottomTool[] = [
  "terminal",
  "gitLog",
  "problems",
  "ports",
  "ci",
  "activity",
  "docker",
  "run",
];

export function opensInWindow(tool: BottomTool): boolean {
  return WINDOW_TOOLS.includes(tool);
}

/**
 * Where a tool goes when its own window closes: the place asked for ("bottom", "left",
 * "right"), otherwise where it was docked before it got its own window.
 */
export function dockAfterToolWindow(
  requested: string,
  lastDock: "bottom" | "left" | "right",
): "bottom" | "left" | "right" {
  return requested === "bottom" || requested === "left" || requested === "right"
    ? requested
    : lastDock;
}

/** Dock modes a tool window sends to move its tool into the other kind of window. */
export const MOVE_TO_SHARED = "move:shared";
export const MOVE_TO_OWN = "move:own";

/** The window a tool moves to when its window closed with mode (null = it docks back here). */
export function windowMoveTarget(mode: string): "shared" | "own" | null {
  if (mode === MOVE_TO_SHARED) return "shared";
  if (mode === MOVE_TO_OWN) return "own";
  return null;
}

/** The key of the shared Tools Window (internal/toolwindow SharedWindow). */
export const SHARED_WINDOW = "tools";

/**
 * The tabs of the shared Tools Window after `tool` leaves it: the active tab stays, or moves to
 * the neighbour of the tool that left.
 */
export function withoutTool(
  tools: readonly BottomTool[],
  active: BottomTool | null,
  tool: BottomTool,
): { tools: BottomTool[]; active: BottomTool | null } {
  const at = tools.indexOf(tool);
  const rest = tools.filter((t) => t !== tool);
  if (active !== tool)
    return { tools: rest, active: active && rest.includes(active) ? active : (rest[0] ?? null) };
  return { tools: rest, active: rest[Math.min(Math.max(at, 0), rest.length - 1)] ?? null };
}
