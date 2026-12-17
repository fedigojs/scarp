import { describe, expect, it } from "vitest";
import {
  isRunShortcut,
  keys,
  runShortcutLabel,
  terminalClipboardKey,
  type ShortcutEvent,
} from "../src/lib/ui/keys";

function ev(key: string, mods: Partial<ShortcutEvent> = {}): ShortcutEvent {
  return { key, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...mods };
}

describe("keys", () => {
  it("leaves labels alone on macOS", () => {
    expect(keys("Push Commits... (⇧⌘K)", true)).toBe("Push Commits... (⇧⌘K)");
  });

  it("spells combos the Linux/Windows way, Ctrl before Alt before Shift", () => {
    expect(keys("⌘P", false)).toBe("Ctrl+P");
    expect(keys("⇧⌘K", false)).toBe("Ctrl+Shift+K");
    expect(keys("⌘⇧W", false)).toBe("Ctrl+Shift+W");
    expect(keys("⌥⌘L", false)).toBe("Ctrl+Alt+L");
    expect(keys("⌘F12", false)).toBe("Ctrl+F12");
    expect(keys("⇧F12", false)).toBe("Shift+F12");
  });

  it("names Enter and Backspace", () => {
    expect(keys("Apply (⌘↵)", false)).toBe("Apply (Ctrl+Enter)");
    expect(keys("Run all statements (⇧⌘↵)", false)).toBe("Run all statements (Ctrl+Shift+Enter)");
    expect(keys("Delete selected rows (⌘⌫)", false)).toBe("Delete selected rows (Ctrl+Backspace)");
    expect(keys("(⌘Enter to commit)", false)).toBe("(Ctrl+Enter to commit)");
  });

  it("rewrites every combo in a sentence and keeps the rest", () => {
    expect(keys("⌘+ / ⌘- / ⌘0", false)).toBe("Ctrl++ / Ctrl+- / Ctrl+0");
    expect(keys("⌘Click / ⌘B", false)).toBe("Ctrl+Click / Ctrl+B");
    expect(keys("⌘↑ ⌘↓", false)).toBe("Ctrl+↑ Ctrl+↓");
    expect(keys("Split Editor Right (⌘\\)", false)).toBe("Split Editor Right (Ctrl+\\)");
    expect(keys("Double ⇧", false)).toBe("Double Shift");
  });
});

describe("isRunShortcut", () => {
  it("is ⌃R on macOS", () => {
    expect(isRunShortcut(ev("r", { ctrlKey: true }), true)).toBe(true);
    expect(isRunShortcut(ev("r", { metaKey: true }), true)).toBe(false);
  });

  it("is not Ctrl+R elsewhere, where Ctrl+R is the editor's Find & Replace", () => {
    expect(isRunShortcut(ev("r", { ctrlKey: true }), false)).toBe(false);
    expect(isRunShortcut(ev("F10", { shiftKey: true }), false)).toBe(true);
    expect(isRunShortcut(ev("F10", { shiftKey: true, ctrlKey: true }), false)).toBe(false);
    expect(runShortcutLabel(false)).toBe("Shift+F10");
    expect(runShortcutLabel(true)).toBe("⌃R");
  });
});

describe("terminalClipboardKey", () => {
  it("copies and pastes with Ctrl+Shift+C/V on Linux and Windows", () => {
    expect(terminalClipboardKey(ev("C", { ctrlKey: true, shiftKey: true }), false)).toBe("copy");
    expect(terminalClipboardKey(ev("V", { ctrlKey: true, shiftKey: true }), false)).toBe("paste");
  });

  it("leaves Ctrl+C / Ctrl+V to the shell and macOS to ⌘C / ⌘V", () => {
    expect(terminalClipboardKey(ev("c", { ctrlKey: true }), false)).toBeNull();
    expect(terminalClipboardKey(ev("v", { ctrlKey: true }), false)).toBeNull();
    expect(terminalClipboardKey(ev("C", { ctrlKey: true, shiftKey: true }), true)).toBeNull();
  });
});
