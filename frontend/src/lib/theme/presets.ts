// Theme presets. Each preset gives three base colors (background, foreground,
// accent) — the ones a user can override in Settings — plus the hues the UI,
// the syntax highlighter and the terminal draw from. Every surface, border and
// muted text tone is derived from background and foreground, so an override of
// either keeps the whole UI consistent.
//
// Palettes are taken from each theme's official specification:
//   Catppuccin   https://catppuccin.com/palette (Latte / Macchiato)
//   Dracula      https://draculatheme.com/spec
//   Everforest   https://github.com/sainnhe/everforest (medium contrast)
//   Gruvbox Mat. https://github.com/sainnhe/gruvbox-material (medium, material)
//   Monokai      classic Monokai (Wimer Hazenberg)
//   Nord         https://www.nordtheme.com/docs/colors-and-palettes
//   One Dark Pro https://github.com/Binaryify/OneDark-Pro
//   One Light    Atom One Light
//   Solarized    https://ethanschoonover.com/solarized/
//   Tokyo Night  https://github.com/folke/tokyonight.nvim (night)
//   Vesper       https://github.com/raunofreiberg/vesper

export type ThemeKind = "light" | "dark";

export interface ThemeHues {
  red: string;
  orange: string;
  yellow: string;
  green: string;
  cyan: string;
  blue: string;
  purple: string;
}

/** Syntax roles; each value is a hex color. */
export interface ThemeSyntax {
  keyword: string;
  func: string;
  property: string;
  type: string;
  string: string;
  number: string;
  constant: string;
  operator: string;
  tag: string;
  attribute: string;
  comment: string;
  punctuation: string;
}

export interface ThemePreset {
  id: string;
  name: string;
  /** Theme family shared by a light and a dark variant (e.g. "catppuccin"). */
  family: string;
  kind: ThemeKind;
  background: string;
  foreground: string;
  accent: string;
  /** Panels around the editor (sidebar, title bar). Derived when omitted. */
  panel?: string;
  /** Muted text such as comments and hints. Derived when omitted. */
  muted?: string;
  /** Hand-tuned values for derived tokens (e.g. "--bg-hover"), used while
   *  background and foreground are not overridden. */
  tokens?: Record<string, string>;
  hues: ThemeHues;
  syntax: ThemeSyntax;
  /** Icon pack used with this theme unless the user picked one. */
  iconPack?: string;
  /** Loaded from the user's themes folder. */
  custom?: boolean;
}

export function syntaxFrom(
  h: ThemeHues,
  comment: string,
  fg: string,
  extra: Partial<ThemeSyntax> = {},
): ThemeSyntax {
  return {
    keyword: h.purple,
    func: h.blue,
    property: h.cyan,
    type: h.yellow,
    string: h.green,
    number: h.orange,
    constant: h.orange,
    operator: h.cyan,
    tag: h.red,
    attribute: h.orange,
    comment,
    punctuation: fg,
    ...extra,
  };
}

const defaultDarkHues: ThemeHues = {
  red: "#de5d68",
  orange: "#d89a4a",
  yellow: "#d8ad5e",
  green: "#4fb878",
  cyan: "#5cb9c9",
  blue: "#5894f6",
  purple: "#a77ef2",
};

const defaultLightHues: ThemeHues = {
  red: "#d03b4a",
  orange: "#b5651d",
  yellow: "#a67a00",
  green: "#2f8a4c",
  cyan: "#0f7f92",
  blue: "#2f6fe0",
  purple: "#8348d6",
};

const catppuccinMacchiato: ThemeHues = {
  red: "#ed8796",
  orange: "#f5a97f",
  yellow: "#eed49f",
  green: "#a6da95",
  cyan: "#8bd5ca",
  blue: "#8aadf4",
  purple: "#c6a0f6",
};

const catppuccinLatte: ThemeHues = {
  red: "#d20f39",
  orange: "#fe640b",
  yellow: "#df8e1d",
  green: "#40a02b",
  cyan: "#179299",
  blue: "#1e66f5",
  purple: "#8839ef",
};

const dracula: ThemeHues = {
  red: "#ff5555",
  orange: "#ffb86c",
  yellow: "#f1fa8c",
  green: "#50fa7b",
  cyan: "#8be9fd",
  blue: "#8be9fd",
  purple: "#bd93f9",
};

