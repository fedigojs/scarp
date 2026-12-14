/**
 * Rules for editor tabs with unsaved changes: what auto-save may write, and what must happen
 * before tabs are closed (tab close, project close, quit) so edits are never dropped silently.
 */

export interface UnsavedTab {
  dirty: boolean;
  isBinary: boolean;
  remoteHost?: string;
  externalChange: boolean;
}

/**
 * Whether an automatic save (idle timer, focus loss, close) may write this tab. Never for SSH
 * files (half-edited server configs), and never when the file changed on disk while the tab had
 * unsaved edits: that would silently overwrite someone else's change. The user decides then
 * (Reload / Overwrite banner, or an explicit save).
 */
export function canAutoSave(tab: UnsavedTab): boolean {
  return tab.dirty && !tab.isBinary && !tab.remoteHost && !tab.externalChange;
}

export interface SettleOptions<T> {
  /** The auto-save setting: save local tabs instead of asking. */
  autoSave: boolean;
  /** Saves one tab; resolves true when it was written. */
  save: (tab: T) => Promise<boolean>;
  /** Asks whether the remaining unsaved tabs may be dropped; resolves true to go on. */
  confirmDiscard: (unsaved: T[]) => Promise<boolean>;
}

/**
 * Makes sure closing `tabs` loses nothing without the user's OK: tabs auto-save may write are
 * saved, and if any unsaved tab is left (SSH files, auto-save off, a save that failed, a file
 * changed on disk) the user is asked once for all of them. Resolves true when closing may go on.
 */
export async function settleUnsavedTabs<T extends UnsavedTab>(
  tabs: T[],
  opts: SettleOptions<T>,
): Promise<boolean> {
  const left: T[] = [];
  for (const tab of tabs) {
    if (!tab.dirty || tab.isBinary) continue;
    if (opts.autoSave && canAutoSave(tab) && (await opts.save(tab)) && !tab.dirty) continue;
    left.push(tab);
  }
  if (left.length === 0) return true;
  return opts.confirmDiscard(left);
}
