/** How far (px) the pointer must travel with the button held before a press becomes a drag. */
export const DRAG_THRESHOLD = 6;

export interface PressStart {
  x: number;
  y: number;
}

/**
 * What a pointer move means for a press on a reorderable toolbar button.
 *
 * "cancel": the primary button is no longer held. The release never reached us
 * (it happened over the window's drag region, outside the window, or something
 * stopped it), so the press is stale and must end. Without this, plain hovering
 * after such a press dragged the button around and swallowed the next click.
 * "wait": still a click, the pointer has not moved far enough.
 * "drag": the user is dragging the button.
 */
export function reorderMoveAction(
  press: PressStart,
  move: { clientX: number; clientY: number; buttons: number },
): "cancel" | "wait" | "drag" {
  if ((move.buttons & 1) === 0) return "cancel";
  if (Math.hypot(move.clientX - press.x, move.clientY - press.y) < DRAG_THRESHOLD) return "wait";
  return "drag";
}
