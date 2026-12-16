// Line-editing keys the way macOS users expect them in a shell prompt.
//
// xterm.js encodes Option+←/→ as CSI 1;3 D/C. Neither zsh nor bash binds that by default:
// zsh swallows the prefix and inserts the trailing "D"/"C" as text. ⌘+←/→ sends nothing at all.
// Translate them into the emacs-mode bindings every shell (and ssh/docker session) understands.

export interface EditingKeyEvent {
  key: string;
  altKey: boolean;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
}

const ESC = "\x1b";

/**
 * Bytes to send to the shell instead of xterm's own encoding, or null to leave the key alone.
 * Full-screen programs (alternate screen: vim, less, htop) always get the key untouched.
 */
export function editingKeySequence(e: EditingKeyEvent, alternateScreen: boolean): string | null {
  if (alternateScreen || e.ctrlKey || e.shiftKey) return null;
  // Exactly one of Option / ⌘.
  if (e.altKey === e.metaKey) return null;
  if (e.altKey) {
    if (e.key === "ArrowLeft") return ESC + "b"; // backward-word
    if (e.key === "ArrowRight") return ESC + "f"; // forward-word
    return null;
  }
  switch (e.key) {
    case "ArrowLeft":
      return "\x01"; // Ctrl-A: beginning of line
    case "ArrowRight":
      return "\x05"; // Ctrl-E: end of line
    case "Backspace":
      return "\x15"; // Ctrl-U: kill to beginning of line
    default:
      return null;
  }
}
