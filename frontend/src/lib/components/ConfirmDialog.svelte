<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { confirmState } from "../state/confirm.svelte";

  const MAX_ITEMS = 12;

  let cancelBtn: HTMLButtonElement | undefined = $state();
  let typed = $state("");

  $effect(() => {
    // Cancel is the default: Enter or Space on an untouched dialog never deletes.
    if (confirmState.current) {
      typed = "";
      queueMicrotask(() => cancelBtn?.focus());
    }
  });

  const blocked = $derived(
    !!confirmState.current?.typeToConfirm && typed !== confirmState.current.typeToConfirm,
  );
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
    {#if p.option}
      <label class="option">
        <input type="checkbox" bind:checked={p.option.checked} />
        <span>
          {p.option.label}
          {#if p.option.hint}<span class="hint">{p.option.hint}</span>{/if}
        </span>
      </label>
    {/if}
    {#if p.typeToConfirm}
      <label class="type">
        <span>Type <code>{p.typeToConfirm}</code> to confirm:</span>
        <input class="dlg-input" bind:value={typed} spellcheck="false" autocomplete="off" />
      </label>
    {/if}

    {#snippet footer()}
      <button
        type="button"
        class="dlg-btn"
        bind:this={cancelBtn}
        onclick={() => confirmState.answer(false)}
      >
        Cancel
      </button>
      <button
        type="button"
        class="dlg-btn danger"
        disabled={blocked}
        onclick={() => !blocked && confirmState.answer(true)}
      >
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

  .option {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    margin-top: 12px;
    line-height: 1.4;
  }

  .option .hint {
    display: block;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .type {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 12px;
  }

  .detail {
    margin: 10px 0 0;
    font-size: 11.5px;
    color: var(--text-muted);
  }
</style>
