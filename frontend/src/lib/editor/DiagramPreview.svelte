<script lang="ts">
  import { keys } from "../ui/keys";
  import mermaid from "mermaid";
  import * as PreviewService from "../../../bindings/scarp/internal/preview/service";
  import { ide } from "../state/ide.svelte";
  import { sanitizeMermaidSvg, sanitizeSvg } from "../security/sanitize";
  import { zoomPan } from "../actions/zoomPan";
  import { stepZoom, type ZoomView } from "../ui/zoomPan";

  const ZOOM_LIMITS = { min: 0.1, max: 8 };

  interface Props {
    workspaceRoot: string;
    filePath: string;
    language: "plantuml" | "mermaid" | "svg";
    source: string;
  }

  let { workspaceRoot, filePath, language, source }: Props = $props();

  let svgHtml = $state("");
  let rendering = $state(false);
  let errorMsg = $state("");
  let hintMsg = $state("");
  let engineLabel = $state("");
  let durationMs = $state(0);
  let darkMode = $state(true);
  let bgMode = $state<"auto" | "light" | "dark">("auto");
  let fullscreen = $state(false);
  let fileName = $derived(filePath.split("/").pop() || filePath);

  // Pan & Zoom state
  let zoom = $state(1);
  let panX = $state(0);
  let panY = $state(0);
  let dragging = $state(false);
  let dragStartX = 0;
  let dragStartY = 0;
  let dragOriginX = 0;
  let dragOriginY = 0;
  let panRaf: number | null = null;
  let pendingPanX = 0;
  let pendingPanY = 0;
  let viewportEl: HTMLDivElement | undefined = $state();
  let stageEl: HTMLDivElement | undefined = $state();

  let renderSeq = 0;
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let hasFittedInitial = false;
  let lastFilePath = "";

  let effectiveBg = $derived(bgMode === "auto" ? (darkMode ? "dark" : "light") : bgMode);

  async function renderNow(src: string, lang: string, dark: boolean, root: string, fp: string) {
    const seq = ++renderSeq;
    rendering = true;
    errorMsg = "";
    hintMsg = "";

    const t0 = performance.now();
    try {
      if (lang === "svg") {
        const clean = sanitizeSvg(src);
        if (seq !== renderSeq) return;
        svgHtml = clean;
        engineLabel = "native svg";
        durationMs = Math.round(performance.now() - t0);
        if (!hasFittedInitial) {
          hasFittedInitial = true;
          requestAnimationFrame(() => fitToViewport());
        }
        return;
      }

      if (lang === "mermaid") {
        mermaid.initialize({
          startOnLoad: false,
          theme: dark ? "dark" : "default",
          securityLevel: "strict",
          fontFamily: "Inter, -apple-system, BlinkMacSystemFont, sans-serif",
        });
        const id = `scarp-mmd-${seq}-${Math.random().toString(36).slice(2, 7)}`;
        const { svg } = await mermaid.render(id, src.trim() || "flowchart LR\n  A[Empty]");
        if (seq !== renderSeq) return;
        svgHtml = sanitizeMermaidSvg(svg);
        engineLabel = "mermaid";
        durationMs = Math.round(performance.now() - t0);
        if (!hasFittedInitial) {
          hasFittedInitial = true;
          requestAnimationFrame(() => fitToViewport());
        }
        return;
      }

      // PlantUML / Graphviz via Go backend (always render true author colors so custom !include styles
      // stay readable; Dark mode uses hue-preserving CSS dark inversion for instant 0ms switching)
      const res = await PreviewService.RenderPlantUML(root, fp, src, false);
      if (seq !== renderSeq) return;
      if (res) {
        if (res.svg) {
          svgHtml = sanitizeSvg(res.svg);
        }
        errorMsg = res.error || "";
        hintMsg = res.hint || "";
        engineLabel = res.cached ? `${res.engine} (cached)` : res.engine || "plantuml";
        durationMs = Number(res.durationMs || 0);
        if (res.svg && !hasFittedInitial) {
          hasFittedInitial = true;
          requestAnimationFrame(() => fitToViewport());
        }
      }
    } catch (err) {
      if (seq !== renderSeq) return;
      errorMsg = err instanceof Error ? err.message : String(err);
    } finally {
      if (seq === renderSeq) {
        rendering = false;
      }
    }
  }

  $effect(() => {
    const src = source;
    const lang = language;
    const dark = lang === "mermaid" ? darkMode : false;
    const root = workspaceRoot;
    const fp = filePath;

    if (fp !== lastFilePath) {
      lastFilePath = fp;
      hasFittedInitial = false;
      zoom = 1;
      panX = 0;
      panY = 0;
    }

    if (debounceTimer) clearTimeout(debounceTimer);
    const delay = lang === "plantuml" ? 320 : 140;
    debounceTimer = setTimeout(() => {
      void renderNow(src, lang, dark, root, fp);
    }, delay);

    return () => {
      if (debounceTimer) clearTimeout(debounceTimer);
    };
  });

  function fitToViewport() {
    if (!viewportEl || !stageEl) return;
    const svg = stageEl.querySelector("svg");
    if (!svg) return;
    const vw = viewportEl.clientWidth - 40;
    const vh = viewportEl.clientHeight - 40;
    if (vw <= 0 || vh <= 0) return;

    const vb = svg.viewBox?.baseVal;
    let sw =
      vb && vb.width > 0 ? vb.width : svg.getBoundingClientRect().width / Math.max(zoom, 0.01);
    let sh =
      vb && vb.height > 0 ? vb.height : svg.getBoundingClientRect().height / Math.max(zoom, 0.01);
    if (!sw || !sh) return;

    const scale = Math.min(vw / sw, vh / sh, 1.25);
    zoom = Math.max(0.1, Math.min(4, Number(scale.toFixed(2))));
    panX = 0;
    panY = 0;
  }

  function resetZoom() {
    zoom = 1;
    panX = 0;
    panY = 0;
  }

  function getView(): ZoomView {
    return { zoom, panX, panY };
  }

  function setView(v: ZoomView) {
    zoom = v.zoom;
    panX = v.panX;
    panY = v.panY;
  }

  function zoomStep(dir: 1 | -1) {
    setView(stepZoom(getView(), dir, ZOOM_LIMITS));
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
    pendingPanX = dragOriginX + (e.clientX - dragStartX);
    pendingPanY = dragOriginY + (e.clientY - dragStartY);
    if (panRaf === null) {
      panRaf = requestAnimationFrame(() => {
        panRaf = null;
        panX = pendingPanX;
        panY = pendingPanY;
      });
    }
  }

  function handleMouseUp() {
    dragging = false;
    if (panRaf !== null) {
      cancelAnimationFrame(panRaf);
      panRaf = null;
      panX = pendingPanX;
      panY = pendingPanY;
    }
  }

  async function copySvg() {
    if (!svgHtml) return;
    try {
      await navigator.clipboard.writeText(svgHtml);
      ide.notify("Copied diagram SVG to clipboard");
    } catch {
      ide.notify("Failed to copy SVG");
    }
  }

  function toggleFullscreen() {
    fullscreen = !fullscreen;
    requestAnimationFrame(() => {
      requestAnimationFrame(() => fitToViewport());
    });
  }

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (e.key === "Escape" && fullscreen) {
      e.preventDefault();
      fullscreen = false;
      requestAnimationFrame(() => fitToViewport());
    }
  }

  async function exportDiagram(fmt: "svg" | "png") {
    if (language !== "plantuml") return;
    try {
      const saved = await PreviewService.ExportPlantUML(
        workspaceRoot,
        filePath,
        source,
        fmt,
        false,
      );
      ide.notify(`Exported ${saved.split("/").pop()}`);
    } catch (err) {
      ide.notify(`Export failed: ${err instanceof Error ? err.message : String(err)}`);
    }
  }
