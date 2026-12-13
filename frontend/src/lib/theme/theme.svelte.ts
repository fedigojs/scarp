// Theme engine: turns a preset plus the user's overrides into the CSS custom
// properties every component reads, and keeps them in step with the system
// appearance when the mode is "system".

import type { ThemeKind, ThemePreset, ThemeSyntax } from "./presets";
import { themes } from "./registry.svelte";

export type ThemeMode = "system" | "light" | "dark";

export interface ThemeOverrides {
  background?: string;
  foreground?: string;
  accent?: string;
}

export interface ThemeConfig {
  mode: ThemeMode;
  lightTheme: string;
  darkTheme: string;
  lightColors?: ThemeOverrides;
  darkColors?: ThemeOverrides;
}

/** A preset with overrides applied: the colors the UI is drawn with. */
export interface ResolvedTheme {
  preset: ThemePreset;
  kind: ThemeKind;
  background: string;
  foreground: string;
  accent: string;
  panel: string;
  muted: string;
  hues: ThemePreset["hues"];
  syntax: ThemeSyntax;
  /** Surfaces text is drawn on; every text color is checked against all. */
  surfaces: { editor: string; panel: string; elevated: string; hover: string; active: string };
  /** Preset's hand-tuned token values; empty once base colors are overridden. */
  tokens: Record<string, string>;
}

// ---------- color math ----------

type RGB = [number, number, number];

