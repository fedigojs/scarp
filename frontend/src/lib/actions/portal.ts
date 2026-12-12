import type { Action } from "svelte/action";

/**
 * Moves the node into `target` (and again whenever the target changes),
 * without re-creating what it contains. Undefined leaves it where it is.
 */
export const portal: Action<HTMLElement, HTMLElement | undefined | null> = (node, target) => {
  const move = (t: HTMLElement | undefined | null) => {
    if (t && node.parentElement !== t) t.appendChild(node);
  };
  move(target);
  return {
    update: move,
    destroy() {
      node.remove();
    },
  };
};
