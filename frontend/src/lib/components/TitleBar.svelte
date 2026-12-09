<script lang="ts">
  import { ide } from "../state/ide.svelte";
</script>

<header class="titlebar">
  <div class="left">
    <div class="brand" title="scarp IDE">
      <span class="brand-glyph">◆</span>
      <span class="brand-name">scarp</span>
    </div>

    <button
      class="workspace-pill"
      onclick={() => ide.openFolderDialog()}
      title={ide.workspace ? ide.workspace.root : "Open Workspace Folder (Cmd+O)"}
    >
      <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
        <path d="M1.75 4.25A1.25 1.25 0 0 1 3 3h2.6l1.3 1.5H13a1.25 1.25 0 0 1 1.25 1.25v6A1.25 1.25 0 0 1 13 13H3a1.25 1.25 0 0 1-1.25-1.25v-7.5Z" />
      </svg>
      <span>{ide.workspace ? ide.workspace.name : "Open Folder..."}</span>
      {#if ide.workspace?.isGitRepo}
        <span class="git-dot" title="Git repository detected">git</span>
      {/if}
    </button>
  </div>

  <div class="center">
    <button
      class="search-trigger"
      disabled={!ide.workspace}
      onclick={() => ide.openQuickOpen()}
      title="Quick Open File (Cmd+P)"
    >
      <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5">
        <circle cx="7" cy="7" r="4.5" />
        <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
      </svg>
      <span class="search-label">
        {ide.workspace ? `Search files in ${ide.workspace.name}...` : "Open a folder to search files"}
      </span>
      <kbd>⌘P</kbd>
    </button>
  </div>

  <div class="right">
    <button
      class="icon-btn"
      class:active={ide.sidebarVisible}
      onclick={() => (ide.sidebarVisible = !ide.sidebarVisible)}
      title="Toggle Sidebar (Cmd+B)"
    >
      <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.4">
        <rect x="1.75" y="2.5" width="12.5" height="11" rx="1.6" />
        <line x1="5.75" y1="2.5" x2="5.75" y2="13.5" />
      </svg>
    </button>
    <button
      class="icon-btn"
      class:active={ide.bottomVisible}
      onclick={() => (ide.bottomVisible = !ide.bottomVisible)}
      title="Toggle Bottom Panel (Cmd+J)"
    >
      <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.4">
        <rect x="1.75" y="2.5" width="12.5" height="11" rx="1.6" />
        <line x1="1.75" y1="9.75" x2="14.25" y2="9.75" />
      </svg>
    </button>
  </div>
</header>

<style>
  .titlebar {
    height: var(--titlebar-h);
    display: grid;
    grid-template-columns: 1fr minmax(220px, 420px) 1fr;
    align-items: center;
    padding: 0 12px 0 78px; /* 78px reserves space for macOS traffic lights */
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    --wails-draggable: drag;
    flex-shrink: 0;
  }

  .left,
  .center,
  .right {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .center {
    justify-content: center;
  }

  .right {
    justify-content: flex-end;
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 5px;
    font-weight: 600;
    letter-spacing: 0.02em;
    color: var(--text-primary);
    font-size: 12.5px;
  }

  .brand-glyph {
    color: var(--accent);
    font-size: 11px;
  }

  .workspace-pill {
    --wails-draggable: no-drag;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 4px 8px;
    border-radius: 6px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
    font-size: 12px;
    transition: background 0.12s, color 0.12s, border-color 0.12s;
  }

  .workspace-pill:hover {
    background: var(--bg-hover);
    border-color: var(--border-strong);
    color: var(--text-primary);
  }

  .git-dot {
    font-size: 10px;
    font-family: var(--font-mono);
    padding: 0 5px;
    border-radius: 4px;
    background: var(--accent-soft);
    color: var(--accent);
    line-height: 1.5;
  }

  .search-trigger {
    --wails-draggable: no-drag;
    width: 100%;
    height: 25px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 9px;
    border-radius: 6px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    color: var(--text-muted);
    font-size: 12px;
    transition: border-color 0.12s, color 0.12s;
  }

  .search-trigger:not(:disabled):hover {
    border-color: var(--border-strong);
    color: var(--text-secondary);
  }

  .search-trigger:disabled {
    opacity: 0.55;
    cursor: default;
  }

  .search-label {
    flex: 1;
    text-align: left;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .search-trigger kbd {
    font-family: var(--font-ui);
    font-size: 10.5px;
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-muted);
  }

  .icon-btn {
    --wails-draggable: no-drag;
    width: 26px;
    height: 24px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: 5px;
    color: var(--text-muted);
    transition: background 0.12s, color 0.12s;
  }

  .icon-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .icon-btn.active {
    color: var(--accent);
    background: var(--accent-soft);
  }
</style>
