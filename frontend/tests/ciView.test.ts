import { describe, expect, it } from "vitest";
import { ciAgo, ciDuration, ciKind, stripAnsi, woodpeckerLink } from "../src/lib/ci/ciView";

describe("ciKind", () => {
  it("draws waiting for approval apart from running and queued", () => {
    expect(ciKind("blocked")).toBe("wait");
    expect(ciKind("running")).toBe("run");
    expect(ciKind("pending")).toBe("queued");
  });
  it("treats every failed end as a failure", () => {
    for (const s of ["failure", "error", "killed"]) expect(ciKind(s)).toBe("fail");
  });
  it("draws ends nobody has to act on as neutral", () => {
    for (const s of ["canceled", "declined", "skipped", "created", "whatever"])
      expect(ciKind(s)).toBe("off");
  });
});

describe("ciDuration", () => {
  it("counts a running step up to now", () => {
    expect(ciDuration(1000, 0, 1045)).toBe("45s");
  });
  it("formats minutes and hours", () => {
    expect(ciDuration(1000, 1185, 0)).toBe("3m 05s");
    expect(ciDuration(1000, 1000 + 3720, 0)).toBe("1h 02m");
  });
  it("shows nothing before the start", () => {
    expect(ciDuration(0, 0, 5000)).toBe("");
  });
});

describe("ciAgo", () => {
  it("rounds down to the unit", () => {
    expect(ciAgo(1000, 1030)).toBe("just now");
    expect(ciAgo(1000, 1000 + 5 * 60 + 59)).toBe("5 min ago");
    expect(ciAgo(1000, 1000 + 2 * 86400)).toBe("2 d ago");
  });
});

describe("woodpeckerLink", () => {
  it("reads the repository and pipeline from a status link", () => {
    expect(woodpeckerLink("https://CI.ksu.ks.ua/repos/2/pipeline/1157/1")).toEqual({
      origin: "https://ci.ksu.ks.ua",
      repoId: 2,
      number: 1157,
    });
    expect(woodpeckerLink("https://ci.example.org/repos/7/pipeline/40")?.number).toBe(40);
  });
  it("ignores links that are not Woodpecker pipelines", () => {
    expect(woodpeckerLink("https://github.com/o/r/actions/runs/5")).toBeNull();
    expect(woodpeckerLink("")).toBeNull();
  });
});

describe("stripAnsi", () => {
  it("removes colours and links, keeps the text", () => {
    expect(stripAnsi("\x1b[31merror\x1b[0m in \x1b]8;;file:///a\x07a.ts\x1b]8;;\x07")).toBe(
      "error in a.ts",
    );
  });
});
