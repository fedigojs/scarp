<script lang="ts">
  import { ide } from "../state/ide.svelte";
</script>

<section class="bottom-panel">
  <div class="header">
    <div class="tabs">
      <button
        class="tab"
        class:active={ide.bottomTab === "git"}
        onclick={() => (ide.bottomTab = "git")}
      >
        Git Log
      </button>
      <button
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
      class="close-btn"
      title="Hide Bottom Panel (Cmd+J)"
      onclick={() => (ide.bottomVisible = false)}
    >
      ×
    </button>
  </div>

  <div class="body">
    {#if ide.bottomTab === "git"}
      <div class="git-stage-info">
        <span class="chip">Next Up · Stage 2</span>
        <p>
          <strong>Git Log &amp; Branch Graph</strong> will dock right here — JetBrains-style 3-pane layout:
          Branch filter on the left, SVG commit graph in the center, and commit file list + side-by-side diff on the right.
        </p>
      </div>
    {:else}
      <div class="log-list">
        {#if ide.activity.length === 0}
          <div class="empty">No workspace activity yet.</div>
        {:else}
          {#each ide.activity as item (item.id)}
            <div class="log-row">
              <span class="time">{item.time}</span>
              <span class="kind" class:save={item.kind === "save"} class:fs={item.kind === "fs"} class:error={item.kind === "error"}>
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
    height: 30px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .tabs {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .tab {
    height: 22px;
    padding: 0 8px;
    border-radius: 5px;
    font-size: 12px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .tab:hover {
    color: var(--text-secondary);
    background: var(--bg-hover);
  }

  .tab.active {
    color: var(--text-primary);
    background: var(--bg-active);
  }

  .pill {
    font-size: 10px;
    font-family: var(--font-mono);
    padding: 0 5px;
    border-radius: 999px;
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-secondary);
  }

  .close-btn {
    width: 22px;
    height: 22px;
    border-radius: 4px;
    font-size: 15px;
    color: var(--text-muted);
  }

  .close-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .body {
    flex: 1;
    overflow: auto;
    padding: 10px 14px;
  }

  .git-stage-info {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    color: var(--text-secondary);
    font-size: 12.5px;
    max-width: 660px;
  }

  .git-stage-info p {
    margin: 0;
    line-height: 1.5;
  }

  .git-stage-info strong {
    color: var(--text-primary);
  }

  .chip {
    font-size: 11px;
    font-weight: 600;
    padding: 2px 8px;
    border-radius: 4px;
    background: var(--accent-soft);
    color: var(--accent);
  }

  .log-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-family: var(--font-mono);
    font-size: 11.5px;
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
    width: 42px;
    text-transform: uppercase;
    font-size: 10px;
    color: var(--blue);
  }

  .kind.save {
    color: var(--green);
  }

  .kind.fs {
    color: var(--accent);
  }

  .kind.error {
    color: var(--red);
  }

  .msg {
    color: var(--text-secondary);
  }

  .empty {
    color: var(--text-muted);
    font-family: var(--font-ui);
    font-size: 12px;
  }
</style>