</script>

<svelte:window
  onmousemove={handleMouseMove}
  onmouseup={handleMouseUp}
  onkeydown={handleWindowKeyDown}
/>

<div class="diag-wrap" class:fullscreen>
  <div class="diag-bar">
    <div class="bar-grp">
      <span class="badge">{language.toUpperCase()}</span>
      {#if fullscreen}
        <span class="fs-title">{fileName}</span>
      {/if}
      {#if rendering}
        <span class="meta spin">Rendering...</span>
      {:else if engineLabel}
        <span class="meta">{engineLabel}{durationMs > 0 ? ` · ${durationMs}ms` : ""}</span>
      {/if}
    </div>

    <div class="bar-grp">
      <button
        type="button"
        class="btn"
        title={keys("Zoom Out (⌘−, pinch)")}
        onclick={() => zoomStep(-1)}
      >
        −
      </button>
      <button type="button" class="btn pct" title="Reset 100%" onclick={resetZoom}>
        {Math.round(zoom * 100)}%
      </button>
      <button
        type="button"
        class="btn"
        title={keys("Zoom In (⌘+, pinch)")}
        onclick={() => zoomStep(1)}
      >
        +
      </button>
      <button
        type="button"
        class="btn"
        title={keys("Fit diagram to panel (⌘0)")}
        onclick={fitToViewport}
      >
        Fit
      </button>

      <span class="sep"></span>

      {#if language !== "svg"}
        <button
          type="button"
          class="btn"
          class:active={darkMode}
          title="Toggle Dark / Light diagram theme (preserves custom style contrast)"
          onclick={() => (darkMode = !darkMode)}
        >
          {darkMode ? "Dark" : "Light"}
        </button>
      {:else}
        <button
          type="button"
          class="btn"
          title="Cycle canvas background"
          onclick={() => (bgMode = bgMode === "dark" ? "light" : "dark")}
        >
          BG: {effectiveBg}
        </button>
      {/if}

      <button
        type="button"
        class="btn"
        title="Re-render diagram"
        onclick={() => void renderNow(source, language, darkMode, workspaceRoot, filePath)}
      >
        ↻
      </button>
      <button
        type="button"
        class="btn"
        title="Copy SVG markup"
        disabled={!svgHtml}
        onclick={() => void copySvg()}
      >
        Copy SVG
      </button>
      {#if language === "plantuml"}
        <button
          type="button"
          class="btn"
          title="Save .svg next to file"
          onclick={() => void exportDiagram("svg")}
        >
          Save SVG
        </button>
        <button
          type="button"
          class="btn"
          title="Save .png next to file"
          onclick={() => void exportDiagram("png")}
        >
          Save PNG
        </button>
      {/if}

      <span class="sep"></span>

      <button
        type="button"
        class="btn"
        class:active={fullscreen}
        title={fullscreen ? "Exit Fullscreen (Esc)" : "Fullscreen Diagram"}
        onclick={toggleFullscreen}
      >
        {fullscreen ? "✕ Exit" : "⤢ Fullscreen"}
      </button>
    </div>
  </div>

  {#if errorMsg}
    <div class="err-strip">
      <strong>Diagram syntax / render issue:</strong>
      {errorMsg}
    </div>
  {/if}
  {#if hintMsg && !errorMsg}
    <div class="hint-strip">{hintMsg}</div>
  {/if}

  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="viewport"
    class:light={effectiveBg === "light"}
    class:dragging
    bind:this={viewportEl}
    use:zoomPan={{ getView, setView, limits: ZOOM_LIMITS, fit: fitToViewport }}
    onmousedown={handleMouseDown}
  >
    {#if svgHtml}
      <div
        class="stage"
        class:dark-invert={language === "plantuml" && darkMode}
        bind:this={stageEl}
        style:transform={`translate3d(${panX}px, ${panY}px, 0) scale(${zoom})`}
      >
        {@html svgHtml}
      </div>
    {:else if !rendering}
      <div class="empty">No diagram preview available.</div>
    {/if}
  </div>
</div>

<style>
  .diag-wrap {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-editor);
  }

  .diag-wrap.fullscreen {
    position: fixed;
    inset: 0;
    z-index: 250;
    height: 100vh;
    width: 100vw;
  }

  .fs-title {
    font-family: var(--font-mono);
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-primary);
    margin: 0 4px;
  }

  .diag-bar {
    height: 30px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .bar-grp {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }

  .badge {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 700;
    padding: 1px 6px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--purple) 20%, transparent);
    color: var(--purple);
    letter-spacing: 0.04em;
  }

  .meta {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .meta.spin {
    color: var(--accent-text);
  }

  .sep {
    width: 1px;
    height: 14px;
    background: var(--border-strong);
    margin: 0 2px;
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
    flex-shrink: 0;
  }

  .btn:hover:not(:disabled) {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .btn:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .btn.pct {
    min-width: 44px;
    font-family: var(--font-mono);
    font-size: 10.5px;
  }

  .btn.active {
    border-color: color-mix(in srgb, var(--accent) 55%, transparent);
    color: var(--accent-text);
  }

  .err-strip {
    padding: 6px 10px;
    font-family: var(--font-mono);
    font-size: 11px;
    background: color-mix(in srgb, var(--red) 14%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--red) 35%, transparent);
    color: var(--red);
    white-space: pre-wrap;
    max-height: 90px;
    overflow: auto;
    flex-shrink: 0;
  }

  .hint-strip {
    padding: 4px 10px;
    font-size: 11px;
    background: color-mix(in srgb, var(--yellow) 10%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--yellow) 25%, transparent);
    color: var(--yellow);
    flex-shrink: 0;
  }

  .viewport {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    background: #181a1f;
    background-image: radial-gradient(rgba(255, 255, 255, 0.05) 1px, transparent 1px);
    background-size: 18px 18px;
    cursor: grab;
    user-select: none;
    contain: strict;
  }

  .viewport.light {
    background-color: #f4f6f9;
    background-image: radial-gradient(rgba(0, 0, 0, 0.08) 1px, transparent 1px);
  }

  .viewport.dragging {
    cursor: grabbing;
  }

  .stage {
    transform-origin: center center;
    will-change: transform;
    backface-visibility: hidden;
    -webkit-backface-visibility: hidden;
    padding: 16px;
  }

  .stage :global(svg) {
    display: block;
    max-width: none;
    height: auto;
    border-radius: 4px;
    border: 1px solid rgba(128, 128, 128, 0.2);
  }

  .stage.dark-invert :global(svg) {
    filter: invert(0.91) hue-rotate(180deg) contrast(1.06);
  }

  .empty {
    color: var(--text-muted);
    font-size: 12.5px;
  }
</style>
