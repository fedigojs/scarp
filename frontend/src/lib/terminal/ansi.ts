// Minimal ANSI SGR parser for plain-text command output (Git Console).
// Colors and text attributes become styled segments; every other escape
// sequence (cursor movement, OSC titles, hyperlinks) is dropped.

export interface AnsiSegment {
  text: string;
  style: string;
}

const PALETTE = [
  "#3b3f46",
  "#e06c75",
  "#98c379",
  "#e5c07b",
  "#61afef",
  "#c678dd",
  "#56b6c2",
  "#c8ccd4",
  "#6b7280",
  "#ff7b85",
  "#b5e890",
  "#ffd68a",
  "#7cc4ff",
  "#de95f0",
  "#6fd4e0",
  "#ffffff",
];

interface SgrState {
  fg: string | null;
  bg: string | null;
  bold: boolean;
  dim: boolean;
  italic: boolean;
  underline: boolean;
}

function xterm256(n: number): string | null {
  if (!Number.isInteger(n) || n < 0 || n > 255) return null;
  if (n < 16) return PALETTE[n];
  if (n >= 232) {
    const v = 8 + (n - 232) * 10;
    return `rgb(${v},${v},${v})`;
  }
  const i = n - 16;
  const level = (c: number) => (c === 0 ? 0 : 55 + c * 40);
  return `rgb(${level(Math.floor(i / 36))},${level(Math.floor(i / 6) % 6)},${level(i % 6)})`;
}

/** Reads an extended color (38/48 ;5;n or ;2;r;g;b) starting at codes[i]. */
function extendedColor(codes: number[], i: number): { color: string | null; next: number } {
  const mode = codes[i + 1];
  if (mode === 5) return { color: xterm256(codes[i + 2]), next: i + 3 };
  if (mode === 2) {
    const [r, g, b] = [codes[i + 2], codes[i + 3], codes[i + 4]];
    const ok = [r, g, b].every((c) => Number.isInteger(c) && c >= 0 && c <= 255);
    return { color: ok ? `rgb(${r},${g},${b})` : null, next: i + 5 };
  }
  return { color: null, next: i + 2 };
}

function applySgr(state: SgrState, params: string): void {
  const codes = params === "" ? [0] : params.split(";").map((p) => (p === "" ? 0 : Number(p)));
  let i = 0;
  while (i < codes.length) {
    const c = codes[i];
    if (c === 0) {
      Object.assign(state, {
        fg: null,
        bg: null,
        bold: false,
        dim: false,
        italic: false,
        underline: false,
      });
    } else if (c === 1) state.bold = true;
    else if (c === 2) state.dim = true;
    else if (c === 3) state.italic = true;
    else if (c === 4) state.underline = true;
    else if (c === 22) state.bold = state.dim = false;
    else if (c === 23) state.italic = false;
    else if (c === 24) state.underline = false;
    else if (c >= 30 && c <= 37) state.fg = PALETTE[c - 30];
    else if (c >= 90 && c <= 97) state.fg = PALETTE[c - 90 + 8];
    else if (c === 39) state.fg = null;
    else if (c >= 40 && c <= 47) state.bg = PALETTE[c - 40];
    else if (c >= 100 && c <= 107) state.bg = PALETTE[c - 100 + 8];
    else if (c === 49) state.bg = null;
    else if (c === 38 || c === 48) {
      const { color, next } = extendedColor(codes, i);
      if (c === 38) state.fg = color;
      else state.bg = color;
      i = next;
      continue;
    }
    i++;
  }
}

function styleOf(s: SgrState): string {
  const parts: string[] = [];
  if (s.fg) parts.push(`color:${s.fg}`);
  if (s.bg) parts.push(`background:${s.bg}`);
  if (s.bold) parts.push("font-weight:600");
  if (s.dim) parts.push("opacity:0.65");
  if (s.italic) parts.push("font-style:italic");
  if (s.underline) parts.push("text-decoration:underline");
  return parts.join(";");
}

// CSI sequences, OSC sequences (BEL or ST terminated) and lone two-byte escapes.
const ESCAPE_RE = /\x1b\[([0-9;?]*)([@-~])|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-_]/g;

/** Splits text with ANSI escapes into styled segments. */
export function parseAnsi(input: string): AnsiSegment[] {
  const segments: AnsiSegment[] = [];
  const state: SgrState = {
    fg: null,
    bg: null,
    bold: false,
    dim: false,
    italic: false,
    underline: false,
  };
  let last = 0;
  const push = (text: string) => {
    if (!text) return;
    const style = styleOf(state);
    const prev = segments[segments.length - 1];
    if (prev && prev.style === style) prev.text += text;
    else segments.push({ text, style });
  };
  for (const m of input.matchAll(ESCAPE_RE)) {
    push(input.slice(last, m.index));
    if (m[2] === "m") applySgr(state, m[1] ?? "");
    last = m.index + m[0].length;
  }
  push(input.slice(last));
  return segments;
}

/** Removes all ANSI escape sequences. */
export function stripAnsi(input: string): string {
  return input.replace(ESCAPE_RE, "");
}
