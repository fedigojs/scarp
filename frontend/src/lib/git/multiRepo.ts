/**
 * A project whose parts each have their own repository (backend/, frontend/...): which of them
 * have work to push, and pushing several of them in one go.
 */
import type { RepoSummary } from "../../../bindings/scarp/internal/git/models";

export interface RepoRef {
  root: string;
  name: string;
}

/** Whether a push from the repository list can send this repository's branch. */
export function canPushFromList(s: RepoSummary | undefined): s is RepoSummary {
  return !!s && !s.error && !s.detached && s.hasRemote && s.outgoing > 0;
}

/** The repositories with commits to push, in the order they are listed. */
export function outgoingRepos(
  repos: readonly RepoRef[],
  sums: Readonly<Record<string, RepoSummary>>,
): RepoRef[] {
  return repos.filter((r) => canPushFromList(sums[r.root]));
}

/** Repositories other than the active one that have commits to push (the switcher's dot). */
export function otherOutgoing(
  activeRoot: string,
  repos: readonly RepoRef[],
  sums: Readonly<Record<string, RepoSummary>>,
): RepoRef[] {
  return outgoingRepos(repos, sums).filter((r) => r.root !== activeRoot);
}

/**
 * Which Push dialog to open. The usual one when there is one repository, or when only the
 * active one has something to push. The repository list as soon as commits wait anywhere
 * else: the active repository alone would say "Nothing to push" while another has commits.
 */
export function pushDialogKind(
  activeRoot: string,
  repos: readonly RepoRef[],
  sums: Readonly<Record<string, RepoSummary>>,
): "single" | "multi" {
  if (repos.length < 2) return "single";
  const out = outgoingRepos(repos, sums);
  if (out.length === 0) return "single";
  if (out.length === 1 && out[0].root === activeRoot) return "single";
  return "multi";
}

/** One line for a repository in the switcher: "dev ↗2 ↙1 · 3 changes". */
export function repoSummaryText(s: RepoSummary | undefined): string {
  if (!s) return "";
  if (s.error) return "unavailable";
  const parts = [s.branch || "HEAD"];
  if (s.outgoing > 0) parts.push(`↗${s.outgoing}`);
  if (s.behind > 0) parts.push(`↙${s.behind}`);
  let text = parts.join(" ");
  if (s.state && s.state !== "normal") text += ` · ${s.state}`;
  if (s.conflicts > 0) text += ` · ${s.conflicts} conflicted`;
  else if (s.changes > 0) text += ` · ${s.changes} ${s.changes === 1 ? "change" : "changes"}`;
  return text;
}

export interface PushOutcome<T> {
  item: T;
  ok: boolean;
  message: string;
}

/**
 * Pushes the items one after another. A failed push does not stop the rest: each repository
 * is independent, and the outcome of every one is reported.
 */
export async function pushEach<T>(
  items: readonly T[],
  push: (item: T) => Promise<string>,
): Promise<PushOutcome<T>[]> {
  const res: PushOutcome<T>[] = [];
  for (const item of items) {
    try {
      res.push({ item, ok: true, message: await push(item) });
    } catch (err) {
      res.push({ item, ok: false, message: err instanceof Error ? err.message : String(err) });
    }
  }
  return res;
}
