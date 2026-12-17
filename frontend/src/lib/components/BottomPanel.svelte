<script lang="ts">
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { parseAnsi } from "../terminal/ansi";
  import GitLogPanel from "./GitLogPanel.svelte";
  import TerminalPanel from "./TerminalPanel.svelte";
  import DockerPanel from "./DockerPanel.svelte";
  import TestRunnerPanel from "./TestRunnerPanel.svelte";
  import DebugPanel from "./DebugPanel.svelte";
  import ProfilerPanel from "./ProfilerPanel.svelte";
  import FileIcon from "./FileIcon.svelte";
  import TodoPanel from "./TodoPanel.svelte";
  import PortsPanel from "./PortsPanel.svelte";
  import CIPanel from "./CIPanel.svelte";
  import PullRequestsPanel from "./PullRequestsPanel.svelte";
  import DatabasePanel from "./DatabasePanel.svelte";
  import ToolWindowIcon from "./ToolWindowIcon.svelte";
  import RunPanel from "./RunPanel.svelte";
  import LogsPanel from "./LogsPanel.svelte";
  import WorktreeStrip from "./WorktreeStrip.svelte";
  import {
    BOTTOM_TAB_LABELS,
    BOTTOM_TOOL_NAMES,
    BOTTOM_TOOL_TABS,
    TOOL_TITLES,
    type BottomTab,
    type BottomTool,
    MOVE_TO_OWN,
    MOVE_TO_SHARED,
    opensInWindow,
  } from "../state/toolWindows";
  import { pendingKeys } from "../terminal/handoff";
  import type { DockMode } from "../state/ide.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";

  interface Props {
    /** The tool window this panel shows. */
    tool: BottomTool;
    /** Pointer down on the header: lets the caller drag the window (tear off / move). */
    onHeaderPointerDown?: (e: PointerEvent) => void;
    /** Shown in its own window: the header docks it back (mode "" = where it was). */
    onDockBack?: (mode: string) => void;
  }

  let { tool, onHeaderPointerDown, onDockBack }: Props = $props();

  let current = $derived(ide.toolTabs[tool]);
  let visible = $derived(ide.isToolVisible(tool));
  let mode = $derived(ide.toolDocks[tool].mode);
  let dockMenu = $state<{ x: number; y: number } | null>(null);

  const DOCK_LABELS: Record<DockMode, string> = {
    bottom: "Dock Bottom",
    left: "Dock Left",
    right: "Dock Right",
    float: "Float",
    window: "Open in New Window",
  };

  let dockMenuItems = $derived.by<ContextMenuItem[]>(() => {
    if (onDockBack) {
      // In a tool window: back into the main window, or into the other kind of window.
      const shared = !!ide.toolDocks[tool].shared;
      return [
        ...(["bottom", "left", "right"] as const).map((m) => ({
          label: DOCK_LABELS[m],
          action: () => onDockBack(m),
        })),
        {
          label: shared ? "Move to Own Window" : "Move to Tools Window",
          action: () => onDockBack(shared ? MOVE_TO_OWN : MOVE_TO_SHARED),
        },
      ];
    }
    const items: ContextMenuItem[] = (["bottom", "left", "right", "float", "window"] as DockMode[])
      .filter((m) => m !== "window" || opensInWindow(tool))
      .map((m) => ({
        label: DOCK_LABELS[m],
        disabled: m === mode,
        action: () => (m === "window" ? void ide.detachTool(tool) : ide.moveToolTo(tool, m)),
      }));
    if (opensInWindow(tool)) {
      items.push({
        label: "Move to Tools Window",
        disabled: mode === "window",
        action: () => void ide.detachTool(tool, true),
      });
    }
    return items;
  });

  function onHeaderDown(e: PointerEvent) {
    if ((e.target as HTMLElement).closest("button, input, select")) return;
    onHeaderPointerDown?.(e);
  }

  // Panels handed back from the Terminal's own window mount at once, with their sessions.
  let mountedTerminalKeys = $state<string[]>(
    untrack(() => (tool === "terminal" ? pendingKeys() : [])),
  );
  let activeTermKey = $derived(ide.activeProjectRoot || "__default__");
  let labelOpen = $state(false);
  let labelText = $state("");

  // Lazily mount a dedicated TerminalPanel for each project when Terminal is opened in it.
  $effect(() => {
    const show = tool === "terminal" && visible && current === "terminal";
    const key = activeTermKey;
    if (!show) return;
    untrack(() => {
      if (!mountedTerminalKeys.includes(key)) {
        mountedTerminalKeys = [...mountedTerminalKeys, key];
      }
    });
  });

  // Unmount (and close PTYs for) TerminalPanels belonging to projects that were closed.
  $effect(() => {
    const openRoots = new Set(ide.projects.map((p) => p.info.root));
    untrack(() => {
      const next = mountedTerminalKeys.filter((k) => k === "__default__" || openRoots.has(k));
      if (next.length !== mountedTerminalKeys.length) {
        mountedTerminalKeys = next;
      }
    });
  });

  let toolTabs = $derived(BOTTOM_TOOL_TABS[tool]);

  async function submitLabel() {
    const txt = labelText.trim();
    labelOpen = false;
    labelText = "";
    if (txt && ide.fileHistoryPath) {
      await ide.putLocalHistoryLabel(ide.fileHistoryPath, txt);
    }
  }
