<script lang="ts">
  import { tick } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import { ide } from "../state/ide.svelte";
  import {
    buildTree,
    canDebug,
    checkState,
    failedLeaves,
    filterTree,
    indexResults,
    nodeStatus,
    nodeTargets,
    selectionTargets,
    toggleNode,
    visibleRows,
    leafStatus,
    type ResultIndex,
    type Status,
    type TestNode,
  } from "../testrunner/testTree";
  import { historyResults, testMark } from "../testrunner/testHistory";
  import {
    ancestorsOf,
    formatMs,
    nextFailed,
    relatedGroup,
    statusGroups,
  } from "../testrunner/testViews";
  import TestCommandDialog from "./TestCommandDialog.svelte";

  let query = $state("");
  let failedOnly = $state(false);
  const expanded = new SvelteSet<string>();
  let focusedKey = $state<string | null>(null);
  let commandDialog = $state<{
    id: string;
    name: string;
    dir: string;
    command: string;
  } | null>(null);

  const projectRoot = $derived(
    ide.activeProject && !ide.activeProject.remoteHost ? ide.activeProject.info.root : "",
  );

  // Load the tree when the tab is first shown and when the active project changes (once per
  // project: a failed search is retried with the refresh button, not in a loop).
  let requestedFor = "";
  $effect(() => {
    const root = projectRoot;
    if (!root || requestedFor === root) return;
    requestedFor = root;
    if (ide.testTree?.root !== root) void ide.loadTestTree();
  });

  // Grouping, related tests, failed-test navigation and history (Settings → Tests).
  const tools = $derived(ide.settings.testTreeTools);
  type GroupBy = "folders" | "files" | "status";
  const GROUP_KEY = "scarp.testGroupBy";
  let groupBy = $state<GroupBy>(storedGroupBy());
  let historyOpen = $state(false);

  function storedGroupBy(): GroupBy {
    try {
      const v = localStorage.getItem(GROUP_KEY);
      return v === "files" || v === "status" ? v : "folders";
    } catch {
      return "folders";
    }
  }

  function setGroupBy(v: GroupBy) {
    groupBy = v;
    if (v === "status") for (const k of ["g:running", "g:failed"]) expanded.add(k);
    try {
      localStorage.setItem(GROUP_KEY, v);
    } catch {
      // not remembered
    }
  }

  /** The tree runs are planned from: with folders when the extras are on (pytest folder runs). */
  const roots = $derived.by(() => {
    const t = ide.testTree;
    if (!t || t.root !== projectRoot) return [] as TestNode[];
    return buildTree(t.projects, t.items, { folders: tools });
  });

  // A tree with one sub-project opens it right away.
  let autoExpandedFor = "";
  $effect(() => {
    const r = roots;
    const root = projectRoot;
    if (r.length === 0 || autoExpandedFor === root) return;
    autoExpandedFor = root;
    if (r.length <= 3) for (const n of r) expanded.add(n.key);
  });

  // Statuses from earlier sessions fill in for tests that have not run in this one.
  const idx = $derived(
    tools
      ? indexResults([...historyResults(ide.testHistory), ...ide.testResults.values()])
      : indexResults(ide.testResults.values()),
  );
  const selected = $derived(new Set(ide.testSelected));

  const related = $derived(tools && ide.testRelated?.root === projectRoot ? ide.testRelated : null);

  function relatedLabel(r: NonNullable<typeof related>): string {
    if (r.scope === "file") return `Related to ${r.subject.split("/").pop()}`;
    if (r.scope === "branch")
      return `Affected by Branch Changes${r.subject ? ` (vs ${r.subject})` : ""}`;
    return "Affected by Uncommitted Changes";
  }

  /** What the tree shows: the run tree, or another view of it, with related tests on top. */
  const viewRoots = $derived.by(() => {
    if (!tools) return roots;
    let base = roots;
    if (groupBy === "status") {
      base = statusGroups(roots, {
        idx,
        history: ide.testHistory,
        durationOf: (id) => ide.testResults.get(id)?.durationMs ?? 0,
      });
    } else if (groupBy === "files") {
      const t = ide.testTree;
      base = t ? buildTree(t.projects, t.items) : [];
    }
    const g = related ? relatedGroup(roots, related.files, relatedLabel(related)) : null;
    return g ? [g, ...base] : base;
  });

  const filtered = $derived(filterTree(viewRoots, query, failedOnly, idx));
  const filtering = $derived(query.trim() !== "" || failedOnly);
  const rows = $derived(visibleRows(filtered, expanded, filtering));
  const allLeaves = $derived(roots.reduce((n, r) => n + r.leaves.length, 0));
  const failedIds = $derived(failedLeaves(roots, idx));
  const focused = $derived(rows.find((r) => r.node.key === focusedKey)?.node ?? null);

  const outputText = $derived.by(() => {
    const n = focused;
    if (n && n.kind === "test" && n.item) {
      const id = n.item.id;
      const parts: string[] = [];
      for (const c of ide.testResults.values()) {
        if ((c.id === id || c.parentId === id) && c.output) parts.push(c.output);
      }
      if (parts.length > 0) return parts.join("\n");
    }
    if (n && n.kind === "file" && n.filePath) {
      const c = ide.testResults.get(n.filePath);
      if (c?.output) return c.output;
    }
    if (ide.testOutputLines.length > 0) return ide.testOutputLines.join("\n");
    return ide.testSummary?.rawOutput || "";
  });

  const passedCount = $derived(ide.testSummary?.passed ?? 0);
  const failedCount = $derived(ide.testSummary?.failed ?? 0);
  const skippedCount = $derived(ide.testSummary?.skipped ?? 0);

  function statusIcon(st: Status): string {
    if (st === "passed") return "✓";
    if (st === "failed") return "✕";
    if (st === "skipped") return "○";
    if (st === "running") return "●";
    return "";
  }

  function toggleExpand(n: TestNode) {
    if (expanded.has(n.key)) expanded.delete(n.key);
    else expanded.add(n.key);
  }

  function expandAll(open: boolean) {
    expanded.clear();
    if (!open) return;
    const walk = (n: TestNode) => {
      if (n.children.length > 0) expanded.add(n.key);
      n.children.forEach(walk);
    };
    viewRoots.forEach(walk);
  }

  /** Passed, failed and all tests under a group, sub-project or folder row. */
  function counts(n: TestNode, ix: ResultIndex): { passed: number; failed: number; total: number } {
    let passed = 0;
    let failed = 0;
    for (const id of n.leaves) {
      const st = leafStatus(id, ix);
      if (st === "passed") passed++;
      else if (st === "failed") failed++;
    }
    return { passed, failed, total: n.leaves.length };
  }

  async function gotoFailed(dir: 1 | -1) {
    const n = nextFailed(filtered, focusedKey, dir, idx);
    if (!n) {
      ide.notify("No failed tests");
      return;
    }
    for (const k of ancestorsOf(filtered, n.key) ?? []) expanded.add(k);
    focusedKey = n.key;
    await tick();
    const el = treeEl?.querySelector<HTMLElement>(`[data-key="${CSS.escape(n.key)}"]`);
    el?.scrollIntoView({ block: "nearest" });
    el?.focus();
  }

  let treeEl = $state<HTMLDivElement | null>(null);

  function showRelated(scope: string) {
    if (scope === "file") {
      const tab = ide.activeTab;
      if (!tab || tab.remoteHost || !projectRoot || !tab.id.startsWith(projectRoot + "/")) {
        ide.notify("Open a file of this project in the editor first");
        return;
      }
      void ide.loadRelatedTests("file", tab.id);
    } else if (scope === "uncommitted" || scope === "branch") {
      void ide.loadRelatedTests(scope);
    }
    expanded.add("g:related");
  }

  // Uncommitted changes move as the user edits: follow the git status while that group shows.
  let relatedTimer: ReturnType<typeof setTimeout> | null = null;
  let lastChanges: unknown = null;
  $effect(() => {
    const changes = ide.gitStatus?.changes;
    if (related?.scope !== "uncommitted" || changes === lastChanges) return;
    const first = lastChanges === null;
    lastChanges = changes;
    if (first) return;
    if (relatedTimer) clearTimeout(relatedTimer);
    relatedTimer = setTimeout(() => {
      relatedTimer = null;
      ide.refreshRelatedTests();
    }, 1000);
  });
  $effect(() => () => {
    if (relatedTimer) clearTimeout(relatedTimer);
  });

  function timeAgo(at: number): string {
    const s = Math.max(0, Math.round((Date.now() - at) / 1000));
    if (s < 60) return "just now";
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
    return new Date(at).toLocaleDateString();
  }

  function toggleCheck(n: TestNode) {
    ide.setTestSelection(toggleNode(n, selected));
  }

  function runNode(n: TestNode) {
    void ide.runTestTargets(nodeTargets(roots, n), n.leaves);
  }

  function runSelected() {
    void ide.runTestTargets(selectionTargets(roots, selected), [...selected]);
  }

  function runFailed() {
    const ids = new Set(failedIds);
    void ide.runTestTargets(selectionTargets(roots, ids), [...ids]);
  }

  function debugNode(n: TestNode) {
    if (n.item) void ide.debugTestItem(n.item);
  }

  function openNode(n: TestNode) {
    if (n.filePath && n.kind !== "project") void ide.openFileAt(n.filePath, n.line ?? 1);
  }

  function onRowKey(e: KeyboardEvent, n: TestNode) {
    if (e.key === "F8" && tools) {
      e.preventDefault();
      void gotoFailed(e.shiftKey ? -1 : 1);
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (e.metaKey || e.ctrlKey) runNode(n);
      else openNode(n);
    } else if (e.key === " ") {
      e.preventDefault();
      toggleCheck(n);
    } else if (e.key === "ArrowRight" && n.children.length > 0 && !expanded.has(n.key)) {
      toggleExpand(n);
    } else if (e.key === "ArrowLeft" && expanded.has(n.key)) {
      toggleExpand(n);
    }
  }

  function editCommand(n: TestNode) {
    const p = n.project;
    commandDialog = {
      id: p.id.slice("custom:".length),
      name: p.name,
      dir: p.relDir === "." ? "" : p.relDir,
      command: p.command ?? "",
    };
  }

  function indeterminate(node: HTMLInputElement, on: boolean) {
    node.indeterminate = on;
    return {
      update(v: boolean) {
        node.indeterminate = v;
      },
    };
  }

  function runnerLabel(n: TestNode): string {
    return n.project.kind === "custom" ? n.project.command || "custom" : n.project.runner;
  }
