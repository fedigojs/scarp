<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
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
  <Dialog title={p.title} width={520} layer={960} role="alertdialog" onclose={() => answer(false)}>
    <p class="lead">{p.message}</p>
    {#each p.groups as g (g.project)}
      {#if p.groups.length > 1}<div class="dlg-section">{g.project}</div>{/if}
      <div class="procs">
        {#each g.items as it, i (i)}
          <div class="proc">
            <span class="dot" aria-hidden="true"></span>
            <code>{it.label}</code>
            <span class="detail">{it.detail}</span>
          </div>
        {/each}
      </div>
    {/each}

    {#snippet footerStart()}
      Processes get SIGTERM first and are killed if they do not exit within a few seconds.
    {/snippet}
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => answer(false)}>Cancel</button>
      <button
        type="button"
        class="dlg-btn danger"
        bind:this={confirmBtn}
        onclick={() => answer(true)}
      >
        {p.confirmLabel}
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .lead {
    margin: 0 0 10px;
    line-height: 1.5;
  }

  .procs {
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    background: var(--bg-input);
    padding: 3px 0;
    margin-bottom: 6px;
  }

  .proc {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 24px;
    padding: 0 10px;
    min-width: 0;
  }

  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--green);
    flex-shrink: 0;
  }

  code {
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--text-bright);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 60%;
  }

  .detail {
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
