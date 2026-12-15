// "Your branch fell behind" notices after a background fetch (Settings → Git):
// - the current branch's own remote got commits (Notify When the Branch Falls Behind);
// - a watched branch such as main or dev got commits the current branch does not have.
// Each notice is shown once per new count: it comes back only when the count grows again.

import type { BranchInfo } from "../../../bindings/scarp/internal/git/models";

/** "main, dev  develop" → ["main", "dev", "develop"]. */
export function parseWatchedBranches(setting: string): string[] {
  const seen = new Set<string>();
  for (const part of setting.split(/[\s,]+/)) {
    const name = part.trim();
    if (name && !name.startsWith("-")) seen.add(name);
  }
  return [...seen];
}

export interface WatchedRef {
  /** The name as written in the setting. */
  name: string;
  /** The ref to compare with: the remote copy when there is one, else the local branch. */
  ref: string;
}

/**
 * Finds what each watched name means in this repository. "dev" is the remote `dev` of the
 * current branch's remote (else of origin), else the local `dev`; "origin/dev" is taken as is.
 * Names the repository does not have are left out, and so is the current branch itself and
 * its own upstream (that one has its own notice).
 */
export function resolveWatchedRefs(
  names: string[],
  branches: BranchInfo[],
  current: { branch: string; upstream: string },
): WatchedRef[] {
  const remotes = new Set(branches.filter((b) => b.isRemote).map((b) => b.name));
  const locals = new Set(branches.filter((b) => !b.isRemote).map((b) => b.name));
  const upstreamRemote = current.upstream.includes("/") ? current.upstream.split("/")[0] : "";
  const remoteOrder = [...new Set([upstreamRemote, "origin"].filter(Boolean))];
  const out: WatchedRef[] = [];
  const used = new Set<string>();
  for (const name of names) {
    let ref = "";
    if (remotes.has(name)) ref = name;
    else {
      const remote = remoteOrder.find((r) => remotes.has(`${r}/${name}`));
      if (remote) ref = `${remote}/${name}`;
      else if (locals.has(name)) ref = name;
    }
    if (!ref || used.has(ref) || ref === current.branch || ref === current.upstream) continue;
    used.add(ref);
    out.push({ name, ref });
  }
  return out;
}

/**
 * Remembers the last count reported for each key and says whether this one is news: more
 * commits than last time. A count of 0 (caught up) resets it.
 */
export class BehindTracker {
  private last = new Map<string, number>();

  isNews(key: string, behind: number): boolean {
    const prev = this.last.get(key) ?? 0;
    this.last.set(key, behind);
    return behind > 0 && behind > prev;
  }

  /** Forget a project, e.g. when it closes. */
  forget(prefix: string) {
    for (const k of [...this.last.keys()]) if (k.startsWith(prefix)) this.last.delete(k);
  }
}
