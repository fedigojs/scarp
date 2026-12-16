/**
 * A project can be a sub-folder of a git repository (a monorepo package opened on its own), or
 * the other way round: a monorepo whose sub-projects have their own repositories, one of which
 * the Git tools work on.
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

/** "api/" when gitRoot is <projectRoot>/api (a sub-project's own repository), else "". */
export function repoSubdir(projectRoot: string, gitRoot: string | null | undefined): string {
  return gitPrefix(gitRoot ?? "", projectRoot);
}

/**
 * A project-relative path as git sees it (relative to the repository top folder). A file
 * outside a sub-project's repository gets a "../" path that git refuses ("outside repository"),
 * never a path that could name a file of that repository.
 */
export function toGitPath(projectRoot: string, gitRoot: string | null | undefined, rel: string) {
  const r = rel.replace(/^\/+/, "");
  const sub = repoSubdir(projectRoot, gitRoot);
  if (sub) return r.startsWith(sub) ? r.slice(sub.length) : `../${r}`;
  return gitPrefix(projectRoot, gitRoot) + r;
}

/** The project-relative path of a git path, or null when it is outside the project. */
export function projectPathOfGit(
  projectRoot: string,
  gitRoot: string | null | undefined,
  gitRel: string,
): string | null {
  const g = gitRel.replace(/^\/+/, "");
  const sub = repoSubdir(projectRoot, gitRoot);
  if (sub) return sub + g;
  const prefix = gitPrefix(projectRoot, gitRoot);
  return g.startsWith(prefix) ? g.slice(prefix.length) : null;
}

/** The absolute path of a git (repository-relative) path. */
export function absFromGitPath(
  projectRoot: string,
  gitRoot: string | null | undefined,
  gitRel: string,
): string {
  const nested = gitPrefix(projectRoot, gitRoot) || repoSubdir(projectRoot, gitRoot);
  const base = (nested ? gitRoot! : projectRoot).replace(/\/+$/, "");
  return `${base}/${gitRel.replace(/^\/+/, "")}`;
}
