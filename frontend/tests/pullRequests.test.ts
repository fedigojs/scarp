import { describe, expect, it, vi } from "vitest";

vi.mock("../bindings/scarp/internal/git/service", () => ({}));

import {
  BRANCH_PR_RECHECK_MS,
  branchPrCheckDue,
  diffSelection,
  labelColors,
} from "../src/lib/git/pullRequests";

describe("diffSelection", () => {
  it("sends only what the user changed, so others' edits survive", () => {
    // Someone else added "urgent" on GitHub; our picker was opened before that and the user only
    // added "bug" and removed "wip". "urgent" is not in either list and must not be touched.
    expect(diffSelection(["wip", "docs"], ["docs", "bug"])).toEqual({
      add: ["bug"],
      remove: ["wip"],
    });
  });

  it("ignores case changes of the same name", () => {
    expect(diffSelection(["Ann"], ["ann"])).toEqual({ add: [], remove: [] });
  });
});

describe("labelColors", () => {
  it("never puts an untrusted color string into CSS", () => {
    expect(labelColors("red;background:url(x)").bg).toBe("#808080");
    expect(labelColors("ffffff").fg).toBe("#1a1a1a");
  });
});

describe("branchPrCheckDue", () => {
  const last = { root: "/r", branch: "main", at: 1_000 };

  it("does not look up again soon after a lookup, even one that failed", () => {
    // A failed lookup (no Git account chosen) used to leave nothing behind, so every git status
    // refresh asked the backend again and flooded the log with errors.
    expect(branchPrCheckDue(last, "/r", "main", 1_000 + 8_000)).toBe(false);
  });

  it("looks up for another project or branch, when forced, or after the recheck time", () => {
    expect(branchPrCheckDue(null, "/r", "main", 0)).toBe(true);
    expect(branchPrCheckDue(last, "/r-wt", "main", 1_001)).toBe(true);
    expect(branchPrCheckDue(last, "/r", "feature", 1_001)).toBe(true);
    expect(branchPrCheckDue(last, "/r", "main", 1_001, true)).toBe(true);
    expect(branchPrCheckDue(last, "/r", "main", 1_000 + BRANCH_PR_RECHECK_MS)).toBe(true);
  });
});