</script>

<div class="tr-shell">
  <div class="tr-toolbar">
    <div class="tb-left">
      {#if ide.testRunning}
        <button type="button" class="tb-btn danger" onclick={() => void ide.stopTestRun()}>
          ■ Stop
        </button>
      {:else}
        <button
          type="button"
          class="tb-btn primary"
          disabled={selected.size === 0}
          title="Run the checked tests"
          onclick={runSelected}
        >
          ▶ Run Selected{selected.size > 0 ? ` (${selected.size})` : ""}
        </button>
        <button
          type="button"
          class="tb-btn"
          disabled={failedIds.length === 0}
          title="Run the tests that failed last time"
          onclick={runFailed}
        >
          Run Failed{failedIds.length > 0 ? ` (${failedIds.length})` : ""}
        </button>
        <button
          type="button"
          class="tb-btn"
          disabled={!focused || !canDebug(focused)}
          title="Debug the highlighted test"
          onclick={() => focused && debugNode(focused)}
        >
          Debug
        </button>
        <button
          type="button"
          class="tb-btn"
          title="Run the last run again"
          onclick={() => void ide.rerunLastTests()}
        >
          ↻ Rerun
        </button>
      {/if}

      <span class="sep"></span>

      <input
        class="tr-filter"
        type="search"
        placeholder="Filter tests"
        spellcheck="false"
        bind:value={query}
      />
      <button
        type="button"
        class="flt-btn"
        class:active={failedOnly}
        title="Show failed tests only"
        onclick={() => (failedOnly = !failedOnly)}
      >
        Failed
      </button>
      {#if tools}
        <select
          class="tb-select"
          title="Group the tests"
          aria-label="Group By"
          value={groupBy}
          onchange={(e) => setGroupBy((e.currentTarget as HTMLSelectElement).value as GroupBy)}
        >
          <option value="folders">By Folder</option>
          <option value="files">By File</option>
          <option value="status">By Status</option>
        </select>
        <select
          class="tb-select"
          title="Show the tests related to a change on top of the tree"
          aria-label="Related Tests"
          value=""
          disabled={!projectRoot || roots.length === 0}
          onchange={(e) => {
            const el = e.currentTarget as HTMLSelectElement;
            showRelated(el.value);
            el.value = "";
          }}
        >
          <option value="" disabled>Related…</option>
          <option value="uncommitted">Affected by Uncommitted Changes</option>
          <option value="branch">Affected by Branch Changes</option>
          <option value="file">Related to Current File</option>
        </select>
        <button
          type="button"
          class="icon-btn"
          title="Previous Failed Test (Shift+F8)"
          aria-label="Previous Failed Test"
          disabled={failedIds.length === 0}
          onclick={() => void gotoFailed(-1)}
        >
          ↑✕
        </button>
        <button
          type="button"
          class="icon-btn"
          title="Next Failed Test (F8)"
          aria-label="Next Failed Test"
          disabled={failedIds.length === 0}
          onclick={() => void gotoFailed(1)}
        >
          ↓✕
        </button>
      {/if}
    </div>

    <div class="tb-right">
      {#if ide.testRunning}
        <span class="pill running">Running {ide.testRunnerName || "tests"}...</span>
      {:else if ide.testSummary}
        <span class="pill ok">✓ {passedCount}</span>
        {#if failedCount > 0}
          <span class="pill err">✕ {failedCount}</span>
        {/if}
        {#if skippedCount > 0}
          <span class="pill dim">○ {skippedCount}</span>
        {/if}
        <span class="dur">{ide.testSummary.durationMs} ms</span>
      {/if}
      <span class="sep"></span>
      {#if tools}
        <div class="hist-wrap">
          <button
            type="button"
            class="icon-btn"
            class:active={historyOpen}
            title="Run History"
            aria-label="Run History"
            aria-expanded={historyOpen}
            onclick={() => (historyOpen = !historyOpen)}
          >
            ◷
          </button>
          {#if historyOpen}
            <div class="hist-pop" role="dialog" aria-label="Run History">
              <div class="hist-head">
                <span>Recent Runs</span>
                <button
                  type="button"
                  class="link-btn"
                  disabled={ide.testHistory.runs.length === 0 &&
                    Object.keys(ide.testHistory.tests).length === 0}
                  onclick={() => {
                    historyOpen = false;
                    void ide.clearTestHistory();
                  }}
                >
                  Clear History…
                </button>
              </div>
              {#if ide.testHistory.runs.length === 0}
                <div class="hist-empty">No runs recorded yet.</div>
              {:else}
                {#each [...ide.testHistory.runs].reverse() as run (run.at)}
                  <div class="hist-row">
                    <span class="hist-when" title={new Date(run.at).toLocaleString()}>
                      {timeAgo(run.at)}
                    </span>
                    <span class="pill ok">✓ {run.passed}</span>
                    {#if run.failed > 0}<span class="pill err">✕ {run.failed}</span>{/if}
                    {#if run.skipped > 0}<span class="pill dim">○ {run.skipped}</span>{/if}
                    {#if run.newFailures > 0}
                      <span class="mark mark-new">{run.newFailures} new</span>
                    {/if}
                    <span class="hist-dur">{formatMs(run.durationMs)}</span>
                  </div>
                {/each}
              {/if}
            </div>
          {/if}
        </div>
      {/if}
      <button
        type="button"
        class="icon-btn"
        title="Expand All"
        aria-label="Expand All"
        onclick={() => expandAll(true)}
      >
        ⊞
      </button>
      <button
        type="button"
        class="icon-btn"
        title="Collapse All"
        aria-label="Collapse All"
        onclick={() => expandAll(false)}
      >
        ⊟
      </button>
      <button
        type="button"
        class="icon-btn"
        title="Add Test Command (for languages without built-in support)"
        aria-label="Add Test Command"
        disabled={!projectRoot}
        onclick={() => (commandDialog = { id: "", name: "", dir: "", command: "" })}
      >
        +
      </button>
      <button
        type="button"
        class="icon-btn"
        class:spin={ide.testTreeLoading}
        title="Find Tests Again"
        aria-label="Find Tests Again"
        disabled={!projectRoot || ide.testTreeLoading}
        onclick={() => void ide.loadTestTree()}
      >
        ⟳
      </button>
    </div>
  </div>

  <div class="tr-split">
    <div class="tr-tree" role="tree" aria-label="Tests" bind:this={treeEl}>
      {#if !projectRoot}
        <div class="empty">The test runner works with local projects.</div>
      {:else if ide.testTreeError}
        <div class="empty err">{ide.testTreeError}</div>
      {:else if roots.length === 0}
        <div class="empty">
          {#if ide.testTreeLoading}
            Looking for tests...
          {:else}
            No tests found. Scarp finds <code>go test</code>, <code>pytest</code> / Django,
            <code>vitest</code> / <code>jest</code> / <code>node --test</code> and
            <code>cargo test</code> tests in every sub-project. For other languages, add a test
            command with <strong>+</strong>.
          {/if}
        </div>
      {:else}
        {#if ide.testTree?.truncated}
          <div class="notice">The project is very large: only part of it was searched.</div>
        {/if}
        <div class="tree-head">
          <span>
            {allLeaves} tests in {roots.length} sub-project{roots.length === 1 ? "" : "s"}
          </span>
          {#if selected.size > 0}
            <button type="button" class="link-btn" onclick={() => ide.setTestSelection([])}>
              Clear selection
            </button>
          {/if}
        </div>
        {#if related}
          <div class="related-bar">
            <span class="related-title">{relatedLabel(related)}</span>
            <span class="related-state" class:err={!!related.error}>
              {#if related.loading}
                Looking for related tests...
              {:else if related.error}
                {related.error}
              {:else if related.changedCount === 0}
                {related.scope === "file" ? "" : "No changed files."}
              {:else if related.files.length === 0}
                No test is related to {related.changedCount} changed file{related.changedCount === 1
                  ? ""
                  : "s"}.
              {:else}
                {related.files.length} test file{related.files.length === 1 ? "" : "s"} for {related.changedCount}
                changed file{related.changedCount === 1 ? "" : "s"}
              {/if}
            </span>
            <button
              type="button"
              class="icon-btn"
              title="Look Again"
              aria-label="Look for Related Tests Again"
              disabled={related.loading}
              onclick={() => ide.refreshRelatedTests()}
            >
              ⟳
            </button>
            <button
              type="button"
              class="icon-btn"
              title="Hide Related Tests"
              aria-label="Hide Related Tests"
              onclick={() => ide.closeRelatedTests()}
            >
              ✕
            </button>
          </div>
        {/if}
        {#each rows as { node, depth } (node.key)}
          {@const st = nodeStatus(node, idx)}
          {@const cs = checkState(node, selected)}
          <div
            class="tc-row"
            class:selected={focusedKey === node.key}
            class:project={node.kind === "project" || node.kind === "group"}
            class:group={node.kind === "group"}
            data-key={node.key}
            role="treeitem"
            aria-selected={focusedKey === node.key}
            aria-expanded={node.children.length > 0
              ? expanded.has(node.key) || filtering
              : undefined}
            tabindex="0"
            style:padding-left={`${4 + depth * 14}px`}
            onclick={() => (focusedKey = node.key)}
            ondblclick={() => openNode(node)}
            onkeydown={(e) => onRowKey(e, node)}
          >
            {#if node.children.length > 0}
              <button
                type="button"
                class="chev"
                class:open={expanded.has(node.key) || filtering}
                aria-label={expanded.has(node.key) ? "Collapse" : "Expand"}
                tabindex="-1"
                onclick={(e) => {
                  e.stopPropagation();
                  toggleExpand(node);
                }}
              >
                ▸
              </button>
            {:else}
              <span class="chev-space"></span>
            {/if}
            <input
              type="checkbox"
              class="chk"
              tabindex="-1"
              checked={cs === "all"}
              use:indeterminate={cs === "some"}
              aria-label={`Select ${node.label}`}
              onclick={(e) => {
                e.stopPropagation();
                toggleCheck(node);
              }}
            />
            <span class={`st st-${st}`}>{statusIcon(st)}</span>
            <span
              class="tc-name"
              class:file={node.kind === "file"}
              class:dir={node.kind === "dir"}
              title={node.filePath ?? node.dirPath ?? node.label}
            >
              {node.label}
            </span>
            {#if node.hint && tools}
              <span class="tc-hint" title={node.hint}>{node.hint}</span>
            {/if}
            {#if tools && (node.kind === "group" || node.kind === "project" || node.kind === "dir") && node.leaves.length > 0 && !(node.kind === "project" && node.project.kind === "custom")}
              {@const c = counts(node, idx)}
              <span class="tc-counts" title="Failed, passed and all tests">
                {#if c.failed > 0}<span class="cnt-err">✕{c.failed}</span>{/if}
                {#if c.passed > 0}<span class="cnt-ok">✓{c.passed}</span>{/if}
                <span class="cnt-all">{c.total}</span>
              </span>
            {/if}
            {#if node.kind === "project"}
              <span class="runner" title={runnerLabel(node)}>{runnerLabel(node)}</span>
            {:else if node.kind === "test" && node.item}
              {@const r = ide.testResults.get(node.item.id)}
              {@const rec = tools ? ide.testHistory.tests[node.item.id] : undefined}
              {#if tools}
                {@const m = testMark(rec)}
                {#if m.mark === "new"}
                  <span class="mark mark-new" title="Failed in the last run after passing before">
                    new
                  </span>
                {:else if m.mark === "flaky"}
                  <span
                    class="mark mark-flaky"
                    title={`Flipped between passing and failing ${m.count} times in its recent runs`}
                  >
                    flaky
                  </span>
                {:else if m.mark === "streak"}
                  <span class="mark mark-streak" title={`Failed ${m.count} runs in a row`}>
                    ×{m.count}
                  </span>
                {/if}
              {/if}
              {#if r && r.durationMs > 0}
                <span class="tc-dur">{r.durationMs}ms</span>
              {:else if rec && rec.d > 0}
                <span class="tc-dur" title="Duration of the last run">{rec.d}ms</span>
              {/if}
            {/if}
            <div class="tc-acts">
              {#if node.kind === "project" && node.project.kind === "custom"}
                <button
                  type="button"
                  class="mini-btn neutral"
                  title="Edit Test Command"
                  onclick={(e) => {
                    e.stopPropagation();
                    editCommand(node);
                  }}
                >
                  ✎
                </button>
                <button
                  type="button"
                  class="mini-btn neutral"
                  title="Remove Test Command"
                  onclick={(e) => {
                    e.stopPropagation();
                    void ide.removeTestCommand(
                      node.project.id.slice("custom:".length),
                      node.project.name,
                    );
                  }}
                >
                  ✕
                </button>
              {/if}
              <button
                type="button"
                class="mini-btn"
                title="Run"
                disabled={ide.testRunning}
                onclick={(e) => {
                  e.stopPropagation();
                  runNode(node);
                }}
              >
                ▶
              </button>
              {#if canDebug(node)}
                <button
                  type="button"
                  class="mini-btn dbg"
                  title="Debug this test"
                  onclick={(e) => {
                    e.stopPropagation();
                    debugNode(node);
                  }}
                >
                  🐞
                </button>
              {/if}
            </div>
          </div>
        {/each}
      {/if}
    </div>

    <div class="tr-out">
      {#if ide.testCommand}
        <div class="cmd-bar" title={ide.testCommand}>$ {ide.testCommand}</div>
      {/if}
      <pre class="out-pre">{outputText || "Test output will appear here."}</pre>
    </div>
  </div>
</div>

{#if commandDialog}
  <TestCommandDialog
    initial={commandDialog}
    root={projectRoot}
    onclose={() => (commandDialog = null)}
  />
{/if}

<style>
  .tr-shell {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-panel);
  }

  .tr-toolbar {
    height: 30px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .tb-left,
  .tb-right {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
  }

  .sep {
    width: 1px;
    height: 14px;
    background: var(--bg-active);
    margin: 0 2px;
  }

  .tb-btn,
  .flt-btn {
    height: 21px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    white-space: nowrap;
  }

  .tb-btn:hover:not(:disabled),
  .flt-btn:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .tb-btn:disabled,
  .icon-btn:disabled,
  .mini-btn:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .tb-btn.primary {
    background: color-mix(in srgb, var(--green) 20%, transparent);
    border-color: color-mix(in srgb, var(--green) 55%, transparent);
    color: var(--green);
    font-weight: 500;
  }

  .tb-btn.primary:hover:not(:disabled) {
    background: color-mix(in srgb, var(--green) 26%, transparent);
    color: var(--green);
  }

  .tb-btn.danger {
    background: color-mix(in srgb, var(--red) 20%, transparent);
    border-color: color-mix(in srgb, var(--red) 55%, transparent);
    color: var(--red);
  }

  .flt-btn.active {
    background: color-mix(in srgb, var(--red) 18%, transparent);
    border-color: color-mix(in srgb, var(--red) 50%, transparent);
    color: var(--red);
  }

  .tr-filter {
    height: 21px;
    width: 150px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-input, var(--bg-surface));
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .icon-btn {
    width: 22px;
    height: 21px;
    border-radius: 3px;
    font-size: 12px;
    color: var(--text-secondary);
    background: transparent;
  }

  .icon-btn:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .icon-btn.spin {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }

  .pill {
    height: 18px;
    padding: 0 7px;
    border-radius: 9px;
    font-size: 10.5px;
    display: inline-flex;
    align-items: center;
    white-space: nowrap;
  }

  .pill.ok {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 14%, transparent);
  }

  .pill.err {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 14%, transparent);
  }

  .pill.dim {
    color: var(--text-muted);
    background: var(--bg-active);
  }

  .pill.running {
    color: var(--accent-text);
    background: color-mix(in srgb, var(--accent) 14%, transparent);
  }

  .dur {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .tr-split {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: minmax(280px, 40%) 1fr;
    overflow: hidden;
  }

  .tr-tree {
    border-right: 1px solid var(--border-subtle);
    /* The scrollbar's 6px are always taken (its track is transparent), so expanding a group
       does not shift the rows. WebKit ignores scrollbar-gutter. */
    overflow-x: auto;
    overflow-y: scroll;
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .tree-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 2px 6px 4px;
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .link-btn {
    font-size: 10.5px;
    color: var(--accent-text);
    background: none;
  }

  .link-btn:hover {
    text-decoration: underline;
  }

  .notice {
    margin: 2px 4px 4px;
    padding: 4px 8px;
    border-radius: 3px;
    font-size: 10.5px;
    color: var(--text-secondary);
    background: color-mix(in srgb, var(--yellow, #d8a400) 14%, transparent);
  }

  .tc-row {
    min-height: 22px;
    padding-right: 6px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    gap: 4px;
    font-size: 11.5px;
    cursor: pointer;
    flex-shrink: 0;
  }

  .tc-row:hover {
    background: var(--bg-hover);
  }

  .tc-row.selected {
    background: var(--bg-selected);
  }

  .tc-row:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }

  .chev,
  .chev-space {
    width: 14px;
    flex-shrink: 0;
  }

  .chev {
    height: 16px;
    font-size: 9px;
    color: var(--text-muted);
    background: none;
    transition: transform 0.1s;
  }

  .chev.open {
    transform: rotate(90deg);
  }

  .chk {
    margin: 0 2px 0 0;
    flex-shrink: 0;
  }

  .st {
    font-family: var(--font-mono);
    font-size: 11px;
    font-weight: 700;
    width: 12px;
    text-align: center;
    flex-shrink: 0;
  }

  .st-passed {
    color: var(--green);
  }

  .st-failed {
    color: var(--red);
  }

  .st-skipped {
    color: var(--text-muted);
  }

  .st-running {
    color: var(--accent-text);
    animation: pulse 1s ease-in-out infinite;
  }

  @keyframes pulse {
    50% {
      opacity: 0.35;
    }
  }

  .tc-name {
    font-family: var(--font-mono);
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  .tc-row.project .tc-name {
    font-family: var(--font-ui, inherit);
    font-weight: 600;
  }

  .tc-name.file {
    color: var(--text-secondary);
  }

  .runner {
    font-size: 10px;
    color: var(--text-muted);
    max-width: 140px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 1;
  }

  .tc-dur {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .tc-hint {
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    flex-shrink: 1;
  }

  .tc-name.dir {
    color: var(--text-secondary);
  }

  .tc-row.group .tc-name {
    font-weight: 600;
  }

  .tc-counts {
    display: inline-flex;
    gap: 5px;
    font-family: var(--font-mono);
    font-size: 10px;
    flex-shrink: 0;
  }

  .cnt-err {
    color: var(--red);
  }

  .cnt-ok {
    color: var(--green);
  }

  .cnt-all {
    color: var(--text-muted);
  }

  .mark {
    height: 15px;
    padding: 0 5px;
    border-radius: 3px;
    font-size: 9.5px;
    font-weight: 600;
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    text-transform: uppercase;
  }

  .mark-new {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 16%, transparent);
  }

  .mark-flaky {
    color: var(--orange);
    background: color-mix(in srgb, var(--orange) 16%, transparent);
  }

  .mark-streak {
    color: var(--red);
    background: var(--bg-active);
    text-transform: none;
  }

  .tb-select {
    height: 21px;
    padding: 0 4px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-input, var(--bg-surface));
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    max-width: 130px;
  }

  .icon-btn.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .tb-left .icon-btn {
    width: auto;
    padding: 0 4px;
    font-size: 11px;
  }

  .related-bar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 3px 8px;
    font-size: 11px;
    background: color-mix(in srgb, var(--accent) 8%, transparent);
    border-bottom: 1px solid var(--border-subtle);
  }

  .related-title {
    font-weight: 600;
    color: var(--text-primary);
    white-space: nowrap;
  }

  .related-state {
    color: var(--text-muted);
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .related-state.err {
    color: var(--red);
  }

  .hist-wrap {
    position: relative;
  }

  .hist-pop {
    position: absolute;
    right: 0;
    top: 24px;
    z-index: 20;
    width: 320px;
    max-height: 320px;
    overflow: auto;
    padding: 6px;
    border-radius: 6px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    box-shadow: 0 6px 20px rgba(0, 0, 0, 0.3);
  }

  .hist-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-secondary);
    padding: 2px 4px 6px;
  }

  .hist-empty {
    font-size: 11px;
    color: var(--text-muted);
    padding: 6px 4px;
  }

  .hist-row {
    display: flex;
    align-items: center;
    gap: 5px;
    padding: 3px 4px;
    font-size: 11px;
  }

  .hist-when {
    width: 80px;
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .hist-dur {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .tc-acts {
    display: none;
    align-items: center;
    gap: 3px;
    flex-shrink: 0;
  }

  .tc-row:hover .tc-acts,
  .tc-row.selected .tc-acts {
    display: inline-flex;
  }

  .mini-btn {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    font-size: 9.5px;
    color: var(--green);
    background: var(--bg-active);
  }

  .mini-btn.neutral {
    color: var(--text-secondary);
  }

  .mini-btn:hover:not(:disabled) {
    background: var(--border-strong);
  }

  .mini-btn.dbg {
    font-size: 10px;
  }

  .tr-out {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }

  .cmd-bar {
    padding: 4px 10px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-strong);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .out-pre {
    flex: 1;
    margin: 0;
    padding: 8px 10px;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.5;
    color: var(--text-primary);
    -webkit-user-select: text;
    user-select: text;
    white-space: pre-wrap;
    word-break: break-word;
  }

  .empty {
    padding: 16px 12px;
    font-size: 11.5px;
    color: var(--text-muted);
    line-height: 1.5;
  }

  .empty.err {
    color: var(--red);
  }

  .empty code {
    font-family: var(--font-mono);
    color: var(--accent-text);
  }
</style>
