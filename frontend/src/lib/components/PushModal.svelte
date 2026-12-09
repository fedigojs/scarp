<script lang="ts">
  import { ide } from "../state/ide.svelte";

  let forceWithLease = $state(false);
  let selectedHash = $state<string | null>(null);

  $effect(() => {
    if (ide.pushDialog) {
      forceWithLease = false;
      selectedHash = ide.pushDialog.commits?.[0]?.hash ?? null;
    }
  });
</script>

{#if ide.pushDialog}
  {@const p = ide.pushDialog}
  <div
    class="backdrop"
    role="presentation"
    onclick={() => ide.closePushDialog()}
  >
    <div
      class="modal"
      role="dialog"
      aria-label="Push Commits"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") ide.closePushDialog();
      }}
    >
      <div class="header">
        <div class="title-col">
          <h3>Push Commits</h3>
          <span class="sub">
            <code>{p.branch}</code> → <code>{p.upstream}</code>
            {#if !p.hasUpstream}
              <span class="new-badge">new remote branch</span>
            {/if}
          </span>
        </div>
        <button type="button" class="close" onclick={() => ide.closePushDialog()}>×</button>
      </div>

      <div class="body">
        {#if (p.commits ?? []).length === 0}
          <div class="empty">
            No outgoing commits to push on <code>{p.branch}</code>.
          </div>
        {:else}
          <div class="count-bar">
            {(p.commits ?? []).length} outgoing commit{(p.commits ?? []).length === 1 ? "" : "s"} will be pushed:
          </div>
          <div class="commit-list">
            {#each p.commits ?? [] as c (c.hash)}
              <button
                type="button"
                class="crow"
                class:selected={selectedHash === c.hash}
                onclick={() => {
                  selectedHash = c.hash;
                  void ide.selectCommit(c.hash);
                }}
              >
                <span class="chash">{c.shortHash}</span>
                <span class="csub">{c.subject}</span>
                <span class="cauth">{c.author}</span>
                <span class="cdate">{c.relDate}</span>
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <div class="footer">
        <label class="force-opt">
          <input type="checkbox" bind:checked={forceWithLease} />
          <span>Force push (<code>--force-with-lease</code>)</span>
        </label>

        <div class="btns">
          <button type="button" class="btn" onclick={() => ide.closePushDialog()}>Cancel</button>
          <button
            type="button"
            class="btn primary"
            class:danger={forceWithLease}
            disabled={ide.gitBusy}
            onclick={() => void ide.executePush(p.branch, p.remote, forceWithLease)}
          >
            {forceWithLease ? "Force Push" : "Push"}
          </button>
        </div>
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 6, 10, 0.65);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 120;
  }

  .modal {
    width: min(680px, 90vw);
    max-height: 76vh;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.68);
    overflow: hidden;
  }

  .header {
    padding: 10px 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
  }

  .title-col h3 {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .sub {
    font-size: 11.5px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .sub code {
    font-family: var(--font-mono);
    color: var(--accent);
  }

  .new-badge {
    font-size: 10px;
    padding: 0 5px;
    border-radius: 2px;
    background: rgba(79, 184, 120, 0.16);
    color: var(--green);
  }

  .close {
    width: 24px;
    height: 24px;
    border-radius: 2px;
    font-size: 16px;
    color: var(--text-muted);
  }

  .close:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .body {
    flex: 1;
    min-height: 160px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .count-bar {
    padding: 7px 14px;
    font-size: 11px;
    color: var(--text-muted);
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-editor);
  }

  .commit-list {
    flex: 1;
    overflow-y: auto;
    background: var(--bg-editor);
  }

  .crow {
    width: 100%;
    height: 26px;
    padding: 0 12px;
    display: flex;
    align-items: center;
    gap: 10px;
    text-align: left;
    border-bottom: 1px solid rgba(255, 255, 255, 0.02);
  }

  .crow:hover {
    background: var(--bg-hover);
  }

  .crow.selected {
    background: var(--bg-active);
  }

  .chash {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent);
    width: 56px;
    flex-shrink: 0;
  }

  .csub {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-primary);
  }

  .cauth {
    font-size: 11px;
    color: var(--text-muted);
    max-width: 110px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cdate {
    font-size: 10.5px;
    color: var(--text-muted);
    width: 82px;
    text-align: right;
  }

  .empty {
    padding: 28px 16px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12.5px;
  }

  .empty code {
    font-family: var(--font-mono);
    color: var(--text-primary);
  }

  .footer {
    padding: 9px 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    background: var(--bg-bar);
    border-top: 1px solid var(--border-subtle);
  }

  .force-opt {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    color: var(--text-secondary);
    cursor: pointer;
  }

  .force-opt input {
    margin: 0;
    accent-color: var(--red);
  }

  .force-opt code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .btns {
    display: flex;
    gap: 6px;
  }

  .btn {
    height: 26px;
    padding: 0 12px;
    border-radius: 3px;
    font-size: 12px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .btn.primary {
    background: var(--accent);
    border-color: transparent;
    color: #0b0e14;
    font-weight: 600;
  }

  .btn.primary.danger {
    background: var(--red);
  }

  .btn:disabled {
    opacity: 0.4;
    cursor: default;
  }
</style>
