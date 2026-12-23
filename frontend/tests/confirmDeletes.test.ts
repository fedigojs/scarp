import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import ts from "typescript";
import { describe, expect, it } from "vitest";
import {
  confirmDelete,
  confirmDeleteWithOption,
  confirmState,
} from "../src/lib/state/confirm.svelte";

// Product rule: every action that deletes, drops, discards, resets or clears user data asks first
// through confirmDelete. This test finds every call of a destructive backend method in the
// frontend and fails when the function making it does not call confirmDelete before it.

const SRC = join(import.meta.dirname, "..", "src");
const DESTRUCTIVE =
  /^(Delete|Trash|Drop|Discard|Remove|Reset|Revert|Undo|Clear|Rollback|Squash|Kill|Truncate|Prune|Forget|Abort|KeepClashingName|StashDrop|StashPop|Restore(CommitChunk|FileBeforeCommit|Snapshot))/;

// Calls that are destructive by name only, each with the reason it needs no dialog.
const ALLOWED: Record<string, string> = {
  "GitService.RevertCommit": "adds a new commit; nothing is lost",
  "GitService.UndoLastCommit": "soft reset: the changes stay staged",
  "GitService.SquashCommits": "the squash dialog (message) is the confirmation; no content is lost",
  "GitService.StashPop":
    "Restore applies the stash; the stash entry is only removed when it applied",
};

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name);
    if (e.isDirectory()) return sources(p);
    return /\.(ts|svelte)$/.test(e.name) ? [p] : [];
  });
}

function script(file: string): string {
  const src = readFileSync(file, "utf8");
  if (!file.endsWith(".svelte")) return src;
  return [...src.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)].map((m) => m[1]).join("\n");
}

type Call = { where: string; call: string; confirmed: boolean; before: string };

function serviceCalls(method: RegExp): Call[] {
  const out: Call[] = [];
  for (const file of sources(SRC)) {
    const src = script(file);
    const sf = ts.createSourceFile(file, src, ts.ScriptTarget.Latest, true);
    const visit = (n: ts.Node) => {
      if (
        ts.isCallExpression(n) &&
        ts.isPropertyAccessExpression(n.expression) &&
        ts.isIdentifier(n.expression.expression) &&
        /Service$/.test(n.expression.expression.text) &&
        method.test(n.expression.name.text)
      ) {
        // The outermost function around the call (a method or component function), so
        // callbacks like runBackgroundTask(() => Service.X()) count as part of it.
        let outer: ts.Node | undefined;
        for (let p: ts.Node | undefined = n.parent; p && !ts.isSourceFile(p); p = p.parent) {
          if (ts.isClassLike(p)) break;
          if (ts.isFunctionLike(p)) outer = p;
        }
        const before = outer ? src.slice(outer.getStart(sf), n.getStart(sf)) : "";
        const line = sf.getLineAndCharacterOfPosition(n.getStart(sf)).line + 1;
        out.push({
          where: `${relative(SRC, file)}:${line}`,
          call: n.expression.getText(sf),
          confirmed: /\bconfirmDelete(WithOption)?\(/.test(before),
          before,
        });
      }
      ts.forEachChild(n, visit);
    };
    visit(sf);
  }
  return out;
}

describe("destructive actions", () => {
  const calls = serviceCalls(DESTRUCTIVE);

  it("are found (the scan itself works)", () => {
    expect(calls.map((c) => c.call)).toEqual(
      expect.arrayContaining([
        "GitService.DeleteBranch",
        "WorkspaceService.DeletePath",
        "WorkspaceService.TrashScratch",
      ]),
    );
  });

  it("all ask through confirmDelete first", () => {
    const missing = calls
      .filter((c) => !c.confirmed && !ALLOWED[c.call])
      .map((c) => `${c.where} ${c.call}`);
    expect(missing).toEqual([]);
  });

  it("have no stale allow-list entries", () => {
    const seen = new Set(calls.map((c) => c.call));
    expect(Object.keys(ALLOWED).filter((k) => !seen.has(k))).toEqual([]);
  });
});

describe("table grid submit", () => {
  it("asks before every submit on a production connection", () => {
    const calls = serviceCalls(/^ApplyTableChanges$/);
    expect(calls.length).toBeGreaterThan(0);
    for (const c of calls) {
      // The confirmation must be reached for production even when nothing is deleted.
      expect(c.before, c.where).toMatch(/env\s*===\s*"production"/);
      expect(c.before, c.where).toMatch(/\|\|\s*prod\b|prod\s*\|\|/);
      expect(c.confirmed, c.where).toBe(true);
    }
  });
});

describe("accept a conflict side", () => {
  it("asks before accepting a side that deleted the file", () => {
    const calls = serviceCalls(/^AcceptConflictSide$/);
    expect(calls.length).toBeGreaterThan(0);
    for (const c of calls) {
      // Modify/delete conflicts: "D" on the chosen side means the file gets removed.
      expect(c.before, c.where).toMatch(/indexStatus\s*===\s*"D"/);
      expect(c.before, c.where).toMatch(/workStatus\s*===\s*"D"/);
      expect(c.confirmed, c.where).toBe(true);
    }
  });
});

describe("confirmDelete", () => {
  it("resolves true only for an explicit confirm, one dialog at a time", async () => {
    const first = confirmDelete({ title: "A", message: "a" });
    const second = confirmDeleteWithOption({
      title: "B",
      message: "b",
      option: { label: "force", checked: true },
    });
    expect(confirmState.current?.title).toBe("A");
    confirmState.answer(false);
    expect(await first).toBe(false);
    expect(confirmState.current?.title).toBe("B");
    confirmState.answer(true);
    expect(await second).toEqual({ ok: true, option: true });
    expect(confirmState.current).toBeNull();
  });

  it("never reports the option as on when cancelled", async () => {
    const p = confirmDeleteWithOption({
      title: "C",
      message: "c",
      option: { label: "force", checked: true },
    });
    confirmState.answer(false);
    expect(await p).toEqual({ ok: false, option: false });
  });
});
