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
</script>

<footer class="statusbar">
  <div class="left">
    <button
      class="status-item git-chip"
      onclick={() => {
        ide.bottomTab = "git";
        ide.bottomVisible = !ide.bottomVisible;
      }}
      title="Toggle Git Panel (Cmd+J)"
    >
      <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.5">
        <circle cx="4.5" cy="3.5" r="1.75" />
        <circle cx="4.5" cy="12.5" r="1.75" />
        <circle cx="11.5" cy="6.5" r="1.75" />
        <path d="M4.5 5.25v5.5M4.5 5.5c0 2 7 0 7 2.5" />
      </svg>
      <span>{ide.workspace?.isGitRepo ? "Git Ready (Stage 2)" : "No Git"}</span>
    </button>

    {#if ide.toast}
      <span class="toast-inline">{ide.toast}</span>
    {/if}
  </div>

  <div class="right">
    {#if ide.activeTab && !ide.activeTab.isBinary}
      <span class="status-item">
        Ln {cursor.line}, Col {cursor.col}
        {#if cursor.selectedChars > 0}
          <span class="sel-count">({cursor.selectedChars} sel)</span>
        {/if}
      </span>
      <span class="sep"></span>
      <span class="status-item lang-item">
        <span class="lang-dot" style:background={langMeta?.color}></span>
        {langMeta?.label}
      </span>
      <span class="sep"></span>
      <span class="status-item">UTF-8</span>
      <span class="sep"></span>
      <span class="status-item">LF</span>
    {:else}
      <span class="status-item muted">scarp v0.1</span>
    {/if}
  </div>
</footer>

<style>
  .statusbar {
    height: var(--statusbar-h);
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 10px;
    background: var(--bg-surface);
    border-top: 1px solid var(--border-subtle);
    font-size: 11.5px;
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .left,
  .right {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .status-item {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--text-secondary);
    padding: 1px 4px;
    border-radius: 4px;
  }

  .git-chip:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .toast-inline {
    color: var(--accent);
    font-size: 11.5px;
  }

  .sel-count {
    color: var(--text-muted);
    margin-left: 2px;
  }

  .lang-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
  }

  .sep {
    width: 1px;
    height: 11px;
    background: var(--border-subtle);
  }

  .muted {
    color: var(--text-muted);
  }
</style>
