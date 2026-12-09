<script lang="ts">
  import { ide } from "../state/ide.svelte";
</script>

<header class="titlebar">
  <div class="left">
    <div class="brand" title="scarp IDE">
      <svg viewBox="0 0 16 16" width="13" height="13" fill="none" aria-hidden="true">
        <path d="M2.5 12.5 8 2.5l5.5 10h-2.4L8 6.8l-3.1 5.7H2.5Z" fill="currentColor" />
      </svg>
      <span>scarp</span>
    </div>

    <button
      type="button"
      class="tb-btn"
      onclick={() => ide.openFolderDialog()}
      title="Open Project in New Tab (Cmd+O)"
    >
      <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.4">
        <path d="M1.75 4.25A1 1 0 0 1 2.75 3.25h2.7l1.25 1.4h6.55a1 1 0 0 1 1 1v6.1a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1v-7.5Z" />
      </svg>
      <span>Open</span>
    </button>

    {#if ide.gitStatus?.isRepo}
      <div class="git-quick">
        <button
          type="button"
          class="tb-btn branch-btn"
          onclick={() => {
            ide.bottomTab = "git";
            ide.bottomVisible = true;
          }}
          title="Open Git Log & Branches (Cmd+9)"
        >
          <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.4">
            <circle cx="4.5" cy="3.5" r="1.6" />
            <circle cx="4.5" cy="12.5" r="1.6" />
            <circle cx="11.5" cy="6.5" r="1.6" />
            <path d="M4.5 5.1v5.8M4.5 5.5c0 2 7 0 7 2.5" />
          </svg>
          <span class="branch-name">{ide.gitStatus.branch || "HEAD"}</span>
          {#if ide.gitStatus.ahead > 0}
            <span class="ab">↑{ide.gitStatus.ahead}</span>
          {/if}
          {#if ide.gitStatus.behind > 0}
            <span class="ab">↓{ide.gitStatus.behind}</span>
          {/if}
        </button>

        <button
          type="button"
          class="icon-btn"
          disabled={ide.gitBusy}
          onclick={() => void ide.fetchRepo()}
          title="Git Fetch All"
        >
          <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
            <path d="M13 8a5 5 0 1 1-1.35-3.42M13 3v2.5h-2.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <button
          type="button"
          class="icon-btn"
          disabled={ide.gitBusy}
          onclick={() => void ide.pullRepo()}
          title="Git Pull (Cmd+T)"
        >
          <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
            <path d="M8 2.5v9M4.75 8.5 8 11.75 11.25 8.5M3 13.5h10" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <button
          type="button"
          class="icon-btn"
          disabled={ide.gitBusy}
          onclick={() => void ide.openPushDialog()}
          title="Push Commits... (Cmd+Shift+K)"
        >
          <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
            <path d="M8 12.5v-9M4.75 6.5 8 3.25 11.25 6.5M3 13.5h10" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
      </div>
    {/if}
  </div>

  <div class="center">
    <button
      type="button"
      class="search-trigger"
      disabled={!ide.workspace}
      onclick={() => ide.openQuickOpen()}
      title="Quick Open File (Cmd+P)"
    >
      <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.5">
        <circle cx="7" cy="7" r="4.5" />
        <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
      </svg>
      <span class="search-label">
        {ide.workspace ? `${ide.workspace.name} — Jump to file...` : "Open a project..."}
      </span>
      <kbd>⌘P</kbd>
    </button>
  </div>

  <div class="right">
    <button
      type="button"
      class="icon-btn"
      class:active={ide.sidebarVisible}
      onclick={() => (ide.sidebarVisible = !ide.sidebarVisible)}
      title="Toggle Sidebar (Cmd+B)"
    >
      <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
        <rect x="1.75" y="2.5" width="12.5" height="11" rx="1" />
        <line x1="5.75" y1="2.5" x2="5.75" y2="13.5" />
      </svg>
    </button>
    <button
      type="button"
      class="icon-btn"
      class:active={ide.bottomVisible}
      onclick={() => (ide.bottomVisible = !ide.bottomVisible)}
      title="Toggle Bottom Panel (Cmd+J)"
    >
      <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
        <rect x="1.75" y="2.5" width="12.5" height="11" rx="1" />
        <line x1="1.75" y1="9.75" x2="14.25" y2="9.75" />
      </svg>
    </button>
  </div>
</header>

<style>
  .titlebar {
    height: var(--titlebar-h);
    display: grid;
    grid-template-columns: 1fr minmax(200px, 380px) 1fr;
    align-items: center;
    padding: 0 10px 0 76px;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    --wails-draggable: drag;
    flex-shrink: 0;
  }

  .left,
  .center,
  .right {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .center {
    justify-content: center;
  }

  .right {
    justify-content: flex-end;
  }

  .brand {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-weight: 600;
    letter-spacing: 0.03em;
    color: var(--text-primary);
    font-size: 12px;
    margin-right: 4px;
  }

  .brand svg {
    color: var(--text-secondary);
  }

  .tb-btn {
    --wails-draggable: no-drag;
    height: 23px;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 0 7px;
    border-radius: var(--radius-sm);
    background: transparent;
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
    font-size: 11.5px;
    transition: background 0.1s, color 0.1s, border-color 0.1s;
    flex-shrink: 0;
  }

  .tb-btn:hover {
    background: var(--bg-hover);
    border-color: var(--border-strong);
    color: var(--text-primary);
  }

  .git-quick {
    --wails-draggable: no-drag;
    display: inline-flex;
    align-items: center;
    gap: 2px;
    padding-left: 6px;
    border-left: 1px solid var(--border-subtle);
    min-width: 0;
  }

  .branch-btn {
    max-width: 170px;
  }

  .branch-name {
    font-family: var(--font-mono);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ab {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--accent);
  }

  .search-trigger {
    --wails-draggable: no-drag;
    width: 100%;
    height: 23px;
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 0 8px;
    border-radius: var(--radius-sm);
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    color: var(--text-muted);
    font-size: 11.5px;
  }

  .search-trigger:not(:disabled):hover {
    border-color: var(--border-strong);
    color: var(--text-secondary);
  }

  .search-trigger:disabled {
    opacity: 0.5;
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
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .icon-btn {
    --wails-draggable: no-drag;
    width: 24px;
    height: 23px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: var(--radius-sm);
    color: var(--text-muted);
    transition: background 0.1s, color 0.1s;
  }

  .icon-btn:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .icon-btn:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .icon-btn.active {
    color: var(--text-primary);
    background: var(--bg-active);
  }
</style>