function parseHex(hex: string): RGB {
  const h = hex.replace("#", "");
  const full =
    h.length === 3
      ? h
          .split("")
          .map((c) => c + c)
          .join("")
      : h.slice(0, 6);
  const n = parseInt(full, 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function toHex([r, g, b]: RGB): string {
  return (
    "#" +
    [r, g, b]
      .map((v) =>
        Math.round(Math.min(255, Math.max(0, v)))
          .toString(16)
          .padStart(2, "0"),
      )
      .join("")
  );
}

/** Mixes `b` into `a` by `t` (0 → a, 1 → b). */
export function mix(a: string, b: string, t: number): string {
  const x = parseHex(a);
  const y = parseHex(b);
  return toHex([x[0] + (y[0] - x[0]) * t, x[1] + (y[1] - x[1]) * t, x[2] + (y[2] - x[2]) * t]);
}

export function alpha(hex: string, a: number): string {
  const [r, g, b] = parseHex(hex);
  return `rgba(${r}, ${g}, ${b}, ${a})`;
}

function luminance(hex: string): number {
  const lin = parseHex(hex).map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
}

export function contrast(a: string, b: string): number {
  const la = luminance(a);
  const lb = luminance(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}

/** Lowest contrast of `fg` against any of `bgs`. */
export function minContrast(fg: string, bgs: string[]): number {
  return Math.min(...bgs.map((b) => contrast(fg, b)));
}

/**
 * Moves `fg` away from the backgrounds (toward white on dark themes, toward
 * black on light ones) in small steps until it reaches `ratio` against all of
 * them. The hue is kept; only lightness changes, as little as needed.
 */
export function ensureContrast(fg: string, bgs: string[], ratio: number, dark: boolean): string {
  if (minContrast(fg, bgs) >= ratio) return fg;
  const target = dark ? "#ffffff" : "#000000";
  for (let t = 0.04; t <= 1.0001; t += 0.04) {
    const c = mix(fg, target, t);
    if (minContrast(c, bgs) >= ratio) return c;
  }
  return target;
}

/** Strongest self-tint a chip uses behind its own colored text (e.g. a red
 *  badge on an 18% red background). Stronger mixes are borders, not text
 *  backgrounds. */
const TINT = 0.2;

/** WCAG 2.x AA targets used across the UI. */
export const CONTRAST = {
  text: 4.5, // body text, labels, syntax tokens, comments
  primary: 7, // main text (AAA where the palette allows)
  secondary: 5.5,
  control: 3, // non-text: control borders, focus rings (WCAG 1.4.11)
} as const;

export function isHexColor(v: string | undefined): v is string {
  return !!v && /^#[0-9a-fA-F]{6}$/.test(v);
}

// ---------- resolve ----------

export function resolveTheme(preset: ThemePreset, o: ThemeOverrides = {}): ResolvedTheme {
  const background = isHexColor(o.background) ? o.background.toLowerCase() : preset.background;
  const foreground = isHexColor(o.foreground) ? o.foreground.toLowerCase() : preset.foreground;
  const accent = isHexColor(o.accent) ? o.accent.toLowerCase() : preset.accent;
  const bgChanged = background !== preset.background;
  const fgChanged = foreground !== preset.foreground;
  const dark = preset.kind === "dark";
  const tokens = bgChanged || fgChanged ? {} : (preset.tokens ?? {});
  const panel = !bgChanged && preset.panel ? preset.panel : mix(background, foreground, 0.035);
  const surfaces = {
    editor: background,
    panel,
    elevated:
      tokens["--bg-elevated"] ??
      (dark ? mix(background, foreground, 0.065) : mix(background, "#ffffff", 0.6)),
    hover: tokens["--bg-hover"] ?? mix(background, foreground, dark ? 0.075 : 0.06),
    active: tokens["--bg-active"] ?? mix(background, foreground, dark ? 0.11 : 0.09),
  };
  // Chips and selected rows sit one step above bg-active.
  const chip = mix(surfaces.active, foreground, 0.05);
  const textBgs = [
    surfaces.editor,
    surfaces.panel,
    surfaces.elevated,
    surfaces.hover,
    surfaces.active,
    chip,
  ];
  const codeBgs = [surfaces.editor, surfaces.panel];
  const readable = (c: string, bgs: string[], r: number = CONTRAST.text) =>
    ensureContrast(c, bgs, r, dark);

  const fg = readable(foreground, textBgs, CONTRAST.primary);
  const rawMuted =
    !bgChanged && !fgChanged && preset.muted ? preset.muted : mix(foreground, background, 0.5);
  const muted = readable(rawMuted, textBgs);
  // Status colors also sit on chips tinted with themselves (badges, pills,
  // danger buttons), so they are checked against those tints as well. The
  // tint is taken from the preset color, not from the adjusted one: chasing
  // a tint that lightens with the text never converges and ends in white.
  const tinted = (c: string) =>
    [surfaces.editor, surfaces.elevated, surfaces.hover].map((b) => mix(b, c, TINT));
  const hues = Object.fromEntries(
    Object.entries(preset.hues).map(([k, v]) => [k, readable(v, [...textBgs, ...tinted(v)])]),
  ) as unknown as ThemePreset["hues"];
  const baseSyntax = {
    ...preset.syntax,
    comment: fgChanged || bgChanged ? rawMuted : preset.syntax.comment,
  };
  const syntax = Object.fromEntries(
    Object.entries(baseSyntax).map(([k, v]) => [k, readable(v, codeBgs)]),
  ) as unknown as ThemeSyntax;
  return {
    preset,
    kind: preset.kind,
    background,
    foreground: fg,
    accent,
    panel,
    muted,
    hues,
    syntax,
    surfaces,
    tokens,
  };
}

/** CSS custom properties for a resolved theme. */
export function themeTokens(t: ResolvedTheme): Record<string, string> {
  const dark = t.kind === "dark";
  const bg = t.background;
  const fg = t.foreground;
  const sf = t.surfaces;
  const textBgs = [sf.editor, sf.panel, sf.elevated, sf.hover, sf.active, mix(sf.active, fg, 0.05)];
  const readable = (c: string, r: number = CONTRAST.text) => ensureContrast(c, textBgs, r, dark);

  // Text on a solid accent fill: take whichever of light/dark reads better,
  // and darken (or lighten) the fill itself if neither reaches AA.
  const light = "#ffffff";
  const darkInk = mix(dark ? bg : fg, "#000000", 0.35);
  let accentFill = t.accent;
  let onAccent = contrast(light, accentFill) >= contrast(darkInk, accentFill) ? light : darkInk;
  for (let i = 0; i < 20 && contrast(onAccent, accentFill) < CONTRAST.text; i++) {
    accentFill = mix(accentFill, onAccent === light ? "#000000" : "#ffffff", 0.06);
  }
  const onFill = (c: string) => (contrast(light, c) >= contrast(darkInk, c) ? light : darkInk);

  const tokens: Record<string, string> = {
    "--bg-editor": bg,
    "--bg-panel": t.panel,
    "--bg-surface": t.panel,
    "--bg-bar": mix(t.panel, bg, 0.5),
    "--bg-elevated": sf.elevated,
    "--bg-input": dark ? mix(bg, "#000000", 0.12) : mix(bg, "#ffffff", 0.7),
    "--bg-hover": sf.hover,
    "--bg-active": sf.active,
    "--bg-selection": alpha(t.accent, dark ? 0.24 : 0.22),
    "--bg-selected": alpha(t.accent, 0.18),

    "--border-subtle": mix(bg, fg, dark ? 0.1 : 0.12),
    "--border-strong": mix(bg, fg, dark ? 0.2 : 0.24),

    "--text-primary": fg,
    "--text-secondary": readable(mix(fg, bg, 0.3), CONTRAST.secondary),
    "--text-muted": t.muted,
    "--text-bright": dark ? mix(fg, "#ffffff", 0.6) : mix(fg, "#000000", 0.4),

    "--accent": t.accent,
    "--accent-fill": accentFill,
    "--accent-hover": mix(accentFill, onAccent, 0.12),
    "--accent-soft": alpha(t.accent, 0.16),
    "--accent-text": ensureContrast(
      dark ? mix(t.accent, fg, 0.2) : t.accent,
      [...textBgs, mix(sf.elevated, t.accent, TINT), mix(sf.hover, t.accent, TINT)],
      CONTRAST.text,
      dark,
    ),
    "--on-accent": onAccent,
    "--on-red": onFill(t.hues.red),
    "--on-green": onFill(t.hues.green),

    "--dirty": t.hues.orange,
    "--red": t.hues.red,
    "--orange": t.hues.orange,
    "--yellow": t.hues.yellow,
    "--green": t.hues.green,
    "--cyan": t.hues.cyan,
    "--blue": t.hues.blue,
    "--purple": t.hues.purple,

    "--shadow-color": dark ? "rgba(0, 0, 0, 0.55)" : "rgba(15, 20, 30, 0.16)",
    "--backdrop": dark ? "rgba(5, 6, 10, 0.58)" : "rgba(20, 24, 32, 0.28)",
  };
  Object.assign(tokens, t.tokens);
  // Hand-tuned tokens must still pass the same checks.
  tokens["--text-secondary"] = readable(tokens["--text-secondary"], CONTRAST.secondary);
  for (const [role, color] of Object.entries(t.syntax)) {
    tokens[`--syn-${role}`] = color;
  }
  return tokens;
}

/** xterm.js theme for a resolved theme. */
export function terminalTheme(t: ResolvedTheme) {
  const dark = t.kind === "dark";
  const bright = (c: string) => (dark ? mix(c, "#ffffff", 0.18) : mix(c, "#000000", 0.12));
  return {
    background: t.background,
    foreground: t.foreground,
    cursor: t.accent,
    cursorAccent: t.background,
    selectionBackground: alpha(t.accent, 0.3),
    black: dark ? mix(t.background, t.foreground, 0.12) : mix(t.foreground, "#000000", 0.2),
    red: t.hues.red,
    green: t.hues.green,
    yellow: t.hues.yellow,
    blue: t.hues.blue,
    magenta: t.hues.purple,
    cyan: t.hues.cyan,
    white: dark ? t.foreground : mix(t.background, t.foreground, 0.25),
    brightBlack: t.muted,
    brightRed: bright(t.hues.red),
    brightGreen: bright(t.hues.green),
    brightYellow: bright(t.hues.yellow),
    brightBlue: bright(t.hues.blue),
    brightMagenta: bright(t.hues.purple),
    brightCyan: bright(t.hues.cyan),
    brightWhite: dark ? mix(t.foreground, "#ffffff", 0.6) : t.foreground,
  };
}

// ---------- live state ----------

class ThemeState {
  config = $state<ThemeConfig>({
    mode: "dark",
    lightTheme: "default-light",
    darkTheme: "default-dark",
  });
  systemDark = $state<boolean>(true);

  kind = $derived<ThemeKind>(
    this.config.mode === "system" ? (this.systemDark ? "dark" : "light") : this.config.mode,
  );

  current = $derived<ResolvedTheme>(
    this.kind === "dark"
      ? resolveTheme(themes.find(this.config.darkTheme, "dark"), this.config.darkColors)
      : resolveTheme(themes.find(this.config.lightTheme, "light"), this.config.lightColors),
  );

  constructor() {
    if (typeof window !== "undefined" && window.matchMedia) {
      const mq = window.matchMedia("(prefers-color-scheme: dark)");
      this.systemDark = mq.matches;
      mq.addEventListener("change", (e) => {
        this.systemDark = e.matches;
        this.apply();
      });
    }
  }

  setConfig(cfg: ThemeConfig) {
    this.config = cfg;
    this.apply();
  }

  apply() {
    if (typeof document === "undefined") return;
    const root = document.documentElement;
    const t = this.current;
    for (const [k, v] of Object.entries(themeTokens(t))) root.style.setProperty(k, v);
    root.style.colorScheme = t.kind;
    root.dataset.theme = t.kind;
  }
}

export const theme = new ThemeState();
