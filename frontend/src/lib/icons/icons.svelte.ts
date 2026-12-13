// Icon registry: every app icon is drawn by id through <Icon>, from the
// selected icon pack, falling back to the Line pack for ids the pack lacks.
//
// Built-in packs live in ./packs/<id>/ in the same format as user packs
// (manifest.json + SVG files), so adding one is dropping in a folder.
// User packs come from <UserConfigDir>/scarp/icons via the backend.

import { sanitizeIconSvg } from "../security/sanitize";
import { theme } from "../theme/theme.svelte";
import { FALLBACK_PACK, ICON_IDS, isIconId } from "./ids";

export interface LoadError {
  file: string;
  message: string;
}

export interface IconPackInfo {
  /** Built-in ids are plain ("tiles"); user packs are "custom:<id>". */
  id: string;
  name: string;
  grid: number;
  builtIn: boolean;
  /** Raw SVG markup by icon id; sanitized on first use. */
  icons: Record<string, string>;
}

interface Manifest {
  name: string;
  id: string;
  grid?: number;
  icons: Record<string, string>;
}

const manifests = import.meta.glob<Manifest>("./packs/*/manifest.json", {
  eager: true,
  import: "default",
});
const svgFiles = import.meta.glob<string>("./packs/*/*.svg", {
  eager: true,
  query: "?raw",
  import: "default",
});

/** Display order of the built-in packs; any other folder goes last. */
const BUILTIN_ORDER = ["line", "tiles", "bubble", "bauhaus"];

function loadBuiltins(): IconPackInfo[] {
  const packs: IconPackInfo[] = [];
  for (const [path, mf] of Object.entries(manifests)) {
    const dir = path.slice(0, path.lastIndexOf("/") + 1);
    const icons: Record<string, string> = {};
    for (const [iconId, file] of Object.entries(mf.icons)) {
      const svg = svgFiles[dir + file];
      if (svg) icons[iconId] = svg;
    }
    packs.push({ id: mf.id, name: mf.name, grid: mf.grid ?? 24, builtIn: true, icons });
  }
  const rank = (id: string) => {
    const i = BUILTIN_ORDER.indexOf(id);
    return i < 0 ? BUILTIN_ORDER.length : i;
  };
  return packs.sort((a, b) => rank(a.id) - rank(b.id) || a.name.localeCompare(b.name));
}

export const BUILTIN_PACKS = loadBuiltins();

export const CUSTOM_PREFIX = "custom:";

class IconRegistry {
  userPacks = $state<IconPackInfo[]>([]);
  errors = $state<LoadError[]>([]);
  dir = $state("");
  /** The pack picked in Settings; "" = the color theme's own pack. */
  selected = $state("");
  /** The pack the current color theme brings ("" = Line). */
  themePack = $derived<string>(theme.current.preset.iconPack ?? "");

  packs = $derived<IconPackInfo[]>([...BUILTIN_PACKS, ...this.userPacks]);

  /** Resolves a pack reference: built-in id, "custom:<id>" or a bare user
   *  pack id (as a theme file names it). */
  resolve(ref: string): IconPackInfo | undefined {
    if (!ref) return undefined;
    return (
      this.packs.find((p) => p.id === ref) ??
      this.userPacks.find((p) => p.id === CUSTOM_PREFIX + ref)
    );
  }

  fallback = $derived<IconPackInfo>(
    BUILTIN_PACKS.find((p) => p.id === FALLBACK_PACK) ?? BUILTIN_PACKS[0],
  );

  /** The pack the theme would use, shown as "Match theme (…)". */
  themeDefault = $derived<IconPackInfo>(this.resolve(this.themePack) ?? this.fallback);

  active = $derived<IconPackInfo>(this.resolve(this.selected) ?? this.themeDefault);

  private cache = new Map<string, string>();

  /** Sanitized SVG of `id` in `pack` (default: the active pack). */
  svg(id: string, pack: IconPackInfo = this.active): string {
    const own = pack.icons[id] !== undefined;
    const src = own ? pack : this.fallback;
    const key = `${src.id}\u0000${id}`;
    let out = this.cache.get(key);
    if (out === undefined) {
      out = sanitizeIconSvg(src.icons[id] ?? "", `ic-${src.id}-${id}`, src.grid);
      // An icon the sanitizer emptied still falls back.
      if (!out && src !== this.fallback) return this.svg(id, this.fallback);
      this.cache.set(key, out);
    }
    return out;
  }

  /** Whether `pack` draws `id` itself (for the Settings preview). */
  has(pack: IconPackInfo, id: string): boolean {
    return pack.icons[id] !== undefined;
  }

  setUserPacks(list: {
    packs: {
      id: string;
      name: string;
      grid: number;
      folder: string;
      icons: Record<string, string>;
    }[];
    errors: LoadError[];
    dir: string;
  }) {
    for (const key of [...this.cache.keys()]) {
      if (key.startsWith(CUSTOM_PREFIX)) this.cache.delete(key);
    }
    const errors = [...list.errors];
    this.userPacks = list.packs.map((p) => {
      const unknown = Object.keys(p.icons).filter((id) => !isIconId(id));
      if (unknown.length) {
        errors.push({
          file: `${p.folder}/manifest.json`,
          message: `unknown icon id${unknown.length > 1 ? "s" : ""} ${unknown.join(", ")} (known: ${ICON_IDS.join(", ")})`,
        });
      }
      return {
        id: CUSTOM_PREFIX + p.id,
        name: p.name,
        grid: p.grid || 24,
        builtIn: false,
        icons: p.icons,
      };
    });
    this.errors = errors;
    this.dir = list.dir;
  }
}

export const icons = new IconRegistry();
