/**
 * One confirmation dialog for every destructive action in Scarp.
 *
 * Anything that deletes, drops, discards, resets or clears user data must
 * `await confirmDelete({...})` first and stop when it resolves to false.
 * The dialog is rendered once by ConfirmDialog.svelte (mounted in App.svelte);
 * Cancel has the focus by default, so Enter or Escape never destroys anything.
 */

export interface ConfirmRequest {
  /** Dialog title, e.g. "Delete Branch". */
  title: string;
  /** What exactly is removed, in one or two sentences. */
  message: string;
  /** Names of the things removed (files, branches, ...), shown as a list. */
  items?: string[];
  /** Extra line under the list, e.g. "This cannot be undone." */
  detail?: string;
  /** Label of the danger button. Defaults to "Delete". */
  confirmLabel?: string;
}

interface Pending extends ConfirmRequest {
  resolve: (ok: boolean) => void;
}

class ConfirmState {
  current = $state<Pending | null>(null);
  private queue: Pending[] = [];

  ask(req: ConfirmRequest): Promise<boolean> {
    return new Promise((resolve) => {
      const p: Pending = { ...req, resolve };
      if (this.current) this.queue.push(p);
      else this.current = p;
    });
  }

  answer(ok: boolean) {
    const p = this.current;
    if (!p) return;
    this.current = this.queue.shift() ?? null;
    p.resolve(ok);
  }
}

export const confirmState = new ConfirmState();

/** Asks the user to confirm a destructive action. Resolves to true only on an explicit click on the danger button. */
export function confirmDelete(req: ConfirmRequest): Promise<boolean> {
  return confirmState.ask(req);
}

/** "3 files" / "1 file". */
export function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}
