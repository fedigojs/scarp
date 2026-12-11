<script lang="ts">
  import mermaid from "mermaid";
  import * as PreviewService from "../../../bindings/scarp/internal/preview/service";
  import { ide } from "../state/ide.svelte";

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

  // Pan & Zoom state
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

  let renderSeq = 0;
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let hasFittedInitial = false;
  let lastFilePath = "";

  let effectiveBg = $derived(
    bgMode === "auto" ? (darkMode ? "dark" : "light") : bgMode
  );

  function sanitizeSvg(raw: string): string {
    if (!raw) return "";
    // Remove script tags and event handlers for safety while keeping diagram styling intact
    return raw
      .replace(/<script[\s\S]*?<\/script>/gi, "")
      .replace(/\son[a-z]+\s*=\s*("[^"]*"|'[^']*')/gi, "");
  }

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
        svgHtml = sanitizeSvg(svg);
        engineLabel = "mermaid";
        durationMs = Math.round(performance.now() - t0);
        if (!hasFittedInitial) {
          hasFittedInitial = true;
          requestAnimationFrame(() => fitToViewport());
        }
        return;
      }

      // PlantUML via Go backend (local plantuml -> server fallback)
      const res = await PreviewService.RenderPlantUML(root, fp, src, dark);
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
    const dark = darkMode;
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
    let sw = vb && vb.width > 0 ? vb.width : svg.getBoundingClientRect().width / Math.max(zoom, 0.01);
    let sh = vb && vb.height > 0 ? vb.height : svg.getBoundingClientRect().height / Math.max(zoom, 0.01);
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

  function stepZoom(delta: number) {
    zoom = Math.max(0.1, Math.min(8, Number((zoom + delta).toFixed(2))));
  }

  function handleWheel(e: WheelEvent) {
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.12 : 1 / 1.12;
    zoom = Math.max(0.1, Math.min(8, Number((zoom * factor).toFixed(3))));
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

  function handleMouseUp() {
    dragging = false;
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

  async function exportDiagram(fmt: "svg" | "png") {
    if (language !== "plantuml") return;
    try {
      const saved = await PreviewService.ExportPlantUML(workspaceRoot, filePath, source, fmt, darkMode);
      ide.notify(`Exported ${saved.split("/").pop()}`);
    } catch (err) {
      ide.notify(`Export failed: ${err instanceof Error ? err.message : String(err)}`);
    }
  }
</script>

<svelte:window onmousemove={handleMouseMove} onmouseup={handleMouseUp} />

<div class="diag-wrap">
  <div class="diag-bar">
    <div class="bar-grp">
      <span class="badge">{language.toUpperCase()}</span>
      {#if rendering}
        <span class="meta spin">Rendering...</span>
      {:else if engineLabel}
        <span class="meta">{engineLabel}{durationMs > 0 ? ` · ${durationMs}ms` : ""}</span>
      {/if}
    </div>

    <div class="bar-grp">
      <button type="button" class="btn" title="Zoom Out" onclick={() => stepZoom(-0.15)}>−</button>
      <button type="button" class="btn pct" title="Reset 100%" onclick={resetZoom}>
        {Math.round(zoom * 100)}%
      </button>
      <button type="button" class="btn" title="Zoom In" onclick={() => stepZoom(0.15)}>+</button>
      <button type="button" class="btn" title="Fit diagram to panel" onclick={fitToViewport}>Fit</button>

      <span class="sep"></span>

      {#if language !== "svg"}
        <button
          type="button"
          class="btn"
          class:active={darkMode}
          title="Toggle Dark / Light diagram theme"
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

      <button type="button" class="btn" title="Re-render diagram" onclick={() => void renderNow(source, language, darkMode, workspaceRoot, filePath)}>
        ↻
      </button>
      <button type="button" class="btn" title="Copy SVG markup" disabled={!svgHtml} onclick={() => void copySvg()}>
        Copy SVG
      </button>
      {#if language === "plantuml"}
        <button type="button" class="btn" title="Save .svg next to file" onclick={() => void exportDiagram("svg")}>
          Save SVG
        </button>
        <button type="button" class="btn" title="Save .png next to file" onclick={() => void exportDiagram("png")}>
          Save PNG
        </button>
      {/if}
    </div>
  </div>

  {#if errorMsg}
    <div class="err-strip">
      <strong>Diagram syntax / render issue:</strong> {errorMsg}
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
    onwheel={handleWheel}
    onmousedown={handleMouseDown}
  >
    {#if svgHtml}
      <div
        class="stage"
        bind:this={stageEl}
        style:transform={`translate(${panX}px, ${panY}px) scale(${zoom})`}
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
    cursor: pointer;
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
    transition: transform 0.04s linear;
    padding: 16px;
  }

  .stage :global(svg) {
    display: block;
    max-width: none;
    height: auto;
    border-radius: 4px;
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.32);
  }

  .empty {
    color: var(--text-muted);
    font-size: 12.5px;
  }
</style>
