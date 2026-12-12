<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { confirmState } from "../state/confirm.svelte";

  const MAX_ITEMS = 12;

  let cancelBtn: HTMLButtonElement | undefined = $state();

  $effect(() => {
    // Cancel is the default: Enter or Space on an untouched dialog never deletes.
    if (confirmState.current) queueMicrotask(() => cancelBtn?.focus());
  });
</script>

{#if confirmState.current}
  {@const p = confirmState.current}
  {@const items = p.items ?? []}
  <Dialog
    title={p.title}
    width={460}
    layer={980}
    role="alertdialog"
    onclose={() => confirmState.answer(false)}
  >
    <p class="lead">{p.message}</p>
    {#if items.length > 0}
      <div class="items">
        {#each items.slice(0, MAX_ITEMS) as it, i (i)}
          <code class="item">{it}</code>
        {/each}
        {#if items.length > MAX_ITEMS}
          <div class="more">…and {items.length - MAX_ITEMS} more</div>
        {/if}
      </div>
    {/if}
    {#if p.detail}<p class="detail">{p.detail}</p>{/if}

    {#snippet footer()}
      <button
        type="button"
        class="dlg-btn"
        bind:this={cancelBtn}
        onclick={() => confirmState.answer(false)}
      >
        Cancel
      </button>
      <button type="button" class="dlg-btn danger" onclick={() => confirmState.answer(true)}>
        {p.confirmLabel ?? "Delete"}
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .lead {
    margin: 0;
    line-height: 1.5;
    overflow-wrap: anywhere;
  }

  .items {
    margin-top: 10px;
    max-height: 220px;
    overflow: auto;
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    background: var(--bg-input);
    padding: 4px 0;
  }

  .item {
    display: block;
    padding: 2px 10px;
    font-size: 11.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .more {
    padding: 2px 10px;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .detail {
    margin: 10px 0 0;
    font-size: 11.5px;
    color: var(--text-muted);
  }
</style>
