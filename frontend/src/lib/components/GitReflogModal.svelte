<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";
  import type { ReflogEntry } from "../../../bindings/scarp/internal/git/models";

  let query = $state("");
  let branchPromptFor = $state<ReflogEntry | null>(null);
  let newBranchName = $state("");

  let filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return ide.reflogEntries;
    return ide.reflogEntries.filter(
      (r) =>
        r.shortHash.toLowerCase().includes(q) ||
        r.selector.toLowerCase().includes(q) ||
        r.action.toLowerCase().includes(q) ||
        r.message.toLowerCase().includes(q),
    );
  });

  function close() {
    branchPromptFor = null;
    ide.reflogModalOpen = false;
  }

  function actionKind(action: string): string {
    const a = action.toLowerCase();
    if (a.includes("reset")) return "danger";
    if (a.includes("rebase")) return "warn";
    if (a.includes("commit")) return "ok";
    if (a.includes("checkout")) return "info";
    return "neutral";
  }

  async function submitNewBranch() {
    if (!branchPromptFor || !newBranchName.trim()) return;
    const name = newBranchName.trim();
    const hash = branchPromptFor.hash;
    branchPromptFor = null;
    newBranchName = "";
    close();
    await ide.createBranch(name, true, hash);
  }
</script>

{#if ide.reflogModalOpen}
  <Dialog
    title="Reflog"
    subtitle="Recover commits after a reset, rebase or drop"
    width={920}
    height="min(620px, 84vh)"
    flush
    onclose={close}
  >
    {#snippet titlebarExtra()}
      <button
        type="button"
        class="dlg-btn small"
        title="Reload the reflog"
        onclick={() => void ide.loadReflog()}
      >
        Refresh
      </button>
    {/snippet}

    <div class="wrap">
      <div class="dlg-filterbar">
        <input
          class="dlg-input"
          type="text"
          bind:value={query}
          placeholder="Filter by hash, action or message"
          autocomplete="off"
        />
        <span class="dlg-count">{filtered.length} entries</span>
      </div>

      {#if branchPromptFor}
        <div class="dlg-notice">
          <span>
            New branch at <code>{branchPromptFor.shortHash}</code> ({branchPromptFor.selector})
          </span>
          <input
            class="dlg-input mono"
            type="text"
            bind:value={newBranchName}
            placeholder="Branch name"
            onkeydown={(e) => {
              if (e.key === "Enter") void submitNewBranch();
              if (e.key === "Escape") {
                e.stopPropagation();
                branchPromptFor = null;
              }
            }}
          />
          <button
            type="button"
            class="dlg-btn small primary"
            onclick={() => void submitNewBranch()}
          >
            Create
          </button>
          <button type="button" class="dlg-btn small" onclick={() => (branchPromptFor = null)}>
            Cancel
          </button>
        </div>
      {/if}

      <div class="dlg-rows">
        {#if ide.reflogLoading}
          <div class="dlg-empty">Loading…</div>
        {:else if filtered.length === 0}
          <div class="dlg-empty">No entries match the filter.</div>
        {:else}
          {#each filtered as entry (entry.selector + entry.hash)}
            <div class="dlg-rowline">
              <span class="sel">{entry.selector}</span>
              <code class="hash">{entry.shortHash}</code>
              <span class="dlg-tag act {actionKind(entry.action)}">{entry.action}</span>
              <span class="msg" title={entry.message}>{entry.message}</span>
              <span class="row-actions">
                <button
                  type="button"
                  class="dlg-btn small"
                  title="Check out this revision (detached HEAD)"
                  onclick={() => {
                    close();
                    void ide.checkoutRevision(entry.hash);
                  }}
                >
                  Checkout
                </button>
                <button
                  type="button"
                  class="dlg-btn small"
                  title="Create a branch at this revision"
                  onclick={() => {
                    branchPromptFor = entry;
                    newBranchName = `recover/${entry.shortHash}`;
                  }}
                >
                  New Branch
                </button>
                <button
                  type="button"
                  class="dlg-btn small warn-text"
                  title="Reset the current branch to this revision, keeping changes (mixed)"
                  onclick={() => {
                    close();
                    void ide.resetBranch(entry.hash, "mixed");
                  }}
                >
                  Reset
                </button>
                <button
                  type="button"
                  class="dlg-btn small danger-text"
                  title="Reset the current branch to this revision, discarding changes (hard)"
                  onclick={() => {
                    close();
                    void ide.resetBranch(entry.hash, "hard");
                  }}
                >
                  Hard Reset
                </button>
              </span>
              <span class="date">{entry.relDate}</span>
            </div>
          {/each}
        {/if}
      </div>
    </div>
  </Dialog>
{/if}

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    height: 100%;
  }

  code {
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .sel {
    width: 72px;
    flex-shrink: 0;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
  }

  .hash {
    width: 62px;
    flex-shrink: 0;
    color: var(--accent-text);
  }

  .act {
    flex-shrink: 0;
    max-width: 112px;
  }

  .msg {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .date {
    width: 84px;
    flex-shrink: 0;
    text-align: right;
    font-size: 11px;
    color: var(--text-muted);
  }
</style>
