import { describe, expect, it } from "vitest";

import { conflictCounter, overviewMarks, type OverviewHunk } from "../src/lib/editor/mergeOverview";

const hunk = (o: Partial<OverviewHunk> & { id: number }): OverviewHunk => ({
  kind: "conflict",
  cStart: 0,
  cEnd: 0,
  resolved: false,
  ...o,
});

describe("merge overview strip", () => {
  it("places marks where the changes are in the Result now, not where they started", () => {
    // Taking a 50-line side above the second conflict pushes it down in the Result.
    // The strip is drawn from the live ranges, so its mark must move with it.
    const before = overviewMarks(
      [hunk({ id: 1, cStart: 10, cEnd: 12 }), hunk({ id: 2, cStart: 60, cEnd: 70 })],
      100,
    );
    const after = overviewMarks(
      [
        hunk({ id: 1, cStart: 10, cEnd: 60, resolved: true }),
        hunk({ id: 2, cStart: 108, cEnd: 118 }),
      ],
      150,
    );
    expect(before[1].top).toBeCloseTo(0.6);
    expect(after[1].top).toBeCloseTo(108 / 150);
    expect(after[1].height).toBeCloseTo(10 / 150);
    expect(after[1]).toMatchObject({ fromLine: 109, toLine: 118 });
    expect(after[0].resolved).toBe(true);
  });

  it("keeps a mark for a change that removes lines (empty range in the Result)", () => {
    const [m] = overviewMarks([hunk({ id: 1, kind: "leftOnly", cStart: 40, cEnd: 40 })], 80);
    expect(m.top).toBeCloseTo(0.5);
    expect(m.height).toBe(0);
    expect([m.fromLine, m.toLine]).toEqual([41, 41]);
  });

  it("stays inside the strip after the Result was cut shorter by hand", () => {
    const [m] = overviewMarks([hunk({ id: 1, cStart: 95, cEnd: 120 })], 50);
    expect(m.top + m.height).toBeLessThanOrEqual(1);
    expect(m.toLine).toBeLessThanOrEqual(50);
  });

  it("has no marks for unchanged or identical regions", () => {
    const marks = overviewMarks(
      [hunk({ id: 1, kind: "equal" }), hunk({ id: 2, kind: "bothSame" })],
      10,
    );
    expect(marks).toEqual([]);
  });
});

describe("conflict counter", () => {
  const hunks = [
    hunk({ id: 1 }),
    hunk({ id: 2, kind: "leftOnly" }),
    hunk({ id: 3, resolved: true }),
    hunk({ id: 4 }),
  ];

  it("counts all conflicts and says which one is shown", () => {
    expect(conflictCounter(hunks, 4).label).toBe("Conflict 3 of 3");
    expect(conflictCounter(hunks, null).label).toBe("2 conflicts");
    expect(conflictCounter(hunks, 2).label).toBe("2 conflicts");
  });

  it("goes to the next unresolved conflict, skipping resolved ones and wrapping", () => {
    expect(conflictCounter(hunks, 1).nextId).toBe(4);
    expect(conflictCounter(hunks, 4).nextId).toBe(1);
    expect(conflictCounter(hunks, null).nextId).toBe(1);
  });

  it("says so when every conflict is resolved", () => {
    const done = conflictCounter(
      hunks.map((h) => ({ ...h, resolved: true })),
      1,
    );
    expect(done).toMatchObject({ label: "✓ Conflicts resolved", unresolved: 0, nextId: null });
  });
});
