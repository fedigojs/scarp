/**
 * A project can be a sub-folder of a git repository (a monorepo package opened on its own).
 * Editor tabs and the file tree use paths relative to the project; git (status, diffs, commits)
 * uses paths relative to the repository's top folder. Convert at the boundary, never mix them:
 * mixing showed the gutter, blame and history of the same-named file at the repository root
 * (and reverted hunks there).
 */

/** "backend/" when projectRoot is <gitRoot>/backend, "" when they are the same or unrelated. */
export function gitPrefix(projectRoot: string, gitRoot: string | null | undefined): string {
  const p = projectRoot.replace(/\/+$/, "");
  const g = (gitRoot ?? "").replace(/\/+$/, "");
  if (!g || p === g || !p.startsWith(`${g}/`)) return "";
  return `${p.slice(g.length + 1)}/`;
}

/** A project-relative path as git sees it (relative to the repository top folder). */
export function toGitPath(projectRoot: string, gitRoot: string | null | undefined, rel: string) {
  return gitPrefix(projectRoot, gitRoot) + rel.replace(/^\/+/, "");
}

/** The absolute path of a git (repository-relative) path. */
export function absFromGitPath(
  projectRoot: string,
  gitRoot: string | null | undefined,
  gitRel: string,
): string {
  const base = (gitPrefix(projectRoot, gitRoot) ? gitRoot! : projectRoot).replace(/\/+$/, "");
  return `${base}/${gitRel.replace(/^\/+/, "")}`;
}
