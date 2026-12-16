/**
 * Which repository the Git tools of a project work on. A monorepo can have its own repository,
 * sub-projects with their own, or both.
 */
export interface RepoChoiceInput {
  projectRoot: string;
  /** Known repositories: rel "" is the one containing the project folder. */
  repos: { root: string; rel: string }[];
  /** The one picked earlier (settings), maybe gone since. */
  chosen?: string;
}

export function chooseGitDir({ projectRoot, repos, chosen }: RepoChoiceInput): string {
  // A pick whose repository is gone (folder deleted, .git removed) must not keep every git
  // call failing: it is ignored.
  if (chosen && repos.some((r) => r.root === chosen)) return chosen;
  if (repos.length === 0 || repos.some((r) => r.rel === "")) return projectRoot;
  return repos[0].root;
}
