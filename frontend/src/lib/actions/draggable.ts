import type { Action } from "svelte/action";

export interface DraggableOptions {
  /** Selector of the drag handle inside the node; the first match is used. */
  handle?: string;
  /** Turns dragging off (for example while a window is maximized) and recenters. */
  disabled?: boolean;
  /** Double-click on the handle moves the dialog back to its original place. Default true. */
  resetOnDoubleClick?: boolean;
}

const DEFAULT_HANDLE = ".modal-hdr, .header, .hdr, .win-hdr, [data-drag-handle]";
const NO_DRAG = "button, input, textarea, select, a, label, [contenteditable], [data-no-drag]";
// Part of the dialog that must stay on screen, so its title bar can always be grabbed again.
const KEEP_VISIBLE = 48;
const DRAG_THRESHOLD = 3;

/**
 * Lets a dialog be moved by its title bar, like a native window. The dialog keeps its
 * layout position (usually centered by its backdrop) and is shifted with `translate`,
 * kept inside the viewport.
 */
export const draggable: Action<HTMLElement, DraggableOptions | undefined> = (node, initial) => {
  let opts: DraggableOptions = initial ?? {};
  let x = 0;
  let y = 0;
  let handle: HTMLElement | null = null;

  const apply = () => {
    node.style.translate = x || y ? `${x}px ${y}px` : "";
  };

  const clamp = (nx: number, ny: number): [number, number] => {
    // Layout rect without our own offset.
    const r = node.getBoundingClientRect();
    const left = r.left - x;
    const top = r.top - y;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const minX = Math.min(0, KEEP_VISIBLE - (left + r.width));
    const maxX = Math.max(0, vw - KEEP_VISIBLE - left);
    const minY = -top; // the title bar never goes above the window
    const maxY = Math.max(0, vh - KEEP_VISIBLE - top);
    return [Math.min(maxX, Math.max(minX, nx)), Math.min(maxY, Math.max(minY, ny))];
  };

  const reset = () => {
    x = 0;
    y = 0;
    apply();
  };

  const swallowClick = (e: MouseEvent) => {
    // A drag that ends over the backdrop would otherwise "click" it and close the dialog.
    e.stopPropagation();
    e.preventDefault();
  };

  const onPointerDown = (e: PointerEvent) => {
    if (opts.disabled || e.button !== 0) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest(NO_DRAG)) return;
    const startX = e.clientX;
    const startY = e.clientY;
    const baseX = x;
    const baseY = y;
    let moved = false;
    handle?.setPointerCapture(e.pointerId);

    const onMove = (ev: PointerEvent) => {
      const dx = ev.clientX - startX;
      const dy = ev.clientY - startY;
      if (!moved && Math.abs(dx) < DRAG_THRESHOLD && Math.abs(dy) < DRAG_THRESHOLD) return;
      if (!moved) {
        moved = true;
        document.body.style.userSelect = "none";
      }
      [x, y] = clamp(baseX + dx, baseY + dy);
      apply();
    };
    const onUp = (ev: PointerEvent) => {
      handle?.removeEventListener("pointermove", onMove);
      handle?.removeEventListener("pointerup", onUp);
      handle?.removeEventListener("pointercancel", onUp);
      if (handle?.hasPointerCapture(ev.pointerId)) handle.releasePointerCapture(ev.pointerId);
      document.body.style.userSelect = "";
      if (moved) {
        window.addEventListener("click", swallowClick, { capture: true, once: true });
        // If no click follows (pointerup outside any element), drop the guard.
        setTimeout(() => window.removeEventListener("click", swallowClick, { capture: true }), 0);
      }
    };
    handle?.addEventListener("pointermove", onMove);
    handle?.addEventListener("pointerup", onUp);
    handle?.addEventListener("pointercancel", onUp);
  };

  const onDblClick = (e: MouseEvent) => {
    if (opts.disabled || opts.resetOnDoubleClick === false) return;
    if ((e.target as HTMLElement | null)?.closest(NO_DRAG)) return;
    reset();
  };

  const onResize = () => {
    if (x || y) {
      [x, y] = clamp(x, y);
      apply();
    }
  };

  const attach = () => {
    handle?.removeEventListener("pointerdown", onPointerDown);
    handle?.removeEventListener("dblclick", onDblClick);
    handle = node.querySelector<HTMLElement>(opts.handle ?? DEFAULT_HANDLE) ?? null;
    if (!handle) return;
    handle.addEventListener("pointerdown", onPointerDown);
    handle.addEventListener("dblclick", onDblClick);
    handle.style.touchAction = "none";
  };

  attach();
  window.addEventListener("resize", onResize);

  return {
    update(next) {
      opts = next ?? {};
      if (opts.disabled) reset();
      attach();
    },
    destroy() {
      handle?.removeEventListener("pointerdown", onPointerDown);
      handle?.removeEventListener("dblclick", onDblClick);
      window.removeEventListener("resize", onResize);
    },
  };
};
