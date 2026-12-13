import type { Action } from "svelte/action";
import { clampDropSlot } from "../state/tabOrder";

export interface SortableTabsOptions {
  /** Whether the tab with this id is pinned (pinned tabs only move among pinned ones). */
  isPinned: (id: string) => boolean;
  /** Called on drop with the dragged id and its new index among the other tabs. */
  onMove: (id: string, slot: number) => void;
}

const DRAG_THRESHOLD = 4;

/**
 * Lets the user drag the tabs of a tab bar into a new order. Every child with
 * `data-sort-id` is a tab; the node may wrap into several rows. While dragging,
 * a copy of the tab follows the pointer (the tab itself stays in place, faded,
 * with the `sort-dragging` class) and the tab the dragged one would land before
 * (or after, at the end) gets the `drop-before` / `drop-after` class. Nothing
 * else moves until the drop, which goes through `onMove`. Escape cancels.
 * A press on a button inside a tab never starts a drag.
 */
export const sortableTabs: Action<HTMLElement, SortableTabsOptions> = (node, initial) => {
  let opts = initial;
  let press: {
    el: HTMLElement;
    id: string;
    x: number;
    y: number;
    dx: number;
    dy: number;
  } | null = null;
  let dragging = false;
  let slot = -1;
  let ghost: HTMLElement | null = null;
  let scrollTimer: ReturnType<typeof setInterval> | null = null;
  let lastPointer = { x: 0, y: 0 };

  /** The lifted copy of the tab that follows the pointer. */
  function makeGhost(el: HTMLElement): HTMLElement {
    const r = el.getBoundingClientRect();
    const g = el.cloneNode(true) as HTMLElement;
    g.removeAttribute("data-sort-id");
    g.removeAttribute("id");
    g.setAttribute("aria-hidden", "true");
    g.classList.remove("sort-dragging", "drop-before", "drop-after");
    g.classList.add("sort-ghost");
    Object.assign(g.style, {
      position: "fixed",
      left: "0px",
      top: "0px",
      width: `${r.width}px`,
      height: `${r.height}px`,
      margin: "0",
      zIndex: "10000",
      pointerEvents: "none",
      boxSizing: "border-box",
      background: "var(--bg-elevated)",
      border: "1px solid var(--accent-fill)",
      borderRadius: "6px",
      boxShadow: "0 8px 22px rgba(0, 0, 0, 0.35)",
      opacity: "0.95",
      cursor: "grabbing",
      transition: "none",
    });
    document.body.appendChild(g);
    return g;
  }

  function placeGhost(x: number, y: number) {
    if (!ghost || !press) return;
    ghost.style.transform = `translate(${x - press.dx}px, ${y - press.dy}px) rotate(-1.5deg)`;
  }

  /** Scrolls a one-row bar that overflows while the pointer is near its left or right edge. */
  function autoScroll() {
    const box = node.getBoundingClientRect();
    const edge = 36;
    if (node.scrollWidth <= node.clientWidth) return;
    if (lastPointer.x < box.left + edge) node.scrollLeft -= 12;
    else if (lastPointer.x > box.right - edge) node.scrollLeft += 12;
    else return;
    updateSlot(lastPointer.x, lastPointer.y);
  }

  const tabs = () =>
    Array.from(node.querySelectorAll<HTMLElement>("[data-sort-id]")).filter(
      (el) => el.parentElement === node,
    );

  function clearMarks() {
    for (const el of tabs()) el.classList.remove("drop-before", "drop-after", "sort-dragging");
    node.classList.remove("sorting");
  }

  function onPointerDown(e: PointerEvent) {
    if (e.button !== 0) return;
    const target = e.target as HTMLElement;
    if (target.closest("button, input, select, textarea")) return;
    const el = target.closest<HTMLElement>("[data-sort-id]");
    if (!el || el.parentElement !== node) return;
    const r = el.getBoundingClientRect();
    press = {
      el,
      id: el.dataset.sortId!,
      x: e.clientX,
      y: e.clientY,
      dx: e.clientX - r.left,
      dy: e.clientY - r.top,
    };
    window.addEventListener("pointermove", onPointerMove);
    window.addEventListener("pointerup", onPointerUp, { once: true });
    window.addEventListener("keydown", onKeyDown, true);
  }

  /** Index among the other tabs that the pointer points at, reading row by row. */
  function slotAt(x: number, y: number, others: HTMLElement[]): number {
    // Keep the pointer inside the bar vertically, so leaving it a little does not jump to an end.
    const box = node.getBoundingClientRect();
    const py = Math.max(box.top + 1, Math.min(box.bottom - 1, y));
    let n = 0;
    for (const el of others) {
      const r = el.getBoundingClientRect();
      if (r.bottom <= py) n++;
      else if (r.top <= py && r.left + r.width / 2 < x) n++;
    }
    return n;
  }

  function onPointerMove(e: PointerEvent) {
    if (!press) return;
    if (!dragging) {
      if (Math.hypot(e.clientX - press.x, e.clientY - press.y) < DRAG_THRESHOLD) return;
      dragging = true;
      ghost = makeGhost(press.el);
      press.el.classList.add("sort-dragging");
      node.classList.add("sorting");
      document.body.style.cursor = "grabbing";
      scrollTimer = setInterval(autoScroll, 30);
    }
    e.preventDefault();
    lastPointer = { x: e.clientX, y: e.clientY };
    placeGhost(e.clientX, e.clientY);
    updateSlot(e.clientX, e.clientY);
  }

  function updateSlot(x: number, y: number) {
    if (!press) return;
    const all = tabs();
    const others = all.filter((el) => el !== press!.el);
    const ids = others.map((el) => el.dataset.sortId!);
    slot = clampDropSlot(ids, opts.isPinned, opts.isPinned(press.id), slotAt(x, y, others));
    for (const el of others) el.classList.remove("drop-before", "drop-after");
    // No mark when the drop would leave the tab where it is.
    if (slot === all.indexOf(press.el)) return;
    if (slot < others.length) others[slot].classList.add("drop-before");
    else others[others.length - 1]?.classList.add("drop-after");
  }

  function finish(commit: boolean) {
    window.removeEventListener("pointermove", onPointerMove);
    window.removeEventListener("pointerup", onPointerUp);
    window.removeEventListener("keydown", onKeyDown, true);
    if (scrollTimer) clearInterval(scrollTimer);
    scrollTimer = null;
    ghost?.remove();
    ghost = null;
    if (press && dragging) {
      clearMarks();
      document.body.style.cursor = "";
      // The release must not also click the tab. If no click follows, the guard goes away.
      window.addEventListener("click", swallowClick, { capture: true, once: true });
      setTimeout(() => window.removeEventListener("click", swallowClick, { capture: true }), 100);
      const from = tabs().indexOf(press.el);
      if (commit && slot >= 0 && slot !== from) opts.onMove(press.id, slot);
    }
    press = null;
    dragging = false;
    slot = -1;
  }

  function onPointerUp() {
    finish(true);
  }

  function onKeyDown(e: KeyboardEvent) {
    if (e.key !== "Escape" || !dragging) return;
    e.preventDefault();
    e.stopPropagation();
    finish(false);
  }

  function swallowClick(ev: MouseEvent) {
    ev.stopPropagation();
    ev.preventDefault();
  }

  node.addEventListener("pointerdown", onPointerDown);

  return {
    update(next) {
      opts = next;
    },
    destroy() {
      node.removeEventListener("pointerdown", onPointerDown);
      finish(false);
    },
  };
};
