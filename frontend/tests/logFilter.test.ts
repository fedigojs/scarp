import { describe, expect, it } from "vitest";
import { branchFilterGone } from "../src/lib/git/logFilter";

// Igor's log (1.11.0, 1.12.2): Git Log stayed filtered by a branch that had been deleted, and
// every refresh failed with "ambiguous argument" until the filter was changed by hand.
describe("branchFilterGone", () => {
  const branch = "claude/project-thread-osl20e";
  const noPath = `fatal: ambiguous argument '${branch}': unknown revision or path not in the working tree.\nUse '--' to separate paths from revisions, like this:`;
  const withPath = `fatal: bad revision '${branch}'`;

  it("recognizes a deleted filter branch, with and without a path filter", () => {
    expect(branchFilterGone(noPath, branch)).toBe(true);
    expect(branchFilterGone(withPath, branch)).toBe(true);
  });

  it("ignores other errors and other names", () => {
    expect(branchFilterGone(noPath, "main")).toBe(false);
    expect(branchFilterGone(noPath, "ALL")).toBe(false);
    expect(branchFilterGone("fatal: not a git repository", branch)).toBe(false);
  });
});
