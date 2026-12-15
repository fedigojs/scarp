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
