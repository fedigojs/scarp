<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import GitLogPanel from "./GitLogPanel.svelte";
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
        class:active={ide.bottomTab === "history"}
        onclick={() => (ide.bottomTab = "history")}
      >
        File History
        {#if ide.fileHistoryPath}
          <span class="pill">{ide.fileHistoryPath.split("/").pop()}</span>
        {/if}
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

  <div class="body" class:padded={ide.bottomTab === "activity"}>
    {#if ide.bottomTab === "git"}
      <GitLogPanel />
    {:else if ide.bottomTab === "history"}
      <div class="history-view">
        {#if !ide.fileHistoryPath}
          <div class="empty">Open a file and click <strong>History</strong> in the breadcrumb bar to view its Git history.</div>
        {:else if ide.fileHistoryEntries.length === 0}
          <div class="empty">No commit history found for <code>{ide.fileHistoryPath}</code>.</div>
        {:else}
          <div class="hist-hdr">
            <span>History for <code>{ide.fileHistoryPath}</code> ({ide.fileHistoryEntries.length} revisions)</span>
          </div>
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
      </div>
    {:else}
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
                class:error={item.kind === "error"}
              >
                {item.kind}
              </span>
              <span class="msg">{item.message}</span>
            </div>
          {/each}
        {/if}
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
    background: var(--accent);
  }

  .pill {
    font-size: 10px;
    font-family: var(--font-mono);
    padding: 0 4px;
    border-radius: 2px;
    background: rgba(255, 255, 255, 0.06);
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
  }

  .body.padded {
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
    height: 26px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .hist-hdr code {
    font-family: var(--font-mono);
    color: var(--text-primary);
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
    border-bottom: 1px solid rgba(255, 255, 255, 0.02);
  }

  .hist-row:hover {
    background: var(--bg-hover);
  }

  .h-hash {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent);
    width: 60px;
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
    width: 120px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .h-date {
    font-size: 10.5px;
    color: var(--text-muted);
    width: 90px;
    text-align: right;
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
</style>
