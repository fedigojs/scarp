# Color Themes and Icon Packs

Scarp loads color themes and icon packs from plain files. No code runs: a theme is one JSON file, an icon pack is a folder with a manifest and SVG files. Both folders are watched, so a saved change shows up right away.

| What         | Folder                                                |
| ------------ | ----------------------------------------------------- |
| Color themes | `<ConfigDir>/scarp/themes/*.json`                     |
| Icon packs   | `<ConfigDir>/scarp/icons/<pack>/manifest.json` + SVGs |

`<ConfigDir>` is `~/Library/Application Support` on macOS and `~/.config` on Linux. **Settings → Appearance → Open Themes Folder / Open Icons Folder** creates the folder and opens it.

A file that cannot be used is skipped. Its problem (file, line and field) is shown in Settings → Appearance and once as a notification.

## Color themes

One file holds a theme with a dark variant, a light variant, or both. The file name (lower case, without `.json`) is the theme's id.

```json
{
  "name": "Harbor",
  "iconPack": "tiles",
  "dark": {
    "background": "#161b22",
    "foreground": "#d5dae1",
    "accent": "#4ea1e6",
    "panel": "#12161c",
    "muted": "#7d8794",
    "colors": {
      "red": "#e5626b",
      "orange": "#e0955a",
      "yellow": "#dcb862",
      "green": "#5cbf86",
      "cyan": "#5dbfc9",
      "blue": "#5c9ef0",
      "purple": "#a88bf0"
    },
    "syntax": {
      "keyword": "#c48ff0",
      "string": "#8fd19e",
      "comment": "#6b7685"
    }
  },
  "light": {
    "background": "#f7f9fb",
    "foreground": "#243040",
    "accent": "#1f6fd1"
  }
}
```

| Key                                  | Meaning                                                                                                                                                                                                    |
| ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `name`                               | Shown in Settings. Defaults to the file name.                                                                                                                                                              |
| `extends`                            | A built-in theme to start from: `default`, `catppuccin`, `dracula`, `everforest`, `gruvbox`, `monokai`, `nord`, `one`, `tokyo-night`, `solarized`, `vesper`. Everything the file leaves out comes from it. |
| `iconPack`                           | Icon pack used with this theme while Settings → Icon Pack is on **Match Theme**: a built-in pack (`line`, `tiles`, `bubble`, `bauhaus`) or the `id` of a pack in the icons folder.                         |
| `dark`, `light`                      | The variants. At least one is required.                                                                                                                                                                    |
| `background`, `foreground`, `accent` | Required in each variant unless the theme `extends` another.                                                                                                                                               |
| `panel`, `muted`                     | Sidebar/title bar background and muted text. Derived when left out.                                                                                                                                        |
| `colors`                             | `red`, `orange`, `yellow`, `green`, `cyan`, `blue`, `purple`: status colors, terminal colors and the default syntax colors.                                                                                |
| `syntax`                             | `keyword`, `func`, `property`, `type`, `string`, `number`, `constant`, `operator`, `tag`, `attribute`, `comment`, `punctuation`. Any role left out is derived from `colors`.                               |

Colors are `#rrggbb` (or `#rgb`). Unknown keys are reported as errors, so a typo does not go unnoticed. Text colors are still checked for contrast: a color too close to the background is made lighter or darker just enough to stay readable.

A small theme that only changes the accent of Nord:

```json
{ "name": "Nord Rose", "extends": "nord", "dark": { "accent": "#e07aa0" } }
```

## Icon packs

A pack is a folder in the icons folder:

```
icons/
  my-pack/
    manifest.json
    project.svg
    git.svg
    ...
```

```json
{
  "name": "My Pack",
  "id": "my-pack",
  "grid": 24,
  "icons": {
    "project": "project.svg",
    "git": "git.svg"
  }
}
```

| Key     | Meaning                                                                      |
| ------- | ---------------------------------------------------------------------------- |
| `name`  | Shown in Settings. Defaults to the folder name.                              |
| `id`    | Used by themes in `iconPack`. Defaults to the folder name.                   |
| `grid`  | Size of the drawing grid (8–64); used as the `viewBox` when an SVG has none. |
| `icons` | Icon id → SVG file inside the pack folder.                                   |

Icons a pack leaves out are drawn from the **Line** pack, so a pack can start with a few icons.

Icon ids: `project`, `search`, `changes`, `remote`, `git`, `terminal`, `run`, `debug`, `docker`, `database`, `problems`, `activity`, `commit`, `branch`, `fetch`, `pull`, `push`, `refresh`, `collapse-all`, `expand-all`, `new-file`, `new-folder`, `back`, `forward`, `run-configs`, `notifications`, `settings`.

How to draw them:

- Use `currentColor` for strokes and fills that should follow the theme's text color. Fixed colors are allowed (they stay the same in light and dark themes, so check both).
- Icons are shown at 13–16 px. Keep details on whole grid units and strokes at least 1.5 units on a 24 grid.
- Only shapes are kept. Scripts, styles, `style` attributes, images, animation, links and any reference outside the icon itself (`url(https://…)`, `href` to other files) are removed. Masks, gradients and clip paths that point to elements inside the same SVG work.
- An SVG file may be up to 64 KB. Files must stay inside the pack folder (no `..`, no links pointing outside).

## Built-in packs

Scarp ships **Line** (the default), **Tiles**, **Bubble** and **Bauhaus**. Each built-in color theme brings one of them; **Settings → Appearance → Icon Pack** overrides that for every theme. Built-in packs live in `frontend/src/lib/icons/packs/<id>/` in the same format as above: adding a folder there adds a pack.
