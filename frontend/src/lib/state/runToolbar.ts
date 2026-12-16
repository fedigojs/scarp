// What the title bar Run widget shows: whether the selected run configuration is running (the
// Run button turns into Rerun and Stop appears) and which other configurations of the project are
// still running (Stop then offers them).

export interface ToolbarRun {
  key: string;
  configId: string;
  projectRoot: string;
  name: string;
  running: boolean;
}

/**
 * `selected`: the selected configuration's run, when it is running in this project.
 * `running`: every running run of this project, in launch order.
 */
export function runToolbarState<T extends ToolbarRun>(
  sessions: readonly T[],
  projectRoot: string,
  selectedConfigId: string,
): { selected: T | null; running: T[] } {
  const running = sessions.filter((r) => r.running && r.projectRoot === projectRoot);
  const selected = running.find((r) => r.configId === selectedConfigId) ?? null;
  return { selected, running };
}

/** Configuration ids that are running in this project (marked in the configuration list). */
export function runningConfigIds(
  sessions: readonly ToolbarRun[],
  projectRoot: string,
): Set<string> {
  return new Set(
    sessions.filter((r) => r.running && r.projectRoot === projectRoot).map((r) => r.configId),
  );
}
