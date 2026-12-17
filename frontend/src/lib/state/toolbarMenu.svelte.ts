import type { ContextMenuItem } from "../components/ContextMenu.svelte";
import { ide } from "./ide.svelte";
import { buttonLabel, withHidden } from "./toolbarPrefs";

/** One toolbar in the Toolbar Settings dialog. */
export interface ToolbarSection {
  bar: string;
  title: string;
  items: { id: string; label: string }[];
}

/**
 * The context menu and the Toolbar Settings dialog of customizable toolbars. Toolbars
 * live in many components (and in plain actions), so one host draws both
 * (ToolbarCustomizeHost.svelte).
 */
export const toolbarUi = $state<{
  menu: { x: number; y: number; items: ContextMenuItem[] } | null;
  settings: { title: string; sections: ToolbarSection[] } | null;
}>({ menu: null, settings: null });

export function setButtonHidden(bar: string, id: string, hidden: boolean): void {
  void ide.saveSettings({
    toolbarHidden: withHidden(ide.settings.toolbarHidden, bar, id, hidden),
  });
}

export function showAllButtons(bars: string[]): void {
  const next = { ...(ide.settings.toolbarHidden ?? {}) };
  for (const bar of bars) delete next[bar];
  void ide.saveSettings({ toolbarHidden: next });
}

/** The buttons of a `reorderable` toolbar, in display order. Separators are left out. */
export function barSection(node: HTMLElement, bar: string, title: string): ToolbarSection {
  const items = Array.from(node.children)
    .filter(
      (el): el is HTMLElement =>
        el instanceof HTMLElement && !!el.dataset.rid && el.getAttribute("aria-hidden") !== "true",
    )
    .sort((a, b) => Number(a.style.order || 0) - Number(b.style.order || 0))
    .map((el) => ({ id: el.dataset.rid!, label: buttonLabel(el) }));
  return { bar, title, items };
}

export function openToolbarSettings(title: string, sections: ToolbarSection[]): void {
  toolbarUi.menu = null;
  toolbarUi.settings = { title, sections };
}
