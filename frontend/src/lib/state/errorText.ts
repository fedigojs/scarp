import { stripAnsi } from "../terminal/ansi";

/**
 * The text of an error as the user should read it: up to three non-empty lines joined, without
 * colour codes or the class name in front. Wails rejects a bound call that returned an error with
 * a RuntimeError, whose String() is "RuntimeError: <message>"; the message alone is what Go said.
 */
export function cleanErr(err: unknown): string {
  const text = err instanceof Error ? err.message : String(err ?? "Unknown error");
  const raw = stripAnsi(text)
    .replace(/^(?:Runtime)?Error:\s*/i, "")
    .trim();
  const lines = raw
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean);
  return lines.slice(0, 3).join(" · ") || "Operation failed";
}

/** The whole text of an error (every line), without colour codes or the class name in front. */
export function fullErr(err: unknown): string {
  const text = err instanceof Error ? err.message : String(err ?? "");
  return stripAnsi(text)
    .replace(/^(?:Runtime)?Error:\s*/i, "")
    .trim();
}

/**
 * Git's own error lines ("fatal: …", "error: …") from a command's output, which often starts
 * with progress ("Delta compression using…") that says nothing about what went wrong.
 * Falls back to the first lines when there are none.
 */
export function gitErrorSummary(text: string): string {
  const seen = new Set<string>();
  const lines = stripAnsi(text)
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter((l) => /^(?:fatal|error):/i.test(l) && !seen.has(l) && seen.add(l));
  return lines.length ? lines.slice(0, 3).join(" · ") : cleanErr(text);
}

/** The last lines a failed pre-push hook printed, without git's own "failed to push" line. */
export function hookOutputTail(text: string, max = 8): string {
  const lines = stripAnsi(text)
    .split(/\r?\n/)
    .map((l) => l.trimEnd())
    .filter((l) => l.trim() && !/^error: failed to push some refs/i.test(l.trim()));
  return lines.slice(-max).join("\n");
}
