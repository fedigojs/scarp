import { describe, expect, it, vi } from "vitest";

import { glyphAtlasRefresher } from "../src/lib/terminal/atlas";

describe("glyphAtlasRefresher", () => {
  it("redraws glyphs every time a hidden terminal is shown again", () => {
    // Switching to another project (a worktree) and back left the terminal drawing garbled
    // characters from stale WebGL texture pages until something forced a full redraw.
    const redraw = vi.fn();
    const r = glyphAtlasRefresher(redraw);
    r.setShown(true);
    expect(redraw).toHaveBeenCalledTimes(1);
    r.setShown(false);
    r.setShown(true);
    expect(redraw).toHaveBeenCalledTimes(2);
  });

  it("does not redraw while the terminal stays shown (focus moving between panes)", () => {
    const redraw = vi.fn();
    const r = glyphAtlasRefresher(redraw);
    r.setShown(false);
    expect(redraw).not.toHaveBeenCalled();
    r.setShown(true);
    r.setShown(true);
    r.setShown(true);
    expect(redraw).toHaveBeenCalledTimes(1);
  });
});
