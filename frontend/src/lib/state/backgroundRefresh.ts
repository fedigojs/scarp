/**
 * Background refreshes (git polling, LSP diagnostics, file watcher events) run all the time.
 * Every value they assign to the store re-renders whatever reads it, so on a slow machine
 * a stream of "new but identical" values keeps the main thread busy and clicks wait in line.
 * These helpers keep that work proportional to what actually changed.
 */

import type { Diagnostic } from "../../../bindings/scarp/internal/lsp/models";

/** `prev` when `next` holds the same data, else `next`: assigning `prev` back notifies nobody. */
export function keepIfSame<T>(prev: T, next: T): T {
  if (prev === next) return prev;
  if (prev == null || next == null) return next;
  return JSON.stringify(prev) === JSON.stringify(next) ? prev : next;
}

/**
 * `next` with every item that equals the one under the same key in `prev` replaced by that
 * old item, or `prev` itself when nothing changed. A keyed list re-renders only the rows whose
 * item changed identity, so the Git log (hundreds of rows, each with its graph drawing) no
 * longer redraws whole after a refresh that found one new commit, or none.
 */
export function keepSameItems<T>(prev: T[], next: T[], key: (item: T) => string): T[] {
  if (prev === next) return prev;
  const old = new Map<string, T>();
  for (const item of prev) old.set(key(item), item);
  let reused = 0;
  const merged = next.map((item) => {
    const before = old.get(key(item));
    if (before !== undefined && keepIfSame(before, item) === before) {
      reused++;
      return before;
    }
    return item;
  });
  if (reused === prev.length && merged.length === prev.length) {
    for (let i = 0; i < merged.length; i++) if (merged[i] !== prev[i]) return merged;
    return prev;
  }
  return merged;
}

/**
 * The periodic git status poll runs only while the window is in front: when the user comes
 * back, the focus refresh catches up anyway.
 */
export function shouldPollGitStatus(opts: {
  hidden: boolean;
  focused: boolean;
  busy: boolean;
  remote: boolean;
  isRepo: boolean;
}): boolean {
  return !opts.hidden && opts.focused && !opts.busy && !opts.remote && opts.isRepo;
}

/** What a git status poll has to reload after it read a new `git status`. */
export type GitPollRefresh = "none" | "status" | "full";

/** How often a poll that only saw file edits still reloads branches, stashes and worktrees. */
export const FULL_GIT_REFRESH_EVERY_MS = 60_000;

interface PolledStatus {
  isRepo?: boolean;
  branch?: string;
  upstream?: string;
  headHash?: string;
  ahead?: number;
  behind?: number;
  detached?: boolean;
  state?: string;
  changes?: unknown[] | null;
}

/**
 * Picks the work for a git status poll. Editing files changes `git status` every few
 * seconds while you work, and each change used to reload branches, tags, worktrees, stashes
 * and authors: a dozen git processes and more per poll, which kept clicks waiting. When only
 * the changed files differ, nothing those views show has moved, so the poll reloads the
 * status alone; a full reload still runs at least every FULL_GIT_REFRESH_EVERY_MS, to pick
 * up what git does behind the IDE's back (a stash or worktree made in a terminal).
 */
export function gitPollRefresh(
  prev: PolledStatus | null | undefined,
  next: PolledStatus | null | undefined,
  lastFullAt: number | undefined,
  now: number,
): GitPollRefresh {
  if (keepIfSame(prev, next) === prev) return "none";
  if (!prev || !next || lastFullAt === undefined) return "full";
  if (now - lastFullAt >= FULL_GIT_REFRESH_EVERY_MS) return "full";
  const sameRefs =
    prev.isRepo === next.isRepo &&
    prev.branch === next.branch &&
    prev.upstream === next.upstream &&
    prev.headHash === next.headHash &&
    prev.ahead === next.ahead &&
    prev.behind === next.behind &&
    prev.detached === next.detached &&
    prev.state === next.state;
  return sameRefs ? "status" : "full";
}

/**
 * Runs background work one at a time per key (a project's git refresh). A call made while one
 * runs does not start a second, overlapping run: it waits for one more run after the current
 * one, with the most important of the calls made meanwhile (a full refresh beats a poll).
 * Overlapping runs used to double the git processes on every file save, and the slower,
 * older one could finish last and put back a status that was already out of date.
 */
export class SingleFlight {
  private flights = new Map<
    string,
    { next: (() => Promise<unknown>) | null; nextRank: number; done: Promise<void> }
  >();

  run(key: string, fn: () => Promise<unknown>, rank = 0): Promise<void> {
    const cur = this.flights.get(key);
    if (cur) {
      if (!cur.next || rank >= cur.nextRank) {
        cur.next = fn;
        cur.nextRank = rank;
      }
      return cur.done;
    }
    const flight = {
      next: fn as (() => Promise<unknown>) | null,
      nextRank: rank,
      done: Promise.resolve(),
    };
    this.flights.set(key, flight);
    flight.done = (async () => {
      try {
        while (flight.next) {
          const step = flight.next;
          flight.next = null;
          try {
            await step();
          } catch {
            // Each run reports its own errors; the next one still runs.
          }
        }
      } finally {
        this.flights.delete(key);
      }
    })();
    return flight.done;
  }

