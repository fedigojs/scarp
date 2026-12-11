<script lang="ts">
  import type { BranchInfo } from "../../../bindings/scarp/internal/git/models";
  import BranchTreeList from "./BranchTreeList.svelte";

  export interface BranchTreeNode {
    key: string;
    name: string;
    dirs: BranchTreeNode[];
    branches: BranchInfo[];
    total: number;
  }

  interface Props {
    node: BranchTreeNode;
    depth?: number;
    activeFilter: string;
    selectedFullName: string | null;
    currentBranch: string;
    isRemoteSection?: boolean;
    onSelect: (b: BranchInfo) => void;
    onCheckout: (b: BranchInfo) => void;
    onContextMenu: (e: MouseEvent, b: BranchInfo) => void;
  }

  let {
    node,
    depth = 0,
    activeFilter,
    selectedFullName,
    currentBranch,
    isRemoteSection = false,
    onSelect,
    onCheckout,
    onContextMenu,
  }: Props = $props();

  let collapsed = $state(false);

  function shortLabel(b: BranchInfo): string {
    const idx = b.name.lastIndexOf("/");
    return idx === -1 ? b.name : b.name.slice(idx + 1);
  }
</script>

{#if node.name !== ""}
  <button
    type="button"
    class="bt-dir"
    style:padding-left={`${8 + depth * 12}px`}
    onclick={() => (collapsed = !collapsed)}
  >
    <span class="bt-chev" class:open={!collapsed}>▸</span>
    <span class="bt-folder">▸</span>
    <span class="bt-dname" title={node.key}>{node.name}</span>
    <span class="bt-cnt">{node.total}</span>
  </button>
{/if}

{#if !collapsed}
  {#each node.dirs as sub (sub.key)}
    <BranchTreeList
      node={sub}
      depth={node.name === "" ? depth : depth + 1}
      {activeFilter}
      {selectedFullName}
      {currentBranch}
      {isRemoteSection}
      {onSelect}
      {onCheckout}
      {onContextMenu}
    />
  {/each}

  {#each node.branches as b (b.fullName)}
    <div
      class="bt-row"
      class:active={activeFilter === b.name || selectedFullName === b.fullName}
      style:padding-left={`${(node.name === "" ? 12 : 22) + depth * 12}px`}
      role="button"
      tabindex="0"
      title={b.isCurrent
        ? `${b.name} (current)${b.upstream ? ` -> ${b.upstream}` : ""}`
        : b.isRemote
          ? `${b.name} (right-click for Checkout / Rebase / Delete)`
          : b.mergedIntoHead
            ? `${b.name} · merged into ${currentBranch}`
            : `${b.name} · ${b.aheadOfHead} unmerged commit(s) not in ${currentBranch}`}
      onclick={() => onSelect(b)}
      ondblclick={() => {
        if (!b.isCurrent) onCheckout(b);
      }}
      oncontextmenu={(e) => onContextMenu(e, b)}
      onkeydown={(e) => {
        if (e.key === "Enter") onSelect(b);
      }}
    >
      <span class="bt-ico" class:current={b.isCurrent} class:remote={isRemoteSection}>
        {b.isCurrent ? "◆" : "⑂"}
      </span>
      <span class="bt-name" class:current={b.isCurrent} class:remote={isRemoteSection}>
        {node.name === "" ? b.name : shortLabel(b)}
      </span>

      {#if !isRemoteSection}
        <span class="bt-badges">
          {#if b.ahead > 0 && b.behind > 0}
            <span
              class="trk-diverged"
              title={`Diverged from ${b.upstream || "origin"}: ${b.ahead} outgoing (↗) & ${b.behind} incoming (↙)`}
            >
              <span class="trk out">↗{b.ahead}</span>
              <span class="trk in">↙{b.behind}</span>
            </span>
          {:else}
            {#if b.ahead > 0}
              <span class="trk out" title={`${b.ahead} outgoing commit(s) to push`}>
                ↗{b.ahead}
              </span>
            {/if}
            {#if b.behind > 0}
              <span class="trk in" title={`${b.behind} incoming commit(s) to pull`}>
                ↙{b.behind}
              </span>
            {/if}
          {/if}
          {#if !b.isCurrent}
            {#if b.mergedIntoHead}
              <span class="m-badge merged" title={`Merged into ${currentBranch}`}>✓</span>
            {:else if b.aheadOfHead > 0}
              <span
                class="m-badge unmerged"
                title={`${b.aheadOfHead} commit(s) not merged into ${currentBranch}`}
              >
                +{b.aheadOfHead}
              </span>
            {/if}
          {/if}
        </span>
      {/if}
    </div>
  {/each}
{/if}

<style>
  .bt-dir {
    width: 100%;
    height: 22px;
    display: flex;
    align-items: center;
    gap: 5px;
    padding-right: 8px;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font-size: 11px;
    cursor: pointer;
    text-align: left;
  }
  .bt-dir:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .bt-chev {
    font-size: 9px;
    color: var(--text-muted);
    transition: transform 0.1s;
    display: inline-block;
    width: 9px;
    text-align: center;
  }
  .bt-chev.open {
    transform: rotate(90deg);
  }
  .bt-folder {
    display: none;
  }
  .bt-dname {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
  }
  .bt-cnt {
    font-size: 10px;
    color: var(--text-muted);
    font-family: var(--font-mono);
  }
  .bt-row {
    width: 100%;
    height: 24px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding-right: 8px;
    cursor: pointer;
    color: var(--text-primary);
    font-size: 12px;
  }
  .bt-row:hover {
    background: var(--bg-hover);
  }
  .bt-row.active {
    background: color-mix(in srgb, var(--accent) 24%, transparent);
  }
  .bt-ico {
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 0;
  }
  .bt-ico.current {
    color: var(--yellow);
  }
  .bt-ico.remote {
    color: var(--purple);
    opacity: 0.85;
  }
  .bt-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11.5px;
  }
  .bt-name.current {
    font-weight: 600;
  }
  .bt-name.remote {
    color: var(--text-secondary);
  }
  .bt-badges {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }
  .trk {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
  }
  .trk.out {
    color: #4ec97d;
  }
  .trk.in {
    color: #5b9bf8;
  }
  .trk-diverged {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding: 0 4px;
    border-radius: 3px;
    background: rgba(229, 148, 69, 0.14);
    border: 1px solid rgba(229, 148, 69, 0.4);
  }
  .m-badge {
    font-family: var(--font-mono);
    font-size: 9.5px;
    padding: 0 4px;
    border-radius: 3px;
  }
  .m-badge.merged {
    color: #4ec97d;
    background: rgba(78, 201, 125, 0.14);
  }
  .m-badge.unmerged {
    color: var(--text-muted);
    background: var(--bg-elevated);
  }
</style>
