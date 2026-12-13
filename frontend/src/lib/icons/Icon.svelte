<script lang="ts">
  import { icons } from "./icons.svelte";
  import type { IconId } from "./ids";

  interface Props {
    name: IconId;
    /** Rendered width and height in CSS pixels. */
    size?: number;
  }

  let { name, size = 16 }: Props = $props();

  // Sanitized by the registry (sanitizeIconSvg) before it gets here.
  let html = $derived(icons.svg(name));
</script>

<span class="icon" style:width="{size}px" style:height="{size}px" aria-hidden="true">
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- sanitized with sanitizeIconSvg -->
  {@html html}
</span>

<style>
  .icon {
    display: inline-flex;
    flex: none;
    line-height: 0;
  }
  .icon :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
    overflow: visible;
  }
</style>
