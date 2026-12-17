/**
 * Whether git log failed because the branch the log is filtered by no longer exists (deleted
 * here, in another worktree or by another tool). git says "ambiguous argument 'x'" without a
 * path filter and "bad revision 'x'" with one; the same text comes back from a remote host.
 */
export function branchFilterGone(errText: string, filter: string): boolean {
  if (!filter || filter === "ALL") return false;
  const m = /(?:ambiguous argument|bad revision) '([^']+)'/.exec(errText);
  return m?.[1] === filter;
}
