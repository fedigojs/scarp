import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { MIRRORS } from "../src/lib/state/toolWindowMirror";

// A tool in its own window runs a copy of the store that holds only what the main window mirrors
// to it: an action that ran there instead of in the main window would act on an empty project, or
// do nothing at all. Every store method a tool's views call must be forwarded to the main window,
// or be listed here as safe to run in the window, with the reason. New buttons in these views
// fail here until they are wired one way or the other.

const SRC = join(__dirname, "..", "src");

function read(file: string): string {
  return readFileSync(join(SRC, file), "utf8");
}

/** Parts of BottomPanel that draw a tool's tab themselves. */
function bottomPanelTabs(...tabs: string[]): string {
  const parts = read("lib/components/BottomPanel.svelte").split(
    /\{:else if current === "|\{#if current === "/,
  );
  return parts.filter((p) => tabs.some((t) => p.startsWith(`${t}"`))).join("\n");
}

interface ToolViews {
  tool: keyof typeof MIRRORS;
  source: string;
  /** Store methods that run in the tool window itself. */
  local: Record<string, string>;
  /** Store fields the window may set: its own UI state, or handled as requests. */
  writable: string[];
}

const TOOLS: ToolViews[] = [
  {
    // Log, Console, File History, Pull Requests.
    tool: "gitLog",
    source: [
      ...[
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
      ].map(read),
      bottomPanelTabs("console", "history"),
    ].join("\n"),
    local: {
      notify: "a toast in the window",
      openExternalURL: "opens the browser",
      getCommitCI: "reads mirrored CI data",
      getRerereState: "reads git config of the repository",
      worktreeLabel: "formats a path",
      ensureGitAccount: "asks in the window (GitAccountPromptModal is mounted there)",
    },
    writable: ["pullRequestFocus"],
  },
  {
    // Output, Tests, Profiler.
    tool: "run",
    source: [
      "lib/components/RunPanel.svelte",
      "lib/components/TestRunnerPanel.svelte",
      "lib/components/TestCommandDialog.svelte",
      "lib/components/ProfilerPanel.svelte",
    ]
      .map(read)
      .join("\n"),
    local: {
      notify: "a toast in the window",
      registerRunStopper: "the run panes live in the window and stop their own runs",
    },
    writable: ["profileMode"],
  },
];

const store = read("lib/state/ide.svelte.ts");

describe.each(TOOLS)("$tool in its own window", ({ tool, source, local, writable }) => {
  const forwarded = new Set(MIRRORS[tool].forward);

  it("runs every action of its views in the main window", () => {
    const calls = new Set([...source.matchAll(/\bide\.([A-Za-z_]\w*)\s*\(/g)].map((m) => m[1]));
    const stray = [...calls].filter((c) => !forwarded.has(c) && !(c in local));
    expect(stray, "call neither forwarded nor allowed locally").toEqual([]);
  });

  it("forwards only methods the store has", () => {
    const missing = [...forwarded].filter(
      (m) => !new RegExp(`^\\s+(?:async\\s+)?${m}\\s*\\(`, "m").test(store),
    );
    expect(missing).toEqual([]);
  });

  it("changes no store field the main window owns", () => {
    // A field written in the window is overwritten by the next mirror; the main window never
    // sees it.
    const writes = [...source.matchAll(/\bide\.([A-Za-z_]\w*)\s*=[^=]/g)].map((m) => m[1]);
    expect(writes.filter((w) => !writable.includes(w))).toEqual([]);
  });
});
