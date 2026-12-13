import type {
  PullRequestActivityItem,
  PullRequestActivitySnapshot,
} from "../../../bindings/scarp/internal/git/models";

export type PrActivityEventKind =
  "review_requested" | "new_comment" | "new_review" | "checks_failed";

export interface PrActivityEvent {
  kind: PrActivityEventKind;
  severity: "info" | "success" | "warning" | "error";
  prNumber: number;
  title: string;
  body: string;
}

/**
 * Compares two consecutive PR activity snapshots for the same repository and returns
 * newly observed events (review requests, new comments, new reviews, newly failed checks).
 *
 * When `prev` is null (first poll of a session) or from a different repo, returns an empty
 * array so startup never floods the user with old notifications.
 */
export function diffPullRequestActivity(
  prev: PullRequestActivitySnapshot | null,
  next: PullRequestActivitySnapshot | null,
): PrActivityEvent[] {
  if (!prev || !next || prev.repo !== next.repo) return [];

  const events: PrActivityEvent[] = [];
  const prevReviewNums = new Set((prev.reviewRequested ?? []).map((p) => p.number));

  // 1. Pull requests newly waiting for my review.
  for (const pr of next.reviewRequested ?? []) {
    if (!prevReviewNums.has(pr.number)) {
      events.push({
        kind: "review_requested",
        severity: "info",
        prNumber: pr.number,
        title: `Review requested on PR #${pr.number}`,
        body: `${pr.author ? `@${pr.author}: ` : ""}${pr.title}`,
      });
    }
  }

  // 2. Changes on pull requests authored by me.
  const prevAuthored = new Map<number, PullRequestActivityItem>();
  for (const pr of prev.authored ?? []) prevAuthored.set(pr.number, pr);

  for (const pr of next.authored ?? []) {
    const old = prevAuthored.get(pr.number);
    if (!old) continue;

    // 2a. New review submitted by someone else.
    if (
      pr.latestReviewAt &&
      pr.latestReviewAt !== old.latestReviewAt &&
      pr.latestReviewAuthor &&
      pr.latestReviewAuthor.toLowerCase() !== (next.viewer || "").toLowerCase()
    ) {
      const state = (pr.latestReviewState || "").toUpperCase();
      if (state === "APPROVED") {
        events.push({
          kind: "new_review",
          severity: "success",
          prNumber: pr.number,
          title: `@${pr.latestReviewAuthor} approved PR #${pr.number}`,
          body: pr.title,
        });
      } else if (state === "CHANGES_REQUESTED") {
        events.push({
          kind: "new_review",
          severity: "warning",
          prNumber: pr.number,
          title: `@${pr.latestReviewAuthor} requested changes on PR #${pr.number}`,
          body: pr.title,
        });
      } else {
        events.push({
          kind: "new_review",
          severity: "info",
          prNumber: pr.number,
          title: `@${pr.latestReviewAuthor} reviewed PR #${pr.number}`,
          body: pr.title,
        });
      }
    }

    // 2b. New comments (conversation or inline review threads).
    const addedComments = (pr.commentCount ?? 0) - (old.commentCount ?? 0);
    if (addedComments > 0) {
      events.push({
        kind: "new_comment",
        severity: "info",
        prNumber: pr.number,
        title:
          addedComments === 1
            ? `New comment on PR #${pr.number}`
            : `${addedComments} new comments on PR #${pr.number}`,
        body: pr.title,
      });
    }

    // 2c. Newly failing CI checks.
    const oldFailed = new Set(old.failingChecks ?? []);
    const newlyFailed = (pr.failingChecks ?? []).filter((name) => !oldFailed.has(name));
    if (newlyFailed.length > 0) {
      const preview =
        newlyFailed.length > 3
          ? `${newlyFailed.slice(0, 3).join(", ")} (+${newlyFailed.length - 3} more)`
          : newlyFailed.join(", ");
      events.push({
        kind: "checks_failed",
        severity: "error",
        prNumber: pr.number,
        title: `Checks failed on PR #${pr.number}`,
        body: `${preview} — ${pr.title}`,
      });
    }
  }

  return events;
}
