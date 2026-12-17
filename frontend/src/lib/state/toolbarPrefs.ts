/**
 * Hidden toolbar buttons and the place of the title bar Git buttons. Both only apply
 * while Settings → Appearance → Customizable Toolbars is on: with it off every button
 * shows and the Git buttons stay on the left, but the user's choices are kept.
 */

/** Toolbar id the tool window stripes store their hidden buttons under. */
export const TOOL_STRIPE_BAR = "toolStripe";

export type TitleGitPlacement = "left" | "center";

export interface ToolbarPrefs {
  toolbarCustomize?: boolean;
  toolbarHidden?: { [bar: string]: string[] | null | undefined } | null;
  titleGitPlacement?: string;
}

/** The ids hidden on one toolbar; empty while customization is off. */
export function hiddenIds(prefs: ToolbarPrefs, bar: string): string[] {
  if (!prefs.toolbarCustomize) return [];
  return prefs.toolbarHidden?.[bar] ?? [];
}

export function isHidden(prefs: ToolbarPrefs, bar: string, id: string): boolean {
  return hiddenIds(prefs, bar).includes(id);
}

/** A copy of the hidden map with one button hidden or shown. Empty toolbars are dropped. */
export function withHidden(
  map: ToolbarPrefs["toolbarHidden"],
  bar: string,
  id: string,
  hidden: boolean,
): { [bar: string]: string[] } {
  const out: { [bar: string]: string[] } = {};
  for (const [k, v] of Object.entries(map ?? {})) if (v?.length) out[k] = [...v];
  const ids = (out[bar] ?? []).filter((x) => x !== id);
  if (hidden) ids.push(id);
  if (ids.length) out[bar] = ids;
  else delete out[bar];
  return out;
}

export function titleGitPlacement(prefs: ToolbarPrefs): TitleGitPlacement {
  return prefs.toolbarCustomize && prefs.titleGitPlacement === "center" ? "center" : "left";
}

/**
 * A readable name for a toolbar button: its `data-label`, else its tooltip without the
 * shortcut and the explanation after it ("Commit... (⌘K)" → "Commit...").
 */
export function buttonLabel(el: HTMLElement): string {
  return shortLabel(
    el.dataset.label ||
      el.getAttribute("aria-label") ||
      el.getAttribute("title") ||
      el.dataset.rid ||
      "",
  );
}

/** "Docker: Containers & Images (Cmd+8)" → "Docker"; "Navigate Back (⌘[)" → "Navigate Back". */
export function shortLabel(raw: string): string {
  const short = raw.split(/\s+[—–(]|:\s/)[0].trim();
  return short || raw.trim();
}

/** Half the width of the drop area in the middle of the title bar, in CSS px. */
export const TITLE_CENTER_HALF = 110;

/**
 * Where a dragged title bar Git button would land: "center" over the middle of the
 * window, "left" anywhere left of that. null keeps it a reorder within its own group.
 * `width` is the title bar's width and `x` the pointer, both in client px.
 */
export function titleGitDropZone(
  x: number,
  width: number,
  current: TitleGitPlacement,
): TitleGitPlacement | null {
  const mid = width / 2;
  if (current === "left" && Math.abs(x - mid) <= TITLE_CENTER_HALF) return "center";
  if (current === "center" && x < mid - TITLE_CENTER_HALF) return "left";
  return null;
}

/** The left padding of the title bar: room for the macOS traffic lights, which full screen hides. */
export function titlebarLeftInset(isMac: boolean, fullscreen: boolean): number {
  return isMac && !fullscreen ? 76 : 10;
}