  busy(key: string): boolean {
    return this.flights.has(key);
  }
}

/** A live log keeps this many lines; past that it drops the oldest down to LOG_KEEP_LINES. */
export const LOG_MAX_LINES = 4000;
export const LOG_KEEP_LINES = 3000;

/** `lines` with `add` appended, trimmed to the newest LOG_KEEP_LINES once past LOG_MAX_LINES. */
export function appendLogLines(lines: string[], add: string[]): string[] {
  if (add.length === 0) return lines;
  const next = lines.concat(add);
  return next.length > LOG_MAX_LINES ? next.slice(-LOG_KEEP_LINES) : next;
}

/**
 * Collects streamed log lines and hands them over once per tick. `docker logs -f` sends one
 * event per line, hundreds in a burst (the tail on start, a chatty container); appending
 * each one copied the whole log, re-rendered it and scrolled to the end, which froze the
 * UI for most of a second while the mouse and clicks waited.
 */
export function createLogLineBatcher(
  apply: (streamId: string, lines: string[]) => void,
  schedule: (flush: () => void) => void,
) {
  let pending = new Map<string, string[]>();
  let scheduled = false;

  function flush() {
    scheduled = false;
    const batch = pending;
    pending = new Map();
    for (const [id, lines] of batch) apply(id, lines);
  }

  return {
    push(streamId: string, line: string) {
      let lines = pending.get(streamId);
      if (!lines) {
        lines = [];
        pending.set(streamId, lines);
      }
      lines.push(line);
      if (!scheduled) {
        scheduled = true;
        schedule(flush);
      }
    },
    flush,
  };
}

export interface DiagnosticsUpdate {
  workspaceRoot: string;
  filePath: string;
  diagnostics: Diagnostic[] | null | undefined;
}

/**
 * Collects `lsp:diagnostics` events and hands them over once per tick, grouped by project.
 * A language server publishes for hundreds of files in a burst (project open, save); applying
 * each event on its own copied the whole map and re-sorted every problem each time.
 */
export function createDiagnosticsBatcher(
  apply: (workspaceRoot: string, files: Map<string, Diagnostic[]>) => void,
  schedule: (flush: () => void) => void,
) {
  let pending = new Map<string, Map<string, Diagnostic[]>>();
  let scheduled = false;

  function flush() {
    scheduled = false;
    const batch = pending;
    pending = new Map();
    for (const [root, files] of batch) apply(root, files);
  }

  return {
    push(ev: DiagnosticsUpdate) {
      let files = pending.get(ev.workspaceRoot);
      if (!files) {
        files = new Map();
        pending.set(ev.workspaceRoot, files);
      }
      files.set(ev.filePath, ev.diagnostics ?? []); // the latest publish for a file wins
      if (!scheduled) {
        scheduled = true;
        schedule(flush);
      }
    },
    flush,
  };
}

/**
 * The next diagnostics map after a batch, or `current` itself when nothing changes
 * (servers publish an empty list for every clean file, again and again).
 */
export function mergeDiagnostics(
  current: Record<string, Diagnostic[]>,
  files: Map<string, Diagnostic[]>,
): Record<string, Diagnostic[]> {
  let next: Record<string, Diagnostic[]> | null = null;
  for (const [path, list] of files) {
    const prev = current[path];
    if (list.length === 0 && (!prev || prev.length === 0)) continue;
    if (prev && keepIfSame(prev, list) === prev) continue;
    next ??= { ...current };
    if (list.length === 0) delete next[path];
    else next[path] = list;
  }
  return next ?? current;
}

export interface FsChange {
  workspaceRoot: string;
  path: string;
  op: string;
}

/** One batch of file watcher events of a project, reduced to the work it needs. */
export interface FsBatch {
  /** Folders to list again, once each. */
  dirs: Set<string>;
  /** Every changed path with all the operations seen on it (an atomic save is several). */
  ops: Map<string, Set<string>>;
}

function parentDir(path: string): string {
  const p = path.replace(/\/+$/, "");
  const i = p.lastIndexOf("/");
  return i <= 0 ? "/" : p.slice(0, i);
}

/**
 * Groups watcher events by project. A build or `npm install` in an open folder produces
 * thousands of events; handling each one listed the same folder again every time.
 */
export function groupFsEvents(events: FsChange[]): Map<string, FsBatch> {
  const out = new Map<string, FsBatch>();
  for (const ev of events) {
    let b = out.get(ev.workspaceRoot);
    if (!b) {
      b = { dirs: new Set(), ops: new Map() };
      out.set(ev.workspaceRoot, b);
    }
    b.dirs.add(parentDir(ev.path));
    let ops = b.ops.get(ev.path);
    if (!ops) {
      ops = new Set();
      b.ops.set(ev.path, ops);
    }
    ops.add(ev.op);
  }
  return out;
}
