<script lang="ts">
  import type { BranchInfo, WorktreeInfo } from "../../../bindings/scarp/internal/git/models";
  import BranchTreeList from "./BranchTreeList.svelte";
  import FileIcon from "./FileIcon.svelte";
  import {
    FRESH_SECONDS,
    STALE_SECONDS,
    branchAge,
    branchTooltip,
    longAge,
    shortAge,
  } from "../git/branchView";
  import { untrack } from "svelte";

  export interface BranchTreeNode {
    key: string;
    name: string;
    dirs: BranchTreeNode[];
    branches: BranchInfo[];
    total: number;
    /** The current branch lives somewhere below this node. */
    hasCurrent: boolean;
    /** Sum of commits to push / to pull over every branch below this node. */
    outgoing: number;
    incoming: number;
    /** Newest tip commit below this node (Unix seconds, 0 if unknown). */
    newest: number;
  }

  interface Props {
    node: BranchTreeNode;
    depth?: number;
    activeFilter: string;
    selectedFullName: string | null;
    currentBranch: string;
    isRemoteSection?: boolean;
    /** Unix seconds, refreshed by the parent so ages stay current. */
    now: number;
    /** Remote branch name -> local branch that tracks it. */
    trackedBy?: Map<string, BranchInfo>;
    /** Local branch name -> another worktree it is checked out in. */
    worktreeOf?: Map<string, WorktreeInfo>;
    /** Full ref names of pinned branches: they get a star. */
    pinned?: Set<string>;
    /** Folders inside a remote (origin/feat/...) start collapsed. */
    collapseRemoteFolders?: boolean;
    /** Last-commit age on each row and a dot on recently active branches and folders. */
    showAge?: boolean;
    /** Merged ✓ / +N commits not in HEAD on local rows, branch count on folders. */
    showCounts?: boolean;
    /** Single click: select the branch and jump to its last commit. */
    onSelect: (b: BranchInfo) => void;
    /** Double click / Enter: show only this branch in the log (toggles). */
    onFilter: (b: BranchInfo) => void;
    onContextMenu: (e: MouseEvent, b: BranchInfo) => void;
  }

  let {
    node,
    depth = 0,
    activeFilter,
    selectedFullName,
    currentBranch,
    isRemoteSection = false,
    now,
    trackedBy,
    worktreeOf,
    pinned,
    collapseRemoteFolders = false,
    showAge = false,
    showCounts = false,
    onSelect,
    onFilter,
    onContextMenu,
  }: Props = $props();

  // Only the starting state: a folder the user opened stays open when the setting changes.
  // depth 0 is the remote itself (origin), deeper folders are its branch groups.
  let collapsed = $state(untrack(() => isRemoteSection && collapseRemoteFolders && depth > 0));

  let folderFresh = $derived(node.newest > 0 && now - node.newest < FRESH_SECONDS);

  function shortLabel(b: BranchInfo): string {
    const idx = b.name.lastIndexOf("/");
    return idx === -1 ? b.name : b.name.slice(idx + 1);
  }
</script>

