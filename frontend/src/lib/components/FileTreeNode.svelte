<script lang="ts">
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { getFileBadgeColor } from "../editor/languages";
  import type { FileEntry } from "../../../bindings/scarp/internal/workspace/models";
  import FileTreeNode from "./FileTreeNode.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";

  interface Props {
    entry: FileEntry;
    depth: number;
  }

  let { entry, depth }: Props = $props();

  let isExpanded = $derived(entry.isDir && !!ide.expandedDirs[entry.path]);
  let isActive = $derived(!ide.activeDiff && ide.activeTabId === entry.path);
  let isSelected = $derived(ide.selectedTreePath === entry.path);
  let children = $derived(entry.isDir ? (ide.treeMap[entry.path] ?? []) : []);
  let isDirty = $derived(
    !entry.isDir && ide.tabs.some((t) => t.id === entry.path && t.dirty)
  );
  let gitChange = $derived(!entry.isDir ? ide.gitStatusByRelPath[entry.relPath] : undefined);

  let gitColor = $derived.by<string | undefined>(() => {
    if (!gitChange) return undefined;
    if (gitChange.conflicted) return "var(--red)";
    if (gitChange.untracked || gitChange.indexStatus === "A") return "var(--green)";
    if (gitChange.indexStatus === "D" || gitChange.workStatus === "D") return "var(--red)";
    return "var(--blue)";
  });

  let showInlineHere = $derived(
    entry.isDir && ide.inlineCreate?.parentDir === entry.path
  );

  let renaming = $state(false);
  let renameValue = $state("");
  let renameInputEl: HTMLInputElement | undefined = $state();
  let createValue = $state("");
  let createInputEl: HTMLInputElement | undefined = $state();
  let confirmDelete = $state(false);
  let nodeCtx = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  function openNodeMenu(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    ide.selectedTreePath = entry.path;
    const items: ContextMenuItem[] = [];
    if (!entry.isDir) {
      items.push(
        {
          label: "Local History (Show & Revert)...",
          action: () => void ide.openFileHistory(entry.relPath, "local"),
        },
        {
          label: "Git File History",
          disabled: !ide.gitStatus?.isRepo,
          action: () => void ide.openFileHistory(entry.relPath, "git"),
        },
        { divider: true }
      );
    } else {
      items.push(
        {
          label: "New File...",
          action: () => {
            ide.selectedTreePath = entry.path;
            ide.startInlineCreate("file");
          },
        },
        {
          label: "New Folder...",
          action: () => {
            ide.selectedTreePath = entry.path;
            ide.startInlineCreate("dir");
          },
        },
        { divider: true }
      );
    }
    items.push(
      {
        label: "Rename...",
        action: () => {
          confirmDelete = false;
          renameValue = entry.name;
          renaming = true;
          tick().then(() => renameInputEl?.focus());
        },
      },
      {
        label: "Delete",
        danger: true,
        action: () => void ide.deleteEntry(entry.path),
      }
    );
    nodeCtx = { x: e.clientX, y: e.clientY, items };
  }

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
    style:padding-left={`${8 + depth * 13}px`}
    role="treeitem"
    aria-selected={isSelected}
    tabindex="0"
    onclick={handleClick}
    oncontextmenu={openNodeMenu}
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
        <svg viewBox="0 0 12 12" width="10" height="10" fill="none" stroke="currentColor" stroke-width="1.5">
          <path d="M4.25 2.5 7.75 6l-3.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </span>
      <svg class="folder-icon" viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.35">
        <path d="M1.75 4.25A1 1 0 0 1 2.75 3.25h2.7l1.25 1.4h6.55a1 1 0 0 1 1 1v6.1a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1v-7.5Z" />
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
      <span
        class="name"
        class:muted={!gitColor && (entry.name.startsWith(".") || entry.name === "node_modules")}
        style:color={gitColor}
      >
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
            type="button"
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
        <button type="button" class="act-btn" title="Rename" onclick={startRename}>✎</button>
        <button
          type="button"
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
        <div class="inline-create-row" style:padding-left={`${22 + (depth + 1) * 13}px`}>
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

{#if nodeCtx}
  <ContextMenu
    x={nodeCtx.x}
    y={nodeCtx.y}
    items={nodeCtx.items}
    onClose={() => (nodeCtx = null)}
  />
{/if}

<style>
  .row {
    height: 23px;
    display: flex;
    align-items: center;
    gap: 5px;
    padding-right: 6px;
    cursor: pointer;
    color: var(--text-secondary);
    position: relative;
  }

  .row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .row.selected {
    background: rgba(255, 255, 255, 0.04);
    color: var(--text-primary);
  }

  .row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .chevron {
    width: 11px;
    height: 11px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    transition: transform 0.1s;
    flex-shrink: 0;
  }

  .chevron.open {
    transform: rotate(90deg);
  }

  .chevron.spacer {
    width: 11px;
  }

  .folder-icon {
    color: #79839a;
    flex-shrink: 0;
  }

  .file-dot {
    width: 6px;
    height: 6px;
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
    font-size: 12px;
  }

  .name.muted {
    color: var(--text-muted);
  }

  .dirty-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--dirty);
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
    width: 17px;
    height: 17px;
    border-radius: 2px;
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
    background: rgba(222, 93, 104, 0.22);
    color: var(--red);
  }

  .inline-create-row {
    padding: 2px 8px 2px 22px;
  }

  .inline-input {
    width: 100%;
    height: 20px;
    padding: 0 5px;
    border-radius: 2px;
    border: 1px solid var(--accent);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }
</style>
