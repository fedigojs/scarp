/**
 * Nerd Font icons (prompt themes, file icons, git symbols) live in the Unicode Private Use
 * Area. WebKit does not fall back to other system fonts for those code points, so an icon
 * only renders if a font named in the terminal's font chain has it. Every terminal font chain
 * therefore ends with an installed "Symbols Nerd Font Mono" (if any) and the symbols font
 * bundled with Scarp, whatever the main font is.
 */

/** Family name of the bundled symbols font, declared with @font-face in app.css. */
export const NERD_SYMBOLS_FAMILY = "Scarp Nerd Symbols";

const NERD_FALLBACKS = ["Symbols Nerd Font Mono", NERD_SYMBOLS_FAMILY];

const GENERIC_FAMILIES = new Set([
  "monospace",
  "ui-monospace",
  "serif",
  "sans-serif",
  "system-ui",
  "cursive",
  "fantasy",
]);

function unquote(name: string): string {
  return name.replace(/^["']|["']$/g, "").trim();
}

function quote(name: string): string {
  return /^[\w-]+$/.test(name) ? name : `"${name}"`;
}

/**
 * Returns `chain` with the Nerd Font symbol fallbacks inserted before its trailing generic
 * family ("monospace"), so they are tried before the browser gives up on a glyph.
 */
export function withNerdSymbols(chain: string): string {
  const parts = chain
    .split(",")
    .map((p) => p.trim())
    .filter(Boolean);
  const generics: string[] = [];
  while (parts.length && GENERIC_FAMILIES.has(unquote(parts[parts.length - 1]).toLowerCase())) {
    generics.unshift(parts.pop()!);
  }
  const present = new Set(parts.map((p) => unquote(p).toLowerCase()));
  for (const f of NERD_FALLBACKS) {
    if (!present.has(f.toLowerCase())) parts.push(quote(f));
  }
  return [...parts, ...(generics.length ? generics : ["monospace"])].join(", ");
}

let loading: Promise<void> | null = null;

/**
 * Loads the bundled symbols font. The terminal draws on a canvas, which does not wait for web
 * fonts, so terminals redraw once this resolves.
 */
export function loadNerdSymbols(): Promise<void> {
  loading ??= document.fonts
    .load(`12px "${NERD_SYMBOLS_FAMILY}"`, "")
    .then(() => undefined)
    .catch(() => undefined);
  return loading;
}
