import { describe, expect, it } from "vitest";
import { buildCustomThemes, type ThemeFile } from "../src/lib/theme/registry.svelte";
import { THEME_FAMILIES } from "../src/lib/theme/presets";

// Theme files from the user's themes folder become presets. A file that only
// tweaks a built-in theme must keep that theme's hand-tuned colors.
describe("custom themes", () => {
  const nordDark = THEME_FAMILIES.find((f) => f.id === "nord")!.dark!;

  it("keeps the base theme's palette when only the accent changes", () => {
    const errors: { file: string; message: string }[] = [];
    const [p] = buildCustomThemes(
      [
        {
          id: "my-nord",
          name: "My Nord",
          file: "my-nord.json",
          extends: "nord",
          dark: { accent: "#ff00aa", colors: {}, syntax: {} },
        },
      ],
      errors,
    );
    expect(errors).toEqual([]);
    expect(p.accent).toBe("#ff00aa");
    expect(p.syntax).toEqual(nordDark.syntax);
    expect(p.panel).toBe(nordDark.panel);
    expect(p.iconPack).toBe(nordDark.iconPack);
  });

  it("derives syntax from its own colors and reports an unknown base", () => {
    const errors: { file: string; message: string }[] = [];
    const files: ThemeFile[] = [
      {
        id: "sea",
        name: "Sea",
        file: "sea.json",
        iconPack: "tiles",
        light: {
          background: "#f4f8fb",
          foreground: "#203040",
          accent: "#0070c0",
          colors: { purple: "#7a3db8" },
          syntax: { string: "#2a7a2a" },
        },
      },
      { id: "x", name: "X", file: "x.json", extends: "nope", dark: { colors: {}, syntax: {} } },
    ];
    const out = buildCustomThemes(files, errors);
    expect(out).toHaveLength(1);
    expect(out[0].id).toBe("custom:sea-light");
    expect(out[0].syntax.keyword).toBe("#7a3db8");
    expect(out[0].syntax.string).toBe("#2a7a2a");
    expect(out[0].iconPack).toBe("tiles");
    expect(errors[0].message).toContain('extends "nope"');
  });
});
