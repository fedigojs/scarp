import { describe, expect, it } from "vitest";
import {
  checkCommitMessage,
  commitCompletions,
  issueKeyFromBranch,
  scopesFromHistory,
} from "../src/lib/git/commitMessage";

const conv = { conventional: true, requireIssue: false, issuePattern: "", maxHeader: 72 };

describe("commit message check", () => {
  it("accepts Conventional Commits headers", () => {
    for (const m of ["feat: add x", "fix(git): y", "refactor(ui/menu)!: z", "docs: a\n\nbody"]) {
      expect(checkCommitMessage(m, conv)).toEqual([]);
    }
  });

  it("explains what is wrong", () => {
    expect(checkCommitMessage("added stuff", conv)[0]).toContain("type(scope)");
    expect(checkCommitMessage("feature: x", conv)[0]).toContain("'feature' is not");
    expect(checkCommitMessage("fix: x\nbody", conv)[0]).toContain("empty line");
    expect(checkCommitMessage(`fix: ${"x".repeat(80)}`, conv)[0]).toContain("within 72");
  });

  it("checks only what is turned on", () => {
    expect(checkCommitMessage("anything goes", { ...conv, conventional: false })).toEqual([]);
    expect(checkCommitMessage("", conv)).toEqual([]);
  });

  it("requires an issue key when asked, with the default or a custom pattern", () => {
    const req = { ...conv, conventional: false, requireIssue: true };
    expect(checkCommitMessage("fix login", req)).toHaveLength(1);
    expect(checkCommitMessage("KSU-12 fix login", req)).toEqual([]);
    expect(checkCommitMessage("fix #45", { ...req, issuePattern: "#\\d+" })).toEqual([]);
    // A broken pattern must not throw or block.
    expect(checkCommitMessage("fix", { ...req, issuePattern: "([" })).toEqual([]);
  });
});

describe("issue key and scopes", () => {
  it("finds the issue key in the branch name", () => {
    expect(issueKeyFromBranch("feature/KSU-123-login", "")).toBe("KSU-123");
    expect(issueKeyFromBranch("main", "")).toBe("");
    expect(issueKeyFromBranch("fix/45-x", "\\d+")).toBe("45");
  });

  it("collects scopes from history, most used first", () => {
    expect(
      scopesFromHistory(["fix(git): a", "feat(ui): b", "feat(git): c", "plain subject"]),
    ).toEqual(["git", "ui"]);
  });
});

describe("completion", () => {
  const ctx = { scopes: ["git", "editor"], issueKey: "KSU-123", branch: "feature/KSU-123-login" };

  it("offers types at the start of the first line", () => {
    const c = commitCompletions("fe", 2, ctx)!;
    expect(c.from).toBe(0);
    expect(c.items.map((i) => i.label)).toEqual(["feat"]);
    expect(commitCompletions("", 0, ctx)!.items.length).toBeGreaterThan(5);
  });

  it("offers scopes used before inside type(", () => {
    const c = commitCompletions("feat(ed", 7, ctx)!;
    expect(c.items[0]).toMatchObject({ label: "editor", insert: "editor): " });
    expect(c.from).toBe(5);
  });

  it("offers the branch's issue key for a word that starts like it", () => {
    const text = "fix: login\n\nks";
    const c = commitCompletions(text, text.length, ctx)!;
    expect(c.items[0].insert).toBe("KSU-123");
    expect(c.from).toBe(text.length - 2);
  });

  it("offers nothing in the middle of ordinary text", () => {
    expect(commitCompletions("fix: login page", 15, ctx)).toBeNull();
  });
});
