<script lang="ts">
  // Instant tooltips for every `title` in the app. WebKit shows a native title
  // only after a fixed delay of a second or more, which cannot be configured,
  // so the title is moved to data-scarp-tip on first hover (that suppresses
  // the native one) and drawn here after a short delay instead.
  import { onDestroy, onMount, tick } from "svelte";

  const SHOW_DELAY_MS = 80;
  const GAP = 6;

  let text = $state("");
  let visible = $state(false);
  let left = $state(0);
  let top = $state(0);
  let tipEl: HTMLDivElement | undefined = $state();

  let anchor: HTMLElement | null = null;
  let timer: ReturnType<typeof setTimeout> | null = null;

  /** Takes over the element's title; returns the tooltip text. */
  function adoptTitle(el: HTMLElement): string {
    const title = el.getAttribute("title");
    if (title !== null) {
      // Svelte writes `title` again when its value changes; the newest wins.
      el.setAttribute("data-scarp-tip", title);
      el.removeAttribute("title");
      if (!el.hasAttribute("aria-label") && !el.textContent?.trim()) {
        el.setAttribute("aria-label", title);
      }
    }
    return el.getAttribute("data-scarp-tip") ?? "";
  }

  function hide() {
    if (timer) clearTimeout(timer);
    timer = null;
    anchor = null;
    visible = false;
  }

  async function place() {
    if (!anchor || !tipEl) return;
    const r = anchor.getBoundingClientRect();
    const t = tipEl.getBoundingClientRect();
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    let y = r.bottom + GAP;
    if (y + t.height > vh - 4) y = r.top - GAP - t.height;
    let x = r.left + r.width / 2 - t.width / 2;
    x = Math.max(4, Math.min(x, vw - t.width - 4));
    left = x;
    top = Math.max(4, y);
  }

  function onOver(e: PointerEvent) {
    const target = (e.target as Element | null)?.closest<HTMLElement>("[title], [data-scarp-tip]");
    if (target === anchor) return;
    hide();
    if (!target) return;
    const tip = adoptTitle(target).trim();
    if (!tip) return;
    anchor = target;
    timer = setTimeout(async () => {
      if (anchor !== target || !target.isConnected) return;
      text = tip;
      visible = true;
      await tick();
      void place();
    }, SHOW_DELAY_MS);
  }

  function onOut(e: PointerEvent) {
    if (!anchor) return;
    const to = e.relatedTarget as Node | null;
    if (to && anchor.contains(to)) return;
    hide();
  }

  onMount(() => {
    document.addEventListener("pointerover", onOver, true);
    document.addEventListener("pointerout", onOut, true);
    document.addEventListener("pointerdown", hide, true);
    document.addEventListener("keydown", hide, true);
    document.addEventListener("scroll", hide, true);
    window.addEventListener("blur", hide);
  });

  onDestroy(() => {
    hide();
    document.removeEventListener("pointerover", onOver, true);
    document.removeEventListener("pointerout", onOut, true);
    document.removeEventListener("pointerdown", hide, true);
    document.removeEventListener("keydown", hide, true);
    document.removeEventListener("scroll", hide, true);
    window.removeEventListener("blur", hide);
  });
</script>

{#if visible}
  <div
    class="hover-tip"
    role="tooltip"
    bind:this={tipEl}
    style:left={`${left}px`}
    style:top={`${top}px`}
  >
    {text}
  </div>
{/if}

<style>
  .hover-tip {
    position: fixed;
    z-index: 2000;
    max-width: 360px;
    padding: 4px 8px;
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    box-shadow: 0 4px 14px var(--shadow-color);
    color: var(--text-primary);
    font-family: var(--font-ui);
    font-size: 11.5px;
    line-height: 1.4;
    white-space: pre-line;
    overflow-wrap: anywhere;
    pointer-events: none;
  }
</style>
