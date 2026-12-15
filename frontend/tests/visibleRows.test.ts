import { describe, expect, it } from "vitest";
import { visibleRowHashes } from "../src/lib/git/visibleRows";

const hashes = Array.from({ length: 100 }, (_, i) => `h${i}`);

describe("visibleRowHashes", () => {
  it("takes the rows on screen and a buffer around them", () => {
    // 25px rows, scrolled to row 40, 10 rows tall.
    expect(visibleRowHashes(hashes, 1000, 250, 25, 5)).toEqual(hashes.slice(35, 55));
  });

  it("stops at both ends of the list", () => {
    expect(visibleRowHashes(hashes, 0, 250, 25, 5)).toEqual(hashes.slice(0, 15));
    expect(visibleRowHashes(hashes, 2400, 250, 25, 5)).toEqual(hashes.slice(91, 100));
  });

  it("asks for nothing while the list has no size yet", () => {
    expect(visibleRowHashes(hashes, 0, 0, 25, 5)).toEqual([]);
    expect(visibleRowHashes([], 0, 250, 25, 5)).toEqual([]);
  });
});
