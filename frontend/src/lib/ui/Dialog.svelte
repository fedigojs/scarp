<script lang="ts">
  import type { Snippet } from "svelte";
  import { draggable } from "../actions/draggable";

  interface Props {
    title: string;
    subtitle?: string;
    /** Window width in CSS px (clamped to the viewport). */
    width?: number;
    /** Fixed window height; by default the window fits its content. */
    height?: number | string;
    onclose: () => void;
    /** Called on Cmd/Ctrl+Enter, usually the primary action. */
    onsubmit?: () => void;
    /** Closing by clicking outside is off for dialogs with unsaved input. */
    closeOnBackdrop?: boolean;
    role?: "dialog" | "alertdialog";
    /** Body without padding, for lists and split panes that draw their own edges. */
    flush?: boolean;
    children: Snippet;
    footer?: Snippet;
    footerStart?: Snippet;
    titlebarExtra?: Snippet;
    subtitleSnippet?: Snippet;
    /** Stacking order of the backdrop, for dialogs that open over other dialogs. */
    layer?: number;
  }

  let {
    title,
    subtitle = "",
    width = 520,
    height,
    onclose,
    onsubmit,
    closeOnBackdrop = true,
    role = "dialog",
    flush = false,
    children,
    footer,
    footerStart,
    titlebarExtra,
    subtitleSnippet,
    layer,
  }: Props = $props();

  let win = $state<HTMLDivElement | null>(null);

  $effect(() => {
    // Take focus so Escape works without clicking first, unless a field already has it.
    if (win && !win.contains(document.activeElement)) win.focus();
  });

  function onKeydown(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.stopPropagation();
      onclose();
    } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && onsubmit) {
      e.preventDefault();
      onsubmit();
    }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div
  class="dlg-backdrop"
  style:z-index={layer}
  onclick={() => {
    if (closeOnBackdrop) onclose();
  }}
>
  <div
    bind:this={win}
    use:draggable={{ handle: ".dlg-titlebar" }}
    class="dlg"
    style:width={`${width}px`}
    style:height={typeof height === "number" ? `${height}px` : height}
    {role}
    aria-label={title}
    aria-modal="true"
    tabindex="-1"
    onclick={(e) => e.stopPropagation()}
    onkeydown={onKeydown}
  >
    <div class="dlg-titlebar">
      <span class="dlg-title">{title}</span>
      {#if subtitleSnippet}
        <span class="dlg-subtitle">{@render subtitleSnippet()}</span>
      {:else if subtitle}
        <span class="dlg-subtitle" title={subtitle}>{subtitle}</span>
      {:else}
        <span class="dlg-subtitle"></span>
      {/if}
      {#if titlebarExtra}
        <div class="dlg-titlebar-extra">{@render titlebarExtra()}</div>
      {/if}
      <button
        type="button"
        class="dlg-close"
        aria-label="Close"
        title="Close (Esc)"
        onclick={onclose}
      >
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
          <path
            d="M1 1l8 8M9 1L1 9"
            stroke="currentColor"
            stroke-width="1.4"
            stroke-linecap="round"
          />
        </svg>
      </button>
    </div>

    <div class="dlg-body" class:padded={!flush}>
      {@render children()}
    </div>

    {#if footer || footerStart}
      <div class="dlg-footer">
        <div class="dlg-footer-start">
          {#if footerStart}{@render footerStart()}{/if}
        </div>
        {#if footer}{@render footer()}{/if}
      </div>
    {/if}
  </div>
</div>
