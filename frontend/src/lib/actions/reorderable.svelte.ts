import type { Action } from "svelte/action";
import { ide } from "../state/ide.svelte";
import { reorderMoveAction } from "./reorderGesture";

export interface ReorderableOptions {
  /** Toolbar id the order is stored under in settings (`toolbarOrders`). */
  bar: string;
  /** Direction the buttons run in. Default "y" (a vertical rail). */
  axis?: "x" | "y";
}

/**
 * Lets the user rearrange a toolbar's buttons by dragging them, and remembers
 * the order in settings. Every child with `data-rid` takes part (separators
 * too); the order is applied with CSS `order`, so the markup keeps its default
 * order and new buttons simply show up next to their default neighbour.
 * The node must be a flex container.
 */
export const reorderable: Action<HTMLElement, ReorderableOptions> = (node, initial) => {
  let opts = initial;

  const items = () =>
    Array.from(node.children).filter(
      (el): el is HTMLElement => el instanceof HTMLElement && !!el.dataset.rid,
    );

  /** The ids in display order: saved ones first, unsaved ones after their DOM predecessor. */
  function orderedIds(): string[] {
    const domIds = items().map((el) => el.dataset.rid!);
    const saved = ide.settings.toolbarOrders?.[opts.bar] ?? [];
    const out = saved.filter((id) => domIds.includes(id));
    domIds.forEach((id, i) => {
      if (out.includes(id)) return;
      const at = i > 0 ? out.indexOf(domIds[i - 1]) : -1;
      out.splice(at + 1, 0, id);
    });
    return out;
  }

  function apply(ids = orderedIds()) {
    for (const el of items()) el.style.order = String(ids.indexOf(el.dataset.rid!));
  }

  // Re-apply when buttons appear or disappear, and when settings load or change.
  const observer = new MutationObserver(() => apply());
  observer.observe(node, { childList: true });
  $effect(() => {
    void ide.settings.toolbarOrders?.[opts.bar];
    apply();
  });

  let press: { el: HTMLElement; id: string; x: number; y: number; pointerId: number } | null = null;
  let dragging = false;
  let liveIds: string[] = [];

  function onPointerDown(e: PointerEvent) {
    if (e.button !== 0) return;
    if ((e.target as HTMLElement).closest("select, input, textarea")) return;
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-rid]");
    if (!el || el.parentElement !== node) return;
    press = { el, id: el.dataset.rid!, x: e.clientX, y: e.clientY, pointerId: e.pointerId };
    window.addEventListener("pointermove", onPointerMove);
    // Capture phase, so a handler that stops the event further down can't hide the release.
    window.addEventListener("pointerup", onPointerUp, { capture: true });
    window.addEventListener("pointercancel", onPointerUp, { capture: true });
  }

  function onPointerMove(e: PointerEvent) {
    if (!press) return;
    const action = reorderMoveAction(press, e);
    if (action === "cancel") {
      onPointerUp();
      return;
    }
    if (!dragging) {
      if (action === "wait") return;
      dragging = true;
      liveIds = orderedIds();
      press.el.classList.add("reorder-dragging");
      node.classList.add("reorder-active");
    }
    const vertical = (opts.axis ?? "y") === "y";
    const pos = vertical ? e.clientY : e.clientX;
    // Slot = number of other buttons whose middle lies before the pointer.
    const others = liveIds.filter((id) => id !== press!.id);
    let slot = 0;
    for (const id of others) {
      const el = items().find((x) => x.dataset.rid === id);
      if (!el) continue;
      const r = el.getBoundingClientRect();
      const mid = vertical ? r.top + r.height / 2 : r.left + r.width / 2;
      if (pos > mid) slot++;
    }
    others.splice(slot, 0, press.id);
    if (others.join() !== liveIds.join()) {
      liveIds = others;
      apply(liveIds);
    }
  }

  function onPointerUp() {
    window.removeEventListener("pointermove", onPointerMove);
    window.removeEventListener("pointerup", onPointerUp, { capture: true });
    window.removeEventListener("pointercancel", onPointerUp, { capture: true });
    if (press && dragging) {
      press.el.classList.remove("reorder-dragging");
      node.classList.remove("reorder-active");
      // The release must not also press the button. If no click follows (released
      // off the button), the guard goes away on its own.
      window.addEventListener("click", swallowClick, { capture: true, once: true });
      setTimeout(() => window.removeEventListener("click", swallowClick, { capture: true }), 100);
      const ids = liveIds;
      if (ids.join() !== orderedIds().join()) {
        void ide.saveSettings({
          toolbarOrders: { ...(ide.settings.toolbarOrders ?? {}), [opts.bar]: ids },
        });
      }
    }
    press = null;
    dragging = false;
  }

  function swallowClick(ev: MouseEvent) {
    ev.stopPropagation();
    ev.preventDefault();
  }

  node.addEventListener("pointerdown", onPointerDown);

  return {
    update(next) {
      opts = next;
      apply();
    },
    destroy() {
      observer.disconnect();
      node.removeEventListener("pointerdown", onPointerDown);
      window.removeEventListener("pointermove", onPointerMove);
      window.removeEventListener("pointerup", onPointerUp, { capture: true });
      window.removeEventListener("pointercancel", onPointerUp, { capture: true });
    },
  };
};
