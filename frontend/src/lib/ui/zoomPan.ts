// Pure zoom/pan math shared by the diagram, image and markdown-diagram viewers.
//
// Coordinates: the zoomed content is centered in its viewport and transformed
// with `translate(panX, panY) scale(zoom)` around its center, so a content
// point p (relative to the content center) lands on screen at pan + zoom * p,
// measured from the viewport center.

export interface ZoomView {
  zoom: number;
  panX: number;
  panY: number;
}

export interface ZoomLimits {
  min: number;
  max: number;
}

export function clampZoom(zoom: number, limits: ZoomLimits): number {
  if (!Number.isFinite(zoom)) return limits.min;
  return Math.min(limits.max, Math.max(limits.min, zoom));
}

/**
 * Zoom to `nextZoom` keeping the content point under (cx, cy) in place.
 * cx/cy are relative to the viewport center.
 */
export function zoomAt(
  view: ZoomView,
  nextZoom: number,
  cx: number,
  cy: number,
  limits: ZoomLimits,
): ZoomView {
  const zoom = clampZoom(nextZoom, limits);
  if (view.zoom <= 0) return { zoom, panX: view.panX, panY: view.panY };
  const k = zoom / view.zoom;
  return {
    zoom,
    panX: cx - (cx - view.panX) * k,
    panY: cy - (cy - view.panY) * k,
  };
}

export type WheelAction =
  { kind: "zoom"; factor: number } | { kind: "pan"; dx: number; dy: number } | { kind: "none" };

export interface WheelLike {
  deltaX: number;
  deltaY: number;
  deltaMode: number;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
}

const LINE_PX = 16;
const PAGE_PX = 400;
// Pinch deltas are a few pixels per event, a mouse wheel notch is ~100:
// exp() keeps both smooth and symmetric (in then out returns to the start).
const ZOOM_SENSITIVITY = 0.01;
const MAX_STEP = 2;

/**
 * Decide what a wheel event means for a zoomable canvas.
 * - Trackpad pinch arrives as ctrl+wheel (Chromium/WebKit) and zooms.
 * - Cmd+wheel zooms too (mouse users).
 * - Anything else is a two-finger scroll / wheel and pans the canvas.
 */
export function wheelAction(e: WheelLike): WheelAction {
  const unit = e.deltaMode === 1 ? LINE_PX : e.deltaMode === 2 ? PAGE_PX : 1;
  const dx = e.deltaX * unit;
  const dy = e.deltaY * unit;
  if (e.ctrlKey || e.metaKey) {
    if (dy === 0) return { kind: "none" };
    const factor = Math.exp(-dy * ZOOM_SENSITIVITY);
    return { kind: "zoom", factor: Math.min(MAX_STEP, Math.max(1 / MAX_STEP, factor)) };
  }
  if (dx === 0 && dy === 0) return { kind: "none" };
  // Shift+wheel on a mouse scrolls sideways.
  if (e.shiftKey && dx === 0) return { kind: "pan", dx: -dy, dy: 0 };
  return { kind: "pan", dx: -dx, dy: -dy };
}

export type ZoomKey = "in" | "out" | "fit";

/** Cmd/Ctrl + = / + / - / 0 → zoom command, else null. */
export function zoomKey(e: {
  key: string;
  metaKey: boolean;
  ctrlKey: boolean;
  altKey: boolean;
}): ZoomKey | null {
  if (!(e.metaKey || e.ctrlKey) || e.altKey) return null;
  if (e.key === "=" || e.key === "+") return "in";
  if (e.key === "-" || e.key === "_") return "out";
  if (e.key === "0") return "fit";
  return null;
}

/** Zoom factor for one keyboard / toolbar step. */
export const ZOOM_STEP = 1.2;

/** One zoom step around the viewport center (toolbar buttons, Cmd+= / Cmd+-). */
export function stepZoom(view: ZoomView, dir: 1 | -1, limits: ZoomLimits): ZoomView {
  return zoomAt(view, view.zoom * (dir > 0 ? ZOOM_STEP : 1 / ZOOM_STEP), 0, 0, limits);
}
