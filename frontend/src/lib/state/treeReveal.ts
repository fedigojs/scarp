/**
 * The folders to expand, outermost first, so that `filePath` shows in a Project tree rooted at
 * `root`. The root itself is left out: it is always expanded. Null when the file is not inside
 * the root (a file opened from elsewhere), which the tree cannot show.
 */
export function foldersToReveal(root: string, filePath: string): string[] | null {
  const base = root.replace(/\/+$/, "");
  if (!base || !filePath.startsWith(base + "/")) return null;
  const parts = filePath
    .slice(base.length + 1)
    .split("/")
    .filter(Boolean);
  if (parts.length === 0) return null;
  const dirs: string[] = [];
  let dir = base;
  for (const part of parts.slice(0, -1)) {
    dir = `${dir}/${part}`;
    dirs.push(dir);
  }
  return dirs;
}
