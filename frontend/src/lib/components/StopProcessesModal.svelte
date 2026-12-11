<script lang="ts">
  import { draggable } from "../actions/draggable";
  import { ide } from "../state/ide.svelte";

  let confirmBtn: HTMLButtonElement | undefined = $state();

  $effect(() => {
    if (ide.stopPrompt) queueMicrotask(() => confirmBtn?.focus());
  });

  function answer(ok: boolean) {
    ide.stopPrompt?.resolve(ok);
  }
</script>

{#if ide.stopPrompt}
  {@const p = ide.stopPrompt}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="modal-backdrop" onclick={() => answer(false)}>
    <div
      use:draggable
      class="modal-card"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") answer(false);
      }}
      role="alertdialog"
      tabindex="-1"
      aria-label={p.title}
    >
      <div class="modal-hdr">
        <span class="warn" aria-hidden="true">⚠</span>
        <span class="title">{p.title}</span>
      </div>
      <div class="body">
        <p>{p.message}</p>
        {#each p.groups as g (g.project)}
          {#if p.groups.length > 1}<div class="proj">{g.project}</div>{/if}
          <ul>
            {#each g.items as it, i (i)}
              <li>
                <span class="dot" aria-hidden="true">●</span>
                <code>{it.label}</code>
                <span class="muted">{it.detail}</span>
              </li>
            {/each}
          </ul>
        {/each}
        <p class="muted small">
          Processes get SIGTERM first and are killed if they have not exited after a few seconds.
        </p>
      </div>
      <div class="acts">
        <button type="button" class="btn" onclick={() => answer(false)}>Cancel</button>
        <button
          type="button"
          class="btn danger"
          bind:this={confirmBtn}
          onclick={() => answer(true)}
        >
          {p.confirmLabel}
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
    z-index: 960;
  }
  .modal-card {
    width: min(540px, 92vw);
    max-height: 80vh;
    display: flex;
    flex-direction: column;
    background: var(--bg-panel);
    border: 1px solid var(--border);
    border-radius: 8px;
    box-shadow: 0 22px 54px rgba(0, 0, 0, 0.55);
    font-family: var(--font-ui);
    color: var(--text-primary);
    outline: none;
  }
  .modal-hdr {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 14px 18px 6px;
    font-size: 14px;
    font-weight: 600;
    color: var(--text-bright);
  }
  .warn {
    color: #e8a33d;
  }
  .body {
    padding: 4px 18px 8px;
    font-size: 12.5px;
    line-height: 1.55;
    overflow: auto;
  }
  .proj {
    margin-top: 8px;
    font-weight: 600;
  }
  ul {
    list-style: none;
    margin: 6px 0;
    padding: 0;
  }
  li {
    display: flex;
    align-items: baseline;
    gap: 8px;
    padding: 3px 0;
  }
  .dot {
    color: #61c97c;
    font-size: 9px;
  }
  code {
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--text-bright);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 60%;
  }
  .muted {
    color: var(--text-muted);
  }
  .small {
    font-size: 11.5px;
  }
  .acts {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 18px 16px;
  }
  .btn {
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font: inherit;
    font-size: 12.5px;
    padding: 6px 14px;
    border-radius: 5px;
    cursor: pointer;
  }
  .btn:hover {
    background: var(--bg-hover);
  }
  .btn.danger {
    background: #c94a4a;
    border-color: #c94a4a;
    color: #fff;
  }
  .btn.danger:hover {
    background: #b33f3f;
  }
</style>
