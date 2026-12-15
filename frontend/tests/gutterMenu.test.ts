import { describe, expect, it, vi } from "vitest";
import {
  buildGutterMenu,
  isBreakpointClick,
  type GutterMenuActions,
  type GutterMenuInput,
  type GutterMenuItem,
} from "../src/lib/editor/gutterMenu";

const ZERO = "0000000000000000000000000000000000000000";

function input(over: Partial<GutterMenuInput> = {}): GutterMenuInput {
  return {
    line: 12,
    relPath: "fem.backend/src/server.py",
    isRepo: true,
    isRemote: false,
    isDirty: false,
    blameEnabled: false,
    blame: [],
    hunks: [],
    hasBreakpoint: false,
    showLineNumbers: true,
    ...over,
  };
}

function actions(): GutterMenuActions {
  return {
    toggleBlame: vi.fn(),
    showCommit: vi.fn(),
    copyCommitHash: vi.fn(),
    showChanges: vi.fn(),
    toggleBreakpoint: vi.fn(),
    copyText: vi.fn(),
    toggleLineNumbers: vi.fn(),
    openWebLink: vi.fn(),
    copyWebLink: vi.fn(),
  };
}

function item(items: GutterMenuItem[], prefix: string): GutterMenuItem {
  const found = items.find((i) => i.label?.startsWith(prefix));
  if (!found) throw new Error(`no item "${prefix}" in ${items.map((i) => i.label).join(", ")}`);
  return found;
}

describe("gutter menu", () => {
  it("offers web links for the clicked line only when the setting is on", () => {
    const act = actions();
    const off = buildGutterMenu(input({ line: 9 }), act);
    expect(off.some((i) => i.label === "Open Line in Browser")).toBe(false);
    const on = buildGutterMenu(input({ line: 9, webLinks: true }), act);
    item(on, "Open Line in Browser").action!();
    item(on, "Copy Web Link to Line").action!();
    expect(act.openWebLink).toHaveBeenCalledWith(9);
    expect(act.copyWebLink).toHaveBeenCalledWith(9);
    const remote = buildGutterMenu(input({ line: 9, webLinks: true, isRemote: true }), act);
    expect(remote.some((i) => i.label === "Open Line in Browser")).toBe(false);
  });

  it("acts on the clicked line, not on another one", () => {
    const act = actions();
    const items = buildGutterMenu(input({ line: 84 }), act);
    item(items, "Show Commit").action!();
    item(items, "Copy Commit Hash").action!();
    item(items, "Add Breakpoint").action!();
    item(items, "Copy Reference").action!();
    expect(act.showCommit).toHaveBeenCalledWith(84);
    expect(act.copyCommitHash).toHaveBeenCalledWith(84);
    expect(act.toggleBreakpoint).toHaveBeenCalledWith(84);
    expect(act.copyText).toHaveBeenCalledWith("fem.backend/src/server.py:84");
  });

  it("names the clicked line's commit from the annotations", () => {
    const items = buildGutterMenu(
      input({
        line: 2,
        blameEnabled: true,
        blame: [
          { line: 1, hash: "a".repeat(40), shortHash: "aaaaaaa", author: "Ann" },
          { line: 2, hash: "b".repeat(40), shortHash: "bbbbbbb", author: "Igor" },
        ],
      }),
      actions(),
    );
    const show = item(items, "Show Commit");
    expect(show.label).toBe("Show Commit bbbbbbb (Igor)");
    expect(show.disabled).toBe(false);
  });

  it("does not offer a commit for a line that is not committed", () => {
    const items = buildGutterMenu(
      input({
        line: 3,
        blameEnabled: true,
        blame: [{ line: 3, hash: ZERO, shortHash: "0000000", author: "Not Committed Yet" }],
      }),
      actions(),
    );
    expect(item(items, "Line 3 Is Not Committed Yet").disabled).toBe(true);
    expect(item(items, "Copy Commit Hash").disabled).toBe(true);
  });

  it("does not offer a commit while the file has unsaved edits (blame lines would be off)", () => {
    const items = buildGutterMenu(
      input({
        isDirty: true,
        blameEnabled: true,
        blame: [{ line: 12, hash: "c".repeat(40), shortHash: "ccccccc", author: "Ann" }],
      }),
      actions(),
    );
    expect(item(items, "Show Commit").disabled).toBe(true);
    expect(item(items, "Copy Commit Hash").disabled).toBe(true);
  });

  it("offers Show Changes only on a changed line, with that line's hunk", () => {
    const hunks = [
      { startLine: 5, endLine: 7 },
      { startLine: 20, endLine: 20 },
    ];
    const act = actions();
    item(buildGutterMenu(input({ line: 6, hunks }), act), "Show Changes").action!();
    expect(act.showChanges).toHaveBeenCalledWith(hunks[0]);
    const clean = buildGutterMenu(input({ line: 8, hunks }), act);
    expect(clean.some((i) => i.label === "Show Changes")).toBe(false);
  });

  it("has no git or breakpoint items for remote files", () => {
    const labels = buildGutterMenu(input({ isRemote: true }), actions()).map((i) => i.label);
    expect(labels.some((l) => l?.includes("Commit") || l?.includes("Annotat"))).toBe(false);
    expect(labels.some((l) => l?.includes("Breakpoint"))).toBe(false);
  });

  it("Ctrl+click on macOS opens the menu and must not also toggle a breakpoint", () => {
    expect(isBreakpointClick({ button: 0, ctrlKey: false })).toBe(true);
    expect(isBreakpointClick({ button: 0, ctrlKey: true })).toBe(false);
    expect(isBreakpointClick({ button: 2, ctrlKey: false })).toBe(false);
  });
});
