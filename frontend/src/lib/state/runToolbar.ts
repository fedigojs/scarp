// What the title bar Run widget shows: whether the picked run configuration is running (the
// Run button turns into Rerun and Stop appears) and which other configurations of the project are
// still running (Stop then offers them).

import { pickValue, type RunPick } from "./runConfigList";

export interface ToolbarRun {
  key: string;
  configId: string;
  projectRoot: string;
  name: string;
  running: boolean;
}

/**
 * `selected`: the picked configuration's run, when it is running. The pick can be another open
 * project's configuration: it is matched by project and id, as ids repeat between projects.
 * `running`: every running run of the active project, in launch order.
 */
export function runToolbarState<T extends ToolbarRun>(
  sessions: readonly T[],
  activeRoot: string,
  pick: RunPick | null,
): { selected: T | null; running: T[] } {
  const selected =
    (pick &&
      sessions.find((r) => r.running && r.projectRoot === pick.root && r.configId === pick.id)) ||
    null;
  const running = sessions.filter((r) => r.running && r.projectRoot === activeRoot);
  return { selected, running };
}

/** Running configurations of every project, as pick values (marked in the list). */
export function runningPickValues(sessions: readonly ToolbarRun[]): Set<string> {
  return new Set(
    sessions
      .filter((r) => r.running)
      .map((r) => pickValue({ root: r.projectRoot, id: r.configId })),
  );
}
