// Pointer-driven drag of tool window buttons between stripes. Pointer events
// are used instead of HTML5 drag and drop so the webview's own file-drop
// handling never sees the drag, and so the insertion marker can follow the
// pointer exactly.

import type { StripeId, ToolWindowId } from "./toolWindows";

export interface ToolDropTarget {
  stripe: StripeId;
  /** Insertion position, counting the dragged button where it still sits. */
  index: number;
}

class ToolDragState {
  id = $state<ToolWindowId | null>(null);
  x = $state(0);
  y = $state(0);
  target = $state<ToolDropTarget | null>(null);

  get active(): boolean {
    return this.id !== null;
  }
}

export const toolDrag = new ToolDragState();

const DRAG_THRESHOLD = 4;

/** Finds the stripe and the insertion index under the pointer. */
function targetAt(x: number, y: number): ToolDropTarget | null {
  const rail = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-tool-rail]");
  if (!rail) return null;
  const groups = Array.from(rail.querySelectorAll<HTMLElement>("[data-stripe]"));
  if (groups.length === 0) return null;

  // The free space between the two groups is split at its middle.
  let group = groups[0];
  if (groups.length > 1) {
    const top = groups[0].getBoundingClientRect();
    const bottom = groups[1].getBoundingClientRect();
    group = y < (top.bottom + bottom.top) / 2 ? groups[0] : groups[1];
  }

  const buttons = Array.from(group.querySelectorAll<HTMLElement>("[data-tool-id]"));
  let index = buttons.length;
  for (let i = 0; i < buttons.length; i++) {
    const r = buttons[i].getBoundingClientRect();
    if (y < r.top + r.height / 2) {
      index = i;
      break;
    }
  }
  return { stripe: group.dataset.stripe as StripeId, index };
}

/**
 * Starts tracking a press on a tool button. A press that moves past the
 * threshold becomes a drag; `onDrop` runs when it ends over a stripe. Returns
 * nothing: a plain click is left to the button's own click handler, and the
 * click that follows a drag is swallowed.
 */
export function beginToolPress(
  e: PointerEvent,
  id: ToolWindowId,
  onDrop: (target: ToolDropTarget) => void,
) {
  if (e.button !== 0) return;
  const startX = e.clientX;
  const startY = e.clientY;
  let dragging = false;

  const onMove = (ev: PointerEvent) => {
    if (!dragging) {
      if (Math.hypot(ev.clientX - startX, ev.clientY - startY) < DRAG_THRESHOLD) return;
      dragging = true;
      toolDrag.id = id;
    }
    toolDrag.x = ev.clientX;
    toolDrag.y = ev.clientY;
    toolDrag.target = targetAt(ev.clientX, ev.clientY);
  };

  const finish = (drop: boolean) => {
    window.removeEventListener("pointermove", onMove);
    window.removeEventListener("pointerup", onUp);
    window.removeEventListener("pointercancel", onCancel);
    window.removeEventListener("keydown", onKey, true);
    if (!dragging) return;
    const target = toolDrag.target;
    toolDrag.id = null;
    toolDrag.target = null;
    // The click event fires right after pointerup; a drag must not toggle the tool.
    const swallow = (ce: MouseEvent) => {
      ce.stopPropagation();
      ce.preventDefault();
    };
    window.addEventListener("click", swallow, { capture: true, once: true });
    setTimeout(() => window.removeEventListener("click", swallow, { capture: true }), 0);
    if (drop && target) onDrop(target);
  };

  const onUp = () => finish(true);
  const onCancel = () => finish(false);
  const onKey = (ke: KeyboardEvent) => {
    if (ke.key === "Escape" && dragging) {
      ke.preventDefault();
      ke.stopPropagation();
      finish(false);
    }
  };

  window.addEventListener("pointermove", onMove);
  window.addEventListener("pointerup", onUp);
  window.addEventListener("pointercancel", onCancel);
  window.addEventListener("keydown", onKey, true);
}
