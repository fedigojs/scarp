<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";
  import { longAge } from "../git/branchView";
  import { GROUP_TITLES, groupCleanup, lossWarning, selectedByDefault } from "../git/branchCleanup";
  import type { CleanupBranch } from "../../../bindings/scarp/internal/git/models";
  import type { EffectiveGit } from "../git/projectGit";

  let picked = $state<Record<string, boolean>>({});
  let busy = $state(false);

  // Each fresh list starts with the safe branches ticked.
  $effect(() => {
    const next: Record<string, boolean> = {};
    for (const b of ide.branchCleanupList) next[b.name] = selectedByDefault(b);
    picked = next;
  });

  let groups = $derived(groupCleanup(ide.branchCleanupList));
  let selected = $derived(ide.branchCleanupList.filter((b) => picked[b.name]));
  let warning = $derived(lossWarning(selected));

  function close() {
    ide.branchCleanupOpen = false;
  }

  function why(b: CleanupBranch): string {
    const parts: string[] = [];
    if (b.mergedInto) parts.push(`merged into ${b.mergedInto}`);
    if (b.gone) parts.push(`remote ${b.upstream || "branch"} deleted`);
    if (b.stale) parts.push("no recent commits");
    if (!b.mergedInto && b.unmerged > 0)
      parts.push(`${b.unmerged} commit${b.unmerged === 1 ? "" : "s"} in no base branch`);
    return parts.join(" · ");
  }

  function setGroup(items: CleanupBranch[], on: boolean) {
    const next = { ...picked };
    for (const b of items) next[b.name] = on;
    picked = next;
  }

  // The choices here belong to this project (Settings → Git → This Project shows them too).
  let git = $derived(ide.gitFor(ide.activeProject));

  async function saveAndReload<K extends "cleanupBases" | "cleanupStaleDays" | "cleanupExclude">(
    key: K,
    value: EffectiveGit[K],
  ) {
    const root = ide.activeProject?.info.root;
    if (!root) return;
    await ide.setProjectGit(root, key, value);
    await ide.loadBranchCleanup();
  }

  async function run() {
    busy = true;
    try {
      await ide.deleteCleanupBranches(selected, warning);
    } finally {
      busy = false;
    }
  }
</script>

{#if ide.branchCleanupOpen}
  <Dialog
    title="Clean Up Branches"
    subtitle="Local branches that are merged, lost their remote branch or went quiet"
    width={760}
    height="min(640px, 86vh)"
    flush
    onclose={close}
  >
    <div class="wrap">
      <div class="opts">
        <label>
          <span>Merged into</span>
          <input
            class="dlg-input mono"
            type="text"
            spellcheck="false"
            value={git.cleanupBases}
            placeholder="main, dev"
            title="Base branches, comma-separated. The remote copy (origin/…) is used when there is one."
            onchange={(e) =>
              void saveAndReload("cleanupBases", (e.currentTarget as HTMLInputElement).value)}
          />
        </label>
        <label>
          <span>Stale after</span>
          <select
            class="dlg-select"
            value={String(git.cleanupStaleDays)}
            onchange={(e) =>
              void saveAndReload(
                "cleanupStaleDays",
                Number((e.currentTarget as HTMLSelectElement).value),
              )}
          >
            <option value="0">Never</option>
            <option value="30">30 days</option>
            <option value="60">60 days</option>
            <option value="90">90 days</option>
            <option value="180">180 days</option>
            <option value="365">1 year</option>
          </select>
        </label>
        <label>
          <span>Never offer</span>
          <input
            class="dlg-input mono"
            type="text"
            spellcheck="false"
            value={git.cleanupExclude}
            placeholder="release/*, hotfix/*"
            title="Branch name patterns that are never listed, comma-separated."
            onchange={(e) =>
              void saveAndReload("cleanupExclude", (e.currentTarget as HTMLInputElement).value)}
          />
        </label>
      </div>

      <div class="dlg-rows list">
        {#if ide.branchCleanupLoading && ide.branchCleanupList.length === 0}
          <div class="dlg-empty">Looking at branches…</div>
        {:else if groups.length === 0}
          <div class="dlg-empty">
            Nothing to clean up. The current branch, branches open in a worktree, the base branches
            and excluded ones are never listed.
          </div>
        {/if}
        {#each groups as g (g.group)}
          <div class="group">
            <span class="g-title">{GROUP_TITLES[g.group]} ({g.items.length})</span>
            <button type="button" class="dlg-btn small" onclick={() => setGroup(g.items, true)}>
              Select All
            </button>
            <button type="button" class="dlg-btn small" onclick={() => setGroup(g.items, false)}>
              Select None
            </button>
          </div>
          {#each g.items as b (b.name)}
            <label class="row" title={b.subject}>
              <input type="checkbox" bind:checked={picked[b.name]} />
              <span class="name mono">{b.name}</span>
              <span class="why" class:risky={!b.mergedInto && b.unmerged > 0}>{why(b)}</span>
              <span class="meta">
                {b.author} · {b.commitTime
                  ? longAge(Math.floor(Date.now() / 1000) - b.commitTime)
                  : ""}
              </span>
            </label>
          {/each}
        {/each}
      </div>

      {#if warning}
        <div class="dlg-notice warn">{warning}</div>
      {/if}
    </div>

    {#snippet footerStart()}
      Only local branches are deleted. Restore is offered right after.
    {/snippet}
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close}>Close</button>
      <button
        type="button"
        class="dlg-btn danger"
        disabled={busy || selected.length === 0}
        onclick={() => void run()}
      >
        Delete {selected.length}
        {selected.length === 1 ? "Branch" : "Branches"}...
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }

  .opts {
    display: flex;
    gap: 12px;
    padding: 10px 12px;
    border-bottom: 1px solid var(--border-subtle);
    flex-wrap: wrap;
  }

  .opts label {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .opts input {
    width: 170px;
  }

  .list {
    flex: 1;
    min-height: 0;
    overflow: auto;
  }

  .group {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 8px 12px 4px;
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-muted);
  }

  .g-title {
    margin-right: auto;
  }

  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 3px 12px;
    font-size: 12px;
    min-width: 0;
    cursor: var(--cursor-action);
  }

  .row:hover {
    background: var(--bg-hover);
  }

  .name {
    flex-shrink: 0;
    max-width: 260px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .why {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-muted);
  }

  .why.risky {
    color: var(--orange, var(--yellow));
  }

  .meta {
    flex-shrink: 0;
    color: var(--text-muted);
    font-size: 11px;
  }

  .mono {
    font-family: var(--font-mono);
  }

  .warn {
    margin: 8px 12px;
  }
</style>
