import { describe, expect, it } from "vitest";
import { editingKeySequence, type EditingKeyEvent } from "../src/lib/terminal/macKeys";

function key(k: string, mods: Partial<EditingKeyEvent> = {}): EditingKeyEvent {
  return { key: k, altKey: false, metaKey: false, ctrlKey: false, shiftKey: false, ...mods };
}

describe("editingKeySequence", () => {
  it("Option+←/→ move by word (not CSI 1;3 D, which zsh prints as 'D')", () => {
    expect(editingKeySequence(key("ArrowLeft", { altKey: true }), false)).toBe("\x1bb");
    expect(editingKeySequence(key("ArrowRight", { altKey: true }), false)).toBe("\x1bf");
  });

  it("⌘+←/→ go to line start/end, ⌘+Backspace kills to line start", () => {
    expect(editingKeySequence(key("ArrowLeft", { metaKey: true }), false)).toBe("\x01");
    expect(editingKeySequence(key("ArrowRight", { metaKey: true }), false)).toBe("\x05");
    expect(editingKeySequence(key("Backspace", { metaKey: true }), false)).toBe("\x15");
  });

  it("leaves full-screen programs (alternate screen) alone", () => {
    expect(editingKeySequence(key("ArrowLeft", { altKey: true }), true)).toBeNull();
    expect(editingKeySequence(key("ArrowLeft", { metaKey: true }), true)).toBeNull();
  });

  it("does not touch other keys and modifier combos", () => {
    expect(editingKeySequence(key("ArrowLeft"), false)).toBeNull();
    expect(
      editingKeySequence(key("ArrowLeft", { altKey: true, shiftKey: true }), false),
    ).toBeNull();
    expect(editingKeySequence(key("ArrowLeft", { altKey: true, metaKey: true }), false)).toBeNull();
    expect(editingKeySequence(key("ArrowLeft", { ctrlKey: true }), false)).toBeNull();
    // Option+Backspace already deletes a word (ESC DEL), ⌘↑/⌘↓ jump between command blocks.
    expect(editingKeySequence(key("Backspace", { altKey: true }), false)).toBeNull();
    expect(editingKeySequence(key("ArrowUp", { metaKey: true }), false)).toBeNull();
  });
});
