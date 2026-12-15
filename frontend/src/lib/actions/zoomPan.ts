import {
  stepZoom,
  wheelAction,
  zoomAt,
  zoomKey,
  type ZoomLimits,
  type ZoomView,
} from "../ui/zoomPan";

export interface ZoomPanOptions {
  getView: () => ZoomView;
  setView: (view: ZoomView) => void;
  limits: ZoomLimits;
  /** Fit content to the viewport (Cmd+0, double-click when already at 100%). */
  fit: () => void;
}

// WebKit (macOS) reports trackpad pinch as non-standard GestureEvents.
interface GestureLike extends UIEvent {
  scale: number;
  clientX: number;
  clientY: number;
}

/**
 * Trackpad-friendly zoom & pan for a viewport element:
 * pinch zooms at the fingers, two-finger scroll pans, Cmd+wheel zooms,
 * double-click toggles 100% / fit, and Cmd+= / Cmd+- / Cmd+0 zoom the
 * canvas (instead of the whole UI) while the pointer is over it or it has focus.
 * Mouse drag panning stays in the component.
 */
export function zoomPan(node: HTMLElement, initial: ZoomPanOptions) {
  let opts = initial;
  let hovered = false;
  let gestureBase: number | null = null;

  function fromCenter(clientX: number, clientY: number): [number, number] {
    const r = node.getBoundingClientRect();
    return [clientX - (r.left + r.width / 2), clientY - (r.top + r.height / 2)];
  }

  function onWheel(e: WheelEvent) {
    const action = wheelAction(e);
    if (action.kind === "none") return;
    e.preventDefault();
    const view = opts.getView();
    if (action.kind === "zoom") {
      // WebKit may send ctrl+wheel alongside gesture events for the same pinch.
      if (gestureBase !== null) return;
      const [cx, cy] = fromCenter(e.clientX, e.clientY);
      opts.setView(zoomAt(view, view.zoom * action.factor, cx, cy, opts.limits));
    } else {
      opts.setView({ zoom: view.zoom, panX: view.panX + action.dx, panY: view.panY + action.dy });
    }
  }

  function onGestureStart(e: Event) {
    e.preventDefault();
    gestureBase = opts.getView().zoom;
  }

  function onGestureChange(e: Event) {
    e.preventDefault();
    if (gestureBase === null) return;
    const g = e as GestureLike;
    if (!Number.isFinite(g.scale) || g.scale <= 0) return;
    const [cx, cy] = fromCenter(g.clientX, g.clientY);
    opts.setView(zoomAt(opts.getView(), gestureBase * g.scale, cx, cy, opts.limits));
  }

  function onGestureEnd(e: Event) {
    e.preventDefault();
    gestureBase = null;
  }

  function onDblClick(e: MouseEvent) {
    const view = opts.getView();
    if (Math.abs(view.zoom - 1) < 0.01) {
      opts.fit();
    } else {
      const [cx, cy] = fromCenter(e.clientX, e.clientY);
      opts.setView(zoomAt(view, 1, cx, cy, opts.limits));
    }
  }

  function onKeyDown(e: KeyboardEvent) {
    if (!hovered && !node.contains(document.activeElement)) return;
    if (!node.isConnected || node.getClientRects().length === 0) return;
    const key = zoomKey(e);
    if (!key) return;
    // Capture phase on window: runs before the app-wide UI scale shortcut.
    e.preventDefault();
    e.stopImmediatePropagation();
    if (key === "fit") opts.fit();
    else opts.setView(stepZoom(opts.getView(), key === "in" ? 1 : -1, opts.limits));
  }

  const onEnter = () => (hovered = true);
  const onLeave = () => (hovered = false);

  node.addEventListener("wheel", onWheel, { passive: false });
  node.addEventListener("gesturestart", onGestureStart);
  node.addEventListener("gesturechange", onGestureChange);
  node.addEventListener("gestureend", onGestureEnd);
  node.addEventListener("dblclick", onDblClick);
  node.addEventListener("pointerenter", onEnter);
  node.addEventListener("pointerleave", onLeave);
  window.addEventListener("keydown", onKeyDown, true);

  return {
    update(next: ZoomPanOptions) {
      opts = next;
    },
    destroy() {
      node.removeEventListener("wheel", onWheel);
      node.removeEventListener("gesturestart", onGestureStart);
      node.removeEventListener("gesturechange", onGestureChange);
      node.removeEventListener("gestureend", onGestureEnd);
      node.removeEventListener("dblclick", onDblClick);
      node.removeEventListener("pointerenter", onEnter);
      node.removeEventListener("pointerleave", onLeave);
      window.removeEventListener("keydown", onKeyDown, true);
    },
  };
}
