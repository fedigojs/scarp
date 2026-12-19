import { describe, expect, it } from "vitest";
import { outgoingRepos, pushDialogKind, pushEach, repoSummaryText } from "../src/lib/git/multiRepo";
import type { RepoSummary } from "../bindings/scarp/internal/git/models";

function sum(root: string, over: Partial<RepoSummary> = {}): RepoSummary {
  return {
    root,
    branch: "dev",
    detached: false,
    upstream: "origin/dev",
    outgoing: 0,
    behind: 0,
    changes: 0,
    conflicts: 0,
    hasRemote: true,
    state: "normal",
    ...over,
  };
}

const backend = { root: "/p/backend", name: "backend" };
const frontend = { root: "/p/frontend", name: "frontend" };
const docs = { root: "/p/docs", name: "docs" };
const repos = [backend, frontend, docs];

describe("which Push dialog opens in a project with several repositories", () => {
  it("lists the repositories when commits wait in one that isn't active", () => {
    // backend is active and has nothing; the agent committed in frontend. The usual dialog
    // would say "Nothing to push".
    const sums = { [frontend.root]: sum(frontend.root, { outgoing: 2 }) };
    expect(pushDialogKind(backend.root, repos, sums)).toBe("multi");
  });

  it("keeps the usual dialog when only the active repository has commits", () => {
    const sums = { [backend.root]: sum(backend.root, { outgoing: 1 }) };
    expect(pushDialogKind(backend.root, repos, sums)).toBe("single");
    expect(pushDialogKind(backend.root, repos, {})).toBe("single");
    expect(pushDialogKind(backend.root, [backend], { [backend.root]: sum(backend.root) })).toBe(
      "single",
    );
  });

  it("leaves out repositories a push can't send from the list", () => {
    const sums = {
      [backend.root]: sum(backend.root, { outgoing: 1, detached: true }),
      [frontend.root]: sum(frontend.root, { outgoing: 1, hasRemote: false }),
      [docs.root]: sum(docs.root, { outgoing: 1, error: "not a git repository" }),
    };
    expect(outgoingRepos(repos, sums)).toEqual([]);
    expect(pushDialogKind(backend.root, repos, sums)).toBe("single");
  });
});

describe("pushing several repositories", () => {
  it("pushes the rest after one is rejected, and reports each", async () => {
    const pushed: string[] = [];
    const res = await pushEach([backend, frontend, docs], async (r) => {
      if (r === frontend) throw new Error("rejected: fetch first");
      pushed.push(r.name);
      return "ok";
    });
    expect(pushed).toEqual(["backend", "docs"]);
    expect(res.map((o) => [o.item.name, o.ok])).toEqual([
      ["backend", true],
      ["frontend", false],
      ["docs", true],
    ]);
    expect(res[1].message).toContain("fetch first");
  });

  it("pushes only the repositories it is given (unchecked ones stay)", async () => {
    const pushed: string[] = [];
    await pushEach([docs], async (r) => {
      pushed.push(r.name);
      return "";
    });
    expect(pushed).toEqual(["docs"]);
  });
});

it("summarises a repository in one line", () => {
  expect(repoSummaryText(sum("/x", { outgoing: 2, behind: 1, changes: 3 }))).toBe(
    "dev ↗2 ↙1 · 3 changes",
  );
  expect(repoSummaryText(sum("/x", { error: "gone" }))).toBe("unavailable");
});
