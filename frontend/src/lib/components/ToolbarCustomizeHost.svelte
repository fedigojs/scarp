<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { setButtonHidden, showAllButtons, toolbarUi } from "../state/toolbarMenu.svelte";
  import { isHidden } from "../state/toolbarPrefs";
  import Dialog from "../ui/Dialog.svelte";
  import ContextMenu from "./ContextMenu.svelte";

  let settings = $derived(toolbarUi.settings);
  let anyHidden = $derived(
    !!settings?.sections.some((s) => s.items.some((it) => isHidden(ide.settings, s.bar, it.id))),
  );
</script>

{#if toolbarUi.menu}
  <ContextMenu
    x={toolbarUi.menu.x}
    y={toolbarUi.menu.y}
    items={toolbarUi.menu.items}
    onClose={() => (toolbarUi.menu = null)}
  />
{/if}

{#if settings}
  <Dialog
    title={settings.title}
    subtitle="Checked buttons are shown"
    width={380}
    onclose={() => (toolbarUi.settings = null)}
  >
    {#each settings.sections as section (section.bar)}
      {#if settings.sections.length > 1}
        <div class="sec">{section.title}</div>
      {/if}
      {#each section.items as item (item.id)}
        <label class="item">
          <input
            type="checkbox"
            checked={!isHidden(ide.settings, section.bar, item.id)}
            onchange={(e) =>
              setButtonHidden(section.bar, item.id, !(e.currentTarget as HTMLInputElement).checked)}
          />
          <span>{item.label}</span>
        </label>
      {/each}
    {/each}
    {#snippet footer()}
      <button
        type="button"
        class="dlg-btn"
        disabled={!anyHidden}
        onclick={() => showAllButtons(settings!.sections.map((s) => s.bar))}
      >
        Show All
      </button>
      <button type="button" class="dlg-btn primary" onclick={() => (toolbarUi.settings = null)}>
        Close
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .sec {
    margin: 10px 0 4px;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .sec:first-child {
    margin-top: 0;
  }

  .item {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 0;
    font-size: 12.5px;
    color: var(--text-primary);
    cursor: var(--cursor-action);
  }
</style>
