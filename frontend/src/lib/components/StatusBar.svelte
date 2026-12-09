<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { getLanguageMeta } from "../editor/languages";
  import type { CursorInfo } from "../editor/CodeEditor.svelte";

  interface Props {
    cursor: CursorInfo;
  }

  let { cursor }: Props = $props();

  let langMeta = $derived(
    ide.activeTab ? getLanguageMeta(ide.activeTab.language) : null
  );
  let changesCount = $derived(ide.gitStatus?.changes?.length ?? 0);
</script>

<footer class="statusbar">
  <div class="left">
    <button
      type="button"
      class="status-item git-chip"
      onclick={() => {
        ide.bottomTab = "git";
        ide.bottomVisible = !ide.bottomVisible;
        if (ide.bottomVisible) void ide.refreshGitLog();
      }}
      title="Toggle Git Log (Cmd+9)"
    >
      <svg viewBox="0 0 16 16" width="11" height="11" fill="none" stroke="currentColor" stroke-width="1.5">
        <circle cx="4.5" cy="3.5" r="1.6" />
        <circle cx="4.5" cy="12.5" r="1.6" />
        <circle cx="11.5" cy="6.5" r="1.6" />
        <path d="M4.5 5.1v5.8M4.5 5.5c0 2 7 0 7 2.5" />
      </svg>
      {#if ide.gitStatus?.isRepo}
        <span class="mono">{ide.gitStatus.branch || "HEAD"}</span>
        {#if ide.gitStatus.ahead > 0}
          <span class="ab">↑{ide.gitStatus.ahead}</span>
        {/if}
        {#if ide.gitStatus.behind > 0}
          <span class="ab">↓{ide.gitStatus.behind}</span>
        {/if}
        {#if changesCount > 0}
          <span class="chg">· {changesCount} changed</span>
        {/if}
      {:else}
        <span class="muted">No Git</span>
      {/if}
    </button>

    {#if ide.toast}
      <span class="sep"></span>
      <span class="toast-inline">{ide.toast}</span>
    {/if}
  </div>

  <div class="right">
    {#if ide.activeDiff}
      <span class="status-item mono">DIFF · {ide.activeDiff.diff.path}</span>
    {:else if ide.activeTab && !ide.activeTab.isBinary}
      <span class="status-item mono">
        Ln {cursor.line}, Col {cursor.col}
        {#if cursor.selectedChars > 0}
          <span class="muted">({cursor.selectedChars})</span>
        {/if}
      </span>
      <span class="sep"></span>
      <span class="status-item">
        <span class="lang-dot" style:background={langMeta?.color}></span>
        {langMeta?.label}
      </span>
      <span class="sep"></span>
      <span class="status-item">UTF-8</span>
      <span class="sep"></span>
      <span class="status-item">LF</span>
    {:else}
      <span class="status-item muted mono">scarp 0.2</span>
    {/if}
  </div>
</footer>

<style>
  .statusbar {
    height: var(--statusbar-h);
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 8px;
    background: var(--bg-bar);
    border-top: 1px solid var(--border-subtle);
    font-size: 11px;
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .left,
  .right {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .status-item {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--text-secondary);
    padding: 0 4px;
    height: 18px;
    border-radius: 2px;
  }

  .mono {
    font-family: var(--font-mono);
    font-size: 10.5px;
  }

  .git-chip:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .ab {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--accent);
  }

  .chg {
    color: var(--dirty);
  }

  .toast-inline {
    color: var(--accent);
    font-size: 11px;
  }

  .lang-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
  }

  .sep {
    width: 1px;
    height: 10px;
    background: var(--border-subtle);
  }

  .muted {
    color: var(--text-muted);
  }
</style>
