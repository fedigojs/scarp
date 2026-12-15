import { describe, expect, it } from "vitest";
import { DRAG_THRESHOLD, reorderMoveAction } from "../src/lib/actions/reorderGesture";

const press = { x: 100, y: 10 };

describe("reorderMoveAction", () => {
  it("ends a stale press when the button is no longer held, however far the pointer went", () => {
    // The release was lost; the user is just hovering over the toolbar.
    expect(reorderMoveAction(press, { clientX: 160, clientY: 10, buttons: 0 })).toBe("cancel");
    expect(reorderMoveAction(press, { clientX: 101, clientY: 10, buttons: 0 })).toBe("cancel");
  });

  it("keeps a small jitter during a click a click", () => {
    expect(
      reorderMoveAction(press, { clientX: 100 + DRAG_THRESHOLD - 1, clientY: 10, buttons: 1 }),
    ).toBe("wait");
  });

  it("starts a drag once the held pointer travels past the threshold", () => {
    expect(
      reorderMoveAction(press, { clientX: 100 + DRAG_THRESHOLD, clientY: 10, buttons: 1 }),
    ).toBe("drag");
  });
});
