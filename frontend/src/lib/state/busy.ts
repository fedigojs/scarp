/**
 * Per-project "git operation running" counts. Each git action in the store calls begin()
 * before it starts and end() in its finally block.
 *
 * Counts, not a flag: two overlapping operations in one project (a pull started while a push
 * is still running) stay busy until both are done. Keyed by project: a long push in one project
 * must not disable git buttons, status polling and auto-fetch in every other open project.
 */
export class BusyCounts {
  /** Pass a reactive ($state) record to make busy() reactive. */
  constructor(private readonly counts: Record<string, number> = {}) {}

  begin(key: string | null | undefined): void {
    if (!key) return;
    this.counts[key] = (this.counts[key] ?? 0) + 1;
  }

  end(key: string | null | undefined): void {
    if (!key) return;
    const n = (this.counts[key] ?? 0) - 1;
    if (n > 0) this.counts[key] = n;
    else delete this.counts[key];
  }

  busy(key: string | null | undefined): boolean {
    return !!key && (this.counts[key] ?? 0) > 0;
  }
}

/** A cancellable call, as Wails bindings return them. */
export interface Cancellable<T> extends PromiseLike<T> {
  cancel?: (cause?: unknown) => unknown;
}

/**
 * LatestCall keeps only the newest of a series of calls (a search re-run on every keystroke).
 * Starting a call cancels the one before it, so the backend stops working on it, and run()
 * resolves { stale: true } for any call that was superseded, so an older, slower answer can
 * never overwrite a newer one.
 */
export class LatestCall {
  private seq = 0;
  private pending: Cancellable<unknown> | null = null;

  async run<T>(start: () => Cancellable<T>): Promise<{ stale: true } | { stale: false; value: T }> {
    this.cancel();
    const seq = ++this.seq;
    const call = start();
    this.pending = call;
    try {
      const value = await call;
      if (seq !== this.seq) return { stale: true };
      return { stale: false, value };
    } catch (err) {
      if (seq !== this.seq) return { stale: true };
      throw err;
    } finally {
      if (this.pending === call) this.pending = null;
    }
  }

  /** Cancels the call in flight, if any; its run() resolves as stale. */
  cancel(): void {
    const p = this.pending;
    if (p) {
      this.seq++;
      this.pending = null;
      try {
        p.cancel?.();
      } catch {
        // already settled
      }
    }
  }
}
