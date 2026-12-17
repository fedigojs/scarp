// @vitest-environment jsdom
import { flushSync } from "svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// Customizable Toolbars: right click hides a button, hidden buttons stay hidden, and none
// of it happens while the setting is off.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

const { ide } = await import("../src/lib/state/ide.svelte");
const { reorderable } = await import("../src/lib/actions/reorderable.svelte");
const { toolbarUi } = await import("../src/lib/state/toolbarMenu.svelte");

let node: HTMLElement;
let stop: () => void;

function mount() {
  node = document.createElement("div");
  node.innerHTML = `
    <button data-rid="a" title="Alpha (⌘A)"></button>
    <span data-rid="sep" aria-hidden="true"></span>
    <button data-rid="b" title="Beta"></button>`;
  document.body.append(node);
  stop = $effect.root(() => {
    const action = reorderable(node, { bar: "testBar", title: "Test" });
    return () => action?.destroy?.();
  });
  flushSync();
}

const el = (rid: string) => node.querySelector<HTMLElement>(`[data-rid="${rid}"]`)!;

function rightClick(target: HTMLElement) {
  const ev = new MouseEvent("contextmenu", { bubbles: true, cancelable: true });
  target.dispatchEvent(ev);
  return ev;
}

beforeEach(() => {
  toolbarUi.menu = null;
  ide.settings = { ...ide.settings, toolbarCustomize: true, toolbarHidden: {} };
  vi.spyOn(ide, "saveSettings").mockImplementation(async (patch) => {
    ide.settings = { ...ide.settings, ...patch };
  });
  mount();
});

afterEach(() => {
  stop();
  node.remove();
  vi.restoreAllMocks();
});

describe("hiding toolbar buttons", () => {
  it("right click on a button offers to hide it, and hiding sticks", async () => {
    const ev = rightClick(el("a"));
    expect(ev.defaultPrevented).toBe(true);
    const hide = toolbarUi.menu!.items.find((i) => i.label === 'Hide "Alpha"');
    expect(hide).toBeTruthy();
    hide!.action!();
    await Promise.resolve();
    flushSync();
    expect(ide.settings.toolbarHidden).toEqual({ testBar: ["a"] });
    expect(el("a").classList.contains("tb-hidden")).toBe(true);
    // The separator would now lead the toolbar, so it goes too.
    expect(el("sep").classList.contains("tb-hidden")).toBe(true);
    expect(el("b").classList.contains("tb-hidden")).toBe(false);
  });

  it("right click on empty space offers Toolbar Settings only", () => {
    rightClick(node);
    expect(toolbarUi.menu!.items.map((i) => i.label)).toEqual(["Toolbar Settings…"]);
    toolbarUi.menu!.items[0].action!();
    expect(toolbarUi.settings!.sections[0].items).toEqual([
      { id: "a", label: "Alpha" },
      { id: "b", label: "Beta" },
    ]);
  });

  it("with the setting off, the menu is the page's and every button shows", () => {
    ide.settings = { ...ide.settings, toolbarHidden: { testBar: ["a"] }, toolbarCustomize: false };
    flushSync();
    expect(el("a").classList.contains("tb-hidden")).toBe(false);
    const ev = rightClick(el("a"));
    expect(ev.defaultPrevented).toBe(false);
    expect(toolbarUi.menu).toBeNull();
  });
});
