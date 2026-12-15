// Git settings that can differ per project (Settings → Git → This Project). A project without
// its own value follows the value for all projects.

import type {
  AppSettings,
  ProjectGitSettings,
} from "../../../bindings/scarp/internal/workspace/models";

export interface EffectiveGit {
  autoFetchMinutes: number;
  behindNotify: boolean;
  watchedBranches: string;
  commitConvention: string;
  commitRequireIssue: boolean;
  commitIssuePattern: string;
  cleanupBases: string;
  cleanupStaleDays: number;
  cleanupExclude: string;
}

export type ProjectGitKey = keyof EffectiveGit;

/** The setting for all projects that each per-project value overrides. */
export const GLOBAL_GIT_KEYS = {
  autoFetchMinutes: "gitAutoFetchMinutes",
  behindNotify: "gitBehindNotify",
  watchedBranches: "gitWatchedBranches",
  commitConvention: "gitCommitConvention",
  commitRequireIssue: "gitCommitRequireIssue",
  commitIssuePattern: "gitCommitIssuePattern",
  cleanupBases: "gitCleanupBases",
  cleanupStaleDays: "gitCleanupStaleDays",
  cleanupExclude: "gitCleanupExclude",
} as const satisfies Record<ProjectGitKey, keyof AppSettings>;

function own(settings: AppSettings, root: string): ProjectGitSettings {
  return (root && settings.projectGit?.[root]) || {};
}

export function effectiveGit(settings: AppSettings, root: string): EffectiveGit {
  const p = own(settings, root);
  const out = {} as Record<ProjectGitKey, unknown>;
  for (const k of Object.keys(GLOBAL_GIT_KEYS) as ProjectGitKey[]) {
    const v = p[k];
    out[k] = v === undefined || v === null ? settings[GLOBAL_GIT_KEYS[k]] : v;
  }
  return out as unknown as EffectiveGit;
}

export function isOverridden(settings: AppSettings, root: string, key: ProjectGitKey): boolean {
  const v = own(settings, root)[key];
  return v !== undefined && v !== null;
}

/** The projectGit map with one value set for a project, or removed when value is null. */
export function withProjectGit<K extends ProjectGitKey>(
  map: AppSettings["projectGit"],
  root: string,
  key: K,
  value: EffectiveGit[K] | null,
): Record<string, ProjectGitSettings> {
  const next: Record<string, ProjectGitSettings> = {};
  for (const [r, p] of Object.entries(map ?? {})) if (p) next[r] = { ...p };
  const entry: ProjectGitSettings = { ...(next[root] ?? {}) };
  if (value === null) delete entry[key];
  else (entry as Record<string, unknown>)[key] = value;
  if (Object.values(entry).every((v) => v === undefined || v === null)) delete next[root];
  else next[root] = entry;
  return next;
}

/**
 * Whether a project's background fetch is due. The first tick after a project shows up only
 * starts its clock, like the global timer used to wait a full interval before the first fetch.
 */
export function fetchDue(last: number | undefined, minutes: number, now: number): boolean {
  if (minutes <= 0 || last === undefined) return false;
  return now - last >= minutes * 60_000;
}

/**
 * Whether a background fetch brought anything new. `git fetch` prints nothing when no ref
 * moved, and GitService.Fetch then returns its "Fetched all remotes" placeholder. Most
 * background fetches change nothing, and refreshing every open project after each of them
 * spawned dozens of git processes for no visible change. Anything else counts as new.
 */
export function fetchUpdatedRefs(output: string | null | undefined): boolean {
  return (output ?? "").trim() !== "Fetched all remotes";
}
