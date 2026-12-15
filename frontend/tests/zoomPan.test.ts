// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { zoomPan } from "../src/lib/actions/zoomPan";
import { wheelAction, zoomAt, zoomKey, type ZoomView } from "../src/lib/ui/zoomPan";

// Diagram / image viewers are used from a Mac trackpad only: two-finger scroll used to zoom by
// 12% per event (unusable), pinch did nothing, and Cmd+= scaled the whole UI instead.

const limits = { min: 0.1, max: 8 };
const wheel = (o: Partial<WheelEvent>) => ({
  deltaX: 0,
  deltaY: 0,
  deltaMode: 0,
  ctrlKey: false,
  metaKey: false,
  shiftKey: false,
  ...o,
});

describe("wheelAction", () => {
  it("two-finger scroll pans, never zooms", () => {
    expect(wheelAction(wheel({ deltaX: 3, deltaY: -7 }))).toEqual({ kind: "pan", dx: -3, dy: 7 });
  });

  it("pinch (ctrl+wheel) zooms, and pinching back returns to the same zoom", () => {
    const a = wheelAction(wheel({ deltaY: -4, ctrlKey: true }));
    const b = wheelAction(wheel({ deltaY: 4, ctrlKey: true }));
    expect(a.kind).toBe("zoom");
    expect(b.kind).toBe("zoom");
    if (a.kind !== "zoom" || b.kind !== "zoom") return;
    expect(a.factor).toBeGreaterThan(1);
    expect(a.factor * b.factor).toBeCloseTo(1, 10);
  });

  it("a single big mouse-wheel notch cannot jump more than 2x", () => {
    const a = wheelAction(wheel({ deltaY: -3, deltaMode: 1, metaKey: true }));
    expect(a.kind === "zoom" && a.factor).toBeLessThanOrEqual(2);
  });
});

describe("zoomAt", () => {
  it("keeps the point under the fingers in place", () => {
    const v: ZoomView = { zoom: 1.5, panX: 40, panY: -20 };
    const cx = 120;
    const cy = 80;
    const contentX = (cx - v.panX) / v.zoom;
    const contentY = (cy - v.panY) / v.zoom;
    const n = zoomAt(v, 3, cx, cy, limits);
    expect(n.panX + n.zoom * contentX).toBeCloseTo(cx, 9);
    expect(n.panY + n.zoom * contentY).toBeCloseTo(cy, 9);
  });

  it("pinching past the limit does not drift the diagram", () => {
    const v: ZoomView = { zoom: 8, panX: 10, panY: 10 };
    expect(zoomAt(v, 20, 200, 200, limits)).toEqual(v);
  });
});

describe("zoomKey", () => {
  it("maps Cmd+= / Cmd+- / Cmd+0 and ignores plain typing", () => {
    const k = (key: string, metaKey = true) =>
      zoomKey({ key, metaKey, ctrlKey: false, altKey: false });
    expect(k("=")).toBe("in");
    expect(k("+")).toBe("in");
    expect(k("-")).toBe("out");
    expect(k("0")).toBe("fit");
    expect(k("=", false)).toBeNull();
  });
});

describe("zoomPan action", () => {
  let cleanup: (() => void)[] = [];
  afterEach(() => {
    cleanup.forEach((f) => f());
    cleanup = [];
    document.body.innerHTML = "";
  });

  function mount() {
    const node = document.createElement("div");
    document.body.appendChild(node);
    // jsdom has no layout: give the node a box so it counts as visible.
    node.getBoundingClientRect = () => ({ left: 0, top: 0, width: 400, height: 300 }) as DOMRect;
    node.getClientRects = () => [node.getBoundingClientRect()] as unknown as DOMRectList;
    let view: ZoomView = { zoom: 1, panX: 0, panY: 0 };
    const fit = vi.fn();
    const action = zoomPan(node, {
      getView: () => view,
      setView: (v) => (view = v),
      limits,
      fit,
    });
    cleanup.push(() => action.destroy());
    return {
      node,
      fit,
      get view() {
        return view;
      },
    };
  }

  it("WebKit pinch gesture zooms relative to where the pinch started", () => {
    const m = mount();
    const gesture = (type: string, scale: number) => {
      const e = new Event(type, { cancelable: true }) as Event & Record<string, number>;
      Object.assign(e, { scale, clientX: 200, clientY: 150 });
      m.node.dispatchEvent(e);
      return e;
    };
    expect(gesture("gesturestart", 1).defaultPrevented).toBe(true);
    gesture("gesturechange", 1.5);
    gesture("gesturechange", 2);
    expect(m.view.zoom).toBeCloseTo(2, 9);
    // ctrl+wheel echoes of the same pinch must not double-apply.
    m.node.dispatchEvent(new WheelEvent("wheel", { deltaY: -10, ctrlKey: true, cancelable: true }));
    expect(m.view.zoom).toBeCloseTo(2, 9);
    gesture("gestureend", 2);
  });

  it("Cmd+= zooms the diagram, not the UI, only while the pointer is over it", () => {
    const m = mount();
    const appShortcut = vi.fn();
    window.addEventListener("keydown", appShortcut);
    cleanup.push(() => window.removeEventListener("keydown", appShortcut));
    const press = (key: string) =>
      document.body.dispatchEvent(
        new KeyboardEvent("keydown", { key, metaKey: true, bubbles: true }),
      );

    press("=");
    expect(appShortcut).toHaveBeenCalledTimes(1);
    expect(m.view.zoom).toBe(1);

    m.node.dispatchEvent(new Event("pointerenter"));
    press("=");
    press("0");
    expect(appShortcut).toHaveBeenCalledTimes(1);
    expect(m.view.zoom).toBeGreaterThan(1);
    expect(m.fit).toHaveBeenCalledTimes(1);

    m.node.dispatchEvent(new Event("pointerleave"));
    press("-");
    expect(appShortcut).toHaveBeenCalledTimes(2);
  });
});
