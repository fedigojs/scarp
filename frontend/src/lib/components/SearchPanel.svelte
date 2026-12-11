<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import FileIcon from "./FileIcon.svelte";

  let showReplace = $state(false);
  let confirmReplaceAll = $state(false);
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;

  function triggerSearch() {
    confirmReplaceAll = false;
    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => {
      void ide.runProjectSearch();
    }, 180);
  }

  function handleReplaceAll() {
    if (!confirmReplaceAll) {
      confirmReplaceAll = true;
      return;
    }
    confirmReplaceAll = false;
    void ide.replaceInProject();
  }
</script>

<div class="search-panel">
  <div class="panel-header">
    <span class="title">Search</span>
    <button
      type="button"
      class="tbtn"
      class:active={showReplace}
      onclick={() => (showReplace = !showReplace)}
      title="Toggle Replace"
    >
      Replace
    </button>
  </div>

  {#if !ide.activeProject}
    <div class="empty">Open a project to search across files.</div>
  {:else}
    <div class="controls">
      <div class="input-row">
        <input
          bind:value={ide.activeProject.searchQuery}
          oninput={triggerSearch}
          placeholder="Search in project..."
          onkeydown={(e) => {
            if (e.key === "Enter") void ide.runProjectSearch();
          }}
        />
        <button
          type="button"
          class="flag-btn"
          class:active={ide.activeProject.searchCase}
          title="Match Case"
          onclick={() => {
            ide.activeProject!.searchCase = !ide.activeProject!.searchCase;
            void ide.runProjectSearch();
          }}
        >
          Aa
        </button>
        <button
          type="button"
          class="flag-btn"
          class:active={ide.activeProject.searchRegex}
          title="Use Regular Expression"
          onclick={() => {
            ide.activeProject!.searchRegex = !ide.activeProject!.searchRegex;
            void ide.runProjectSearch();
          }}
        >
          .*
        </button>
      </div>

      {#if showReplace}
        <div class="input-row">
          <input bind:value={ide.activeProject.searchReplace} placeholder="Replace with..." />
          <button
            type="button"
            class="rep-btn"
            class:danger={confirmReplaceAll}
            disabled={ide.searchBusy || !ide.activeProject.searchResults?.totalMatches}
            onclick={handleReplaceAll}
            onmouseleave={() => (confirmReplaceAll = false)}
          >
            {confirmReplaceAll ? "Confirm" : "All"}
          </button>
        </div>
      {/if}

      <input
        class="glob-input"
        bind:value={ide.activeProject.searchGlob}
        oninput={triggerSearch}
        placeholder="File filter (e.g. *.go, *.svelte)"
      />
    </div>

    <div class="summary">
      {#if ide.searchBusy}
        <span>Searching...</span>
      {:else if ide.activeProject.searchResults}
        <span>
          {ide.activeProject.searchResults.totalMatches} match{ide.activeProject.searchResults
            .totalMatches === 1
            ? ""
            : "es"}
          in {(ide.activeProject.searchResults.files ?? []).length} file{(
            ide.activeProject.searchResults.files ?? []
          ).length === 1
            ? ""
            : "s"}
          {ide.activeProject.searchResults.truncated ? " (truncated)" : ""}
        </span>
      {:else}
        <span>Type to search across {ide.activeProject.info.name}</span>
      {/if}
    </div>

    <div class="results-scroll">
      {#each ide.activeProject.searchResults?.files ?? [] as fileRes (fileRes.path)}
        <div class="file-group">
          <div class="file-hdr" title={fileRes.relPath}>
            <FileIcon name={fileRes.name} size={14} />
            <span class="fname">{fileRes.name}</span>
            <span class="fpath">{fileRes.relPath}</span>
            <span class="fcnt">{(fileRes.matches ?? []).length}</span>
          </div>

          {#each fileRes.matches ?? [] as m (`${fileRes.path}:${m.line}:${m.col}`)}
            <button
              type="button"
              class="match-row"
              onclick={() => void ide.openFileAt(fileRes.path, m.line, m.col)}
            >
              <span class="lno">{m.line}</span>
              <span class="ltxt">
                {m.lineText.slice(0, m.matchStart)}<mark>
                  {m.lineText.slice(m.matchStart, m.matchEnd)}
                </mark>{m.lineText.slice(m.matchEnd)}
              </span>
            </button>
          {/each}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .search-panel {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    overflow: hidden;
  }

  .panel-header {
    height: 31px;
    padding: 0 8px 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title {
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--text-secondary);
  }

  .tbtn {
    height: 20px;
    padding: 0 6px;
    border-radius: 2px;
    font-size: 10.5px;
    color: var(--text-muted);
    border: 1px solid transparent;
  }

  .tbtn:hover,
  .tbtn.active {
    background: var(--bg-active);
    color: var(--text-primary);
    border-color: var(--border-strong);
  }

  .controls {
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .input-row {
    display: flex;
    gap: 4px;
  }

  input {
    flex: 1;
    min-width: 0;
    height: 24px;
    padding: 0 7px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    border-radius: 2px;
    font-size: 12px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  input:focus {
    border-color: var(--accent);
  }

  .glob-input {
    height: 22px;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .flag-btn,
  .rep-btn {
    height: 24px;
    padding: 0 6px;
    border-radius: 2px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .flag-btn:hover,
  .rep-btn:hover:not(:disabled) {
    color: var(--text-primary);
    border-color: var(--border-strong);
  }

  .flag-btn.active {
    background: var(--accent-soft);
    border-color: var(--accent);
    color: var(--accent-text);
  }

  .rep-btn.danger {
    background: color-mix(in srgb, var(--red) 20%, transparent);
    border-color: var(--red);
    color: var(--red);
  }

  .rep-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .summary {
    height: 23px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    font-size: 10.5px;
    color: var(--text-muted);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .results-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 4px 0 14px;
  }

  .file-group {
    margin-bottom: 6px;
  }

  .file-hdr {
    height: 22px;
    padding: 0 8px 0 10px;
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    color: var(--text-primary);
  }

  .fname {
    font-weight: 500;
    flex-shrink: 0;
  }

  .fpath {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  .fcnt {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .match-row {
    width: 100%;
    height: 21px;
    padding: 0 8px 0 16px;
    display: flex;
    align-items: center;
    gap: 8px;
    text-align: left;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
  }

  .match-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .lno {
    width: 30px;
    text-align: right;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .ltxt {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  mark {
    background: color-mix(in srgb, var(--accent) 28%, transparent);
    color: var(--text-bright);
    border-radius: 1px;
    padding: 0 1px;
  }

  .empty {
    padding: 16px 12px;
    color: var(--text-muted);
    font-size: 12px;
  }
</style>