const everforestDark: ThemeHues = {
  red: "#e67e80",
  orange: "#e69875",
  yellow: "#dbbc7f",
  green: "#a7c080",
  cyan: "#83c092",
  blue: "#7fbbb3",
  purple: "#d699b6",
};

const everforestLight: ThemeHues = {
  red: "#f85552",
  orange: "#f57d26",
  yellow: "#dfa000",
  green: "#8da101",
  cyan: "#35a77c",
  blue: "#3a94c5",
  purple: "#df69ba",
};

const gruvboxDark: ThemeHues = {
  red: "#ea6962",
  orange: "#e78a4e",
  yellow: "#d8a657",
  green: "#a9b665",
  cyan: "#89b482",
  blue: "#7daea3",
  purple: "#d3869b",
};

const gruvboxLight: ThemeHues = {
  red: "#c14a4a",
  orange: "#c35e0a",
  yellow: "#b47109",
  green: "#6c782e",
  cyan: "#4c7a5d",
  blue: "#45707a",
  purple: "#945e80",
};

const monokai: ThemeHues = {
  red: "#f92672",
  orange: "#fd971f",
  yellow: "#e6db74",
  green: "#a6e22e",
  cyan: "#66d9ef",
  blue: "#66d9ef",
  purple: "#ae81ff",
};

const nord: ThemeHues = {
  red: "#bf616a",
  orange: "#d08770",
  yellow: "#ebcb8b",
  green: "#a3be8c",
  cyan: "#88c0d0",
  blue: "#81a1c1",
  purple: "#b48ead",
};

const oneDark: ThemeHues = {
  red: "#e06c75",
  orange: "#d19a66",
  yellow: "#e5c07b",
  green: "#98c379",
  cyan: "#56b6c2",
  blue: "#61afef",
  purple: "#c678dd",
};

const oneLight: ThemeHues = {
  red: "#e45649",
  orange: "#986801",
  yellow: "#c18401",
  green: "#50a14f",
  cyan: "#0184bc",
  blue: "#4078f2",
  purple: "#a626a4",
};

const solarized: ThemeHues = {
  red: "#dc322f",
  orange: "#cb4b16",
  yellow: "#b58900",
  green: "#859900",
  cyan: "#2aa198",
  blue: "#268bd2",
  purple: "#6c71c4",
};

const tokyoNight: ThemeHues = {
  red: "#f7768e",
  orange: "#ff9e64",
  yellow: "#e0af68",
  green: "#9ece6a",
  cyan: "#7dcfff",
  blue: "#7aa2f7",
  purple: "#bb9af7",
};

const tokyoDay: ThemeHues = {
  red: "#f52a65",
  orange: "#b15c00",
  yellow: "#8c6c3e",
  green: "#587539",
  cyan: "#007197",
  blue: "#2e7de9",
  purple: "#9854f1",
};

const vesper: ThemeHues = {
  red: "#ff8080",
  orange: "#ffc799",
  yellow: "#ffc799",
  green: "#99ffe4",
  cyan: "#99ffe4",
  blue: "#a0a0a0",
  purple: "#ffc799",
};

