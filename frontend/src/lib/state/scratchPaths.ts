/** Path rules of the Scratches section (paths as the backend returns them, "/" separated). */

/** The workspace root the backend reads and saves scratch files under. */
export const SCRATCHES_ROOT = "__scratches__";

export function parentOf(path: string): string {
  const i = path.lastIndexOf("/");
  return i > 0 ? path.slice(0, i) : "/";
}

/** Whether path lies under dir (dir itself does not count). */
export function isUnder(dir: string, path: string): boolean {
  if (!dir) return false;
  return path.startsWith(dir.endsWith("/") ? dir : `${dir}/`);
}

/**
 * Whether an open file belongs to the scratches rather than to the project: it lies in the
 * scratch folder and not in the project (whose own tools then apply to it).
 */
export function isScratchFile(scratchRoot: string, projectRoot: string, path: string): boolean {
  return isUnder(scratchRoot, path) && !isUnder(projectRoot, path);
}

/** Where path ends up when `from` (a file or folder) becomes `to`; null when it is not in it. */
export function movedPath(path: string, from: string, to: string): string | null {
  if (path === from) return to;
  return isUnder(from, path) ? to + path.slice(from.length) : null;
}

/** Where a dragged scratch can be dropped: a folder's path, or one of the two parts. */
export type DropTarget = "project" | "shared" | (string & {});

/**
 * Whether dropping `source` on `target` would do anything: not where it already is, and not a
 * folder on itself or inside itself. The backend checks again before it moves.
 */
export function canDrop(
  source: string,
  target: DropTarget,
  root: string,
  projectPath: string,
): boolean {
  if (target === "project" && !projectPath) return true;
  const dir = target === "project" ? projectPath : target === "shared" ? root : target;
  return dir !== source && !isUnder(source, dir) && parentOf(source) !== dir;
}

export interface ScratchType {
  label: string;
  /** With the dot; "" for the "Other" entry, where the user types the whole name. */
  ext: string;
}

export const SCRATCH_TYPES: ScratchType[] = [
  { label: "Plain Text", ext: ".txt" },
  { label: "Markdown", ext: ".md" },
  { label: "Python", ext: ".py" },
  { label: "TypeScript", ext: ".ts" },
  { label: "TSX", ext: ".tsx" },
  { label: "JavaScript", ext: ".js" },
  { label: "JSX", ext: ".jsx" },
  { label: "Svelte", ext: ".svelte" },
  { label: "Go", ext: ".go" },
  { label: "Rust", ext: ".rs" },
  { label: "SQL", ext: ".sql" },
  { label: "JSON", ext: ".json" },
  { label: "YAML", ext: ".yaml" },
  { label: "TOML", ext: ".toml" },
  { label: "HTML", ext: ".html" },
  { label: "CSS", ext: ".css" },
  { label: "XML", ext: ".xml" },
  { label: "Shell", ext: ".sh" },
  { label: "HTTP Request", ext: ".http" },
  { label: "Mermaid", ext: ".mmd" },
  { label: "PlantUML", ext: ".puml" },
  { label: "Diff / Patch", ext: ".diff" },
  { label: "Other (type the extension)", ext: "" },
];

/** The scratch type for a file (by its extension), for New Scratch from Selection. */
export function scratchExtFor(fileName: string): string {
  const i = fileName.lastIndexOf(".");
  const ext = i > 0 ? fileName.slice(i).toLowerCase() : "";
  if (ext === ".yml") return ".yaml";
  return SCRATCH_TYPES.some((t) => t.ext && t.ext === ext) ? ext : ".txt";
}

/**
 * The file name to create: an extension typed in the name wins over the chosen type. Empty
 * when no usable name can be made.
 */
export function scratchFileName(name: string, ext: string): string {
  const clean = name.trim();
  if (/[/\\]/.test(clean) || clean === "." || clean === "..") return "";
  if (/.\.[^.\s]+$/.test(clean) || clean.startsWith(".")) return clean;
  if (!ext) return ""; // "Other" needs an extension in the name
  return (clean || "scratch").replace(/\.+$/, "") + ext;
}
