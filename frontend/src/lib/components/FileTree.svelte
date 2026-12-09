<script lang="ts">
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import FileTreeNode from "./FileTreeNode.svelte";

  let rootEntries = $derived(
    ide.workspace ? (ide.treeMap[ide.workspace.root] ?? []) : []
  );

  let showRootInlineCreate = $derived(
    !!ide.workspace && ide.inlineCreate?.parentDir === ide.workspace.root
  );

  let createValue = $state("");
  let createInputEl: HTMLInputElement | undefined = $state();

  $effect(() => {
    if (showRootInlineCreate) {
      createValue = "";
      tick().then(() => createInputEl?.focus());
    }
  });
</script>

<aside class="sidebar">
  {#if ide.sidebarTool === "files"}
    <div class="sidebar-header">
      <span class="title" title={ide.workspace?.root ?? ""}>
        {ide.workspace ? ide.workspace.name : "Project"}
      </span>
      {#if ide.workspace}
        <div class="tools">
          <button
            class="tool-btn"
            title="New File (Cmd+N)"
            onclick={() => ide.startInlineCreate("file")}
          >
            <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
              <path d="M4 2h5.2L12.5 5.3V14H4V2Z" />
              <path d="M8 7v4M6 9h4" stroke-linecap="round" />
            </svg>
          </button>
          <button
            class="tool-btn"
            title="New Folder"
            onclick={() => ide.startInlineCreate("dir")}
          >
            <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
              <path d="M1.75 4.25A1.25 1.25 0 0 1 3 3h2.6l1.3 1.5H13a1.25 1.25 0 0 1 1.25 1.25v6A1.25 1.25 0 0 1 13 13H3a1.25 1.25 0 0 1-1.25-1.25v-7.5Z" />
              <path d="M8 6.75v3.5M6.25 8.5h3.5" stroke-linecap="round" />
            </svg>
          </button>
          <button
            class="tool-btn"
            title="Refresh Tree"
            onclick={() => ide.refreshTree()}
          >
            <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
              <path d="M13 8a5 5 0 1 1-1.35-3.42M13 3v2.5h-2.5" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </button>
          <button
            class="tool-btn"
            title="Collapse All"
            onclick={() => ide.collapseAll()}
          >
            <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4">
              <path d="M4.5 5.5 8 2.75 11.5 5.5M4.5 10.5 8 13.25l3.5-2.75" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </button>
        </div>
      {/if}
    </div>

    {#if !ide.workspace}
      <div class="empty-state">
        <p>No workspace opened.</p>
        <button class="open-btn" onclick={() => ide.openFolderDialog()}>
          Open Folder...
        </button>
      </div>
    {:else}
      <div class="tree-scroll" role="tree">
        {#if showRootInlineCreate}
          <div class="root-inline">
            <input
              bind:this={createInputEl}
              bind:value={createValue}
              class="inline-input"
              placeholder={ide.inlineCreate?.kind === "dir" ? "Folder name..." : "File name..."}
              onblur={() => void ide.commitInlineCreate(createValue)}
              onkeydown={(e) => {
                if (e.key === "Enter") void ide.commitInlineCreate(createValue);
                if (e.key === "Escape") ide.inlineCreate = null;
              }}
            />
          </div>
        {/if}

        {#each rootEntries as entry (entry.path)}
          <FileTreeNode {entry} depth={0} />
        {/each}
      </div>
    {/if}
  {:else}
    <div class="sidebar-header">
      <span class="title">Commit (Git)</span>
    </div>
    <div class="git-placeholder">
      <div class="badge">Stage 2</div>
      <h3>JetBrains-style Commit Panel</h3>
      <p>
        {#if ide.workspace?.isGitRepo}
          Git repository detected in <strong>{ide.workspace.name}</strong>.
        {:else}
          Open a Git repository to inspect changes.
        {/if}
      </p>
      <ul>
        <li>File tree with checkboxes &amp; hunk staging</li>
        <li>Side-by-side diff via <code>@codemirror/merge</code></li>
        <li>Commit, Amend &amp; Commit + Push</li>
      </ul>
    </div>
  {/if}
</aside>

<style>
  .sidebar {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    overflow: hidden;
  }

  .sidebar-header {
    height: 34px;
    padding: 0 8px 0 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title {
    font-size: 11.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .tool-btn {
    width: 22px;
    height: 22px;
    border-radius: 4px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
  }

  .tool-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .tree-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 6px 0 16px;
  }

  .root-inline {
    padding: 2px 10px 6px;
  }

  .inline-input {
    width: 100%;
    height: 24px;
    padding: 0 7px;
    border-radius: 4px;
    border: 1px solid var(--accent);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }

  .empty-state {
    padding: 24px 16px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 10px;
    color: var(--text-muted);
    font-size: 12.5px;
  }

  .empty-state p {
    margin: 0;
  }

  .open-btn {
    padding: 6px 12px;
    border-radius: 6px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-size: 12px;
  }

  .open-btn:hover {
    background: var(--bg-hover);
  }

  .git-placeholder {
    padding: 16px 14px;
    color: var(--text-secondary);
    font-size: 12.5px;
    line-height: 1.5;
  }

  .git-placeholder .badge {
    display: inline-block;
    font-size: 10.5px;
    font-weight: 600;
    color: var(--accent);
    background: var(--accent-soft);
    padding: 2px 7px;
    border-radius: 4px;
    margin-bottom: 8px;
  }

  .git-placeholder h3 {
    margin: 0 0 6px;
    font-size: 13px;
    color: var(--text-primary);
  }

  .git-placeholder p {
    margin: 0 0 10px;
  }

  .git-placeholder ul {
    margin: 0;
    padding-left: 16px;
    color: var(--text-muted);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .git-placeholder code {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
  }
</style>
