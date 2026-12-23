<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import type { FileEntry } from "../../../bindings/scarp/internal/workspace/models";
  import ScratchNode from "./ScratchNode.svelte";
  import FileIcon from "./FileIcon.svelte";

  interface Props {
    entry: FileEntry;
    depth: number;
    /** Path of the row being renamed. */
    renaming: string | null;
    /** Folder a dragged scratch is over. */
    dropOn: string | null;
    onmenu: (e: MouseEvent, entry: FileEntry) => void;
    onrename: (entry: FileEntry, name: string | null) => void;
  }

  let { entry, depth, renaming, dropOn, onmenu, onrename }: Props = $props();

  let sc = $derived(ide.scratches);
  let open = $derived(entry.isDir && !!sc.expanded[entry.path]);
  let isActive = $derived(!ide.activeDiff && ide.activeTabId === entry.path);
  let isDirty = $derived(!entry.isDir && ide.tabs.some((t) => t.id === entry.path && t.dirty));

  function activate() {
    sc.selected = entry.path;
    if (entry.isDir) void sc.toggle(entry.path);
    else void ide.openFile(entry.path);
  }

  /** Focuses the rename field with the name selected up to the extension. */
  function editName(el: HTMLInputElement) {
    el.focus();
    const dot = entry.isDir ? -1 : entry.name.lastIndexOf(".");
    el.setSelectionRange(0, dot > 0 ? dot : entry.name.length);
  }
</script>

<div
  class="row"
  class:active={isActive}
  class:selected={sc.selected === entry.path && !isActive}
  class:drop={entry.isDir && dropOn === entry.path}
  style:padding-left={`${8 + depth * 13}px`}
  data-path={entry.path}
  data-scratch={entry.path}
  data-scratch-drop={entry.isDir ? entry.path : undefined}
  role="treeitem"
  aria-selected={sc.selected === entry.path}
  aria-expanded={entry.isDir ? open : undefined}
  tabindex="0"
  onclick={activate}
  oncontextmenu={(e) => onmenu(e, entry)}
  onkeydown={(e) => {
    if (e.target !== e.currentTarget) return;
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      activate();
    }
  }}
>
  <span class="chevron" class:open>
    {#if entry.isDir}
      <svg
        viewBox="0 0 12 12"
        width="10"
        height="10"
        fill="none"
        stroke="currentColor"
        stroke-width="1.5"
      >
        <path d="M4.25 2.5 7.75 6l-3.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
    {/if}
  </span>
  <FileIcon name={entry.name} isDir={entry.isDir} {open} size={16} />
  {#if renaming === entry.path}
    <input
      use:editName
      class="inline-input"
      value={entry.name}
      onclick={(e) => e.stopPropagation()}
      onblur={(e) => onrename(entry, e.currentTarget.value)}
      onkeydown={(e) => {
        if (e.key === "Enter") onrename(entry, e.currentTarget.value);
        if (e.key === "Escape") onrename(entry, null);
      }}
    />
  {:else}
    <span class="name" class:muted={entry.name.startsWith(".")}>{entry.name}</span>
    {#if isDirty}<span class="dirty-dot" title="Unsaved changes"></span>{/if}
  {/if}
</div>

{#if open}
  <div role="group">
    {#each sc.tree[entry.path] ?? [] as child (child.path)}
      <ScratchNode entry={child} depth={depth + 1} {renaming} {dropOn} {onmenu} {onrename} />
    {/each}
  </div>
{/if}

<style>
  .row {
    height: 26px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding-right: 6px;
    cursor: var(--cursor-action);
    color: var(--text-secondary);
  }
  .row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .row.selected {
    background: color-mix(in srgb, var(--text-primary) 4%, transparent);
    color: var(--text-primary);
  }
  .row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }
  .row.drop {
    background: color-mix(in srgb, var(--accent) 22%, transparent);
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .row:global(.flash) {
    animation: scratch-flash 1.2s ease-out;
  }
  @keyframes scratch-flash {
    0%,
    35% {
      box-shadow: inset 0 0 0 1px var(--accent);
      background: color-mix(in srgb, var(--accent) 22%, transparent);
    }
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
  .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13px;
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
  .inline-input {
    width: 100%;
    min-width: 0;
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
