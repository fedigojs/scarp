/**
 * Turns the text of scarp.log, git.log and crash.log into entries for the Logs view: one entry
 * per timestamped line, with the indented lines under it (stacks, git output) as its details.
 */

export type LogFileName = "scarp.log" | "git.log" | "crash.log";
export type EntryLevel = "info" | "warn" | "error";

export interface LogEntry {
  id: number;
  time: string;
  level: EntryLevel;
  component: string;
  message: string;
  details: string;
}

export type LevelFilter = "all" | "warn" | "error";
export type CategoryFilter = "all" | "freezes" | "processes";

const STAMP = /^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d{3})\s+(.*)$/;
const SCARP_LINE = /^(INFO|WARN|ERROR)\s+(\S+)\s+(.*)$/;
const CRASH_START = /^(panic: |fatal error: |SIGSEGV|SIGBUS|unexpected fault|runtime: )/;

/** Keeps the newest entries only, so a long session does not grow the view without bound. */
export const MAX_ENTRIES = 5000;

function gitLevel(rest: string): EntryLevel {
  if (/WARNING/.test(rest)) return "warn";
  const exit = /-> exit (\d+)/.exec(rest);
  if (exit) return exit[1] === "0" ? "info" : "error";
  if (/-> failed:|: error: /.test(rest)) return "error";
  return "info";
}

export function createLogParser(file: LogFileName) {
  let nextId = 1;
  let current: LogEntry | null = null;
  const detailLines: string[] = [];

  function close(out: LogEntry[]) {
    if (!current) return;
    current.details = detailLines.join("\n").replace(/\s+$/, "");
    detailLines.length = 0;
    out.push(current);
    current = null;
  }

  function start(time: string, rest: string): LogEntry {
    if (file === "scarp.log") {
      const m = SCARP_LINE.exec(rest);
      if (m) {
        return {
          id: nextId++,
          time,
          level: m[1].toLowerCase() as EntryLevel,
          component: m[2],
          message: m[3],
          details: "",
        };
      }
    }
    if (file === "git.log") {
      return {
        id: nextId++,
        time,
        level: gitLevel(rest),
        component: "git",
        message: rest,
        details: "",
      };
    }
    return { id: nextId++, time, level: "info", component: "", message: rest, details: "" };
  }

  return {
    /**
     * Parses complete lines. The last entry stays open (its details may continue in the next
     * chunk) until `flush` or the next entry starts.
     */
    push(text: string): LogEntry[] {
      const out: LogEntry[] = [];
      for (const line of text.split("\n")) {
        if (line === "" && !current) continue;
        const m = file === "crash.log" ? null : STAMP.exec(line);
        if (m) {
          close(out);
          current = start(m[1], m[2]);
          continue;
        }
        if (file === "crash.log" && CRASH_START.test(line)) {
          close(out);
          current = {
            id: nextId++,
            time: "",
            level: "error",
            component: "crash",
            message: line,
            details: "",
          };
          continue;
        }
        if (!current) {
          // text before the first entry (the cut start of a tail, a crash report's preamble)
          current = {
            id: nextId++,
            time: "",
            level: "info",
            component: "",
            message: line,
            details: "",
          };
          continue;
        }
        detailLines.push(line.replace(/^ {4}/, ""));
      }
      return out;
    },
    /** Closes the open entry and returns it (or nothing). */
    flush(): LogEntry[] {
      const out: LogEntry[] = [];
      close(out);
      return out;
    },
    /** The entry still collecting details, if any. */
    get open(): LogEntry | null {
      return current ? { ...current, details: detailLines.join("\n").replace(/\s+$/, "") } : null;
    },
  };
}

const FREEZE = /froze for|to show|main thread busy|slow git command|timed out/;

export function matchesFilters(
  e: LogEntry,
  level: LevelFilter,
  category: CategoryFilter,
  query: string,
): boolean {
  if (level === "error" && e.level !== "error") return false;
  if (level === "warn" && e.level === "info") return false;
  if (category === "freezes" && !FREEZE.test(e.message)) return false;
  if (
    category === "processes" &&
    !["lsp", "term", "crash", "panic", "start"].includes(e.component)
  ) {
    return false;
  }
  const q = query.trim().toLowerCase();
  if (q) {
    const hay = `${e.time} ${e.component} ${e.message}\n${e.details}`.toLowerCase();
    if (!hay.includes(q)) return false;
  }
  return true;
}

/**
 * The view's entry list after a parsed chunk. The previous read's open entry (`openId`) is
 * replaced by its newer copy, so an entry whose details arrive over several reads is shown once.
 */
export function applyParsed(
  entries: LogEntry[],
  openId: number | null,
  done: LogEntry[],
  open: LogEntry | null,
  max = MAX_ENTRIES,
): { entries: LogEntry[]; openId: number | null } {
  let next = openId !== null && entries.at(-1)?.id === openId ? entries.slice(0, -1) : entries;
  next = next.concat(done);
  if (open) next = next.concat(open);
  if (next.length > max) next = next.slice(next.length - max);
  return { entries: next, openId: open?.id ?? null };
}
