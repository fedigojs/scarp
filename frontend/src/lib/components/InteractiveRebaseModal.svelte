<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import type { RebaseTodoItem } from "../../../bindings/scarp/internal/git/models";

  const ACTIONS = ["pick", "reword", "squash", "fixup", "drop"] as const;

  let draftItems = $state<RebaseTodoItem[]>([]);

  $effect(() => {
    if (ide.rebaseDialog) {
      draftItems = ide.rebaseDialog.items.map((it) => ({ ...it }));
    }
  });

  function moveItem(index: number, delta: number) {
    const target = index + delta;
    if (target < 0 || target >= draftItems.length) return;
    const copy = [...draftItems];
    const [moved] = copy.splice(index, 1);
    copy.splice(target, 0, moved);
    draftItems = copy;
  }

  function canSquashOrFixup(index: number): boolean {
    for (let i = index - 1; i >= 0; i--) {
      if (draftItems[i].action !== "drop") return true;
    }
    return false;
  }

  let validationError = $derived.by<string | null>(() => {
    for (let i = 0; i < draftItems.length; i++) {
      const a = draftItems[i].action;
      if ((a === "squash" || a === "fixup") && !canSquashOrFixup(i)) {
        return `Commit ${draftItems[i].shortHash} cannot ${a} without an earlier non-dropped commit.`;
      }
    }
    return null;
  });

  async function runRebase() {
    if (!ide.rebaseDialog || validationError) return;
    await ide.executeInteractiveRebase(ide.rebaseDialog.ontoHash, draftItems);
  }
</script>

{#if ide.rebaseDialog}
  <div
    class="backdrop"
    role="presentation"
    onclick={() => ide.closeInteractiveRebase()}
  >
    <div
      class="modal"
      role="dialog"
      aria-label="Interactive Rebase"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") ide.closeInteractiveRebase();
      }}
    >
      <div class="header">
        <div class="title-col">
          <h3>Interactive Rebase</h3>
          <span class="sub">Onto <code>{ide.rebaseDialog.ontoLabel}</code> ({draftItems.length} commits, oldest → newest)</span>
        </div>
        <button type="button" class="close" onclick={() => ide.closeInteractiveRebase()}>×</button>
      </div>

      <div class="list">
        {#each draftItems as item, idx (item.hash)}
          <div class="row" class:dropped={item.action === "drop"}>
            <div class="order-btns">
              <button type="button" disabled={idx === 0} onclick={() => moveItem(idx, -1)} title="Move up">↑</button>
              <button type="button" disabled={idx === draftItems.length - 1} onclick={() => moveItem(idx, 1)} title="Move down">↓</button>
            </div>

            <select class={`act-select act-${item.action}`} bind:value={item.action}>
              {#each ACTIONS as act}
                <option value={act}>{act}</option>
              {/each}
            </select>

            <span class="hash">{item.shortHash}</span>

            <div class="msg-col">
              {#if item.action === "reword" || item.action === "squash"}
                <input
                  class="msg-input"
                  bind:value={item.newMessage}
                  placeholder="New commit message..."
                />
              {:else}
                <span class="subject">{item.subject}</span>
              {/if}
            </div>

            <span class="meta">{item.author} · {item.relDate}</span>
          </div>
        {/each}
      </div>

      {#if validationError}
        <div class="err-bar">{validationError}</div>
      {/if}

      <div class="footer">
        <span class="hint">Tip: reorder commits with ↑/↓, squash combines commits with a new message, fixup discards the squashed message.</span>
        <div class="btns">
          <button type="button" class="btn" onclick={() => ide.closeInteractiveRebase()}>Cancel</button>
          <button
            type="button"
            class="btn primary"
            disabled={!!validationError || ide.gitBusy}
            onclick={() => void runRebase()}
          >
            Start Rebase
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
    width: min(760px, 92vw);
    max-height: 82vh;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.65);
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
    font-size: 11px;
    color: var(--text-muted);
  }

  .sub code {
    font-family: var(--font-mono);
    color: var(--accent);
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

  .list {
    flex: 1;
    overflow-y: auto;
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 5px 8px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
  }

  .row.dropped {
    opacity: 0.48;
  }

  .row.dropped .subject {
    text-decoration: line-through;
  }

  .order-btns {
    display: inline-flex;
    gap: 2px;
  }

  .order-btns button {
    width: 19px;
    height: 19px;
    border-radius: 2px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    color: var(--text-secondary);
    font-size: 11px;
  }

  .order-btns button:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .order-btns button:disabled {
    opacity: 0.3;
    cursor: default;
  }

  .act-select {
    height: 22px;
    padding: 0 5px;
    border-radius: 2px;
    border: 1px solid var(--border-strong);
    background: var(--bg-elevated);
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-primary);
    outline: none;
  }

  .act-select.act-reword {
    color: var(--yellow);
    border-color: rgba(216, 173, 94, 0.45);
  }

  .act-select.act-squash,
  .act-select.act-fixup {
    color: var(--purple);
    border-color: rgba(167, 126, 242, 0.45);
  }

  .act-select.act-drop {
    color: var(--red);
    border-color: rgba(222, 93, 104, 0.45);
  }

  .hash {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent);
    flex-shrink: 0;
  }

  .msg-col {
    flex: 1;
    min-width: 0;
  }

  .subject {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-primary);
  }

  .msg-input {
    width: 100%;
    height: 22px;
    padding: 0 6px;
    border-radius: 2px;
    border: 1px solid var(--accent);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }

  .meta {
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .err-bar {
    padding: 6px 14px;
    background: rgba(222, 93, 104, 0.14);
    border-top: 1px solid rgba(222, 93, 104, 0.35);
    color: var(--red);
    font-size: 11.5px;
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

  .hint {
    font-size: 11px;
    color: var(--text-muted);
  }

  .btns {
    display: flex;
    gap: 6px;
    flex-shrink: 0;
  }

  .btn {
    height: 26px;
    padding: 0 12px;
    border-radius: var(--radius-sm);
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

  .btn:disabled {
    opacity: 0.4;
    cursor: default;
  }
</style>
