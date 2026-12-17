import { Events, Window } from "@wailsio/runtime";

/**
 * Follows whether the main window is in full screen: the state now, then every change
 * the backend reports (window:fullscreen, sent as macOS starts entering or leaving it).
 * Returns the function that stops following.
 */
export function trackFullscreen(set: (fullscreen: boolean) => void): () => void {
  let changed = false;
  const off = Events.On("window:fullscreen", (ev: { data?: boolean }) => {
    changed = true;
    set(!!ev.data);
  });
  // The first answer must not undo an event that arrived while it was on its way.
  Window.IsFullscreen()
    .then((v) => {
      if (!changed) set(v);
    })
    .catch(() => {});
  return off;
}
