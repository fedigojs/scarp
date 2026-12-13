// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import { sortableTabs } from "../src/lib/actions/sortableTabs";

function bar() {
  const node = document.createElement("div");
  for (const id of ["a", "b", "c"]) {
    const t = document.createElement("div");
    t.dataset.sortId = id;
    t.textContent = id;
    node.appendChild(t);
  }
  document.body.appendChild(node);
  return node;
}

function pointer(target: EventTarget, type: string, x: number) {
  target.dispatchEvent(new MouseEvent(type, { bubbles: true, button: 0, clientX: x, clientY: 5 }));
}

describe("sortable tabs", () => {
  // The lifted copy lives on <body>; a drag that ends any way must not leave it behind.
  it("removes the dragged copy on drop and on Escape", () => {
    const node = bar();
    const onMove = vi.fn();
    const action = sortableTabs(node, { isPinned: () => false, onMove });
    const tab = node.children[0];

    pointer(tab, "pointerdown", 0);
    pointer(window, "pointermove", 30);
    expect(document.querySelectorAll(".sort-ghost")).toHaveLength(1);
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(document.querySelectorAll(".sort-ghost")).toHaveLength(0);
    expect(tab.classList.contains("sort-dragging")).toBe(false);
    expect(onMove).not.toHaveBeenCalled();

    pointer(tab, "pointerdown", 0);
    pointer(window, "pointermove", 30);
    pointer(window, "pointerup", 30);
    expect(document.querySelectorAll(".sort-ghost")).toHaveLength(0);

    action?.destroy?.();
    node.remove();
  });
});
