<script lang="ts">
  import { draggable } from "../actions/draggable";
  import { ide } from "../state/ide.svelte";

  function answer(ok: boolean) {
    ide.trustPrompt?.resolve(ok);
  }
</script>

{#if ide.trustPrompt}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="modal-backdrop" onclick={() => answer(false)}>
    <div
      use:draggable
      class="modal-card"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") answer(false);
      }}
      role="dialog"
      tabindex="-1"
      aria-label="Trust this project?"
    >
      <div class="modal-hdr">
        <span class="shield" aria-hidden="true">🛡</span>
        <span class="title">Trust this project?</span>
      </div>
      <div class="body">
        <p>
          Scarp needs to <b>{ide.trustPrompt.action}</b>. This executes code from the project
          folder:
        </p>
        <code class="path">{ide.trustPrompt.root}</code>
        <p class="muted">
          Only trust projects whose authors you trust. A trusted project may also use language
          servers and formatters from its own <code>node_modules/.bin</code> and
          <code>.venv/bin</code>. You can revoke trust in Settings → Privacy &amp; Security.
        </p>
      </div>
      <div class="acts">
        <button type="button" class="btn" onclick={() => answer(false)}>
          Stay in Restricted Mode
        </button>
        <button type="button" class="btn primary" onclick={() => answer(true)}>
          Trust &amp; Continue
        </button>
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
    z-index: 950;
  }
  .modal-card {
    width: min(520px, 92vw);
    background: var(--bg-panel);
    border: 1px solid var(--border);
    border-radius: 8px;
    box-shadow: 0 22px 54px rgba(0, 0, 0, 0.55);
    overflow: hidden;
  }
  .modal-hdr {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 16px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
    font-weight: 600;
    font-size: 13px;
    color: var(--text-primary);
  }
  .body {
    padding: 12px 16px;
    font-size: 12.5px;
    line-height: 1.55;
    color: var(--text-secondary);
  }
  .body p {
    margin: 0 0 8px;
  }
  .muted {
    color: var(--text-muted);
  }
  .path {
    display: block;
    margin: 0 0 10px;
    padding: 6px 8px;
    border-radius: 4px;
    background: var(--bg-editor);
    border: 1px solid var(--border);
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--text-primary);
    word-break: break-all;
  }
  .acts {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 16px 14px;
  }
  .btn {
    height: 28px;
    padding: 0 12px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text-primary);
    font-size: 12px;
    cursor: pointer;
  }
  .btn:hover {
    background: var(--bg-hover);
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--on-accent);
  }
  .btn.primary:hover {
    background: var(--accent-hover);
  }
</style>
