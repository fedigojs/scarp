// @vitest-environment jsdom
import { flushSync, mount, unmount } from "svelte";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../src/lib/state/ide.svelte", () => ({ ide: { notify: vi.fn() } }));

import TableGrid from "../src/lib/editor/TableGrid.svelte";

// jsdom has no layout, so the grid sees an area of 0 × 0.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

let grid: ReturnType<typeof mount> | null = null;

function show(rows: string[][], headerRow: boolean) {
  grid = mount(TableGrid, { target: document.body, props: { rows, headerRow } });
  flushSync();
}

function press(key: string, code: string, opts: KeyboardEventInit = {}) {
  document
    .querySelector(".scroll")!
    .dispatchEvent(new KeyboardEvent("keydown", { key, code, bubbles: true, ...opts }));
  flushSync();
}

afterEach(() => {
  if (grid) void unmount(grid);
  grid = null;
});

describe("TableGrid", () => {
  it("copies the filtered rows, not the ones the filter hid", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    show(
      [
        ["id", "s"],
        ["1", "ok"],
        ["2", "missing"],
        ["3", "ok"],
        ["4", "missing"],
      ],
      true,
    );

    const filter = document.querySelector<HTMLInputElement>(".filter")!;
    filter.value = "missing";
    filter.dispatchEvent(new Event("input", { bubbles: true }));
    flushSync();
    press("a", "KeyA", { metaKey: true });
    press("c", "KeyC", { metaKey: true });

    expect(writeText).toHaveBeenCalledWith("2\tmissing\n4\tmissing");
  });

  it("keeps only the rows on screen in the page", () => {
    show(
      Array.from({ length: 100_000 }, (_, i) => [String(i)]),
      false,
    );
    expect(document.querySelectorAll(".body").length).toBeLessThan(100);
  });
});
