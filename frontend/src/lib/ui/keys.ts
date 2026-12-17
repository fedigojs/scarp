// Shortcut labels are written the macOS way (⇧⌘K). On Linux and Windows the same shortcuts
// run on Ctrl (App.svelte treats metaKey || ctrlKey as the modifier), so the labels must say
// so: "Ctrl+Shift+K". keys() rewrites every glyph run in a label or a whole sentence.

export const isMac =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);

const MODS: Record<string, string> = { "⌃": "Ctrl", "⌘": "Ctrl", "⌥": "Alt", "⇧": "Shift" };
const ORDER = ["Ctrl", "Alt", "Shift"];
const KEY_NAMES: Record<string, string> = { "↵": "Enter", "⌫": "Backspace" };

// A run of modifier glyphs, then the key it modifies if one follows directly.
const COMBO = /([⌃⌘⌥⇧]+)(F\d{1,2}|Enter|Click|[↵⌫↑↓←→]|[^\s⌃⌘⌥⇧/)])?/g;

/** The label as this platform's users read it; unchanged on macOS. */
export function keys(label: string, mac: boolean = isMac): string {
  if (mac) return label;
  return label
    .replace(COMBO, (_, mods: string, key: string | undefined) => {
      const names = ORDER.filter((m) => [...mods].some((g) => MODS[g] === m));
      if (key === undefined) return names.join("+");
      return [...names, KEY_NAMES[key] ?? key].join("+");
    })
    .replace(/[↵⌫]/g, (g) => KEY_NAMES[g]);
}

export interface ShortcutEvent {
  key: string;
  metaKey: boolean;
  ctrlKey: boolean;
  altKey: boolean;
  shiftKey: boolean;
}

// Run Configuration is ⌃R on macOS, where ⌘R is Find & Replace. Elsewhere both would be Ctrl+R
// (the editor's Find & Replace keymap fires as well), so Run takes Shift+F10 there.
export function isRunShortcut(e: ShortcutEvent, mac: boolean = isMac): boolean {
  if (mac) {
    return e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "r";
  }
  return e.key === "F10" && e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey;
}

export function runShortcutLabel(mac: boolean = isMac): string {
  return mac ? "⌃R" : "Shift+F10";
}

// In a terminal Ctrl+C and Ctrl+V belong to the shell (interrupt, literal next), so on Linux and
// Windows copy and paste are Ctrl+Shift+C / Ctrl+Shift+V. macOS uses ⌘C / ⌘V.
export function terminalClipboardKey(
  e: ShortcutEvent,
  mac: boolean = isMac,
): "copy" | "paste" | null {
  if (mac || !e.ctrlKey || !e.shiftKey || e.altKey || e.metaKey) return null;
  const k = e.key.toLowerCase();
  if (k === "c") return "copy";
  if (k === "v") return "paste";
  return null;
}