export const DARK_PRESETS: ThemePreset[] = [
  {
    id: "default-dark",
    family: "default",
    name: "Default Dark",
    kind: "dark",
    background: "#0e1013",
    foreground: "#d8dde8",
    accent: "#4e8ef7",
    panel: "#14161a",
    muted: "#5c6578",
    tokens: {
      "--bg-bar": "#111317",
      "--bg-elevated": "#1a1d23",
      "--bg-hover": "#20242c",
      "--bg-active": "#252a35",
      "--border-subtle": "#21252d",
      "--border-strong": "#303644",
      "--text-secondary": "#929bad",
    },
    hues: defaultDarkHues,
    syntax: {
      keyword: "#c48df0",
      func: "#68a3f8",
      property: "#7db7f5",
      type: "#dbba78",
      string: "#75bd82",
      number: "#d89a4a",
      constant: "#dca060",
      operator: "#5cb9c9",
      tag: "#df737c",
      attribute: "#dca060",
      comment: "#5c6578",
      punctuation: "#808aa0",
    },
  },
  {
    id: "catppuccin-dark",
    family: "catppuccin",
    name: "Catppuccin",
    kind: "dark",
    background: "#24273a",
    foreground: "#cad3f5",
    accent: "#c6a0f6",
    panel: "#1e2030",
    muted: "#6e738d",
    hues: catppuccinMacchiato,
    syntax: syntaxFrom(catppuccinMacchiato, "#6e738d", "#939ab7", {
      property: "#8aadf4",
      operator: "#91d7e3",
      tag: "#8aadf4",
      attribute: "#eed49f",
    }),
  },
  {
    id: "dracula",
    family: "dracula",
    name: "Dracula",
    kind: "dark",
    background: "#282a36",
    foreground: "#f8f8f2",
    accent: "#bd93f9",
    panel: "#21222c",
    muted: "#6272a4",
    hues: dracula,
    syntax: syntaxFrom(dracula, "#6272a4", "#f8f8f2", {
      keyword: "#ff79c6",
      func: "#50fa7b",
      property: "#8be9fd",
      type: "#8be9fd",
      string: "#f1fa8c",
      number: "#bd93f9",
      constant: "#bd93f9",
      operator: "#ff79c6",
      tag: "#ff79c6",
      attribute: "#50fa7b",
    }),
  },
  {
    id: "everforest-dark",
    family: "everforest",
    name: "Everforest",
    kind: "dark",
    background: "#2d353b",
    foreground: "#d3c6aa",
    accent: "#a7c080",
    panel: "#232a2e",
    muted: "#859289",
    hues: everforestDark,
    syntax: syntaxFrom(everforestDark, "#859289", "#9da9a0", {
      keyword: "#e67e80",
      func: "#a7c080",
      property: "#7fbbb3",
      type: "#dbbc7f",
      string: "#83c092",
      number: "#d699b6",
      constant: "#d699b6",
      operator: "#e69875",
      tag: "#e69875",
      attribute: "#dbbc7f",
    }),
  },
  {
    id: "gruvbox-dark",
    family: "gruvbox",
    name: "Gruvbox Material",
    kind: "dark",
    background: "#292828",
    foreground: "#d4be98",
    accent: "#a9b665",
    panel: "#1d2021",
    muted: "#7c6f64",
    hues: gruvboxDark,
    syntax: syntaxFrom(gruvboxDark, "#7c6f64", "#a89984", {
      keyword: "#ea6962",
      func: "#a9b665",
      property: "#7daea3",
      type: "#d8a657",
      string: "#d8a657",
      number: "#d3869b",
      constant: "#d3869b",
      operator: "#e78a4e",
      tag: "#e78a4e",
      attribute: "#a9b665",
    }),
  },
  {
    id: "monokai",
    family: "monokai",
    name: "Monokai",
    kind: "dark",
    background: "#272822",
    foreground: "#f8f8f2",
    accent: "#a6e22e",
    panel: "#1e1f1c",
    muted: "#75715e",
    hues: monokai,
    syntax: syntaxFrom(monokai, "#75715e", "#f8f8f2", {
      keyword: "#f92672",
      func: "#a6e22e",
      property: "#f8f8f2",
      type: "#66d9ef",
      string: "#e6db74",
      number: "#ae81ff",
      constant: "#ae81ff",
      operator: "#f92672",
      tag: "#f92672",
      attribute: "#a6e22e",
    }),
  },
  {
    id: "nord",
    family: "nord",
    name: "Nord",
    kind: "dark",
    background: "#2e3440",
    foreground: "#d8dee9",
    accent: "#88c0d0",
    panel: "#272c36",
    muted: "#616e88",
    hues: nord,
    syntax: syntaxFrom(nord, "#616e88", "#eceff4", {
      keyword: "#81a1c1",
      func: "#88c0d0",
      property: "#d8dee9",
      type: "#8fbcbb",
      string: "#a3be8c",
      number: "#b48ead",
      constant: "#b48ead",
      operator: "#81a1c1",
      tag: "#81a1c1",
      attribute: "#8fbcbb",
    }),
  },
  {
    id: "one-dark-pro",
    family: "one",
    name: "One Dark Pro",
    kind: "dark",
    background: "#282c34",
    foreground: "#abb2bf",
    accent: "#61afef",
    panel: "#21252b",
    muted: "#5c6370",
    hues: oneDark,
    syntax: syntaxFrom(oneDark, "#7f848e", "#abb2bf", {
      property: "#e06c75",
      attribute: "#d19a66",
    }),
  },
  {
    id: "tokyo-night",
    family: "tokyo-night",
    name: "Tokyo Night",
    kind: "dark",
    background: "#1a1b26",
    foreground: "#c0caf5",
    accent: "#7aa2f7",
    panel: "#16161e",
    muted: "#565f89",
    hues: tokyoNight,
    syntax: syntaxFrom(tokyoNight, "#565f89", "#9abdf5", {
      keyword: "#bb9af7",
      property: "#73daca",
      type: "#2ac3de",
      operator: "#89ddff",
      tag: "#f7768e",
      attribute: "#bb9af7",
    }),
  },
  {
    id: "solarized-dark",
    family: "solarized",
    name: "Solarized Dark",
    kind: "dark",
    background: "#002b36",
    foreground: "#93a1a1",
    accent: "#268bd2",
    panel: "#00212b",
    muted: "#586e75",
    hues: solarized,
    syntax: syntaxFrom(solarized, "#586e75", "#839496", {
      keyword: "#859900",
      func: "#268bd2",
      property: "#268bd2",
      type: "#b58900",
      string: "#2aa198",
      number: "#d33682",
      constant: "#cb4b16",
      operator: "#859900",
      tag: "#268bd2",
      attribute: "#93a1a1",
    }),
  },
  {
    id: "vesper",
    family: "vesper",
    name: "Vesper",
    kind: "dark",
    background: "#101010",
    foreground: "#ffffff",
    accent: "#ffc799",
    panel: "#161616",
    muted: "#8b8b8b",
    hues: vesper,
    syntax: {
      keyword: "#a0a0a0",
      func: "#ffc799",
      property: "#ffffff",
      type: "#ffc799",
      string: "#99ffe4",
      number: "#ffc799",
      constant: "#ffc799",
      operator: "#a0a0a0",
      tag: "#a0a0a0",
      attribute: "#ffc799",
      comment: "#8b8b8b",
      punctuation: "#a0a0a0",
    },
  },
];

