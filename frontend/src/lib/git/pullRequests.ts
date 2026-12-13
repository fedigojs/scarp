import { marked } from "marked";
import * as GitService from "../../../bindings/scarp/internal/git/service";
import type { PullRequestMeta } from "../../../bindings/scarp/internal/git/models";
import { sanitizeHtml } from "../security/sanitize";

/** Markdown of a PR description or comment, sanitized for {@html}. */
export function prMarkdown(src: string): string {
  if (!src.trim()) return "";
  return sanitizeHtml(marked.parse(src, { async: false, gfm: true, breaks: true }) as string);
}

export function errText(err: unknown): string {
  return String((err as { message?: string })?.message ?? err).replace(/^Error:\s*/, "");
}

/**
 * What changed between two selections (labels, assignees, reviewers). Only these names are sent
 * to GitHub, so a label someone else added meanwhile is never removed by our save. GitHub logins
 * and label names compare case-insensitively.
 */
export function diffSelection(
  before: string[],
  after: string[],
): { add: string[]; remove: string[] } {
  const lower = (xs: string[]) => new Set(xs.map((x) => x.toLowerCase()));
  const b = lower(before);
  const a = lower(after);
  return {
    add: after.filter((x) => !b.has(x.toLowerCase())),
    remove: before.filter((x) => !a.has(x.toLowerCase())),
  };
}

const metaCache = new Map<string, { at: number; meta: Promise<PullRequestMeta | null> }>();

/** Assignable users, labels and milestones of the repository (cached for 5 minutes). */
export function loadPullRequestMeta(root: string, force = false): Promise<PullRequestMeta | null> {
  const hit = metaCache.get(root);
  if (!force && hit && Date.now() - hit.at < 5 * 60_000) return hit.meta;
  const meta = GitService.GetPullRequestMeta(root).catch((err) => {
    metaCache.delete(root);
    throw err;
  });
  metaCache.set(root, { at: Date.now(), meta });
  return meta;
}

/** CSS color for a GitHub label color ("d73a4a" -> "#d73a4a"), with a readable text color. */
export function labelColors(hex: string): { bg: string; fg: string } {
  const h = /^[0-9a-f]{6}$/i.test(hex) ? hex : "808080";
  const r = parseInt(h.slice(0, 2), 16);
  const g = parseInt(h.slice(2, 4), 16);
  const b = parseInt(h.slice(4, 6), 16);
  const light = (r * 299 + g * 587 + b * 114) / 1000 > 150;
  return { bg: `#${h}`, fg: light ? "#1a1a1a" : "#ffffff" };
}

/** How long the current branch's PR badge is trusted before it is looked up again. */
export const BRANCH_PR_RECHECK_MS = 2 * 60_000;

/**
 * Whether the PR badge of `root` + `branch` must be looked up now. `last` is the previous lookup,
 * whatever its outcome: a lookup that failed (offline, no Git account chosen) counts too, so a
 * failing project is not asked again on every git status refresh.
 */
export function branchPrCheckDue(
  last: { root: string; branch: string; at: number } | null,
  root: string,
  branch: string,
  now: number,
  force = false,
): boolean {
  if (force || !last || last.root !== root || last.branch !== branch) return true;
  return now - last.at >= BRANCH_PR_RECHECK_MS;
}
