// Run configurations of every open project, for the title bar list: each configuration stays
// bound to its own project (its .scarp/run.json, folder, environment and trust), and the
// selection is remembered per project tab.

/** A configuration picked in the title bar: which project's file it is in, and its id. */
export interface RunPick {
  root: string;
  id: string;
}

interface ConfigLike {
  id: string;
  name: string;
}

interface ProjectLike {
  root: string;
  name: string;
}

export interface RunConfigGroup<C extends ConfigLike = ConfigLike> {
  root: string;
  name: string;
  configs: C[];
}

/** Separator of a pick's root and id in one <select> value (a NUL is in no path or id). */
const SEP = "\u0000";

export function pickValue(p: RunPick): string {
  return p.root + SEP + p.id;
}

export function parsePickValue(v: string): RunPick | null {
  const i = v.indexOf(SEP);
  if (i <= 0) return null;
  return { root: v.slice(0, i), id: v.slice(i + 1) };
}

/** The active project's configurations first, then the other open projects' in tab order. */
export function runConfigGroups<C extends ConfigLike>(
  projects: readonly ProjectLike[],
  byRoot: Readonly<Record<string, readonly C[]>>,
  activeRoot: string,
): RunConfigGroup<C>[] {
  const ordered = [
    ...projects.filter((p) => p.root === activeRoot),
    ...projects.filter((p) => p.root !== activeRoot),
  ];
  const groups: RunConfigGroup<C>[] = [];
  for (const p of ordered) {
    const configs = byRoot[p.root] ?? [];
    if (configs.length > 0 || p.root === activeRoot) {
      groups.push({ root: p.root, name: p.name, configs: [...configs] });
    }
  }
  return groups;
}

/**
 * What the title bar shows as selected in the active project: its remembered pick while that
 * configuration still exists in an open project, else the project's own first configuration.
 */
export function resolvePick(
  remembered: RunPick | undefined,
  byRoot: Readonly<Record<string, readonly ConfigLike[]>>,
  openRoots: readonly string[],
  activeRoot: string,
): RunPick | null {
  if (
    remembered &&
    openRoots.includes(remembered.root) &&
    (byRoot[remembered.root] ?? []).some((c) => c.id === remembered.id)
  ) {
    return remembered;
  }
  const first = (byRoot[activeRoot] ?? [])[0];
  return first ? { root: activeRoot, id: first.id } : null;
}