export const LIGHT_PRESETS: ThemePreset[] = [
  {
    id: "default-light",
    family: "default",
    name: "Default Light",
    kind: "light",
    background: "#ffffff",
    foreground: "#1f2329",
    accent: "#2f6fe0",
    panel: "#f5f6f8",
    muted: "#8a909c",
    hues: defaultLightHues,
    syntax: syntaxFrom(defaultLightHues, "#8a909c", "#5c6370", {
      keyword: "#8348d6",
      property: "#1f5fbf",
      type: "#9a6700",
      string: "#2f8a4c",
      tag: "#c0392b",
    }),
  },
  {
    id: "catppuccin-light",
    family: "catppuccin",
    name: "Catppuccin",
    kind: "light",
    background: "#eff1f5",
    foreground: "#4c4f69",
    accent: "#8839ef",
    panel: "#e6e9ef",
    muted: "#9ca0b0",
    hues: catppuccinLatte,
    syntax: syntaxFrom(catppuccinLatte, "#9ca0b0", "#7c7f93", {
      property: "#1e66f5",
      operator: "#04a5e5",
      tag: "#1e66f5",
      attribute: "#df8e1d",
    }),
  },
  {
    id: "everforest-light",
    family: "everforest",
    name: "Everforest",
    kind: "light",
    background: "#fdf6e3",
    foreground: "#5c6a72",
    accent: "#8da101",
    panel: "#f4f0d9",
    muted: "#a6b0a0",
    hues: everforestLight,
    syntax: syntaxFrom(everforestLight, "#939f91", "#829181", {
      keyword: "#f85552",
      func: "#8da101",
      property: "#3a94c5",
      type: "#dfa000",
      string: "#35a77c",
      number: "#df69ba",
      constant: "#df69ba",
      operator: "#f57d26",
      tag: "#f57d26",
      attribute: "#dfa000",
    }),
  },
  {
    id: "gruvbox-light",
    family: "gruvbox",
    name: "Gruvbox Material",
    kind: "light",
    background: "#fbf1c7",
    foreground: "#654735",
    accent: "#6c782e",
    panel: "#f2e5bc",
    muted: "#a89984",
    hues: gruvboxLight,
    syntax: syntaxFrom(gruvboxLight, "#928374", "#7c6f64", {
      keyword: "#c14a4a",
      func: "#6c782e",
      property: "#45707a",
      type: "#b47109",
      string: "#b47109",
      number: "#945e80",
      constant: "#945e80",
      operator: "#c35e0a",
      tag: "#c35e0a",
      attribute: "#6c782e",
    }),
  },
  {
    id: "one-light",
    family: "one",
    name: "One Light",
    kind: "light",
    background: "#fafafa",
    foreground: "#383a42",
    accent: "#4078f2",
    panel: "#f0f0f1",
    muted: "#a0a1a7",
    hues: oneLight,
    syntax: syntaxFrom(oneLight, "#a0a1a7", "#383a42", {
      property: "#e45649",
      attribute: "#986801",
    }),
  },
  {
    id: "tokyo-night-day",
    family: "tokyo-night",
    name: "Tokyo Night Day",
    kind: "light",
    background: "#e1e2e7",
    foreground: "#3760bf",
    accent: "#2e7de9",
    panel: "#d0d5e3",
    muted: "#848cb5",
    hues: tokyoDay,
    syntax: syntaxFrom(tokyoDay, "#848cb5", "#6172b0", {
      keyword: "#9854f1",
      property: "#118c74",
      type: "#188092",
      operator: "#006a83",
      tag: "#f52a65",
      attribute: "#9854f1",
    }),
  },
  {
    id: "solarized-light",
    family: "solarized",
    name: "Solarized Light",
    kind: "light",
    background: "#fdf6e3",
    foreground: "#586e75",
    accent: "#268bd2",
    panel: "#eee8d5",
    muted: "#93a1a1",
    hues: solarized,
    syntax: syntaxFrom(solarized, "#93a1a1", "#657b83", {
      keyword: "#859900",
      func: "#268bd2",
      property: "#268bd2",
      type: "#b58900",
      string: "#2aa198",
      number: "#d33682",
      constant: "#cb4b16",
      operator: "#859900",
      tag: "#268bd2",
      attribute: "#657b83",
    }),
  },
];

