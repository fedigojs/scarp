<script lang="ts">
  import { marked } from "marked";
  import mermaid from "mermaid";
  import * as PreviewService from "../../../bindings/scarp/internal/preview/service";
  import { ide } from "../state/ide.svelte";
  import DiagramZoomOverlay from "./DiagramZoomOverlay.svelte";
  import {
    isExternalHttpUrl,
    sanitizeHtml,
    sanitizeMermaidSvg,
    sanitizeSvg,
  } from "../security/sanitize";

  interface Props {
    workspaceRoot: string;
    filePath: string;
    relPath: string;
    source: string;
  }

  let { workspaceRoot, filePath, relPath, source }: Props = $props();

  let containerEl: HTMLDivElement | undefined = $state();
  let renderedHtml = $state("");
  let renderSeq = 0;
  let zoomed = $state<{ svg: string; invert: boolean } | null>(null);

  const ZOOM_BUTTON =
    '<button type="button" class="md-diag-zoom" title="Open zoomable view (pinch, scroll to pan)">⤢ Zoom</button>';

  function resolveRelativePath(baseRel: string, href: string): string {
    const cleanHref = href.split("#")[0].split("?")[0];
    if (cleanHref.startsWith("/")) return cleanHref.slice(1);
    const dirParts = baseRel.split("/").slice(0, -1);
    for (const part of cleanHref.split("/")) {
      if (!part || part === ".") continue;
      if (part === "..") dirParts.pop();
      else dirParts.push(part);
    }
    return dirParts.join("/");
  }

  function buildMediaUrl(root: string, targetRel: string): string {
    return `/__scarp_media__?root=${encodeURIComponent(root)}&path=${encodeURIComponent(targetRel)}`;
  }

  function escapeHtml(s: string): string {
    return s
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  async function renderMarkdown(src: string, root: string, fp: string, rel: string) {
    const seq = ++renderSeq;
    const diagramJobs: Array<{ id: string; kind: "plantuml" | "mermaid"; code: string }> = [];
    let idx = 0;

    const renderer = new marked.Renderer();

    renderer.code = ({ text, lang }) => {
      const l = (lang || "").trim().toLowerCase();
      if (l === "puml" || l === "plantuml" || l === "mermaid") {
        const id = `md-diag-${seq}-${++idx}`;
        diagramJobs.push({
          id,
          kind: l === "mermaid" ? "mermaid" : "plantuml",
          code: text,
        });
        return `<div class="md-diagram" data-diag-id="${id}"><div class="md-diag-loading">Rendering ${l} diagram...</div></div>`;
      }
      const badge = l ? `<span class="md-code-lang">${escapeHtml(l)}</span>` : "";
      return `<div class="md-code-wrap">${badge}<pre><code>${escapeHtml(text)}</code></pre></div>`;
    };

    renderer.image = ({ href, title, text }) => {
      let resolvedHref = href || "";
      if (
        resolvedHref &&
        !/^(https?:|data:|blob:|\/__scarp_media__)/i.test(resolvedHref) &&
        root &&
        !root.startsWith("ssh://")
      ) {
        const targetRel = resolveRelativePath(rel, resolvedHref);
        resolvedHref = buildMediaUrl(root, targetRel);
      }
      const titleAttr = title ? ` title="${escapeHtml(title)}"` : "";
      return `<img src="${escapeHtml(resolvedHref)}" alt="${escapeHtml(text || "")}"${titleAttr} loading="lazy" />`;
    };

    const html = await marked.parse(src || "", {
      gfm: true,
      breaks: false,
      renderer,
    });
    if (seq !== renderSeq) return;
    renderedHtml = sanitizeHtml(html);

    if (diagramJobs.length === 0) return;

    // Wait a tick for DOM to mount placeholders, then hydrate embedded PlantUML & Mermaid blocks
    await new Promise((r) => requestAnimationFrame(r));
    if (seq !== renderSeq || !containerEl) return;

    for (const job of diagramJobs) {
      if (seq !== renderSeq || !containerEl) return;
      const slot = containerEl.querySelector(`[data-diag-id="${job.id}"]`);
      if (!slot) continue;
      try {
        if (job.kind === "mermaid") {
          mermaid.initialize({
            startOnLoad: false,
            theme: "dark",
            securityLevel: "strict",
          });
          const { svg } = await mermaid.render(`mmd-inline-${job.id}`, job.code);
          if (seq !== renderSeq) return;
          slot.innerHTML = sanitizeMermaidSvg(svg) + ZOOM_BUTTON;
        } else {
          const res = await PreviewService.RenderPlantUML(root, fp, job.code, false);
          if (seq !== renderSeq) return;
          if (res?.svg) {
            slot.classList.add("puml-dark");
            slot.innerHTML = sanitizeSvg(res.svg) + ZOOM_BUTTON;
          } else {
            slot.innerHTML = `<div class="md-diag-err">${escapeHtml(res?.error || "PlantUML render failed")}</div>`;
          }
        }
      } catch (err) {
        slot.innerHTML = `<div class="md-diag-err">${escapeHtml(err instanceof Error ? err.message : String(err))}</div>`;
      }
    }
  }

  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    const src = source;
    const root = workspaceRoot;
    const fp = filePath;
    const rel = relPath;

    if (debounceTimer) clearTimeout(debounceTimer);
    debounceTimer = setTimeout(() => {
      void renderMarkdown(src, root, fp, rel);
    }, 120);

    return () => {
      if (debounceTimer) clearTimeout(debounceTimer);
    };
  });

  function handleClick(e: MouseEvent) {
    const zoomBtn = (e.target as HTMLElement)?.closest(".md-diag-zoom");
    if (zoomBtn) {
      const slot = zoomBtn.closest(".md-diagram");
      const svg = slot?.querySelector("svg");
      if (slot && svg) {
        zoomed = { svg: svg.outerHTML, invert: slot.classList.contains("puml-dark") };
      }
      return;
    }
    const target = (e.target as HTMLElement)?.closest("a");
    if (!target) return;
    const href = target.getAttribute("href");
    if (!href) return;
    e.preventDefault();

    if (href.startsWith("#")) {
      const id = href.slice(1).toLowerCase();
      const heading = containerEl?.querySelector(`[id="${CSS.escape(id)}"]`);
      heading?.scrollIntoView({ behavior: "smooth" });
      return;
    }
    if (/^https?:\/\//i.test(href)) {
      if (isExternalHttpUrl(href)) void ide.openExternalURL(href);
      return;
    }
    // Any other scheme (javascript:, file:, vscode:, ...) is never followed from a preview.
    if (/^[a-z][a-z0-9+.-]*:/i.test(href)) return;
    // Open relative workspace file directly in Scarp!
    const targetRel = resolveRelativePath(relPath, href);
    if (targetRel && workspaceRoot) {
      const fullPath = `${workspaceRoot.replace(/\/$/, "")}/${targetRel}`;
      void ide.openFile(fullPath);
    }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="md-scroll" bind:this={containerEl} onclick={handleClick}>
  <article class="md-body">
    {@html renderedHtml}
  </article>
</div>

{#if zoomed}
  <DiagramZoomOverlay svg={zoomed.svg} invert={zoomed.invert} onclose={() => (zoomed = null)} />
{/if}

<style>
  .md-scroll {
    height: 100%;
    overflow-y: auto;
    padding: 20px 28px 48px;
    background: var(--bg-editor);
    color: var(--text-primary);
    user-select: text;
    -webkit-user-select: text;
  }

  .md-body {
    max-width: 860px;
    margin: 0 auto;
    font-family: var(--font-ui);
    font-size: 13.5px;
    line-height: 1.65;
    word-wrap: break-word;
  }

  .md-body :global(h1),
  .md-body :global(h2),
  .md-body :global(h3),
  .md-body :global(h4) {
    color: var(--text-bright, var(--text-primary));
    font-weight: 600;
    line-height: 1.3;
    margin: 1.4em 0 0.6em;
  }

  .md-body :global(h1) {
    font-size: 1.85em;
    padding-bottom: 0.3em;
    border-bottom: 1px solid var(--border-subtle);
    margin-top: 0.2em;
  }

  .md-body :global(h2) {
    font-size: 1.4em;
    padding-bottom: 0.25em;
    border-bottom: 1px solid var(--border-subtle);
  }

  .md-body :global(h3) {
    font-size: 1.15em;
  }

  .md-body :global(p) {
    margin: 0.7em 0;
  }

  .md-body :global(a) {
    color: var(--accent-text);
    text-decoration: none;
  }

  .md-body :global(a:hover) {
    text-decoration: underline;
  }

  .md-body :global(ul),
  .md-body :global(ol) {
    padding-left: 1.6em;
    margin: 0.6em 0;
  }

  .md-body :global(li) {
    margin: 0.25em 0;
  }

  .md-body :global(code) {
    font-family: var(--font-mono);
    font-size: 0.88em;
    padding: 0.14em 0.4em;
    border-radius: 3px;
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .md-body :global(.md-code-wrap) {
    position: relative;
    margin: 0.9em 0;
    border-radius: 5px;
    background: #14161b;
    border: 1px solid var(--border-subtle);
    overflow: hidden;
  }

  .md-body :global(.md-code-lang) {
    position: absolute;
    top: 5px;
    right: 8px;
    font-family: var(--font-mono);
    font-size: 9.5px;
    text-transform: uppercase;
    color: var(--text-muted);
    pointer-events: none;
  }

  .md-body :global(pre) {
    margin: 0;
    padding: 12px 14px;
    overflow-x: auto;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.5;
  }

  .md-body :global(pre code) {
    padding: 0;
    background: transparent;
    font-size: inherit;
  }

  .md-body :global(blockquote) {
    margin: 0.8em 0;
    padding: 6px 14px;
    border-left: 3px solid var(--accent);
    background: color-mix(in srgb, var(--accent) 6%, transparent);
    color: var(--text-secondary);
    border-radius: 0 4px 4px 0;
  }

  .md-body :global(table) {
    width: 100%;
    border-collapse: collapse;
    margin: 1em 0;
    font-size: 12.5px;
  }

  .md-body :global(th),
  .md-body :global(td) {
    border: 1px solid var(--border-strong);
    padding: 6px 10px;
    text-align: left;
  }

  .md-body :global(th) {
    background: var(--bg-elevated);
    font-weight: 600;
  }

  .md-body :global(tr:nth-child(even) td) {
    background: rgba(255, 255, 255, 0.015);
  }

  .md-body :global(hr) {
    border: none;
    border-top: 1px solid var(--border-subtle);
    margin: 1.5em 0;
  }

  .md-body :global(img) {
    max-width: 100%;
    height: auto;
    border-radius: 4px;
    margin: 8px 0;
  }

  .md-body :global(.md-diagram) {
    margin: 12px 0;
    padding: 12px;
    border-radius: 6px;
    background: #181a1f;
    border: 1px solid var(--border-subtle);
    overflow-x: auto;
    display: flex;
    justify-content: center;
  }

  .md-body :global(.md-diagram) {
    position: relative;
  }

  .md-body :global(.md-diag-zoom) {
    position: absolute;
    top: 6px;
    right: 6px;
    height: 21px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    opacity: 0;
    transition: opacity 0.12s;
  }

  .md-body :global(.md-diagram:hover .md-diag-zoom),
  .md-body :global(.md-diag-zoom:focus-visible) {
    opacity: 1;
  }

  .md-body :global(.md-diagram svg) {
    max-width: 100%;
    height: auto;
  }

  .md-body :global(.md-diagram.puml-dark svg) {
    filter: invert(0.91) hue-rotate(180deg) contrast(1.06);
    border-radius: 4px;
  }

  .md-body :global(.md-diag-loading) {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
    padding: 14px;
  }

  .md-body :global(.md-diag-err) {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--red);
    white-space: pre-wrap;
  }
</style>
