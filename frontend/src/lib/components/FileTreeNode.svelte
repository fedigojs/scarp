<script lang="ts">
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { getFileBadgeColor } from "../editor/languages";
  import type { FileEntry } from "../../../bindings/scarp/internal/workspace/models";
  import FileTreeNode from "./FileTreeNode.svelte";

  interface Props {
    entry: FileEntry;
    depth: number;
  }

  let { entry, depth }: Props = $props();

  let isExpanded = $derived(entry.isDir && !!ide.expandedDirs[entry.path]);
  let isActive = $derived(ide.activeTabId === entry.path);
  let isSelected = $derived(ide.selectedTreePath === entry.path);
  let children = $derived(entry.isDir ? (ide.treeMap[entry.path] ?? []) : []);
  let isDirty = $derived(
    !entry.isDir && ide.tabs.some((t) => t.id === entry.path && t.dirty)
  );
  let showInlineHere = $derived(
    entry.isDir && ide.inlineCreate?.parentDir === entry.path
  );

  let renaming = $state(false);
  let renameValue = $state("");
  let renameInputEl: HTMLInputElement | undefined = $state();
  let createValue = $state("");
  let createInputEl: HTMLInputElement | undefined = $state();
  let confirmDelete = $state(false);

  $effect(() => {
    if (showInlineHere) {
      createValue = "";
      tick().then(() => createInputEl?.focus());
    }
  });

  function handleClick() {
    confirmDelete = false;
    ide.selectedTreePath = entry.path;
    if (entry.isDir) {
      void ide.toggleDir(entry.path);
    } else {
      void ide.openFile(entry.path);
    }
  }

  async function startRename(e: MouseEvent) {
    e.stopPropagation();
    confirmDelete = false;
    renameValue = entry.name;
    renaming = true;
    await tick();
    renameInputEl?.focus();
    const dotIdx = entry.isDir ? -1 : entry.name.lastIndexOf(".");
    if (dotIdx > 0) {
      renameInputEl?.setSelectionRange(0, dotIdx);
    } else {
      renameInputEl?.select();
    }
  }

  async function submitRename() {
    if (!renaming) return;
    const next = renameValue.trim();
    renaming = false;
    if (next && next !== entry.name) {
      await ide.renameEntry(entry.path, next);
    }
  }

  function handleDelete(e: MouseEvent) {
    e.stopPropagation();
    if (!confirmDelete) {
      confirmDelete = true;
      return;
    }
    confirmDelete = false;
    void ide.deleteEntry(entry.path);
  }
</script>

<div class="node">
  <div
    class="row"
    class:active={isActive}
    class:selected={isSelected && !isActive}
    style:padding-left={`${10 + depth * 14}px`}
    role="treeitem"
    aria-selected={isSelected}
    tabindex="0"
    onclick={handleClick}
    onkeydown={(e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        handleClick();
      }
    }}
    onmouseleave={() => (confirmDelete = false)}
  >
    {#if entry.isDir}
      <span class="chevron" class:open={isExpanded}>
        <svg viewBox="0 0 12 12" width="10" height="10" fill="none" stroke="currentColor" stroke-width="1.6">
          <path d="M4.25 2.5 7.75 6l-3.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </span>
      <svg class="folder-icon" viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.35">
        <path d="M1.75 4.25A1.25 1.25 0 0 1 3 3h2.6l1.3 1.5H13a1.25 1.25 0 0 1 1.25 1.25v6A1.25 1.25 0 0 1 13 13H3a1.25 1.25 0 0 1-1.25-1.25v-7.5Z" />
      </svg>
    {:else}
      <span class="chevron spacer"></span>
      <span class="file-dot" style:background={getFileBadgeColor(entry.name)}></span>
    {/if}

    {#if renaming}
      <input
        bind:this={renameInputEl}
        bind:value={renameValue}
        class="inline-input"
        onclick={(e) => e.stopPropagation()}
        onblur={submitRename}
        onkeydown={(e) => {
          if (e.key === "Enter") void submitRename();
          if (e.key === "Escape") renaming = false;
        }}
      />
    {:else}
      <span class="name" class:muted={entry.name.startsWith(".") || entry.name === "node_modules"}>
        {entry.name}
      </span>
      {#if isDirty}
        <span class="dirty-dot" title="Unsaved changes"></span>
      {/if}
    {/if}

    {#if !renaming}
      <div class="row-actions">
        {#if entry.isDir}
          <button
            class="act-btn"
            title="New File inside folder"
            onclick={(e) => {
              e.stopPropagation();
              ide.startInlineCreate("file", entry.path);
            }}
          >
            +
          </button>
        {/if}
        <button class="act-btn" title="Rename" onclick={startRename}>✎</button>
        <button
          class="act-btn"
          class:danger={confirmDelete}
          title={confirmDelete ? "Click again to permanently delete" : "Delete"}
          onclick={handleDelete}
        >
          {confirmDelete ? "✓" : "×"}
        </button>
      </div>
    {/if}
  </div>

  {#if isExpanded}
    <div class="children" role="group">
      {#if showInlineHere}
        <div class="inline-create-row" style:padding-left={`${24 + (depth + 1) * 14}px`}>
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

      {#each children as child (child.path)}
        <FileTreeNode entry={child} depth={depth + 1} />
      {/each}
    </div>
  {/if}
</div>

<style>
  .row {
    height: 25px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding-right: 6px;
    cursor: pointer;
    color: var(--text-secondary);
    border-radius: 5px;
    margin: 0 5px;
    position: relative;
  }

  .row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .row.selected {
    background: rgba(255, 255, 255, 0.05);
    color: var(--text-primary);
  }

  .row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .chevron {
    width: 12px;
    height: 12px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    transition: transform 0.12s;
    flex-shrink: 0;
  }

  .chevron.open {
    transform: rotate(90deg);
  }

  .chevron.spacer {
    width: 12px;
  }

  .folder-icon {
    color: #8b96b0;
    flex-shrink: 0;
  }

  .file-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex-shrink: 0;
    margin: 0 3px;
  }

  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12.5px;
  }

  .name.muted {
    color: var(--text-muted);
  }

  .dirty-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--accent);
    flex-shrink: 0;
  }

  .row-actions {
    display: none;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
  }

  .row:hover .row-actions {
    display: flex;
  }

  .act-btn {
    width: 18px;
    height: 18px;
    border-radius: 4px;
    font-size: 11px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .act-btn:hover {
    background: rgba(255, 255, 255, 0.09);
    color: var(--text-primary);
  }

  .act-btn.danger {
    background: rgba(229, 107, 115, 0.2);
    color: var(--red);
  }

  .inline-create-row {
    padding: 2px 8px 2px 24px;
  }

  .inline-input {
    width: 100%;
    height: 22px;
    padding: 0 6px;
    border-radius: 4px;
    border: 1px solid var(--accent);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }
</style>
