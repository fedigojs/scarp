import type { Action } from "svelte/action";
import type { ContextMenuItem } from "../components/ContextMenu.svelte";
import { ide } from "../state/ide.svelte";
import {
  barSection,
  openToolbarSettings,
  setButtonHidden,
  toolbarUi,
} from "../state/toolbarMenu.svelte";
import { buttonLabel, hiddenIds } from "../state/toolbarPrefs";
import { reorderMoveAction } from "./reorderGesture";

export interface ReorderableOptions {
  /** Toolbar id the order is stored under in settings (`toolbarOrders`). */
  bar: string;
  /** Direction the buttons run in. Default "y" (a vertical rail). */
  axis?: "x" | "y";
  /** Name of the toolbar in its Toolbar Settings dialog. */
  title?: string;
  /** More context menu entries, shown above "Toolbar Settings…". */
  menuExtra?: () => ContextMenuItem[];
  /**
   * Places outside the toolbar a dragged button can be dropped on, to move the whole
   * toolbar there. `at` names the place under the pointer (null: none); `hover` tells
   * the owner what to highlight while a button is dragged; `drop` moves the toolbar.
   */
  dropZone?: {
    at: (x: number, y: number) => string | null;
    hover: (zone: string | null, dragging: boolean) => void;
    drop: (zone: string) => void;
  };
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

  const isSeparator = (el: HTMLElement) => el.getAttribute("aria-hidden") === "true";
  const isHiddenEl = (el: HTMLElement) => el.classList.contains("tb-hidden");

  function apply(ids = orderedIds()) {
    const hidden = hiddenIds(ide.settings, opts.bar);
    const els = items();
    for (const el of els) {
      el.style.order = String(ids.indexOf(el.dataset.rid!));
      el.classList.toggle("tb-hidden", hidden.includes(el.dataset.rid!));
    }
    // A separator left at either end or next to another one by hidden buttons goes too.
    const shown = els
      .filter((el) => !isHiddenEl(el))
      .sort((a, b) => Number(a.style.order) - Number(b.style.order));
    let afterSep = true;
    let trailing: HTMLElement | null = null;
    for (const el of shown) {
      if (!isSeparator(el)) {
        afterSep = false;
        trailing = null;
      } else if (afterSep) {
        el.classList.add("tb-hidden");
      } else {
        afterSep = true;
        trailing = el;
      }
    }
    trailing?.classList.add("tb-hidden");
  }

  // Re-apply when buttons appear or disappear, and when settings load or change.
  const observer = new MutationObserver(() => apply());
  observer.observe(node, { childList: true });
  $effect(() => {
    void ide.settings.toolbarOrders?.[opts.bar];
    void ide.settings.toolbarHidden?.[opts.bar];
    void ide.settings.toolbarCustomize;
    apply();
  });

  /** Right click, while Customizable Toolbars is on: hide a button or open Toolbar Settings. */
  function onContextMenu(e: MouseEvent) {
    if (!ide.settings.toolbarCustomize || e.defaultPrevented) return;
    const hit = (e.target as HTMLElement).closest<HTMLElement>("[data-rid]");
    const button = hit && hit.parentElement === node && !isSeparator(hit) ? hit : null;
    e.preventDefault();
    e.stopPropagation();
    const entries: ContextMenuItem[] = [];
    if (button) {
      entries.push({
        label: `Hide "${buttonLabel(button)}"`,
        action: () => setButtonHidden(opts.bar, button.dataset.rid!, true),
      });
    }
    entries.push(...(opts.menuExtra?.() ?? []));
    if (entries.length) entries.push({ divider: true });
    const title = opts.title ?? "Toolbar";
    entries.push({
      label: "Toolbar Settings…",
      action: () => openToolbarSettings(title, [barSection(node, opts.bar, title)]),
    });
    toolbarUi.menu = { x: e.clientX, y: e.clientY, items: entries };
  }

  let press: { el: HTMLElement; id: string; x: number; y: number; pointerId: number } | null = null;
  let dragging = false;
  let liveIds: string[] = [];
  let zone: string | null = null;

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
      opts.dropZone?.hover(null, true);
    }
    const vertical = (opts.axis ?? "y") === "y";
    const pos = vertical ? e.clientY : e.clientX;
    if (opts.dropZone) {
      // Only away from the toolbar itself, so reordering near its ends stays a reorder.
      const r = node.getBoundingClientRect();
      const away = vertical
        ? e.clientY < r.top - 8 || e.clientY > r.bottom + 8
        : e.clientX < r.left - 8 || e.clientX > r.right + 8;
      const next = away ? opts.dropZone.at(e.clientX, e.clientY) : null;
      if (next !== zone) {
        zone = next;
        opts.dropZone.hover(zone, true);
      }
      if (zone) return;
    }
    // Slot = after the last shown button whose middle lies before the pointer. Hidden
    // buttons have no box, so they keep their place in the order.
    const others = liveIds.filter((id) => id !== press!.id);
    let slot = 0;
    others.forEach((id, i) => {
      const el = items().find((x) => x.dataset.rid === id);
      if (!el || isHiddenEl(el)) return;
      const r = el.getBoundingClientRect();
      const mid = vertical ? r.top + r.height / 2 : r.left + r.width / 2;
      if (pos > mid) slot = i + 1;
    });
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
      const dropped = zone;
      zone = null;
      opts.dropZone?.hover(null, false);
      if (dropped) {
        apply();
        opts.dropZone?.drop(dropped);
      } else if (ids.join() !== orderedIds().join()) {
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
  node.addEventListener("contextmenu", onContextMenu);

  return {
    update(next) {
      opts = next;
      apply();
    },
    destroy() {
      observer.disconnect();
      node.removeEventListener("pointerdown", onPointerDown);
      node.removeEventListener("contextmenu", onContextMenu);
      window.removeEventListener("pointermove", onPointerMove);
      window.removeEventListener("pointerup", onPointerUp, { capture: true });
      window.removeEventListener("pointercancel", onPointerUp, { capture: true });
    },
  };
};
