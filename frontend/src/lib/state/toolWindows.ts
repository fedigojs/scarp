// PyCharm-style tool window stripes: every tool window button sits on one of
// four stripes (left top / left bottom / right top / right bottom) and can be
// dragged between them. Panel tools (Project, Search, Commit, Remote) open in
// the side pane of the stripe's side; bottom tools (Terminal, Docker, Git Log,
// Activity) always open in the bottom panel.

export type ToolWindowId =
  | "project"
  | "search"
  | "commit"
  | "remote"
  | "terminal"
  | "docker"
  | "gitLog"
  | "activity";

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
  docker: "Docker Services (Local & Remote SSH)",
  gitLog: "Git Log & Graph (Cmd+9)",
  activity: "Activity Log",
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
  leftBottom: ["terminal", "docker", "gitLog", "activity"],
  rightTop: [],
  rightBottom: [],
};

const ALL_TOOLS = new Set<ToolWindowId>(STRIPES.flatMap((s) => DEFAULT_TOOL_LAYOUT[s]));

export function stripeSide(stripe: StripeId): Side {
  return stripe.startsWith("left") ? "left" : "right";
}

export function toolForSidePane(tool: SidePaneTool): ToolWindowId {
  const id = (Object.keys(SIDE_PANE_TOOL) as ToolWindowId[]).find((k) => SIDE_PANE_TOOL[k] === tool);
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
export function normalizeToolLayout(raw: { [K in StripeId]?: unknown } | null | undefined): ToolLayout {
  const seen = new Set<ToolWindowId>();
  const out: ToolLayout = { leftTop: [], leftBottom: [], rightTop: [], rightBottom: [] };
  for (const stripe of STRIPES) {
    const list = raw?.[stripe];
    if (!Array.isArray(list)) continue;
    for (const v of list) {
      const id = v as ToolWindowId;
      if (ALL_TOOLS.has(id) && !seen.has(id)) {
        seen.add(id);
        out[stripe].push(id);
      }
    }
  }
  for (const stripe of STRIPES) {
    for (const id of DEFAULT_TOOL_LAYOUT[stripe]) {
      if (!seen.has(id)) out[stripe].push(id);
    }
  }
  return out;
}

/** Returns a new layout with `id` moved to `index` of `stripe`. */
export function moveTool(layout: ToolLayout, id: ToolWindowId, stripe: StripeId, index: number): ToolLayout {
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
