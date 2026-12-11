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
  import PullRequestsPanel from "./PullRequestsPanel.svelte";
  import DatabasePanel from "./DatabasePanel.svelte";

  let mountedTerminalKeys = $state<string[]>([]);
  let activeTermKey = $derived(ide.activeProjectRoot || "__default__");
  let labelOpen = $state(false);
  let labelText = $state("");

  // Lazily mount a dedicated TerminalPanel for each project when Terminal is opened in it.
  $effect(() => {
    const visible = ide.bottomVisible && ide.bottomTab === "terminal";
    const key = activeTermKey;
    if (!visible) return;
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

  function openHistoryTab() {
    ide.bottomTab = "history";
    if (!ide.fileHistoryPath && ide.activeTab && !ide.activeTab.isBinary) {
      void ide.openFileHistory(ide.activeTab.relPath, "local");
    }
  }

  async function submitLabel() {
    const txt = labelText.trim();
    labelOpen = false;
    labelText = "";
    if (txt && ide.fileHistoryPath) {
      await ide.putLocalHistoryLabel(ide.fileHistoryPath, txt);
    }
  }
</script>

<section class="bottom-panel">
  <div class="header">
    <div class="tabs">
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "git"}
        onclick={() => {
          ide.bottomTab = "git";
          void ide.refreshGitLog();
        }}
      >
        Git Log
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "console"}
        onclick={() => {
          ide.bottomTab = "console";
          void ide.refreshGitConsole();
        }}
      >
        Git Console
        {#if ide.gitConsole.length > 0}
          <span class="pill">{ide.gitConsole.length}</span>
        {/if}
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "problems"}
        onclick={() => (ide.bottomTab = "problems")}
      >
        Problems
        {#if ide.totalProblemErrors > 0}
          <span class="pill err-pill">✕ {ide.totalProblemErrors}</span>
        {/if}
        {#if ide.totalProblemWarnings > 0}
          <span class="pill warn-pill">▲ {ide.totalProblemWarnings}</span>
        {/if}
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "tests"}
        onclick={() => (ide.bottomTab = "tests")}
      >
        Tests
        {#if ide.testRunning}
          <span class="pill live-pill">…</span>
        {:else if ide.testSummary}
          {#if ide.testSummary.failed > 0}
            <span class="pill err-pill">✕ {ide.testSummary.failed}</span>
          {:else if ide.testSummary.passed > 0}
            <span class="pill live-pill">✓ {ide.testSummary.passed}</span>
          {/if}
        {/if}
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "debug"}
        onclick={() => (ide.bottomTab = "debug")}
      >
        Debug
        {#if ide.debugState === "paused"}
          <span class="pill warn-pill">paused</span>
        {:else if ide.debugState === "running"}
          <span class="pill live-pill">live</span>
        {/if}
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "profiler"}
        onclick={() => (ide.bottomTab = "profiler")}
      >
        Profiler
        {#if ide.profileRunning}
          <span class="pill live-pill">…</span>
        {:else if ide.profileReport}
          <span class="pill">{ide.profileReport.totalLabel}</span>
        {/if}
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "terminal"}
        onclick={() => {
          ide.bottomTab = "terminal";
          void ide.handleFocusLossAutoSave();
        }}
      >
        Terminal
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "docker"}
        onclick={() => ide.openDockerPanel()}
      >
        Docker
        {#if ide.activeProject?.remoteHost}
          <span class="pill live-pill">{ide.activeProject.remoteHost}</span>
        {:else if ide.dockerResources?.containers?.length}
          <span class="pill">{ide.dockerResources.containers.length}</span>
        {/if}
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "history"}
        onclick={openHistoryTab}
      >
        History
        {#if ide.fileHistoryPath}
          <span class="pill">{ide.fileHistoryPath.split("/").pop()}</span>
        {/if}
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "prs"}
        onclick={() => (ide.bottomTab = "prs")}
      >
        Pull Requests
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "database"}
        onclick={() => (ide.bottomTab = "database")}
      >
        Database
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "todo"}
        onclick={() => (ide.bottomTab = "todo")}
      >
        TODO
      </button>
      <button
        type="button"
        class="tab"
        class:active={ide.bottomTab === "activity"}
        onclick={() => (ide.bottomTab = "activity")}
      >
        Activity
        {#if ide.activity.length > 0}
          <span class="pill">{ide.activity.length}</span>
        {/if}
      </button>
    </div>

    <button
      type="button"
      class="close-btn"
      title="Hide Bottom Panel (Cmd+J)"
      onclick={() => (ide.bottomVisible = false)}
    >
      ×
    </button>
  </div>

  <div class="body">
    <!-- Dedicated per-project TerminalPanel instances: stay alive in background when switching projects -->
    {#each mountedTerminalKeys as projKey (projKey)}
      {@const proj = ide.projects.find((p) => p.info.root === projKey)}
      {@const isCurrent = ide.bottomTab === "terminal" && projKey === activeTermKey}
      <div class="tab-pane" class:hidden={!isCurrent}>
        <TerminalPanel
          projectKey={projKey}
          projectRoot={proj?.info.root || ide.defaultFolder || ""}
          projectName={proj?.info.name || "Local"}
          remoteHost={proj?.remoteHost}
          remoteRoot={proj?.remoteRoot}
          panelActive={ide.bottomVisible && isCurrent}
        />
      </div>
    {/each}

    {#if ide.bottomTab === "git"}
      <div class="tab-pane">
        <GitLogPanel />
      </div>
    {:else if ide.bottomTab === "tests"}
      <div class="tab-pane">
        <TestRunnerPanel />
      </div>
    {:else if ide.bottomTab === "debug"}
      <div class="tab-pane">
        <DebugPanel />
      </div>
    {:else if ide.bottomTab === "profiler"}
      <div class="tab-pane">
        <ProfilerPanel />
      </div>
    {:else if ide.bottomTab === "console"}
      <div class="console-view">
        <div class="hist-hdr">
          <span class="h-path">Git Command Output (stdout / stderr)</span>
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
    {:else if ide.bottomTab === "problems"}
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
                  : `${st.serverName} not installed: ${st.installHint}`}
              >
                <span class="lsp-dot"></span>
                {st.serverName}
              </span>
            {/each}
            <button type="button" class="lbl-btn" onclick={() => ide.openSettings()}>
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
    {:else if ide.bottomTab === "history"}
      <div class="history-view">
        <div class="hist-hdr">
          <div class="h-seg">
            <button
              type="button"
              class:active={ide.historyMode === "local"}
              onclick={() => (ide.historyMode = "local")}
            >
              Local History ({ide.localHistorySnapshots.length})
            </button>
            <button
              type="button"
              class:active={ide.historyMode === "git"}
              onclick={() => (ide.historyMode = "git")}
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
                  onclick={() => void ide.openCommitDiff(entry.hash, ide.fileHistoryPath!)}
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
    {:else if ide.bottomTab === "docker"}
      <div class="tab-pane">
        <DockerPanel />
      </div>
    {:else if ide.bottomTab === "prs"}
      <div class="tab-pane">
        <PullRequestsPanel />
      </div>
    {:else if ide.bottomTab === "database"}
      <div class="tab-pane">
        <DatabasePanel />
      </div>
    {:else if ide.bottomTab === "todo"}
      <div class="tab-pane">
        <TodoPanel />
      </div>
    {:else if ide.bottomTab === "activity"}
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
    cursor: pointer;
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
