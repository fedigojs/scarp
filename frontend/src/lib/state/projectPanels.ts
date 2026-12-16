// Each open project keeps its own tool panels: which tool each dock area (bottom, left, right)
// shows, whether the area is open, which floating tools are up and which tab each tool shows.
// Where a tool is docked, the bottom panel's height and tools in their own windows stay shared:
// they are the window's layout, not the project's.

import { BOTTOM_TOOL_TABS, type BottomTab, type BottomTool } from "./toolWindows";

export type PanelArea = "bottom" | "left" | "right";
export type PanelMode = PanelArea | "float" | "window";

export const PANEL_AREAS: PanelArea[] = ["bottom", "left", "right"];

export interface ProjectPanel {
  /** The tab opened last (the store's bottomTab). */
  focusTab: BottomTab;
  toolTabs: Record<BottomTool, BottomTab>;
  areaTool: Record<PanelArea, BottomTool | null>;
  areaOpen: Record<PanelArea, boolean>;
  /** Open floating tools, bottom-most first. */
  floats: BottomTool[];
}

const TOOLS = Object.keys(BOTTOM_TOOL_TABS) as BottomTool[];

function isTool(v: unknown): v is BottomTool {
  return typeof v === "string" && (TOOLS as string[]).includes(v);
}

function isTabOf(tool: BottomTool, v: unknown): v is BottomTab {
  return typeof v === "string" && (BOTTOM_TOOL_TABS[tool] as string[]).includes(v);
}

function toolOfTab(v: unknown): BottomTool | null {
  return TOOLS.find((t) => isTabOf(t, v)) ?? null;
}

/** A copy of the panel state, safe to keep while the store goes on changing. */
export function copyPanel(p: ProjectPanel): ProjectPanel {
  return {
    focusTab: p.focusTab,
    toolTabs: { ...p.toolTabs },
    areaTool: { ...p.areaTool },
    areaOpen: { ...p.areaOpen },
    floats: [...p.floats],
  };
}

/**
 * The panel state to show for a project: `saved` (its own, possibly from disk and from an older
 * layout) fitted to where tools are docked now. A tool saved in an area it no longer lives in is
 * not pulled back there: that area stays closed. Tools in their own window keep the tab their
 * window shows (`current`), since that window is shared by all projects.
 */
export function fitPanel(
  saved: unknown,
  modes: Record<BottomTool, PanelMode>,
  current: ProjectPanel,
): ProjectPanel {
  const next = copyPanel(current);
  if (!saved || typeof saved !== "object") return next;
  const s = saved as Partial<Record<keyof ProjectPanel, unknown>>;

  const tabs = (s.toolTabs ?? {}) as Record<string, unknown>;
  for (const tool of TOOLS) {
    if (modes[tool] === "window") continue;
    if (isTabOf(tool, tabs[tool])) next.toolTabs[tool] = tabs[tool];
  }

  const areaTool = (s.areaTool ?? {}) as Record<string, unknown>;
  const areaOpen = (s.areaOpen ?? {}) as Record<string, unknown>;
  for (const area of PANEL_AREAS) {
    const tool = areaTool[area];
    if (isTool(tool) && modes[tool] === area) {
      next.areaTool[area] = tool;
      next.areaOpen[area] = areaOpen[area] === true;
    } else {
      // Nothing of this project's fits there now: keep the area's tool, but closed.
      if (next.areaTool[area] && modes[next.areaTool[area]] !== area) next.areaTool[area] = null;
      next.areaOpen[area] = false;
    }
  }

  const floats = Array.isArray(s.floats) ? s.floats : [];
  next.floats = floats.filter(
    (t, i): t is BottomTool => isTool(t) && modes[t] === "float" && floats.indexOf(t) === i,
  );

  const focusTool = toolOfTab(s.focusTab);
  if (focusTool) {
    next.focusTab =
      modes[focusTool] === "window" ? next.toolTabs[focusTool] : (s.focusTab as BottomTab);
  }
  return next;
}

/** Remembers each project's panels in memory; the store persists them through Go. */
export class ProjectPanels {
  private byRoot = new Map<string, ProjectPanel>();

  /** Panels read from disk at startup: root -> JSON. Bad entries are skipped. */
  load(saved: Record<string, string | undefined> | null | undefined) {
    for (const [root, json] of Object.entries(saved ?? {})) {
      if (!root || !json || this.byRoot.has(root)) continue;
      try {
        const v = JSON.parse(json) as unknown;
        if (v && typeof v === "object") this.byRoot.set(root, v as ProjectPanel);
      } catch {
        // a damaged entry: that project starts with the panels it inherits
      }
    }
  }

  remember(root: string, panel: ProjectPanel) {
    this.byRoot.set(root, copyPanel(panel));
  }

  /**
   * The panels for `root`, made to fit the current docks. A project never seen before inherits
   * `current` (the panels of the project shown before it).
   */
  panelFor(
    root: string,
    modes: Record<BottomTool, PanelMode>,
    current: ProjectPanel,
  ): ProjectPanel {
    const saved = this.byRoot.get(root);
    return saved ? fitPanel(saved, modes, current) : copyPanel(current);
  }

  has(root: string): boolean {
    return this.byRoot.has(root);
  }
}
