<script lang="ts">
  import Self from "./TerminalSplitNode.svelte";

  export type SplitDir = "horizontal" | "vertical";

  export interface TermPaneSpec {
    id: number;
    title: string;
    cwd: string;
    program?: "ssh" | "docker";
    args?: string[];
    run?: { command: string; env: Record<string, string> };
    /** A running (or ended) session to show instead of starting a new one. */
    attach?: string;
  }

  export type TermSplitNode =
    | { kind: "pane"; pane: TermPaneSpec }
    | {
        kind: "split";
        id: number;
        dir: SplitDir;
        ratio: number;
        first: TermSplitNode;
        second: TermSplitNode;
      };

  interface Props {
    node: TermSplitNode;
    tabActive: boolean;
    isSplit: boolean;
    focusedPaneId: number;
    onFocusPane: (paneId: number) => void;
    onSplitPane: (paneId: number, dir: SplitDir) => void;
    onClosePane: (paneId: number) => void;
    /**
     * Reports the element a pane's terminal should live in. The terminals themselves are
     * rendered flat by TerminalPanel and moved into these slots, so reshaping the tree
     * (split, close) never re-creates a terminal or its shell session.
     */
    onRegisterSlot: (paneId: number, el: HTMLElement | undefined) => void;
    onResizeSplit: (splitId: number, nextRatio: number) => void;
  }

  let {
    node,
    tabActive,
    isSplit,
    focusedPaneId,
    onFocusPane,
    onSplitPane,
    onClosePane,
    onRegisterSlot,
    onResizeSplit,
  }: Props = $props();

  let splitContainerEl: HTMLDivElement | undefined = $state();
  let slotEl: HTMLDivElement | undefined = $state();

  $effect(() => {
    if (node.kind === "pane" && slotEl) {
      const id = node.pane.id;
      const el = slotEl;
      onRegisterSlot(id, el);
      return () => onRegisterSlot(id, undefined);
    }
  });

  function startDrag(e: MouseEvent, splitId: number, dir: SplitDir) {
    e.preventDefault();
    const el = splitContainerEl;
    if (!el) return;
    const rect = el.getBoundingClientRect();

    const onMove = (ev: MouseEvent) => {
      const raw =
        dir === "horizontal"
          ? (ev.clientX - rect.left) / Math.max(1, rect.width)
          : (ev.clientY - rect.top) / Math.max(1, rect.height);
      const clamped = Math.min(0.85, Math.max(0.15, raw));
      onResizeSplit(splitId, clamped);
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }
</script>

{#if node.kind === "pane"}
  {@const p = node.pane}
  {@const isFocused = tabActive && focusedPaneId === p.id}
  <div class="pane-box" class:focused={isSplit && isFocused}>
    {#if isSplit}
      <div class="pane-hdr" role="presentation" onmousedown={() => onFocusPane(p.id)}>
        <span class="pane-title" title={p.cwd}>{p.title}</span>
        <div class="pane-acts">
          <button
            type="button"
            class="pbtn"
            title="Split Right"
            onclick={(e) => {
              e.stopPropagation();
              onSplitPane(p.id, "horizontal");
            }}
          >
            <svg
              viewBox="0 0 14 14"
              width="11"
              height="11"
              fill="none"
              stroke="currentColor"
              stroke-width="1.3"
            >
              <rect x="1.5" y="2" width="11" height="10" rx="1.2" />
              <path d="M7 2v10" />
            </svg>
          </button>
          <button
            type="button"
            class="pbtn"
            title="Split Down"
            onclick={(e) => {
              e.stopPropagation();
              onSplitPane(p.id, "vertical");
            }}
          >
            <svg
              viewBox="0 0 14 14"
              width="11"
              height="11"
              fill="none"
              stroke="currentColor"
              stroke-width="1.3"
            >
              <rect x="1.5" y="2" width="11" height="10" rx="1.2" />
              <path d="M1.5 7h11" />
            </svg>
          </button>
          <button
            type="button"
            class="pbtn close"
            title="Close Terminal Pane"
            onclick={(e) => {
              e.stopPropagation();
              onClosePane(p.id);
            }}
          >
            ×
          </button>
        </div>
      </div>
    {/if}
    <div class="pane-body" bind:this={slotEl}></div>
  </div>
{:else}
  {@const splitNode = node}
  <div
    class="split-wrap"
    class:vertical={splitNode.dir === "vertical"}
    bind:this={splitContainerEl}
  >
    <div class="split-slot" style:flex={`${splitNode.ratio} 1 0%`}>
      <Self
        node={splitNode.first}
        {tabActive}
        isSplit={true}
        {focusedPaneId}
        {onFocusPane}
        {onSplitPane}
        {onClosePane}
        {onRegisterSlot}
        {onResizeSplit}
      />
    </div>
    <button
      type="button"
      class="split-divider"
      class:vertical={splitNode.dir === "vertical"}
      aria-label="Resize split terminal"
      onmousedown={(e) => startDrag(e, splitNode.id, splitNode.dir)}
    ></button>
    <div class="split-slot" style:flex={`${1 - splitNode.ratio} 1 0%`}>
      <Self
        node={splitNode.second}
        {tabActive}
        isSplit={true}
        {focusedPaneId}
        {onFocusPane}
        {onSplitPane}
        {onClosePane}
        {onRegisterSlot}
        {onResizeSplit}
      />
    </div>
  </div>
{/if}

<style>
  .split-wrap {
    flex: 1;
    min-width: 0;
    min-height: 0;
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: row;
    overflow: hidden;
  }

  .split-wrap.vertical {
    flex-direction: column;
  }

  .split-slot {
    min-width: 0;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }

  .split-divider {
    flex: 0 0 3px;
    background: var(--border-subtle);
    cursor: col-resize;
    transition: background 0.12s;
  }

  .split-divider.vertical {
    cursor: row-resize;
  }

  .split-divider:hover {
    background: var(--accent-fill);
  }

  .pane-box {
    flex: 1;
    min-width: 0;
    min-height: 0;
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    border-top: 1px solid transparent;
  }

  .pane-box.focused {
    border-top-color: var(--accent);
  }

  .pane-hdr {
    height: 20px;
    padding: 0 6px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .pane-title {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pane-box.focused .pane-title {
    color: var(--text-primary);
  }

  .pane-acts {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
  }

  .pbtn {
    width: 17px;
    height: 16px;
    border-radius: 2px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 12px;
  }

  .pbtn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .pbtn.close:hover {
    background: color-mix(in srgb, var(--red) 20%, transparent);
    color: var(--red);
  }

  .pane-body {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }
</style>