{#snippet branchRow(b: BranchInfo)}
  {@const age = branchAge(b, now)}
  {@const fresh = age >= 0 && age < FRESH_SECONDS}
  {@const stale = !b.isCurrent && age >= STALE_SECONDS}
  {@const tracker = isRemoteSection ? trackedBy?.get(b.name) : undefined}
  {@const filtered = activeFilter === b.name}
  {@const elsewhere = isRemoteSection ? undefined : worktreeOf?.get(b.name)}
  {@const isPinned = pinned?.has(b.fullName) ?? false}
  <div
    class="bt-row"
    class:current={b.isCurrent}
    class:selected={selectedFullName === b.fullName}
    class:filtered
    class:merged={!isRemoteSection && !b.isCurrent && b.mergedIntoHead}
    class:stale
    class:fresh
    class:gone={!isRemoteSection && b.gone}
    style:padding-left={`${(node.name === "" ? 12 : 22) + depth * 12}px`}
    role="button"
    tabindex="0"
    title={branchTooltip(b, currentBranch, now, tracker) +
      (elsewhere ? `\nChecked out in worktree ${elsewhere.path}` : "") +
      (isPinned ? "\nPinned" : "")}
    onclick={() => onSelect(b)}
    ondblclick={() => onFilter(b)}
    oncontextmenu={(e) => onContextMenu(e, b)}
    onkeydown={(e) => {
      if (e.key === "Enter") onFilter(b);
    }}
  >
    <span
      class="bt-ico"
      class:current={b.isCurrent}
      class:remote={isRemoteSection}
      class:pin={isPinned && !b.isCurrent}
    >
      {b.isCurrent ? "◆" : isPinned ? "★" : "⑂"}
    </span>
    <span class="bt-name">
      {node.name === "" ? b.name : shortLabel(b)}
    </span>
    {#if elsewhere}
      <svg
        class="bt-wt"
        viewBox="0 0 16 16"
        width="11"
        height="11"
        fill="none"
        stroke="currentColor"
        stroke-width="1.4"
        aria-label={`Checked out in worktree ${elsewhere.path}`}
      >
        <path d="M1.5 4.5v8h13v-7H8L6.5 4h-5z" />
      </svg>
    {/if}
    {#if filtered}
      <svg
        class="bt-funnel"
        viewBox="0 0 16 16"
        width="10"
        height="10"
        fill="currentColor"
        aria-label="Log shows only this branch"
      >
        <path d="M2 3h12l-4.6 5.4V13l-2.8-1.4V8.4z" />
      </svg>
    {/if}

    <!-- Only what needs action stays on the row; age, merge state and the rest are in the tooltip. -->
    <span class="bt-badges">
      {#if !isRemoteSection && !b.gone}
        {#if b.ahead > 0}<span class="mark out">↗{b.ahead}</span>{/if}
        {#if b.behind > 0}<span class="mark in">↙{b.behind}</span>{/if}
      {:else if tracker && tracker.behind > 0}
        <span class="mark in">↙{tracker.behind}</span>
      {/if}
      {#if showCounts && !isRemoteSection && !b.isCurrent}
        {#if b.mergedIntoHead}
          <span class="pill merged" title="Merged into the current branch">✓</span>
        {:else if b.aheadOfHead > 0}
          <span class="pill unmerged" title="Commits not in the current branch">
            +{b.aheadOfHead}
          </span>
        {/if}
      {/if}
      {#if showAge && age >= 0}
        <span class="bt-age" class:fresh>
          {#if fresh}<span class="fresh-dot" aria-hidden="true"></span>{/if}{shortAge(age)}
        </span>
      {/if}
    </span>
  </div>
{/snippet}

{#if node.name !== ""}
  <button
    type="button"
    class="bt-dir"
    class:has-current={node.hasCurrent}
    style:padding-left={`${8 + depth * 12}px`}
    title={[
      `${node.key} (${node.total} branch${node.total === 1 ? "" : "es"})`,
      node.outgoing > 0 ? `${node.outgoing} commit(s) to push` : "",
      node.incoming > 0 ? `${node.incoming} commit(s) to pull` : "",
      node.newest > 0 ? `Newest commit ${longAge(now - node.newest)}` : "",
    ]
      .filter(Boolean)
      .join("\n")}
    onclick={() => (collapsed = !collapsed)}
  >
    <span class="bt-chev" class:open={!collapsed}>▸</span>
    <!-- Empty name: every branch group gets the same plain folder, whatever it is called. -->
    <span class="bt-folder"><FileIcon name="" isDir={true} open={!collapsed} size={14} /></span>
    <span class="bt-dname">{node.name}</span>
    {#if collapsed}
      {#if node.hasCurrent}<span class="dir-mark current" aria-hidden="true">◆</span>{/if}
      {#if node.outgoing > 0}<span class="dir-mark out">↗{node.outgoing}</span>{/if}
      {#if node.incoming > 0}<span class="dir-mark in">↙{node.incoming}</span>{/if}
    {/if}
    {#if showAge && folderFresh}<span class="fresh-dot" aria-hidden="true"></span>{/if}
    {#if showCounts}<span class="bt-cnt">{node.total}</span>{/if}
  </button>
{/if}

{#if !collapsed}
  <!-- The current branch is listed first, above the folders. -->
  {#each node.branches.filter((b) => b.isCurrent) as b (b.fullName)}
    {@render branchRow(b)}
  {/each}

  {#each node.dirs as sub (sub.key)}
    <BranchTreeList
      node={sub}
      depth={node.name === "" ? depth : depth + 1}
      {activeFilter}
      {selectedFullName}
      {currentBranch}
      {isRemoteSection}
      {now}
      {trackedBy}
      {worktreeOf}
      {pinned}
      {collapseRemoteFolders}
      {showAge}
      {showCounts}
      {onSelect}
      {onFilter}
      {onContextMenu}
    />
  {/each}

  {#each node.branches.filter((b) => !b.isCurrent) as b (b.fullName)}
    {@render branchRow(b)}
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
    font-size: 12px;
    cursor: var(--cursor-action);
    text-align: left;
  }
  .bt-dir:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .bt-dir.has-current .bt-dname {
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
    display: inline-flex;
    flex-shrink: 0;
  }
  .bt-dname {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dir-mark {
    font-size: 10px;
  }
  .dir-mark.current {
    color: var(--yellow);
  }
  .dir-mark.out {
    color: var(--green);
  }
  .dir-mark.in {
    color: var(--blue);
  }

  .bt-row {
    position: relative;
    width: 100%;
    height: 22px;
    display: flex;
    align-items: center;
    gap: 6px;
    padding-right: 8px;
    cursor: var(--cursor-action);
    color: color-mix(in srgb, var(--text-primary) 82%, var(--text-muted));
    font-size: 12px;
    outline: none;
  }
  .bt-row:hover {
    background: var(--bg-hover);
  }
  .bt-row:focus-visible {
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .bt-row.fresh,
  .bt-row.current {
    color: var(--text-primary);
  }
  .bt-row.selected {
    background: color-mix(in srgb, var(--accent) 16%, transparent);
  }
  .bt-row.filtered {
    background: color-mix(in srgb, var(--accent) 28%, transparent);
  }

  .bt-ico {
    width: 11px;
    text-align: center;
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 0;
  }
  .bt-ico.current {
    color: var(--yellow);
  }
  .bt-ico.pin {
    color: var(--yellow);
  }
  .bt-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .bt-row.current .bt-name {
    font-weight: 600;
  }
  .bt-row.merged .bt-name,
  .bt-row.stale .bt-name {
    color: var(--text-muted);
  }
  .bt-row.gone .bt-name {
    text-decoration: line-through;
  }
  .bt-wt {
    flex-shrink: 0;
    color: var(--purple);
  }
  .bt-funnel {
    flex-shrink: 0;
    color: var(--accent);
  }

  .bt-badges {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
  }
  .mark {
    font-size: 10.5px;
    white-space: nowrap;
  }
  .mark.out {
    color: var(--green);
  }
  .mark.in {
    color: var(--blue);
  }
  .bt-cnt {
    font-size: 10px;
    color: var(--text-muted);
    min-width: 12px;
    text-align: right;
  }
  .pill {
    font-size: 10px;
    font-weight: 600;
    line-height: 14px;
    padding: 0 4px;
    border-radius: 7px;
    white-space: nowrap;
  }
  .pill.unmerged {
    color: var(--purple);
    background: color-mix(in srgb, var(--purple) 16%, transparent);
  }
  .pill.merged {
    color: var(--text-muted);
    font-weight: 400;
  }
  .bt-age {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    min-width: 22px;
    justify-content: flex-end;
    font-size: 10px;
    color: var(--text-muted);
  }
  .bt-age.fresh {
    color: var(--green);
  }
  .fresh-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--green);
    flex-shrink: 0;
  }
</style>
