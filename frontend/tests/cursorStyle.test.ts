import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { describe, expect, it } from "vitest";

// Every change of the cursor's shape costs a synchronous round trip from the app's main
// thread to the macOS window server. On a Mac with several high-resolution displays each one
// took long enough that hover and clicks lagged, so the interface keeps the arrow over
// clickable controls. Styles use var(--cursor-action), never a literal hand cursor.

const SRC = join(import.meta.dirname, "..", "src");

function styleSources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name);
    if (e.isDirectory()) return styleSources(p);
    return /\.(svelte|css)$/.test(e.name) ? [p] : [];
  });
}

describe("cursor over controls", () => {
  it("no stylesheet sets the hand cursor directly", () => {
    const offenders = styleSources(SRC).flatMap((file) =>
      readFileSync(file, "utf8")
        .split("\n")
        .map((line, i) => ({ line, i }))
        .filter(({ line }) => /cursor:\s*pointer/.test(line))
        .map(({ i }) => `${relative(SRC, file)}:${i + 1}`),
    );
    expect(offenders).toEqual([]);
  });

  it("controls keep the arrow", () => {
    const css = readFileSync(join(SRC, "app.css"), "utf8");
    expect(css).toMatch(/--cursor-action:\s*default;/);
  });
});
