import { describe, expect, it, vi } from "vitest";

vi.mock("../bindings/scarp/internal/git/service", () => ({}));

import { diffSelection, labelColors } from "../src/lib/git/pullRequests";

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
