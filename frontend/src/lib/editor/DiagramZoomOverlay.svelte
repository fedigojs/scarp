<script lang="ts">
  import { keys } from "../ui/keys";
  import { onMount } from "svelte";
  import { portal } from "../actions/portal";
  import { zoomPan } from "../actions/zoomPan";
  import { clampZoom, stepZoom, type ZoomView } from "../ui/zoomPan";

  interface Props {
    /** Already sanitized SVG markup. */
    svg: string;
    /** PlantUML output is light; invert it like the inline preview does. */
    invert: boolean;
    onclose: () => void;
  }

  let { svg, invert, onclose }: Props = $props();

  const ZOOM_LIMITS = { min: 0.1, max: 8 };

  let zoom = $state(1);
  let panX = $state(0);
  let panY = $state(0);
  let dragging = $state(false);
  let dragStartX = 0;
  let dragStartY = 0;
  let dragOriginX = 0;
  let dragOriginY = 0;
  let viewportEl: HTMLDivElement | undefined = $state();
  let stageEl: HTMLDivElement | undefined = $state();

  function getView(): ZoomView {
    return { zoom, panX, panY };
  }

  function setView(v: ZoomView) {
    zoom = v.zoom;
    panX = v.panX;
    panY = v.panY;
  }

  function fit() {
    const svgEl = stageEl?.querySelector("svg");
    if (!viewportEl || !svgEl) return;
    const vw = viewportEl.clientWidth - 48;
    const vh = viewportEl.clientHeight - 48;
    const r = svgEl.getBoundingClientRect();
    const w = r.width / Math.max(zoom, 0.01);
    const h = r.height / Math.max(zoom, 0.01);
    if (vw <= 0 || vh <= 0 || !w || !h) return;
    setView({ zoom: clampZoom(Math.min(vw / w, vh / h, 2), ZOOM_LIMITS), panX: 0, panY: 0 });
  }

  function handleMouseDown(e: MouseEvent) {
    if (e.button !== 0) return;
    dragging = true;
    dragStartX = e.clientX;
    dragStartY = e.clientY;
    dragOriginX = panX;
    dragOriginY = panY;
  }

  function handleMouseMove(e: MouseEvent) {
    if (!dragging) return;
    panX = dragOriginX + (e.clientX - dragStartX);
    panY = dragOriginY + (e.clientY - dragStartY);
  }

  function handleKeyDown(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onclose();
    }
  }

  onMount(() => {
    // Inline diagrams are sized to the markdown column (width="100%", max-width):
    // give the copy its natural size so zoom 100% means real size.
    const svgEl = stageEl?.querySelector("svg");
    const vb = svgEl?.viewBox?.baseVal;
    if (svgEl && vb && vb.width > 0 && vb.height > 0) {
      svgEl.setAttribute("width", String(vb.width));
      svgEl.setAttribute("height", String(vb.height));
      svgEl.style.maxWidth = "none";
    }
    viewportEl?.focus();
    requestAnimationFrame(() => fit());
  });
</script>

<svelte:window
  onmousemove={handleMouseMove}
  onmouseup={() => (dragging = false)}
  onkeydown={handleKeyDown}
/>

<div
  class="zo-wrap"
  use:portal={document.body}
  role="dialog"
  aria-modal="true"
  aria-label="Diagram"
>
  <div class="zo-bar">
    <span class="zo-hint">
      Pinch to zoom · two-finger scroll to pan · double-click for 100% / fit
    </span>
    <div class="zo-grp">
      <button
        type="button"
        class="btn"
        title={keys("Zoom Out (⌘−)")}
        onclick={() => setView(stepZoom(getView(), -1, ZOOM_LIMITS))}
      >
        −
      </button>
      <span class="pct">{Math.round(zoom * 100)}%</span>
      <button
        type="button"
        class="btn"
        title={keys("Zoom In (⌘+)")}
        onclick={() => setView(stepZoom(getView(), 1, ZOOM_LIMITS))}
      >
        +
      </button>
      <button type="button" class="btn" title={keys("Fit (⌘0)")} onclick={fit}>Fit</button>
      <button type="button" class="btn" title="Close (Esc)" onclick={onclose}>✕ Close</button>
    </div>
  </div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_static_element_interactions -->
  <div
    class="zo-viewport"
    class:dragging
    tabindex="0"
    bind:this={viewportEl}
    use:zoomPan={{ getView, setView, limits: ZOOM_LIMITS, fit }}
    onmousedown={handleMouseDown}
  >
    <div
      class="zo-stage"
      class:invert
      bind:this={stageEl}
      style:transform={`translate3d(${panX}px, ${panY}px, 0) scale(${zoom})`}
    >
      <!-- eslint-disable-next-line svelte/no-at-html-tags -- copied from an already sanitized inline diagram -->
      {@html svg}
    </div>
  </div>
</div>

<style>
  .zo-wrap {
    position: fixed;
    inset: 0;
    z-index: 260;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
  }

  .zo-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 6px 10px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-panel);
  }

  .zo-hint {
    font-size: 11px;
    color: var(--text-muted);
  }

  .zo-grp {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .pct {
    min-width: 42px;
    text-align: center;
    font-size: 11px;
    color: var(--text-secondary);
    font-variant-numeric: tabular-nums;
  }

  .btn {
    height: 21px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    cursor: var(--cursor-action);
  }

  .btn:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .zo-viewport {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    align-items: center;
    justify-content: center;
    background: #181a1f;
    background-image: radial-gradient(rgba(255, 255, 255, 0.05) 1px, transparent 1px);
    background-size: 18px 18px;
    cursor: grab;
    user-select: none;
    outline: none;
  }

  .zo-viewport.dragging {
    cursor: grabbing;
  }

  .zo-stage {
    transform-origin: center center;
    will-change: transform;
    padding: 16px;
  }

  .zo-stage :global(svg) {
    display: block;
    max-width: none !important;
    height: auto;
  }

  .zo-stage.invert :global(svg) {
    filter: invert(0.91) hue-rotate(180deg) contrast(1.06);
  }
</style>
