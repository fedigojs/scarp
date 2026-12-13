/** The part of a scroll container that scroll sync reads and writes. */
export interface ScrollPane {
  scrollTop: number;
  readonly scrollHeight: number;
  readonly clientHeight: number;
}

/** Where `target` should be scrolled to follow `source`. */
export function followScrollTop(source: ScrollPane, target: ScrollPane): number {
  const maxSrc = Math.max(1, source.scrollHeight - source.clientHeight);
  const maxT = Math.max(0, target.scrollHeight - target.clientHeight);
  // Similar lengths: keep the same offset. Different lengths: keep the same ratio.
  const direct = Math.min(maxT, source.scrollTop);
  const prop = maxT * (source.scrollTop / maxSrc);
  return Math.abs(maxSrc - maxT) < 120 ? direct : prop;
}

/**
 * Keeps several panes scrolled together.
 *
 * Every scrollTop we set fires a scroll event on that pane a frame later. That
 * event must not be treated as the user scrolling the pane, or it moves the pane
 * that started the scroll, which moves the others again, and the panes drift and
 * jitter on their own. So each pane remembers the position we put it at, and a
 * scroll event that lands there is our own echo and is dropped.
 */
export function createScrollSync(enabled: () => boolean) {
  const expected = new Map<ScrollPane, number>();

  /** Scrolls a pane without making it lead the others. */
  function setScrollTop(pane: ScrollPane, top: number) {
    const before = pane.scrollTop;
    pane.scrollTop = top;
    const after = pane.scrollTop; // the browser clamps and rounds
    // No movement means no scroll event, so nothing to wait for.
    if (Math.abs(after - before) >= 0.5) expected.set(pane, after);
  }

  /**
   * Call from the pane's scroll listener. Returns true when the panes were moved
   * to follow `source`.
   */
  function onScroll(source: ScrollPane, others: ReadonlyArray<ScrollPane | null>): boolean {
    const echo = expected.get(source);
    if (echo !== undefined) {
      expected.delete(source);
      if (Math.abs(source.scrollTop - echo) <= 1) return false;
    }
    if (!enabled()) return false;
    for (const t of others) {
      if (t && t !== source) setScrollTop(t, followScrollTop(source, t));
    }
    return true;
  }

  return { setScrollTop, onScroll };
}
