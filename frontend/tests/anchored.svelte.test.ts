// @vitest-environment jsdom
import { flushSync, mount, unmount } from "svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// Popovers opened from narrow panels stay fully inside the window: the helper details were cut
// off by the sidebar on the left and hidden under the bottom panel.

vi.mock("@wailsio/runtime", () => {
  const ok = () => Object.assign(Promise.resolve(null), { cancel: () => {} });
  return {
    Call: { ByID: () => ok() },
    CancellablePromise: Promise,
    Create: new Proxy({}, { get: () => () => (v: unknown) => v }),
    Events: { On: () => () => {}, Emit: () => {} },
  };
});

const { placeAnchored } = await import("../src/lib/actions/anchored");
const { ide } = await import("../src/lib/state/ide.svelte");
const { default: RemoteHelperChip } = await import("../src/lib/components/RemoteHelperChip.svelte");

const viewport = { width: 1200, height: 800 };
const chip = { left: 106, top: 100, bottom: 118 };

describe("placeAnchored", () => {
  it("opens to the right from a chip near the left edge", () => {
    const p = placeAnchored(chip, { width: 268, height: 400 }, viewport);
    expect(p).toEqual({ left: 106, top: 122, maxHeight: 672 });
  });

  it("moves left when the panel is docked at the right edge", () => {
    const p = placeAnchored({ ...chip, left: 1100 }, { width: 380, height: 200 }, viewport);
    expect(p.left + 380).toBeLessThanOrEqual(viewport.width);
  });

  it("limits the height in a short window instead of running off the bottom", () => {
    const p = placeAnchored(chip, { width: 268, height: 600 }, { width: 1200, height: 400 });
    expect(p.top).toBe(122);
    expect(p.top + p.maxHeight).toBeLessThanOrEqual(400);
  });

  it("opens above an anchor at the bottom of the window", () => {
    const bar = { left: 20, top: 780, bottom: 800 };
    const p = placeAnchored(bar, { width: 260, height: 300 }, viewport);
    expect(p.top + 300).toBe(776);
    // Taller than the limit: still ends right above the anchor and starts inside the window.
    const tall = placeAnchored(bar, { width: 260, height: 2000 }, viewport, 560);
    expect(tall.maxHeight).toBe(560);
    expect(tall.top).toBe(776 - 560);
  });

  it("keeps the left side visible when the window is narrower than the popover", () => {
    const p = placeAnchored(chip, { width: 268, height: 100 }, { width: 200, height: 800 });
    expect(p.left).toBe(6);
  });
});

describe("helper details popover", () => {
  let host: HTMLElement;
  let app: Record<string, unknown>;
  let contentHeight: number;
  let resized: () => void;

  const popover = () => host.querySelector<HTMLElement>(".popover");

  beforeEach(() => {
    contentHeight = 300;
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(cb: () => void) {
          resized = cb;
        }
        observe() {}
        disconnect() {}
      },
    );
    vi.stubGlobal("innerWidth", 1200);
    vi.stubGlobal("innerHeight", 800);
    vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(268);
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(() => contentHeight);
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(
      new DOMRect(106, 100, 60, 18),
    );
    vi.spyOn(ide, "refreshHelperStatus").mockResolvedValue(undefined as never);
    ide.helperStatuses = { srv: { state: "running" } as never };

    // The sidebar clips everything that is not positioned against the window.
    host = document.createElement("div");
    host.style.overflow = "hidden";
    document.body.append(host);
    app = mount(RemoteHelperChip, { target: host, props: { host: "srv" } });
    flushSync();
    host.querySelector<HTMLElement>(".chip")!.click();
    flushSync();
  });

  afterEach(() => {
    void unmount(app);
    host.remove();
    ide.helperStatuses = {};
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("is positioned against the window, not the sidebar", () => {
    expect(popover()!.style.position).toBe("fixed");
    expect(popover()!.style.left).toBe("106px");
    expect(popover()!.style.top).toBe("122px");
  });

  it("follows the window height, also after its content has grown", () => {
    contentHeight = 1500;
    resized();
    expect(popover()!.style.maxHeight).toBe("672px");
    vi.stubGlobal("innerHeight", 400);
    window.dispatchEvent(new Event("resize"));
    expect(popover()!.style.maxHeight).toBe("272px");
    expect(popover()!.style.overflowY).toBe("auto");
  });

  it("closes on Escape before a focused terminal gets the key", () => {
    const terminal = document.createElement("textarea");
    const onKey = vi.fn((e: Event) => e.stopPropagation());
    terminal.addEventListener("keydown", onKey);
    host.append(terminal);
    const esc = () =>
      terminal.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    esc();
    flushSync();
    expect(popover()).toBeNull();
    expect(onKey).not.toHaveBeenCalled();
    esc();
    expect(onKey).toHaveBeenCalledOnce();
  });

  it("closes on a click outside", () => {
    host.querySelector<HTMLElement>(".backdrop")!.click();
    flushSync();
    expect(popover()).toBeNull();
  });
});
