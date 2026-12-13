import { describe, expect, it } from "vitest";
import { diffPullRequestActivity } from "../src/lib/git/prNotifications";
import type { PullRequestActivitySnapshot } from "../bindings/scarp/internal/git/models";

function snap(partial: Partial<PullRequestActivitySnapshot>): PullRequestActivitySnapshot {
  return {
    viewer: "alice",
    repo: "acme/app",
    reviewRequested: [],
    authored: [],
    checkedAt: "2026-01-01T10:00:00Z",
    ...partial,
  };
}

describe("diffPullRequestActivity", () => {
  it("returns no events on initial baseline or repo switch", () => {
    const s = snap({
      reviewRequested: [
        {
          number: 1,
          title: "Old PR",
          author: "bob",
          url: "",
          draft: false,
          updatedAt: "",
          commentCount: 0,
          latestReviewState: "",
          latestReviewAuthor: "",
          latestReviewAt: "",
          checkState: "",
          failingChecks: [],
        },
      ],
    });
    expect(diffPullRequestActivity(null, s)).toEqual([]);
    expect(diffPullRequestActivity(snap({ repo: "other/repo" }), s)).toEqual([]);
  });

  it("emits review_requested, new_review, new_comment and checks_failed deltas without duplicates", () => {
    const prev = snap({
      reviewRequested: [],
      authored: [
        {
          number: 10,
          title: "Add merge UX",
          author: "alice",
          url: "",
          draft: false,
          updatedAt: "2026-01-01T10:00:00Z",
          commentCount: 2,
          latestReviewState: "",
          latestReviewAuthor: "",
          latestReviewAt: "",
          checkState: "PENDING",
          failingChecks: ["lint"],
        },
      ],
    });

    const next = snap({
      reviewRequested: [
        {
          number: 11,
          title: "Fix auth",
          author: "bob",
          url: "",
          draft: false,
          updatedAt: "2026-01-01T10:03:00Z",
          commentCount: 0,
          latestReviewState: "",
          latestReviewAuthor: "",
          latestReviewAt: "",
          checkState: "",
          failingChecks: [],
        },
      ],
      authored: [
        {
          number: 10,
          title: "Add merge UX",
          author: "alice",
          url: "",
          draft: false,
          updatedAt: "2026-01-01T10:03:00Z",
          commentCount: 5,
          latestReviewState: "CHANGES_REQUESTED",
          latestReviewAuthor: "carol",
          latestReviewAt: "2026-01-01T10:02:00Z",
          checkState: "FAILURE",
          failingChecks: ["lint", "go-test"],
        },
      ],
    });

    const events = diffPullRequestActivity(prev, next);
    expect(events.map((e) => e.kind)).toEqual([
      "review_requested",
      "new_review",
      "new_comment",
      "checks_failed",
    ]);
    expect(events[0].title).toContain("#11");
    expect(events[1].severity).toBe("warning");
    expect(events[1].title).toContain("@carol requested changes");
    expect(events[2].title).toContain("3 new comments");
    // Only newly failed check ("go-test") is reported, not already-failing "lint".
    expect(events[3].body).toContain("go-test");
    expect(events[3].body).not.toContain("lint");
  });

  it("ignores viewer's own reviews and unchanged snapshots", () => {
    const prev = snap({
      authored: [
        {
          number: 10,
          title: "Self PR",
          author: "alice",
          url: "",
          draft: false,
          updatedAt: "",
          commentCount: 1,
          latestReviewState: "",
          latestReviewAuthor: "",
          latestReviewAt: "",
          checkState: "SUCCESS",
          failingChecks: [],
        },
      ],
    });
    const next = snap({
      authored: [
        {
          ...prev.authored[0],
          latestReviewState: "COMMENTED",
          latestReviewAuthor: "alice",
          latestReviewAt: "2026-01-01T10:05:00Z",
        },
      ],
    });
    expect(diffPullRequestActivity(prev, next)).toEqual([]);
  });
});
