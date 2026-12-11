<script lang="ts">
  import { draggable } from "../actions/draggable";
  import { ide } from "../state/ide.svelte";

  let tab = $state<"commits" | "files">("commits");

  // Generated bindings type Go slices as nullable; normalize once so the template stays simple.
  let targetOnly = $derived(ide.branchCompareData?.targetOnly ?? []);
  let baseOnly = $derived(ide.branchCompareData?.baseOnly ?? []);
  let files = $derived(ide.branchCompareData?.files ?? []);

  function close() {
    ide.branchCompareModalOpen = false;
  }

  function statusColor(st: string): string {
    if (st === "A") return "#4ec97d";
    if (st === "D") return "#eb5c66";
    if (st === "R") return "#b57ee6";
    return "#5b9bf8";
  }
</script>

{#if ide.branchCompareModalOpen}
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
      aria-label="Compare Branches"
    >
      <div class="modal-hdr">
        <div class="hdr-title">
          {#if ide.branchCompareData}
            <span>Compare</span>
            <code>{ide.branchCompareData.baseRef}</code>
            <span class="arrow">⇄</span>
            <code>{ide.branchCompareData.targetRef}</code>
          {:else}
            <span>Compare Branches</span>
          {/if}
        </div>
        <div class="hdr-right">
          {#if ide.branchCompareData}
            <button
              type="button"
              class="btn"
              title="Swap base and target branches"
              onclick={() =>
                void ide.openBranchCompare(
                  ide.branchCompareData!.baseRef,
                  ide.branchCompareData!.targetRef,
                )}
            >
              ⇄ Swap
            </button>
          {/if}
          <button type="button" class="hdr-btn" onclick={close}>✕</button>
        </div>
      </div>

      <div class="tabs-bar">
        <button
          type="button"
          class="tab-btn"
          class:active={tab === "commits"}
          onclick={() => (tab = "commits")}
        >
          Commits
          {#if ide.branchCompareData}
            <span class="pill">
              +{targetOnly.length} / -{baseOnly.length}
            </span>
          {/if}
        </button>
        <button
          type="button"
          class="tab-btn"
          class:active={tab === "files"}
          onclick={() => (tab = "files")}
        >
          Changed Files
          {#if ide.branchCompareData}
            <span class="pill">{files.length}</span>
          {/if}
        </button>
      </div>

      <div class="content">
        {#if ide.branchCompareLoading}
          <div class="empty">Comparing branches...</div>
        {:else if !ide.branchCompareData}
          <div class="empty">No comparison loaded.</div>
        {:else if tab === "commits"}
          <div class="split-cols">
            <div class="col">
              <div class="col-hdr in">
                Only in <code>{ide.branchCompareData.targetRef}</code> ({targetOnly.length})
              </div>
              <div class="col-scroll">
                {#if targetOnly.length === 0}
                  <div class="empty-sm">
                    No commits unique to {ide.branchCompareData.targetRef}.
                  </div>
                {:else}
                  {#each targetOnly as c (c.hash)}
                    <div class="c-row">
                      <code class="hash">{c.shortHash}</code>
                      <span class="subj" title={c.subject}>{c.subject}</span>
                      <span class="meta">{c.author} · {c.relDate}</span>
                      <button
                        type="button"
                        class="mini-btn"
                        title="Cherry-Pick into current branch"
                        onclick={() => void ide.cherryPickCommit(c.hash)}
                      >
                        Pick
                      </button>
                    </div>
                  {/each}
                {/if}
              </div>
            </div>

            <div class="col">
              <div class="col-hdr out">
                Only in <code>{ide.branchCompareData.baseRef}</code> ({baseOnly.length})
              </div>
              <div class="col-scroll">
                {#if baseOnly.length === 0}
                  <div class="empty-sm">No commits unique to {ide.branchCompareData.baseRef}.</div>
                {:else}
                  {#each baseOnly as c (c.hash)}
                    <div class="c-row">
                      <code class="hash">{c.shortHash}</code>
                      <span class="subj" title={c.subject}>{c.subject}</span>
                      <span class="meta">{c.author} · {c.relDate}</span>
                    </div>
                  {/each}
                {/if}
              </div>
            </div>
          </div>
        {:else}
          <div class="files-scroll">
            {#if files.length === 0}
              <div class="empty">Trees are identical — 0 changed files.</div>
            {:else}
              {#each files as f (f.path)}
                <button
                  type="button"
                  class="f-row"
                  onclick={() =>
                    void ide.openBranchCompareDiff(
                      ide.branchCompareData!.baseRef,
                      ide.branchCompareData!.targetRef,
                      f.path,
                    )}
                >
                  <span class="f-st" style:color={statusColor(f.status)}>{f.status}</span>
                  <span class="f-path">{f.path}</span>
                  <span class="f-stat">
                    {#if f.additions > 0}<span class="add">+{f.additions}</span>{/if}
                    {#if f.deletions > 0}<span class="del">-{f.deletions}</span>{/if}
                  </span>
                </button>
              {/each}
            {/if}
          </div>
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
    width: min(980px, 94vw);
    height: min(640px, 85vh);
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
    font-size: 13px;
    font-weight: 600;
    color: var(--text-primary);
  }
  .hdr-title code {
    font-family: var(--font-mono);
    font-size: 12px;
    padding: 1px 6px;
    border-radius: 4px;
    background: var(--bg-elevated);
    color: var(--accent-text);
  }
  .arrow {
    color: var(--text-muted);
  }
  .hdr-right {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .hdr-btn {
    width: 24px;
    height: 24px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .hdr-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .tabs-bar {
    display: flex;
    gap: 2px;
    padding: 0 12px;
    background: var(--bg-editor);
    border-bottom: 1px solid var(--border);
  }
  .tab-btn {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 32px;
    padding: 0 12px;
    border: none;
    border-bottom: 2px solid transparent;
    background: transparent;
    color: var(--text-secondary);
    font-size: 12px;
    cursor: pointer;
  }
  .tab-btn.active {
    color: var(--text-primary);
    border-bottom-color: var(--accent);
    font-weight: 600;
  }
  .pill {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 0 5px;
    border-radius: 8px;
    background: var(--bg-elevated);
    color: var(--text-muted);
  }
  .content {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .split-cols {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 1fr 1fr;
  }
  .col {
    display: flex;
    flex-direction: column;
    min-height: 0;
    border-right: 1px solid var(--border);
  }
  .col:last-child {
    border-right: none;
  }
  .col-hdr {
    padding: 7px 12px;
    font-size: 11px;
    font-weight: 600;
    border-bottom: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-secondary);
  }
  .col-hdr.in code {
    color: #5b9bf8;
  }
  .col-hdr.out code {
    color: #4ec97d;
  }
  .col-scroll,
  .files-scroll {
    flex: 1;
    overflow: auto;
  }
  .c-row {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 6px 10px;
    font-size: 12px;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 4%, transparent);
  }
  .c-row:hover {
    background: var(--bg-hover);
  }
  .hash {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent-text);
    flex-shrink: 0;
  }
  .subj {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-primary);
  }
  .meta {
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
  }
  .f-row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 14px;
    border: none;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 4%, transparent);
    background: transparent;
    color: var(--text-primary);
    font-size: 12px;
    text-align: left;
    cursor: pointer;
  }
  .f-row:hover {
    background: var(--bg-hover);
  }
  .f-st {
    font-family: var(--font-mono);
    font-weight: 700;
    width: 16px;
  }
  .f-path {
    flex: 1;
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .f-stat {
    display: inline-flex;
    gap: 6px;
    font-family: var(--font-mono);
    font-size: 11px;
  }
  .add {
    color: #4ec97d;
  }
  .del {
    color: #eb5c66;
  }
  .empty,
  .empty-sm {
    padding: 24px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12px;
  }
  .btn,
  .mini-btn {
    height: 24px;
    padding: 0 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 11px;
    cursor: pointer;
  }
  .btn:hover,
  .mini-btn:hover {
    background: var(--bg-elevated);
  }
</style>
