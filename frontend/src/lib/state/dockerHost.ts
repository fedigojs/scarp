// Which Docker host the Docker tool shows when the active project changes.
//
// The tool follows the active project: the SSH server of a Remote SSH project, Local Docker
// otherwise. A host picked on purpose (the Remote SSH "Docker" button, Ports "Show Container",
// the host the tool showed before it moved to its own window) marks the project as synced, so
// the tool keeps that host until the user switches to another project.

/**
 * The host to load, or null to keep the current one.
 * @param activeRoot the active project ("" when none)
 * @param syncedRoot the project the shown host was last chosen for (null: never)
 * @param projectHost the active project's SSH host ("" = local)
 * @param target the host the tool shows now
 * @param loadedHost the host of the loaded containers list (null: nothing loaded)
 */
export function dockerHostToFollow(
  activeRoot: string,
  syncedRoot: string | null,
  projectHost: string,
  target: string,
  loadedHost: string | null,
): string | null {
  if (activeRoot === syncedRoot) return null;
  if (target === projectHost && loadedHost === projectHost) return null;
  return projectHost;
}
