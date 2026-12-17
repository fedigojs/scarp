/**
 * The "Files" project tab: files opened from Finder (or `scarp file`) that belong to no
 * project. It has no folder, so no tree, Git, language server or search; the backend reads and
 * saves only the files the system asked Scarp to open (internal/workspace/loose.go).
 */
export const LOOSE_FILES_ROOT = "__files__";

export function isLooseFilesRoot(root: string | null | undefined): boolean {
  return root === LOOSE_FILES_ROOT;
}

/** The folder part of a Files tab path, shown next to the file name. */
export function looseFileDir(relPath: string): string {
  const i = relPath.lastIndexOf("/");
  return i > 0 ? relPath.slice(0, i) : "";
}
