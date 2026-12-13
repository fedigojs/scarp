<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import {
    worktreeBadges,
    worktreeColor,
    worktreeName,
    worktreeTooltip,
  } from "../git/worktreeView";

  // Every working tree of the repository, so it is obvious in the Git window that the
  // project is one of several trees. Click switches to (or opens) that tree's project tab.
  let list = $derived(ide.activeProject?.remoteHost ? [] : ide.gitWorktrees);
</script>

{#if list.length > 1}
  <div class="wt-strip" role="tablist" aria-label="Working trees">
    <span class="wt-lbl">Trees</span>
    {#each list as wt (wt.path)}
      {@const usable = !wt.bare && !wt.prunable}
      <button
        type="button"
        role="tab"
        class="wt-tab"
        class:active={wt.isCurrent}
        aria-selected={wt.isCurrent}
        disabled={!usable}
        style:--wtc={worktreeColor(list, wt)}
        title={worktreeTooltip(
          wt,
          wt.isCurrent ? "This project" : usable ? "Click to switch to this tree" : "",
        )}
        onclick={() => {
          if (!wt.isCurrent && usable) void ide.openWorktree(wt);
        }}
        oncontextmenu={(e) => e.preventDefault()}
      >
        <span class="sq" aria-hidden="true"></span>
        <span class="nm">{worktreeName(wt.path)}</span>
        {#each worktreeBadges(wt).filter((b) => b.kind !== "here") as b (b.kind)}
          <span class="pill {b.kind}" title={b.title}>{b.text}</span>
        {/each}
      </button>
    {/each}
  </div>
{/if}

<style>
  .wt-strip {
    display: flex;
    align-items: center;
    gap: 3px;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
    margin: 4px 0 4px 8px;
    padding-left: 10px;
    border-left: 1px solid var(--border-subtle);
  }
  .wt-strip::-webkit-scrollbar {
    display: none;
  }
  .wt-lbl {
    font-size: 10.5px;
    color: var(--text-muted);
    margin-right: 3px;
    flex-shrink: 0;
  }
  .wt-tab {
    height: 20px;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 0 7px;
    border-radius: 4px;
    border: 1px solid transparent;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    flex-shrink: 0;
  }
  .wt-tab:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .wt-tab.active {
    color: var(--wtc);
    border-color: color-mix(in srgb, var(--wtc) 60%, transparent);
    background: color-mix(in srgb, var(--wtc) 12%, transparent);
    font-weight: 600;
    cursor: default;
  }
  .wt-tab:disabled {
    opacity: 0.5;
    text-decoration: line-through;
  }
  .sq {
    width: 8px;
    height: 8px;
    border-radius: 2px;
    background: var(--wtc);
    flex-shrink: 0;
  }
  .nm {
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pill {
    font-size: 9.5px;
    font-weight: 600;
    line-height: 13px;
    padding: 0 4px;
    border-radius: 6px;
  }
  .pill.changes {
    color: var(--orange);
    background: color-mix(in srgb, var(--orange) 16%, transparent);
  }
  .pill.state {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 16%, transparent);
  }
  .pill.locked,
  .pill.missing {
    color: var(--text-muted);
    background: var(--bg-active);
    font-weight: 400;
  }
</style>
