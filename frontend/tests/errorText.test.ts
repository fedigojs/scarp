import { describe, expect, it } from "vitest";
import { cleanErr } from "../src/lib/state/errorText";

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
