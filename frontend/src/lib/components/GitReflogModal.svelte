<script lang="ts">
  import { draggable } from "../actions/draggable";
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
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="modal-backdrop" onclick={close}>
    <div
      use:draggable
      class="modal-card"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") close();
      }}
      role="dialog"
      tabindex="-1"
      aria-label="Git Reflog"
    >
      <div class="modal-hdr">
        <div class="hdr-title">
          <span class="hdr-icon">↺</span>
          <span>Git Reflog</span>
          <span class="hdr-sub">Recover commits after reset, rebase, or drop</span>
        </div>
        <div class="hdr-actions">
          <button
            type="button"
            class="hdr-btn"
            title="Refresh Reflog"
            onclick={() => void ide.loadReflog()}
          >
            ↻
          </button>
          <button type="button" class="hdr-btn" title="Close (Esc)" onclick={close}>✕</button>
        </div>
      </div>

      <div class="search-bar">
        <input
          type="text"
          bind:value={query}
          placeholder="Filter reflog by hash, action (reset/rebase/commit), or message..."
          autocomplete="off"
        />
        <span class="cnt">{filtered.length} entries</span>
      </div>

      {#if branchPromptFor}
        <div class="branch-bar">
          <span>
            New branch at <code>{branchPromptFor.shortHash}</code> ({branchPromptFor.selector}):
          </span>
          <input
            type="text"
            bind:value={newBranchName}
            placeholder="recover/my-branch"
            onkeydown={(e) => {
              if (e.key === "Enter") void submitNewBranch();
              if (e.key === "Escape") branchPromptFor = null;
            }}
          />
          <button type="button" class="btn primary" onclick={() => void submitNewBranch()}>
            Create
          </button>
          <button type="button" class="btn" onclick={() => (branchPromptFor = null)}>Cancel</button>
        </div>
      {/if}

      <div class="list-wrap">
        {#if ide.reflogLoading}
          <div class="empty">Loading reflog...</div>
        {:else if filtered.length === 0}
          <div class="empty">No reflog entries match.</div>
        {:else}
          {#each filtered as entry (entry.selector + entry.hash)}
            <div class="row">
              <span class="sel">{entry.selector}</span>
              <code class="hash">{entry.shortHash}</code>
              <span class="badge {actionKind(entry.action)}">{entry.action}</span>
              <span class="msg" title={entry.message}>{entry.message}</span>
              <span class="date">{entry.relDate}</span>
              <div class="acts">
                <button
                  type="button"
                  class="act-btn"
                  title="Checkout this revision (detached HEAD)"
                  onclick={() => {
                    close();
                    void ide.checkoutRevision(entry.hash);
                  }}
                >
                  Checkout
                </button>
                <button
                  type="button"
                  class="act-btn"
                  title="Create a new branch from this reflog entry"
                  onclick={() => {
                    branchPromptFor = entry;
                    newBranchName = `recover/${entry.shortHash}`;
                  }}
                >
                  Branch
                </button>
                <button
                  type="button"
                  class="act-btn warn"
                  title="Reset current branch (mixed) to this revision"
                  onclick={() => {
                    close();
                    void ide.resetBranch(entry.hash, "mixed");
                  }}
                >
                  Reset
                </button>
                <button
                  type="button"
                  class="act-btn danger"
                  title="Reset current branch (hard) to this revision"
                  onclick={() => {
                    close();
                    void ide.resetBranch(entry.hash, "hard");
                  }}
                >
                  Hard
                </button>
              </div>
            </div>
          {/each}
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .modal-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.58);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 900;
  }
  .modal-card {
    width: min(920px, 92vw);
    height: min(620px, 84vh);
    background: var(--bg-panel);
    border: 1px solid var(--border);
    border-radius: 8px;
    box-shadow: 0 22px 54px rgba(0, 0, 0, 0.55);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .modal-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 14px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
  }
  .hdr-title {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 600;
    font-size: 13px;
    color: var(--text-primary);
  }
  .hdr-icon {
    color: var(--accent);
    font-size: 15px;
  }
  .hdr-sub {
    font-weight: 400;
    font-size: 11px;
    color: var(--text-muted);
  }
  .hdr-actions {
    display: flex;
    gap: 4px;
  }
  .hdr-btn {
    width: 24px;
    height: 24px;
    border-radius: 4px;
    border: 1px solid transparent;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .hdr-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .search-bar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 12px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-editor);
  }
  .search-bar input {
    flex: 1;
    height: 26px;
    padding: 0 9px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }
  .search-bar input:focus {
    border-color: var(--accent);
  }
  .cnt {
    font-size: 11px;
    color: var(--text-muted);
    font-family: var(--font-mono);
  }
  .branch-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    background: color-mix(in srgb, var(--accent) 12%, var(--bg-surface));
    border-bottom: 1px solid var(--border);
    font-size: 12px;
    color: var(--text-primary);
  }
  .branch-bar input {
    flex: 1;
    height: 24px;
    padding: 0 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
    font-family: var(--font-mono);
  }
  .list-wrap {
    flex: 1;
    overflow: auto;
    padding: 4px 0;
  }
  .empty {
    padding: 28px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 12px;
    font-size: 12px;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 4%, transparent);
  }
  .row:hover {
    background: var(--bg-hover);
  }
  .sel {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
    width: 72px;
    flex-shrink: 0;
  }
  .hash {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent-text);
    width: 62px;
    flex-shrink: 0;
  }
  .badge {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 1px 6px;
    border-radius: 3px;
    flex-shrink: 0;
    max-width: 112px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    background: var(--bg-elevated);
    color: var(--text-secondary);
  }
  .badge.ok {
    background: rgba(78, 201, 125, 0.16);
    color: #4ec97d;
  }
  .badge.warn {
    background: rgba(229, 148, 69, 0.18);
    color: #e59445;
  }
  .badge.danger {
    background: rgba(235, 92, 102, 0.18);
    color: #eb5c66;
  }
  .badge.info {
    background: rgba(91, 155, 248, 0.18);
    color: #5b9bf8;
  }
  .msg {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-primary);
  }
  .date {
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 0;
    width: 84px;
    text-align: right;
  }
  .acts {
    display: flex;
    gap: 4px;
    flex-shrink: 0;
  }
  .act-btn,
  .btn {
    height: 22px;
    padding: 0 7px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 11px;
    cursor: pointer;
  }
  .act-btn:hover,
  .btn:hover {
    background: var(--bg-elevated);
  }
  .act-btn.warn {
    color: #e59445;
  }
  .act-btn.danger {
    color: #eb5c66;
    border-color: rgba(235, 92, 102, 0.35);
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
</style>
