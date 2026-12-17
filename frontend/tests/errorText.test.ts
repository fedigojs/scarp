import { describe, expect, it } from "vitest";
import { cleanErr, fullErr, gitErrorSummary, hookOutputTail } from "../src/lib/state/errorText";

describe("cleanErr", () => {
  // A bound Go method that returns an error rejects with a RuntimeError; the CI log pane showed
  // "RuntimeError: GitHub gives a job's log once…".
  it("shows what Go said, without the RuntimeError class name", () => {
    // What @wailsio/runtime throws (its class is not exported): an Error named "RuntimeError".
    const err = new Error("GitHub gives a job's log once the job has finished");
    err.name = "RuntimeError";
    expect(String(err)).toMatch(/^RuntimeError: /);
    expect(cleanErr(err)).toBe("GitHub gives a job's log once the job has finished");
  });
  it("still drops an Error: prefix in plain strings and keeps three lines", () => {
    expect(cleanErr("Error: one\n\ntwo\nthree\nfour")).toBe("one · two · three");
    expect(cleanErr(new Error(""))).toBe("Operation failed");
  });
});

describe("git error text", () => {
  // Igor's log (1.12.4): the notification said "Push Rejected: Delta compression using up to 12
  // threads · Total 27 …" — git's progress, not the reason the push failed.
  const pushOutput = [
    "Delta compression using up to 12 threads",
    "Total 27 (delta 21), reused 6 (delta 0), pack-reused 0 (from 0)",
    "error: RPC failed; curl 16 Error in the HTTP2 framing layer",
    "send-pack: unexpected disconnect while reading sideband packet",
    "fatal: the remote end hung up unexpectedly",
    "Everything up-to-date",
  ].join("\n");

  it("summarizes a failed command by git's error lines, not its progress", () => {
    expect(gitErrorSummary(pushOutput)).toBe(
      "error: RPC failed; curl 16 Error in the HTTP2 framing layer · fatal: the remote end hung up unexpectedly",
    );
    expect(gitErrorSummary("just one line")).toBe("just one line");
  });

  it("keeps every line of a bound call's error", () => {
    const err = new Error(pushOutput);
    err.name = "RuntimeError";
    expect(fullErr(err)).toBe(pushOutput);
  });

  it("shows the end of a failed pre-push hook's output", () => {
    const out =
      "error: failed to push some refs to 'https://github.com/o/r.git'\n› lefthook · pre-push\n│ vitest ❯\n\x1b[31m❯\x1b[39m tests/a.test.ts (1 failed)\nexit status 1";
    expect(hookOutputTail(out, 2)).toBe("❯ tests/a.test.ts (1 failed)\nexit status 1");
    expect(hookOutputTail(out)).not.toContain("failed to push some refs");
  });
});
