<script lang="ts">
  import type { CommitFileChange } from "../../../bindings/scarp/internal/git/models";
  import CommitFileTree from "./CommitFileTree.svelte";
  import FileIcon from "./FileIcon.svelte";

  export interface FileTreeGroup {
    key: string;
    name: string;
    dirs: FileTreeGroup[];
    files: CommitFileChange[];
    totalFiles: number;
  }

  interface Props {
    node: FileTreeGroup;
    depth?: number;
    activePath?: string | null;
    expandSignal?: { mode: "expand" | "collapse"; seq: number } | null;
    onSelectFile: (relPath: string) => void;
    onDoubleClickFile?: (relPath: string) => void;
    onContextMenuFile?: (e: MouseEvent, relPath: string) => void;
  }

  let {
    node,
    depth = 0,
    activePath = null,
    expandSignal = null,
    onSelectFile,
    onDoubleClickFile,
    onContextMenuFile,
  }: Props = $props();

  let collapsed = $state(false);

  $effect(() => {
    if (expandSignal) {
      // Keep the synthetic root node expanded on collapse-all if depth === 0 and root has a label?
      // Collapse-all collapses subdirectories under root:
      collapsed = expandSignal.mode === "collapse" && depth > 0;
    }
  });

  function statusColor(st: string): string {
    switch (st) {
      case "A":
        return "var(--green)";
      case "D":
        return "var(--red)";
      case "R":
      case "C":
        return "var(--purple)";
      default:
        return "var(--blue)";
    }
  }

  function baseName(p: string): string {
    const idx = p.lastIndexOf("/");
    return idx === -1 ? p : p.slice(idx + 1);
  }
</script>

{#if node.name !== ""}
  <button
    type="button"
    class="dir-row"
    style:padding-left={`${6 + depth * 12}px`}
    onclick={() => (collapsed = !collapsed)}
  >
    <span class="chev" class:open={!collapsed}>▸</span>
    <FileIcon name={node.name} isDir={true} open={!collapsed} size={14} />
    <span class="dname">{node.name}</span>
    <span class="dcnt">{node.totalFiles} {node.totalFiles === 1 ? "file" : "files"}</span>
  </button>
{/if}

{#if !collapsed}
  {#each node.dirs as sub (sub.key)}
    <CommitFileTree
      node={sub}
      depth={node.name === "" ? depth : depth + 1}
      {activePath}
      {expandSignal}
      {onSelectFile}
      {onDoubleClickFile}
      {onContextMenuFile}
    />
  {/each}

  {#each node.files as f (f.path)}
    <button
      type="button"
      class="file-row"
      class:active={activePath === f.path}
      style:padding-left={`${(node.name === "" ? 8 : 20) + depth * 12}px`}
      title={f.path}
      onclick={() => onSelectFile(f.path)}
      ondblclick={() => onDoubleClickFile?.(f.path)}
      oncontextmenu={(e) => onContextMenuFile?.(e, f.path)}
    >
      <FileIcon name={baseName(f.path)} size={14} />
      <span class="fname" style:color={statusColor(f.status)}>{baseName(f.path)}</span>
      <span class="fst" style:color={statusColor(f.status)}>{f.status}</span>
      {#if f.additions > 0 || f.deletions > 0}
        <span class="fstat">
          {#if f.additions > 0}<span class="add">+{f.additions}</span>{/if}
          {#if f.deletions > 0}<span class="del">-{f.deletions}</span>{/if}
        </span>
      {/if}
    </button>
  {/each}
{/if}

<style>
  .dir-row,
  .file-row {
    width: 100%;
    height: 22px;
    padding-right: 8px;
    display: flex;
    align-items: center;
    gap: 5px;
    text-align: left;
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .dir-row:hover,
  .file-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .file-row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .chev {
    width: 10px;
    font-size: 9px;
    color: var(--text-muted);
    transition: transform 0.1s;
    flex-shrink: 0;
  }

  .chev.open {
    transform: rotate(90deg);
  }

  .dname {
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11.5px;
  }

  .dcnt {
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .fst {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
    width: 11px;
    flex-shrink: 0;
  }

  .fname {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .fstat {
    display: inline-flex;
    gap: 4px;
    font-family: var(--font-mono);
    font-size: 10px;
    flex-shrink: 0;
  }

  .fstat .add {
    color: var(--green);
  }

  .fstat .del {
    color: var(--red);
  }
</style>
