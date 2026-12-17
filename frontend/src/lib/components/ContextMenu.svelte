<script lang="ts">
  import { keys } from "../ui/keys";
  import { tick } from "svelte";

  export interface ContextMenuItem {
    label?: string;
    shortcut?: string;
    danger?: boolean;
    disabled?: boolean;
    divider?: boolean;
    action?: () => void;
  }

  interface Props {
    x: number;
    y: number;
    items: ContextMenuItem[];
    onClose: () => void;
  }

  let { x, y, items, onClose }: Props = $props();

  let menuEl: HTMLDivElement | undefined = $state();
  let left = $state(0);
  let top = $state(0);

  $effect(() => {
    left = x;
    top = y;
    tick().then(() => {
      if (!menuEl) return;
      const rect = menuEl.getBoundingClientRect();
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      left = Math.max(6, Math.min(x, vw - rect.width - 6));
      top = Math.max(6, Math.min(y, vh - rect.height - 6));
    });
  });

  function onKeydown(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

<button
  type="button"
  class="ctx-backdrop"
  aria-label="Close context menu"
  onclick={onClose}
  oncontextmenu={(e) => {
    e.preventDefault();
    onClose();
  }}
></button>

<div
  bind:this={menuEl}
  class="ctx-menu"
  role="menu"
  style:left={`${left}px`}
  style:top={`${top}px`}
>
  {#each items as item}
    {#if item.divider}
      <div class="ctx-sep" role="separator"></div>
    {:else}
      <button
        type="button"
        class="ctx-item"
        class:danger={item.danger}
        disabled={item.disabled}
        role="menuitem"
        onclick={() => {
          if (item.disabled) return;
          onClose();
          item.action?.();
        }}
      >
        <span class="ctx-label">{item.label}</span>
        {#if item.shortcut}
          <span class="ctx-key">{keys(item.shortcut)}</span>
        {/if}
      </button>
    {/if}
  {/each}
</div>

<style>
  .ctx-backdrop {
    position: fixed;
    inset: 0;
    z-index: 200;
    cursor: default;
  }

  .ctx-menu {
    position: fixed;
    min-width: 215px;
    max-width: 300px;
    padding: 4px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    box-shadow: 0 14px 36px var(--shadow-color);
    display: flex;
    flex-direction: column;
    z-index: 210;
  }

  .ctx-sep {
    height: 1px;
    margin: 4px 2px;
    background: var(--border-subtle);
  }

  .ctx-item {
    width: 100%;
    height: 24px;
    padding: 0 9px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 14px;
    text-align: left;
    font-size: 12px;
    color: var(--text-primary);
  }

  .ctx-item:hover:not(:disabled) {
    background: var(--accent-fill);
    color: var(--on-accent);
  }

  .ctx-item:hover:not(:disabled) .ctx-key {
    color: color-mix(in srgb, var(--on-accent) 78%, transparent);
  }

  .ctx-item.danger {
    color: var(--red);
  }

  .ctx-item.danger:hover:not(:disabled) {
    background: var(--red);
    color: var(--on-red);
  }

  .ctx-item:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .ctx-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ctx-key {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    flex-shrink: 0;
  }
</style>
