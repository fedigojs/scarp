// Theme registry: the built-in presets plus the themes loaded from the user's
// themes folder (<UserConfigDir>/scarp/themes/*.json), reloaded live.

import {
  DARK_PRESETS,
  LIGHT_PRESETS,
  THEME_FAMILIES,
  syntaxFrom,
  type ThemeFamily,
  type ThemeHues,
  type ThemeKind,
  type ThemePreset,
  type ThemeSyntax,
} from "./presets";
import type { LoadError } from "../icons/icons.svelte";

/** A theme file as the backend validated it (colors are #rrggbb or absent). */
export interface ThemeFile {
  id: string;
  name: string;
  file: string;
  extends?: string;
  iconPack?: string;
  dark?: ThemeVariantFile | null;
  light?: ThemeVariantFile | null;
}

export interface ThemeVariantFile {
  background?: string;
  foreground?: string;
  accent?: string;
  panel?: string;
  muted?: string;
  colors: Partial<ThemeHues>;
  syntax: Partial<ThemeSyntax>;
}

export const CUSTOM_THEME_PREFIX = "custom:";

function defined<T extends object>(o: T | undefined): Partial<T> {
  return Object.fromEntries(Object.entries(o ?? {}).filter(([, v]) => !!v)) as Partial<T>;
}

/** Builds one preset from a variant of a theme file on top of its base. */
export function variantPreset(
  t: ThemeFile,
  v: ThemeVariantFile,
  kind: ThemeKind,
  base: ThemePreset,
  bothKinds: boolean,
): ThemePreset {
  const background = v.background || base.background;
  const foreground = v.foreground || base.foreground;
  const baseColorsKept = background === base.background && foreground === base.foreground;
  const hueOverrides = defined(v.colors);
  const hues: ThemeHues = { ...base.hues, ...hueOverrides };
  const muted = v.muted || (baseColorsKept ? base.muted : undefined);
  // Keep the base's hand-tuned syntax only while nothing it was tuned for
  // changed; otherwise derive it from this theme's own colors.
  const syntax =
    baseColorsKept && Object.keys(hueOverrides).length === 0 && !v.muted
      ? base.syntax
      : syntaxFrom(hues, muted ?? mixHalf(foreground, background), foreground);
  return {
    id: `${CUSTOM_THEME_PREFIX}${t.id}-${kind}`,
    family: `${CUSTOM_THEME_PREFIX}${t.id}`,
    name: bothKinds ? `${t.name} ${kind === "dark" ? "Dark" : "Light"}` : t.name,
    kind,
    background,
    foreground,
    accent: v.accent || base.accent,
    panel: v.panel || (baseColorsKept ? base.panel : undefined),
    muted,
    tokens: baseColorsKept ? base.tokens : undefined,
    hues,
    syntax: { ...syntax, ...defined(v.syntax) },
    iconPack: t.iconPack || base.iconPack,
    custom: true,
  };
}

function mixHalf(a: string, b: string): string {
  const p = (h: string) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
  const x = p(a);
  const y = p(b);
  return (
    "#" +
    x
      .map((c, i) =>
        Math.round((c + y[i]) / 2)
          .toString(16)
          .padStart(2, "0"),
      )
      .join("")
  );
}

/** Turns validated theme files into presets; problems go to `errors`. */
export function buildCustomThemes(files: ThemeFile[], errors: LoadError[]): ThemePreset[] {
  const out: ThemePreset[] = [];
  for (const t of files) {
    let family: ThemeFamily | undefined;
    const ext = t.extends;
    if (ext) {
      family = THEME_FAMILIES.find((f) => f.id === ext.toLowerCase());
      if (!family) {
        errors.push({
          file: t.file,
          message: `extends "${t.extends}" is not a built-in theme (one of: ${THEME_FAMILIES.map((f) => f.id).join(", ")})`,
        });
        continue;
      }
    }
    const both = !!t.dark && !!t.light;
    for (const kind of ["dark", "light"] as const) {
      const v = t[kind];
      if (!v) continue;
      const base = family?.[kind] ?? (kind === "dark" ? DARK_PRESETS[0] : LIGHT_PRESETS[0]);
      out.push(variantPreset(t, v, kind, base, both));
    }
  }
  return out;
}

class ThemeRegistry {
  custom = $state<ThemePreset[]>([]);
  errors = $state<LoadError[]>([]);
  dir = $state("");
  private names = $state<Record<string, string>>({});

  dark = $derived<ThemePreset[]>([
    ...DARK_PRESETS,
    ...this.custom.filter((p) => p.kind === "dark"),
  ]);
  light = $derived<ThemePreset[]>([
    ...LIGHT_PRESETS,
    ...this.custom.filter((p) => p.kind === "light"),
  ]);

  families = $derived<ThemeFamily[]>([
    ...THEME_FAMILIES,
    ...[...new Set(this.custom.map((p) => p.family))].map((id) => {
      const dark = this.custom.find((p) => p.family === id && p.kind === "dark");
      const light = this.custom.find((p) => p.family === id && p.kind === "light");
      return { id, name: this.names[id] ?? id, dark, light };
    }),
  ]);

  presets(kind: ThemeKind): ThemePreset[] {
    return kind === "dark" ? this.dark : this.light;
  }

  /** Preset by id, including custom ones; the default of that kind when the
   *  id is unknown (e.g. its file was deleted). */
  find(id: string, kind: ThemeKind): ThemePreset {
    const list = this.presets(kind);
    return list.find((p) => p.id === id) ?? list[0];
  }

  setFiles(list: { themes: ThemeFile[]; errors: LoadError[]; dir: string }) {
    const errors = [...list.errors];
    this.names = Object.fromEntries(list.themes.map((t) => [CUSTOM_THEME_PREFIX + t.id, t.name]));
    this.custom = buildCustomThemes(list.themes, errors);
    this.errors = errors;
    this.dir = list.dir;
  }
}

export const themes = new ThemeRegistry();
