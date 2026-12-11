// Theme engine: turns a preset plus the user's overrides into the CSS custom
// properties every component reads, and keeps them in step with the system
// appearance when the mode is "system".

import { findPreset, type ThemeKind, type ThemePreset, type ThemeSyntax } from "./presets";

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
  /** Preset's hand-tuned token values; empty once base colors are overridden. */
  tokens: Record<string, string>;
}

// ---------- color math ----------

type RGB = [number, number, number];

function parseHex(hex: string): RGB {
  const h = hex.replace("#", "");
  const full = h.length === 3 ? h.split("").map((c) => c + c).join("") : h.slice(0, 6);
  const n = parseInt(full, 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function toHex([r, g, b]: RGB): string {
  return "#" + [r, g, b].map((v) => Math.round(Math.min(255, Math.max(0, v))).toString(16).padStart(2, "0")).join("");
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
  const panel = !bgChanged && preset.panel ? preset.panel : mix(background, foreground, 0.035);
  const muted = !bgChanged && !fgChanged && preset.muted ? preset.muted : mix(foreground, background, 0.55);
  return {
    preset,
    kind: preset.kind,
    background,
    foreground,
    accent,
    panel,
    muted,
    hues: preset.hues,
    tokens: bgChanged || fgChanged ? {} : (preset.tokens ?? {}),
    syntax: { ...preset.syntax, comment: fgChanged || bgChanged ? muted : preset.syntax.comment },
  };
}

/** CSS custom properties for a resolved theme. */
export function themeTokens(t: ResolvedTheme): Record<string, string> {
  const dark = t.kind === "dark";
  const bg = t.background;
  const fg = t.foreground;
  const tokens: Record<string, string> = {
    "--bg-editor": bg,
    "--bg-panel": t.panel,
    "--bg-surface": t.panel,
    "--bg-bar": mix(t.panel, bg, 0.5),
    "--bg-elevated": dark ? mix(bg, fg, 0.065) : mix(bg, "#ffffff", 0.6),
    "--bg-input": dark ? mix(bg, "#000000", 0.12) : mix(bg, "#ffffff", 0.7),
    "--bg-hover": mix(bg, fg, dark ? 0.075 : 0.06),
    "--bg-active": mix(bg, fg, dark ? 0.11 : 0.09),
    "--bg-selection": alpha(t.accent, dark ? 0.22 : 0.2),
    "--bg-selected": alpha(t.accent, 0.16),

    "--border-subtle": mix(bg, fg, dark ? 0.09 : 0.1),
    "--border-strong": mix(bg, fg, dark ? 0.17 : 0.2),

    "--text-primary": fg,
    "--text-secondary": mix(fg, bg, 0.33),
    "--text-muted": t.muted,
    "--text-bright": dark ? mix(fg, "#ffffff", 0.6) : mix(fg, "#000000", 0.4),

    "--accent": t.accent,
    "--accent-hover": mix(t.accent, fg, 0.18),
    "--accent-soft": alpha(t.accent, 0.14),
    "--accent-text": dark ? mix(t.accent, fg, 0.35) : mix(t.accent, "#000000", 0.15),
    "--on-accent": luminance(t.accent) > 0.45 ? mix(bg, "#000000", 0.5) : "#ffffff",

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
  config = $state<ThemeConfig>({ mode: "dark", lightTheme: "default-light", darkTheme: "default-dark" });
  systemDark = $state<boolean>(true);

  kind = $derived<ThemeKind>(
    this.config.mode === "system" ? (this.systemDark ? "dark" : "light") : this.config.mode
  );

  current = $derived<ResolvedTheme>(
    this.kind === "dark"
      ? resolveTheme(findPreset(this.config.darkTheme, "dark"), this.config.darkColors)
      : resolveTheme(findPreset(this.config.lightTheme, "light"), this.config.lightColors)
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