export const ALL_PRESETS = [...DARK_PRESETS, ...LIGHT_PRESETS];

export interface ThemeFamily {
  id: string;
  name: string;
  dark?: ThemePreset;
  light?: ThemePreset;
}

const FAMILY_NAMES: Record<string, string> = {
  default: "Scarp Default",
  catppuccin: "Catppuccin",
  dracula: "Dracula",
  everforest: "Everforest",
  gruvbox: "Gruvbox Material",
  monokai: "Monokai",
  nord: "Nord",
  one: "One (Dark Pro / Light)",
  "tokyo-night": "Tokyo Night",
  solarized: "Solarized",
  vesper: "Vesper",
};

/** Each built-in family's own icon pack, applied while the user has not
 *  picked one in Settings. */
export const FAMILY_ICON_PACKS: Record<string, string> = {
  default: "line",
  catppuccin: "bubble",
  dracula: "tiles",
  everforest: "bubble",
  gruvbox: "bauhaus",
  monokai: "tiles",
  nord: "line",
  one: "line",
  "tokyo-night": "tiles",
  solarized: "bauhaus",
  vesper: "line",
};

for (const p of ALL_PRESETS) p.iconPack = FAMILY_ICON_PACKS[p.family];

/** Built-in themes as the user picks them: one entry per family, with its
 *  variants. Custom themes are added by the theme registry. */
export const THEME_FAMILIES: ThemeFamily[] = Object.keys(FAMILY_NAMES).map((id) => ({
  id,
  name: FAMILY_NAMES[id],
  dark: DARK_PRESETS.find((p) => p.family === id),
  light: LIGHT_PRESETS.find((p) => p.family === id),
}));

/** Built-in preset by id; the default of that kind when unknown. Use the
 *  theme registry's `find` to include custom themes. */
export function findPreset(id: string, kind: ThemeKind): ThemePreset {
  const list = kind === "dark" ? DARK_PRESETS : LIGHT_PRESETS;
  return list.find((p) => p.id === id) ?? list[0];
}