</script>

<section class="bottom-panel" class:floating={mode === "float"}>
  <div class="header" role="toolbar" tabindex="-1" onpointerdown={onHeaderDown}>
    <div class="head-left">
      <span class="tool-name" title={TOOL_TITLES[tool]}>
        <ToolWindowIcon id={tool} />
        {BOTTOM_TOOL_NAMES[tool]}
        {#if toolTabs.length === 1}
          {@render tabPill(toolTabs[0])}
        {/if}
      </span>
      {#if toolTabs.length > 1}
        <div class="tabs">
          {#each toolTabs as tab (tab)}
            <button
              type="button"
              class="tab"
              class:active={current === tab}
              onclick={() => ide.showBottomTab(tab)}
            >
              {BOTTOM_TAB_LABELS[tab]}
              {@render tabPill(tab)}
            </button>
          {/each}
        </div>
      {/if}
      {#if tool === "gitLog"}
        <WorktreeStrip />
      {/if}
    </div>

    <div class="head-acts">
      {#if onDockBack}
        <button
          type="button"
          class="head-btn text"
          title="Put it back into the main window, where it was docked"
          onclick={() => onDockBack("")}
        >
          Dock Back
        </button>
      {:else}
        <button
          type="button"
          class="head-btn"
          title={mode === "float" ? "Dock back" : "Float (drag the header to move or dock it)"}
          onclick={() => ide.moveToolTo(tool, mode === "float" ? ide.lastDockOf(tool) : "float")}
        >
          {#if mode === "float"}
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              stroke="currentColor"
              stroke-width="1.35"
            >
              <rect x="2" y="2.5" width="12" height="11" rx="1.3" />
              <path d="M2 9.5h12" />
            </svg>
          {:else}
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              stroke="currentColor"
              stroke-width="1.35"
            >
              <rect x="1.8" y="4.8" width="8.6" height="8.4" rx="1.2" />
              <path d="M5.6 4.8V2.8h8.6v8.4h-3.8" />
            </svg>
          {/if}
        </button>
        {#if opensInWindow(tool)}
          <button
            type="button"
            class="head-btn"
            title="Open in New Window (move it to another monitor)"
            onclick={() => void ide.detachTool(tool)}
          >
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              stroke="currentColor"
              stroke-width="1.35"
            >
              <rect x="1.8" y="4.2" width="9.5" height="9.5" rx="1.2" />
              <path d="M9 1.8h5.2V7M14.2 1.8 8 8" />
            </svg>
          </button>
        {/if}
      {/if}
      <button
        type="button"
        class="head-btn"
        title="Move to..."
        onclick={(e) => {
          const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
          dockMenu = { x: r.left, y: r.bottom + 2 };
        }}
      >
        <svg viewBox="0 0 16 16" width="12" height="12" fill="currentColor">
          <circle cx="3.5" cy="8" r="1.2" />
          <circle cx="8" cy="8" r="1.2" />
          <circle cx="12.5" cy="8" r="1.2" />
        </svg>
      </button>
      {#if !onDockBack}
        <button type="button" class="close-btn" title="Hide" onclick={() => ide.closeTool(tool)}>
          ×
        </button>
      {/if}
    </div>
  </div>
  {#if dockMenu}
    <ContextMenu
      x={dockMenu.x}
      y={dockMenu.y}
      items={dockMenuItems}
      onClose={() => (dockMenu = null)}
    />
  {/if}

  <div class="body">
    <!-- Dedicated per-project TerminalPanel instances: stay alive in background when switching projects -->
    {#if tool === "terminal"}
      {#each mountedTerminalKeys as projKey (projKey)}
        {@const proj = ide.projects.find((p) => p.info.root === projKey)}
        {@const isCurrent = current === "terminal" && projKey === activeTermKey}
        <div class="tab-pane" class:hidden={!isCurrent}>
          <TerminalPanel
            projectKey={projKey}
            projectRoot={proj?.info.root || ide.defaultFolder || ""}
            projectName={proj?.info.name || "Local"}
            remoteHost={proj?.remoteHost}
            remoteRoot={proj?.remoteRoot}
            panelActive={visible && isCurrent}
          />
        </div>
      {/each}
    {/if}

    <!-- Run output stays mounted so launched configurations keep running and logging. -->
    {#if tool === "run"}
      <div class="tab-pane" class:hidden={current !== "run"}>
        <RunPanel panelActive={visible && current === "run"} />
      </div>
    {/if}

    {#if current === "git"}
      <div class="tab-pane">
        <GitLogPanel />
      </div>
    {:else if current === "tests"}
      <div class="tab-pane">
        <TestRunnerPanel />
      </div>
    {:else if current === "debug"}
      <div class="tab-pane">
        <DebugPanel />
      </div>
    {:else if current === "profiler"}
      <div class="tab-pane">
        <ProfilerPanel />
      </div>
    {:else if current === "console"}
      <div class="console-view">
        <div class="hist-hdr">
          <span class="h-path">Git Command Output (stdout / stderr)</span>
          <button
            type="button"
            class="lbl-btn"
            title="Show the git log file: every command with exit code, kept across restarts"
            onclick={() => void ide.revealGitCommandLog()}
          >
            Open Log File
          </button>
          <button type="button" class="lbl-btn" onclick={() => void ide.clearGitConsole()}>
            Clear
          </button>
        </div>
        <div class="console-scroll">
          {#if ide.gitConsole.length === 0}
            <div class="empty">
              No Git commands executed yet. Commit, Push, Pull, Rebase, Merge, and Stash outputs
              appear here.
            </div>
          {:else}
            {#each ide.gitConsole as entry (entry.id)}
              <div class="c-block" class:failed={entry.failed}>
                <div class="c-cmd">
                  <span class="time">{entry.time}</span>
                  <span class="prompt">&gt;</span>
                  <code>{entry.command}</code>
                </div>
                {#if entry.stdout}
                  <pre class="c-out">{#each parseAnsi(entry.stdout) as seg, i (i)}<span
                        style={seg.style || undefined}>{seg.text}</span
                      >{/each}</pre>
                {/if}
                {#if entry.stderr}
                  <pre
                    class="c-err"
                    class:is-err={entry.failed}>{#each parseAnsi(entry.stderr) as seg, i (i)}<span
                        style={seg.style || undefined}>{seg.text}</span
                      >{/each}</pre>
                {/if}
              </div>
            {/each}
          {/if}
        </div>
      </div>
    {:else if current === "problems"}
      <div class="problems-view">
        <div class="hist-hdr">
          <span class="h-path">
            Project Diagnostics ·
            <span class="p-err">{ide.totalProblemErrors} errors</span>,
            <span class="p-warn">{ide.totalProblemWarnings} warnings</span>
            {#if ide.projectCheckSummary}
              <span class="chk-sum">· {ide.projectCheckSummary}</span>
            {/if}
          </span>
          <div class="lsp-strip">
            <button
              type="button"
              class="chk-btn primary"
              disabled={ide.projectCheckBusy}
              title="Run Go (go vet), Python (ruff/pyright/ast), and TypeScript (tsc) error checkers across the project"
              onclick={() => void ide.runProjectCheck("auto")}
            >
              {ide.projectCheckBusy ? "Checking..." : "▶ Check Project Errors"}
            </button>
            <button
              type="button"
              class="chk-btn"
              disabled={ide.projectCheckBusy}
              onclick={() => void ide.runProjectCheck("go")}
            >
              Go
            </button>
            <button
              type="button"
              class="chk-btn"
              disabled={ide.projectCheckBusy}
              onclick={() => void ide.runProjectCheck("python")}
            >
              Py
            </button>
            <button
              type="button"
              class="chk-btn"
              disabled={ide.projectCheckBusy}
              onclick={() => void ide.runProjectCheck("typescript")}
            >
              TS
            </button>
            {#each ide.projectLSPStatuses as st (st.language)}
              <span
                class="lsp-chip"
                class:on={st.running}
                title={st.running
                  ? `${st.serverName} running`
                  : st.error
                    ? `${st.serverName}: ${st.error}`
                    : `${st.serverName} not installed: ${st.installHint}`}
              >
                <span class="lsp-dot"></span>
                {st.serverName}
              </span>
            {/each}
            <button
              type="button"
              class="lbl-btn"
              onclick={() => ide.openSettings("languageServers")}
            >
              LSP Settings
            </button>
          </div>
        </div>
        <div class="problems-scroll">
          {#if ide.projectProblems.length === 0}
            <div class="empty">
              No problems detected in open files.
              {#if ide.projectLSPStatuses.some((s) => !s.running)}
                Open <strong>LSP Settings</strong> to see language server install commands (<code>
                  gopls
                </code>, <code>pyright-langserver</code>, <code>typescript-language-server</code>).
              {/if}
            </div>
          {:else}
            {#each ide.projectProblems as grp (grp.filePath)}
              <div class="p-group">
                <div class="p-file-hdr">
                  <FileIcon name={grp.fileName} size={14} />
                  <span class="p-fname">{grp.fileName}</span>
                  <span class="p-frel">{grp.relPath}</span>
                  <span class="pill">{grp.items.length}</span>
                </div>
                {#each grp.items as d, idx (idx)}
                  <button
                    type="button"
                    class="p-row"
                    onclick={() => void ide.openFileAt(grp.filePath, d.line, d.col)}
                  >
                    <span
                      class="p-sev"
                      class:err={d.severity === "error"}
                      class:warn={d.severity === "warning"}
                    >
                      {d.severity === "error" ? "✕" : d.severity === "warning" ? "▲" : "i"}
                    </span>
                    <span class="p-msg">{d.message}</span>
                    {#if d.source}
                      <span class="p-src">{d.source}</span>
                    {/if}
                    <span class="p-loc">:{d.line}:{d.col}</span>
                  </button>
                {/each}
              </div>
            {/each}
          {/if}
        </div>
      </div>
    {:else if current === "history"}
      <div class="history-view">
        <div class="hist-hdr">
          <div class="h-seg">
            <button
              type="button"
              class:active={ide.historyMode === "local"}
              onclick={() => ide.setHistoryMode("local")}
            >
              Local History ({ide.localHistorySnapshots.length})
            </button>
            <button
              type="button"
              class:active={ide.historyMode === "git"}
              onclick={() => ide.setHistoryMode("git")}
            >
              Git History ({ide.fileHistoryEntries.length})
            </button>
          </div>
          {#if ide.fileHistoryPath}
            <span class="h-path"><code>{ide.fileHistoryPath}</code></span>
            {#if ide.historyMode === "local"}
              {#if labelOpen}
                <div class="lbl-form">
                  <input
                    class="lbl-input"
                    bind:value={labelText}
                    placeholder="Checkpoint label (e.g. before refactor)..."
                    onkeydown={(e) => {
                      if (e.key === "Enter") void submitLabel();
                      if (e.key === "Escape") labelOpen = false;
                    }}
                  />
                  <button type="button" class="restore-btn" onclick={() => void submitLabel()}>
                    Save
                  </button>
                </div>
              {:else}
                <button
                  type="button"
                  class="lbl-btn"
                  title="Save a named Local History checkpoint you can revert to later"
                  onclick={() => (labelOpen = true)}
                >
                  + Put Label...
                </button>
              {/if}
            {/if}
          {/if}
        </div>

        {#if !ide.fileHistoryPath}
          <div class="empty">
            Open a file (or right-click any file → <strong>Local History</strong>) to compare and
            revert changes.
          </div>
        {:else if ide.historyMode === "git"}
          {#if ide.fileHistoryEntries.length === 0}
            <div class="empty">No Git commits found for <code>{ide.fileHistoryPath}</code>.</div>
          {:else}
            <div class="hist-list">
              {#each ide.fileHistoryEntries as entry (entry.hash)}
                <button
                  type="button"
                  class="hist-row"
                  onclick={() => void ide.openFileHistoryCommit(entry.hash)}
                  title="Open Side-by-Side Diff for this revision"
                >
                  <span class="h-hash">{entry.shortHash}</span>
                  <span class="h-sub">{entry.subject}</span>
                  <span class="h-auth">{entry.author}</span>
                  <span class="h-date">{entry.relDate}</span>
                </button>
              {/each}
            </div>
          {/if}
        {:else}
          {#if ide.localHistorySnapshots.length === 0}
            <div class="empty">
              No Local History snapshots yet. Every save or auto-save automatically records a
              snapshot you can diff &amp; revert.
            </div>
          {:else}
            <div class="hist-list">
              {#each ide.localHistorySnapshots as snap (snap.id)}
                <div
                  class="hist-row"
                  role="button"
                  tabindex="0"
                  onclick={() => void ide.openLocalSnapshotDiff(ide.fileHistoryPath!, snap.id)}
                  onkeydown={(e) => {
                    if (e.key === "Enter")
                      void ide.openLocalSnapshotDiff(ide.fileHistoryPath!, snap.id);
                  }}
                >
                  <span class="h-hash">{snap.timeLabel}</span>
                  <span class="h-sub">{snap.label}</span>
                  <span class="h-auth">{(snap.size / 1024).toFixed(1)} KB · {snap.relTime}</span>
                  <button
                    type="button"
                    class="restore-btn"
                    onclick={(e) => {
                      e.stopPropagation();
                      void ide.restoreLocalSnapshot(ide.fileHistoryPath!, snap.id);
                    }}
                  >
                    Revert
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        {/if}
      </div>
    {:else if current === "docker"}
      <div class="tab-pane">
        <DockerPanel />
      </div>
    {:else if current === "prs"}
      <div class="tab-pane">
        <PullRequestsPanel />
      </div>
    {:else if current === "database"}
      <div class="tab-pane">
        <DatabasePanel />
      </div>
    {:else if current === "todo"}
      <div class="tab-pane">
        <TodoPanel />
      </div>
    {:else if current === "ports"}
      <div class="tab-pane">
        <PortsPanel active={visible} />
      </div>
    {:else if current === "ci"}
      <div class="tab-pane">
        <CIPanel active={visible} />
      </div>
    {:else if current === "logs"}
      <LogsPanel />
    {:else if current === "activity"}
      <div class="activity-scroll">
        <div class="log-list">
          {#if ide.activity.length === 0}
            <div class="empty">No workspace activity yet.</div>
          {:else}
            {#each ide.activity as item (item.id)}
              <div class="log-row">
                <span class="time">{item.time}</span>
                <span
                  class="kind"
                  class:save={item.kind === "save"}
                  class:fs={item.kind === "fs"}
                  class:git={item.kind === "git"}
                  class:lsp={item.kind === "lsp"}
                  class:error={item.kind === "error"}
                >
                  {item.kind}
                </span>
                <span class="msg">{item.message}</span>
              </div>
            {/each}
          {/if}
        </div>
      </div>
    {/if}
  </div>
</section>

{#snippet tabPill(tab: BottomTab)}
  {#if tab === "run"}
    {#if ide.runningRunCount > 0}
      <span class="pill live-pill">{ide.runningRunCount}</span>
    {/if}
  {:else if tab === "console"}
    {#if ide.gitConsole.length > 0}
      <span class="pill">{ide.gitConsole.length}</span>
    {/if}
  {:else if tab === "problems"}
    {#if ide.totalProblemErrors > 0}
      <span class="pill err-pill">✕ {ide.totalProblemErrors}</span>
    {/if}
    {#if ide.totalProblemWarnings > 0}
      <span class="pill warn-pill">▲ {ide.totalProblemWarnings}</span>
    {/if}
  {:else if tab === "tests"}
    {#if ide.testRunning}
      <span class="pill live-pill">…</span>
    {:else if ide.testSummary}
      {#if ide.testSummary.failed > 0}
        <span class="pill err-pill">✕ {ide.testSummary.failed}</span>
      {:else if ide.testSummary.passed > 0}
        <span class="pill live-pill">✓ {ide.testSummary.passed}</span>
      {/if}
    {/if}
  {:else if tab === "debug"}
    {#if ide.debugState === "paused"}
      <span class="pill warn-pill">paused</span>
    {:else if ide.debugState === "running"}
      <span class="pill live-pill">live</span>
    {/if}
  {:else if tab === "profiler"}
    {#if ide.profileRunning}
      <span class="pill live-pill">…</span>
    {:else if ide.profileReport}
      <span class="pill">{ide.profileReport.totalLabel}</span>
    {/if}
  {:else if tab === "docker"}
    {#if ide.activeProject?.remoteHost}
      <span class="pill live-pill">{ide.activeProject.remoteHost}</span>
    {:else if ide.dockerResources?.containers?.length}
      <span class="pill">{ide.dockerResources.containers.length}</span>
    {/if}
  {:else if tab === "history"}
    {#if ide.fileHistoryPath}
      <span class="pill">{ide.fileHistoryPath.split("/").pop()}</span>
    {/if}
  {:else if tab === "activity"}
    {#if ide.activity.length > 0}
      <span class="pill">{ide.activity.length}</span>
    {/if}
  {/if}
{/snippet}

<style>
  .bottom-panel {
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    border-top: 1px solid var(--border-subtle);
    overflow: hidden;
  }

  .header {
    height: 28px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-bar);
    flex-shrink: 0;
  }

  .head-acts {
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .head-btn {
    width: 20px;
    height: 20px;
    border-radius: 2px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .head-btn.text {
    width: auto;
    padding: 0 7px;
    font-size: 11px;
  }
  .head-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .header {
    cursor: default;
  }

  .floating .header {
    cursor: grab;
  }

  .head-left {
    display: flex;
    align-items: stretch;
    height: 100%;
    gap: 6px;
    min-width: 0;
  }

  .tool-name {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 0 10px 0 2px;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-primary);
    border-right: 1px solid var(--border-subtle);
  }

  .tabs {
    display: flex;
    align-items: stretch;
    height: 100%;
    gap: 2px;
  }

  .tab {
    height: 100%;
    padding: 0 10px;
    font-size: 11.5px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    gap: 6px;
    position: relative;
  }

  .tab:hover {
    color: var(--text-secondary);
  }

  .tab.active {
    color: var(--text-primary);
  }

  .tab.active::after {
    content: "";
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 2px;
    background: var(--accent-fill);
  }

  .pill {
    font-size: 10px;
    font-family: var(--font-mono);
    padding: 0 4px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--text-primary) 6%, transparent);
    color: var(--text-muted);
  }

  .close-btn {
    width: 20px;
    height: 20px;
    border-radius: 2px;
    font-size: 14px;
    color: var(--text-muted);
  }

  .close-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .body {
    /* Panels switch to a stacked layout when the window is narrow (left/right dock). */
    container-type: inline-size;
    container-name: toolwin;
    flex: 1;
    min-height: 0;
    overflow: hidden;
    position: relative;
  }

  .tab-pane {
    width: 100%;
    height: 100%;
    overflow: hidden;
  }

  .tab-pane.hidden {
    display: none;
  }

  .activity-scroll {
    height: 100%;
    overflow: auto;
    padding: 8px 12px;
  }

  .history-view {
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
  }

  .hist-hdr {
    height: 28px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 12px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .h-seg {
    display: inline-flex;
    border: 1px solid var(--border-subtle);
    border-radius: 2px;
    overflow: hidden;
  }

  .h-seg button {
    height: 20px;
    padding: 0 8px;
    font-size: 10.5px;
    color: var(--text-muted);
    background: var(--bg-editor);
  }

  .h-seg button + button {
    border-left: 1px solid var(--border-subtle);
  }

  .h-seg button.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .h-path code {
    font-family: var(--font-mono);
    color: var(--text-secondary);
  }

  .hist-list {
    flex: 1;
    overflow-y: auto;
  }

  .hist-row {
    width: 100%;
    height: 25px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 10px;
    text-align: left;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 2%, transparent);
    cursor: var(--cursor-action);
  }

  .hist-row:hover {
    background: var(--bg-hover);
  }

  .h-hash {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
    min-width: 60px;
    flex-shrink: 0;
  }

  .h-sub {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-primary);
  }

  .h-auth {
    font-size: 11px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .h-date {
    font-size: 10.5px;
    color: var(--text-muted);
    width: 90px;
    text-align: right;
  }

  .restore-btn {
    height: 18px;
    padding: 0 7px;
    border-radius: 2px;
    font-size: 10.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .restore-btn:hover {
    background: var(--accent-fill);
    color: var(--on-accent);
    border-color: transparent;
  }

  .log-list {
    display: flex;
    flex-direction: column;
    gap: 3px;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .log-row {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .time {
    color: var(--text-muted);
  }

  .kind {
    width: 38px;
    text-transform: uppercase;
    font-size: 9.5px;
    color: var(--blue);
  }

  .kind.save {
    color: var(--green);
  }

  .kind.fs {
    color: var(--dirty);
  }

  .kind.git {
    color: var(--purple);
  }

  .kind.lsp {
    color: var(--cyan);
  }

  .kind.error {
    color: var(--red);
  }

  .msg {
    color: var(--text-secondary);
  }

  .empty {
    padding: 14px;
    color: var(--text-muted);
    font-family: var(--font-ui);
    font-size: 12px;
  }

  .empty code {
    font-family: var(--font-mono);
    color: var(--text-primary);
  }

  .lbl-btn {
    margin-left: auto;
    height: 20px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .lbl-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .lbl-form {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }

  .lbl-input {
    height: 21px;
    width: 210px;
    padding: 0 7px;
    border-radius: 3px;
    background: var(--bg-editor);
    border: 1px solid var(--accent);
    color: var(--text-primary);
    font-size: 11px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .console-view {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .console-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 6px 10px;
    background: var(--bg-bar);
    font-family: var(--font-mono);
    font-size: 11px;
    -webkit-user-select: text;
    user-select: text;
  }

  .c-block {
    padding: 5px 0;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 4%, transparent);
  }

  .c-cmd {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--accent-text);
  }

  .c-block.failed .c-cmd {
    color: var(--red);
  }

  .c-cmd .prompt {
    color: var(--text-muted);
  }

  .c-out,
  .c-err {
    margin: 3px 0 0 58px;
    white-space: pre-wrap;
    word-break: break-word;
    font-size: 10.5px;
    line-height: 1.45;
    color: var(--text-secondary);
  }

  .c-err.is-err {
    color: var(--red);
  }

  .err-pill {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 16%, transparent);
  }

  .warn-pill {
    color: var(--yellow);
    background: color-mix(in srgb, var(--yellow) 16%, transparent);
  }

  .problems-view {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-editor);
  }

  .p-err {
    color: var(--red);
    font-weight: 600;
  }

  .p-warn {
    color: var(--yellow);
    font-weight: 600;
  }

  .lsp-strip {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .lsp-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 0 6px;
    height: 18px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--text-primary) 4%, transparent);
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .lsp-chip.on {
    color: var(--text-secondary);
  }

  .lsp-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--text-muted);
  }

  .lsp-chip.on .lsp-dot {
    background: var(--green);
  }

  .problems-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 4px 0;
  }

  .p-group {
    margin-bottom: 6px;
  }

  .p-file-hdr {
    height: 22px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 11.5px;
    background: color-mix(in srgb, var(--text-primary) 2%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 3%, transparent);
  }

  .p-fname {
    font-weight: 600;
    color: var(--text-primary);
  }

  .p-frel {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .p-row {
    width: 100%;
    min-height: 23px;
    padding: 2px 10px 2px 22px;
    display: flex;
    align-items: center;
    gap: 8px;
    text-align: left;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .p-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .p-sev {
    width: 12px;
    text-align: center;
    font-size: 10.5px;
    flex-shrink: 0;
    color: var(--blue);
  }

  .p-sev.err {
    color: var(--red);
  }

  .p-sev.warn {
    color: var(--yellow);
  }

  .p-msg {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .p-src {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .p-loc {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .live-pill {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 16%, transparent);
  }

  .chk-sum {
    color: var(--text-muted);
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 400;
  }

  .chk-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 10.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .chk-btn.primary {
    border-color: rgba(74, 136, 255, 0.4);
    color: #9dc0ff;
  }

  .chk-btn:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .chk-btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
</style>
