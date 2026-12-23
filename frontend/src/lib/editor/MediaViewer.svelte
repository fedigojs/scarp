<script lang="ts">
  import { keys } from "../ui/keys";
  import * as PreviewService from "../../../bindings/scarp/internal/preview/service";
  import { ide } from "../state/ide.svelte";
  import { zoomPan } from "../actions/zoomPan";
  import SheetView from "./SheetView.svelte";
  import { isWorkbook } from "./tableData";
  import { stepZoom, type ZoomView } from "../ui/zoomPan";

  const ZOOM_LIMITS = { min: 0.05, max: 12 };

  interface Props {
    workspaceRoot: string;
    filePath: string;
    relPath: string;
    size: number;
    version: number;
  }

  let { workspaceRoot, filePath, relPath, size, version }: Props = $props();

  let isRemote = $derived(workspaceRoot.startsWith("ssh://"));
  let ext = $derived(relPath.split(".").pop()?.toLowerCase() ?? "");
  let isImage = $derived(
    ["png", "jpg", "jpeg", "gif", "webp", "ico", "bmp", "avif", "tif", "tiff"].includes(ext),
  );
  let isPdf = $derived(ext === "pdf");
  let isVideo = $derived(["mp4", "mov", "webm", "m4v", "ogv"].includes(ext));
  let isAudio = $derived(["mp3", "wav", "ogg", "m4a", "flac"].includes(ext));

  let isSheet = $derived(ide.settings.tableView && isWorkbook(relPath));

  let mediaUrl = $derived(
    `/__scarp_media__?root=${encodeURIComponent(workspaceRoot)}&path=${encodeURIComponent(filePath)}&v=${version}`,
  );

  let naturalW = $state(0);
  let naturalH = $state(0);
  let zoom = $state(1);
  let panX = $state(0);
  let panY = $state(0);
  let bgMode = $state<"checker" | "dark" | "light">("checker");
  let fullscreen = $state(false);
  let dragging = $state(false);
  let dragStartX = 0;
  let dragStartY = 0;
  let dragOriginX = 0;
  let dragOriginY = 0;
  let imgWrapEl: HTMLDivElement | undefined = $state();
  let lastKey = "";

  $effect(() => {
    const key = `${filePath}:${version}`;
    if (key !== lastKey) {
      lastKey = key;
      naturalW = 0;
      naturalH = 0;
      zoom = 1;
      panX = 0;
      panY = 0;
    }
  });

  function formatSize(bytes: number): string {
    if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
    if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${bytes} B`;
  }

  function fitImage() {
    if (!imgWrapEl || !naturalW || !naturalH) return;
    const vw = imgWrapEl.clientWidth - 48;
    const vh = imgWrapEl.clientHeight - 48;
    if (vw <= 0 || vh <= 0) return;
    zoom = Math.max(0.1, Math.min(1, Number(Math.min(vw / naturalW, vh / naturalH).toFixed(2))));
    panX = 0;
    panY = 0;
  }

  function handleImgLoad(e: Event) {
    const img = e.currentTarget as HTMLImageElement;
    naturalW = img.naturalWidth;
    naturalH = img.naturalHeight;
    fitImage();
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
    panX = dragOriginX + (e.clientX - dragStartX);
    panY = dragOriginY + (e.clientY - dragStartY);
  }

  function handleMouseUp() {
    dragging = false;
  }

  function toggleFullscreen() {
    fullscreen = !fullscreen;
    if (isImage) {
      requestAnimationFrame(() => requestAnimationFrame(() => fitImage()));
    }
  }

  function handleWindowKeyDown(e: KeyboardEvent) {
    if (e.key === "Escape" && fullscreen) {
      e.preventDefault();
      fullscreen = false;
      if (isImage) requestAnimationFrame(() => fitImage());
    }
  }

  async function openExternal() {
    try {
      await PreviewService.OpenExternally(workspaceRoot, filePath);
    } catch (err) {
      ide.notify(`Failed to open externally: ${err instanceof Error ? err.message : String(err)}`);
    }
  }
</script>

<svelte:window
  onmousemove={handleMouseMove}
  onmouseup={handleMouseUp}
  onkeydown={handleWindowKeyDown}
/>

<div class="mv-shell" class:fullscreen>
  <div class="mv-bar">
    <div class="grp">
      <span class="ext-pill">{ext.toUpperCase()}</span>
      <span class="fname" title={relPath}>{relPath}</span>
      {#if isImage && naturalW > 0}
        <span class="meta">{naturalW} × {naturalH}</span>
      {/if}
      <span class="meta">{formatSize(size)}</span>
    </div>

    <div class="grp">
      {#if isRemote}
        <div class="bin-fallback">
          <h3>Remote media file</h3>
          <p><code>{relPath}</code> ({formatSize(size)}) is on a remote SSH host.</p>
        </div>
      {:else if isImage}
        <button
          type="button"
          class="btn"
          title={keys("Zoom Out (⌘−, pinch)")}
          onclick={() => zoomStep(-1)}
        >
          −
        </button>
        <button
          type="button"
          class="btn pct"
          onclick={() => {
            zoom = 1;
            panX = 0;
            panY = 0;
          }}
        >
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
        <button type="button" class="btn" title={keys("Fit to window (⌘0)")} onclick={fitImage}>
          Fit
        </button>
        <button
          type="button"
          class="btn"
          onclick={() =>
            (bgMode = bgMode === "checker" ? "dark" : bgMode === "dark" ? "light" : "checker")}
        >
          BG: {bgMode}
        </button>
      {/if}
      <button type="button" class="btn" onclick={() => void openExternal()}>
        Open Externally ↗
      </button>
      {#if !isRemote}
        <button type="button" class="btn" class:active={fullscreen} onclick={toggleFullscreen}>
          {fullscreen ? "✕ Exit" : "⤢ Fullscreen"}
        </button>
      {/if}
    </div>
  </div>

  {#if isRemote}
    <div class="bin-fallback">
      <h3>Remote media file</h3>
      <p><code>{relPath}</code> ({formatSize(size)}) is on a remote SSH host.</p>
    </div>
  {:else if isImage}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="img-stage"
      class:checker={bgMode === "checker"}
      class:dark={bgMode === "dark"}
      class:light={bgMode === "light"}
      class:dragging
      bind:this={imgWrapEl}
      use:zoomPan={{ getView, setView, limits: ZOOM_LIMITS, fit: fitImage }}
      onmousedown={handleMouseDown}
    >
      <img
        src={mediaUrl}
        alt={relPath}
        draggable="false"
        onload={handleImgLoad}
        style:transform={`translate3d(${panX}px, ${panY}px, 0) scale(${zoom})`}
      />
    </div>
  {:else if isPdf}
    <div class="pdf-stage">
      <iframe class="pdf-frame" src={mediaUrl} title={relPath}></iframe>
    </div>
  {:else if isVideo}
    <div class="av-stage">
      <!-- svelte-ignore a11y_media_has_caption -->
      <video class="video-el" src={mediaUrl} controls></video>
    </div>
  {:else if isAudio}
    <div class="av-stage">
      <div class="audio-card">
        <div class="audio-name">{relPath.split("/").pop()}</div>
        <audio src={mediaUrl} controls></audio>
      </div>
    </div>
  {:else if isSheet}
    {#key filePath}
      <SheetView {workspaceRoot} {filePath} {version} />
    {/key}
  {:else}
    <div class="bin-fallback">
      <h3>Binary file</h3>
      <p><code>{relPath}</code> ({formatSize(size)}) cannot be previewed directly.</p>
      <button type="button" class="btn" onclick={() => void openExternal()}>
        Open Externally ↗
      </button>
    </div>
  {/if}
</div>

<style>
  .mv-shell {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-editor);
  }

  .mv-shell.fullscreen {
    position: fixed;
    inset: 0;
    z-index: 250;
    height: 100vh;
    width: 100vw;
  }

  .mv-bar {
    height: 30px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .grp {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .ext-pill {
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 700;
    padding: 1px 6px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--accent) 20%, transparent);
    color: var(--accent-text);
  }

  .fname {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .meta {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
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

  .btn:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .btn.active {
    border-color: color-mix(in srgb, var(--accent) 55%, transparent);
    color: var(--accent-text);
  }

  .btn.pct {
    min-width: 44px;
    font-family: var(--font-mono);
    font-size: 10.5px;
  }

  .img-stage {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: grab;
    user-select: none;
  }

  .img-stage.dragging {
    cursor: grabbing;
  }

  .img-stage.checker {
    background-color: #1c1e24;
    background-image:
      linear-gradient(45deg, #262932 25%, transparent 25%),
      linear-gradient(-45deg, #262932 25%, transparent 25%),
      linear-gradient(45deg, transparent 75%, #262932 75%),
      linear-gradient(-45deg, transparent 75%, #262932 75%);
    background-size: 16px 16px;
    background-position:
      0 0,
      0 8px,
      8px -8px,
      -8px 0;
  }

  .img-stage.dark {
    background: #121418;
  }

  .img-stage.light {
    background: #eef1f5;
  }

  .img-stage img {
    max-width: none;
    max-height: none;
    transform-origin: center center;
    will-change: transform;
    backface-visibility: hidden;
    -webkit-backface-visibility: hidden;
    border: 1px solid rgba(128, 128, 128, 0.25);
    border-radius: 2px;
  }

  .pdf-stage {
    flex: 1;
    min-height: 0;
    background: #2b2e36;
  }

  .pdf-frame {
    width: 100%;
    height: 100%;
    border: none;
    display: block;
    background: #2b2e36;
  }

  .av-stage {
    flex: 1;
    min-height: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    background: #14161a;
  }

  .video-el {
    max-width: 100%;
    max-height: 100%;
    border-radius: 6px;
    box-shadow: 0 12px 36px rgba(0, 0, 0, 0.5);
  }

  .audio-card {
    padding: 20px 24px;
    border-radius: 8px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 12px;
  }

  .audio-name {
    font-family: var(--font-mono);
    font-size: 12.5px;
    color: var(--text-primary);
  }

  .bin-fallback {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    color: var(--text-muted);
  }

  .bin-fallback h3 {
    margin: 0;
    color: var(--text-primary);
    font-size: 14px;
  }

  .bin-fallback p {
    margin: 0 0 8px;
    font-size: 12px;
  }
</style>
