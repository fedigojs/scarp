import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { MIRRORS } from "../src/lib/state/toolWindowMirror";

// Git in its own window runs a copy of the store with no repository loaded: an action that ran
// there instead of in the main window would act on an empty project, or do nothing at all.
// Every store method the Git tool's views call must be forwarded to the main window, or be
// listed here as safe to run in the window, with the reason.

const SRC = join(__dirname, "..", "src");

/** The views the Git tool shows (Log, Console, File History, Pull Requests). */
const GIT_VIEWS = [
  "lib/components/GitLogPanel.svelte",
  "lib/components/WorktreeStrip.svelte",
  "lib/components/CommitFileTree.svelte",
  "lib/components/BranchTreeList.svelte",
  "lib/components/PullRequestsPanel.svelte",
  "lib/components/PullRequestCreate.svelte",
  "lib/components/PrPicker.svelte",
  "lib/components/PrFileDiff.svelte",
  "lib/components/PrMergePanel.svelte",
  "lib/components/PrThreadCard.svelte",
  "lib/components/PrCommentTools.svelte",
  "lib/git/prViewer.svelte.ts",
];

/** Store methods that run in the Git window itself. */
const LOCAL: Record<string, string> = {
  notify: "a toast in the window",
  openExternalURL: "opens the browser",
  getCommitCI: "reads mirrored CI data",
  getRerereState: "reads git config of the repository",
  worktreeLabel: "formats a path",
  ensureGitAccount: "asks in the window (GitAccountPromptModal is mounted there)",
};

/** The Console and File History tabs, which BottomPanel draws itself. */
function bottomPanelGitTabs(): string {
  const text = readFileSync(join(SRC, "lib/components/BottomPanel.svelte"), "utf8");
  const parts = text.split(/\{:else if current === "|\{#if current === "/);
  return parts.filter((p) => p.startsWith('console"') || p.startsWith('history"')).join("\n");
}

function gitViewsSource(): string {
  return [...GIT_VIEWS.map((f) => readFileSync(join(SRC, f), "utf8")), bottomPanelGitTabs()].join(
    "\n",
  );
}

describe("Git in its own window", () => {
  const source = gitViewsSource();
  const forwarded = new Set(MIRRORS.gitLog.forward);

  it("runs every git action of its views in the main window", () => {
    const calls = new Set([...source.matchAll(/\bide\.([A-Za-z_]\w*)\s*\(/g)].map((m) => m[1]));
    const stray = [...calls].filter((c) => !forwarded.has(c) && !(c in LOCAL));
    expect(stray, "call neither forwarded nor allowed locally").toEqual([]);
  });

  it("forwards only methods the store has", () => {
    const store = readFileSync(join(SRC, "lib/state/ide.svelte.ts"), "utf8");
    const missing = [...forwarded].filter(
      (m) => !new RegExp(`^\\s+(?:async\\s+)?${m}\\s*\\(`, "m").test(store),
    );
    expect(missing).toEqual([]);
  });

  it("changes no store field the main window owns", () => {
    // A field written in the window is overwritten by the next mirror; the main window never
    // sees it. Only these are the window's own (or handled as requests).
    const allowed = new Set(["pullRequestFocus"]);
    const writes = [...source.matchAll(/\bide\.([A-Za-z_]\w*)\s*=[^=]/g)].map((m) => m[1]);
    expect(writes.filter((w) => !allowed.has(w))).toEqual([]);
  });
});
