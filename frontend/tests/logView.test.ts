import { describe, expect, it } from "vitest";
import {
  applyParsed,
  createLogParser,
  matchesFilters,
  type LogEntry,
} from "../src/lib/diag/logView";

function readAll(file: Parameters<typeof createLogParser>[0], chunks: string[]): LogEntry[] {
  const p = createLogParser(file);
  let entries: LogEntry[] = [];
  let openId: number | null = null;
  for (const c of chunks) {
    const r = applyParsed(entries, openId, p.push(c), p.open);
    entries = r.entries;
    openId = r.openId;
  }
  return entries;
}

const SCARP = `2026-12-15 08:39:07.316 WARN  ui     UI froze for 1427ms running="git-refresh 1.2s"
2026-12-15 08:39:07.971 ERROR js     Error: test boom
    stack:
      Error: test boom
          at eval (x.js:1:34)
2026-12-15 08:40:00.000 INFO  lsp    language server started server=gopls
`;

describe("log parser", () => {
  it("reads scarp.log lines with their stack under them", () => {
    const e = readAll("scarp.log", [SCARP]);
    expect(e.map((x) => [x.level, x.component, x.message])).toEqual([
      ["warn", "ui", 'UI froze for 1427ms running="git-refresh 1.2s"'],
      ["error", "js", "Error: test boom"],
      ["info", "lsp", "language server started server=gopls"],
    ]);
    expect(e[1].details).toBe("stack:\n  Error: test boom\n      at eval (x.js:1:34)");
  });

  it("shows an entry once when its stack arrives in a later read", () => {
    const cut = SCARP.indexOf("      Error: test boom");
    const e = readAll("scarp.log", [SCARP.slice(0, cut), SCARP.slice(cut)]);
    expect(e).toHaveLength(3);
    expect(e[1].details).toContain("at eval");
  });

  it("marks failed git commands as errors", () => {
    const e = readAll("git.log", [
      `2026-12-15 08:00:00.000  /r  git push origin main  -> exit 1 (2.1s)
    stderr:
      ! [rejected] main -> main (fetch first)
2026-12-15 08:00:05.000  /r  git commit -m x  -> exit 0 (40ms)
2026-12-15 08:00:06.000  /r  == Drop Commit: ok, HEAD abc -> abc  WARNING: reported success but HEAD did not move
`,
    ]);
    expect(e.map((x) => x.level)).toEqual(["error", "info", "warn"]);
    expect(e[0].details).toContain("[rejected]");
  });

  it("groups a crash report under its panic line", () => {
    const e = readAll("crash.log", [
      `panic: assignment to entry in nil map

goroutine 42 [running]:
scarp/internal/lsp.(*client).dispatch(...)
fatal error: concurrent map writes
goroutine 7 [running]:
`,
    ]);
    expect(e.map((x) => x.message)).toEqual([
      "panic: assignment to entry in nil map",
      "fatal error: concurrent map writes",
    ]);
    expect(e[0].details).toContain("goroutine 42");
    expect(e.every((x) => x.level === "error")).toBe(true);
  });

  it("keeps only the newest entries", () => {
    const p = createLogParser("scarp.log");
    let text = "";
    for (let i = 0; i < 30; i++) text += `2026-12-15 08:00:00.000 INFO  ui     m${i}\n`;
    const r = applyParsed([], null, p.push(text), p.open, 10);
    expect(r.entries).toHaveLength(10);
    expect(r.entries.at(-1)?.message).toBe("m29");
  });
});

describe("log filters", () => {
  const e = readAll("scarp.log", [SCARP]);
  it("Warnings includes errors, Errors only errors", () => {
    expect(e.filter((x) => matchesFilters(x, "warn", "all", "")).length).toBe(2);
    expect(e.filter((x) => matchesFilters(x, "error", "all", "")).map((x) => x.component)).toEqual([
      "js",
    ]);
  });
  it("Freezes and Processes pick their entries", () => {
    expect(
      e.filter((x) => matchesFilters(x, "all", "freezes", "")).map((x) => x.component),
    ).toEqual(["ui"]);
    expect(
      e.filter((x) => matchesFilters(x, "all", "processes", "")).map((x) => x.component),
    ).toEqual(["lsp"]);
  });
  it("search looks into the details too", () => {
    expect(e.filter((x) => matchesFilters(x, "all", "all", "X.JS:1")).length).toBe(1);
  });
});
