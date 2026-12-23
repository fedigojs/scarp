import type { Action } from "svelte/action";

/** Distance kept from the window edges, and between the anchor and the popover. */
const MARGIN = 6;
const GAP = 4;

export interface Placement {
  left: number;
  top: number;
  /** The room on the chosen side; taller content scrolls inside the popover. */
  maxHeight: number;
}

/**
 * Places a popover next to its anchor so that all of it stays inside the window: left edges
 * aligned, moved sideways when it does not fit, below the anchor unless there is more room above.
 */
export function placeAnchored(
  anchor: { left: number; top: number; bottom: number },
  size: { width: number; height: number },
  viewport: { width: number; height: number },
  heightLimit = Infinity,
): Placement {
  const left = Math.max(MARGIN, Math.min(anchor.left, viewport.width - size.width - MARGIN));
  const below = Math.max(0, viewport.height - anchor.bottom - GAP - MARGIN);
  const above = Math.max(0, anchor.top - GAP - MARGIN);
  const wanted = Math.min(size.height, heightLimit);
  if (wanted <= below || below >= above) {
    return { left, top: anchor.bottom + GAP, maxHeight: Math.min(below, heightLimit) };
  }
  const maxHeight = Math.min(above, heightLimit);
  return { left, top: anchor.top - GAP - Math.min(wanted, maxHeight), maxHeight };
}

export interface AnchoredOptions {
  anchor: HTMLElement | undefined;
  /** Largest share of the window height the popover may take (0..1). */
  maxHeightShare?: number;
}

/**
 * Keeps a popover next to its anchor and inside the window, also when its content or the window
 * changes size. Fixed positioning keeps panels with `overflow: hidden` from cutting it off.
 */
export const anchored: Action<HTMLElement, AnchoredOptions> = (node, options) => {
  let opts = options;
  node.style.position = "fixed";
  // Measured from the left edge, so the room right of the anchor does not squeeze the width.
  node.style.left = "0";
  node.style.overflowY = "auto";

  const place = () => {
    if (!opts.anchor) return;
    const p = placeAnchored(
      opts.anchor.getBoundingClientRect(),
      {
        width: node.offsetWidth,
        // The whole content, also while the popover is limited and scrolls.
        height: node.scrollHeight + node.offsetHeight - node.clientHeight,
      },
      { width: window.innerWidth, height: window.innerHeight },
      window.innerHeight * (opts.maxHeightShare ?? 1),
    );
    node.style.left = `${p.left}px`;
    node.style.top = `${p.top}px`;
    node.style.maxHeight = `${p.maxHeight}px`;
  };

  place();
  const observer = new ResizeObserver(place);
  observer.observe(node);
  window.addEventListener("resize", place);
  return {
    update(next) {
      opts = next;
      place();
    },
    destroy() {
      observer.disconnect();
      window.removeEventListener("resize", place);
    },
  };
};
