/**
 * The WebGL terminal renderer draws glyphs from a texture atlas that xterm shares between all
 * terminals with the same font settings. A terminal that was hidden (another project's tab,
 * another terminal tab) can come back with stale texture pages and show garbled characters, as
 * can a terminal whose window moved to a display with a different pixel ratio. Rebuilding the
 * atlas and redrawing when a terminal is shown again fixes that and costs one frame.
 */
export function glyphAtlasRefresher(redraw: () => void): { setShown(shown: boolean): void } {
  let wasShown = false;
  return {
    setShown(shown: boolean) {
      // Only on hidden -> shown: the "active" effect also re-runs when focus moves between panes.
      if (shown && !wasShown) redraw();
      wasShown = shown;
    },
  };
}
