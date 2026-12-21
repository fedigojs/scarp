// Every icon an icon pack can replace. A pack maps these ids to SVG files;
// ids a pack leaves out are drawn from the Line pack.

export const ICON_IDS = [
  // Tool windows
  "project",
  "search",
  "changes",
  "remote",
  "git",
  "terminal",
  "run",
  "debug",
  "docker",
  "database",
  "problems",
  "ports",
  "ci",
  "activity",
  // Actions
  "commit",
  "branch",
  "fetch",
  "pull",
  "push",
  "refresh",
  "collapse-all",
  "expand-all",
  "locate",
  "new-file",
  "new-folder",
  "back",
  "forward",
  "run-configs",
  "notifications",
  "settings",
] as const;

export type IconId = (typeof ICON_IDS)[number];

const KNOWN = new Set<string>(ICON_IDS);

export function isIconId(id: string): id is IconId {
  return KNOWN.has(id);
}

/** The pack every other pack falls back to. */
export const FALLBACK_PACK = "line";
