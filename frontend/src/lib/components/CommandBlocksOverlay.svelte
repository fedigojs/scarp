<script lang="ts">
  import { untrack } from "svelte";
  import type { Terminal } from "@xterm/xterm";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import type { CommandBlock, CommandBlocks } from "../terminal/commandBlocks";

  // Draws command blocks over a terminal: a stripe left of each command (red when it failed),
  // a Copy toolbar on the block under the mouse, and a context menu with the same actions.

  interface Props {
    term: Terminal;
    blocks: CommandBlocks;
    /** Element that holds the terminal and this overlay (mouse events are read on it). */
    wrap: HTMLElement;
    /** Changes whenever the terminal redrew, scrolled or the blocks changed. */
    tick: number;
    selectedId: number | null;
    onSelect: (block: CommandBlock) => void;
    onCopy: (text: string) => void;
    onSave: (block: CommandBlock) => void;
  }

  let { term, blocks, wrap, tick, selectedId, onSelect, onCopy, onSave }: Props = $props();

  interface Row {
    block: CommandBlock;
    top: number;
    height: number;
    /** The block's exit code and whether it ended, when the row was made: they change later. */
    exit: number | null;
    ended: boolean;
  }

  let rows = $state.raw<Row[]>([]);
  let hoverLine = $state<number | null>(null);
  let menu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  let copied = $state<string | null>(null);
  let copiedTimer: ReturnType<typeof setTimeout> | undefined;

  function geometry() {
    const screen = wrap.querySelector<HTMLElement>(".xterm-screen");
    if (!screen || term.rows === 0) return null;
    const s = screen.getBoundingClientRect();
    const w = wrap.getBoundingClientRect();
    return { top: s.top - w.top, cell: s.height / term.rows, screenTop: s.top };
  }

  // Where the stripes go is measured once and again only when the terminal's size changes:
  // measuring on every frame the terminal draws (a dev server printing) forced a layout of the
  // whole window each frame.
  let placed: { top: number; cell: number; rows: number } | null = null;
  let layoutGen = $state(0);

  function placement() {
    if (!placed || placed.rows !== term.rows) {
      const g = geometry();
      placed = g ? { top: g.top, cell: g.cell, rows: term.rows } : null;
    }
    return placed;
  }

  $effect(() => {
    const ro = new ResizeObserver(() => {
      placed = null;
      layoutGen++;
    });
    ro.observe(wrap);
    const screen = wrap.querySelector<HTMLElement>(".xterm-screen");
    if (screen) {
      ro.observe(screen);
      if (screen.parentElement) ro.observe(screen.parentElement);
    }
    return () => ro.disconnect();
  });

  function sameRows(a: Row[], b: Row[]): boolean {
    if (a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) {
      const x = a[i];
      const y = b[i];
      if (
        x.block !== y.block ||
        x.top !== y.top ||
        x.height !== y.height ||
        x.exit !== y.exit ||
        x.ended !== y.ended
      ) {
        return false;
      }
    }
    return true;
  }

  $effect(() => {
    void tick;
    void layoutGen;
    const g = placement();
    const buf = term.buffer.active;
    if (!g || buf.type !== "normal") {
      if (untrack(() => rows.length)) rows = [];
      return;
    }
    const first = buf.viewportY;
    const last = first + term.rows - 1;
    const out: Row[] = [];
    const list = blocks.blocks;
    for (let i = list.length - 1; i >= 0; i--) {
      const b = list[i];
      const end = blocks.lastLine(b);
      if (end < first) break;
      if (!b.output || b.prompt.line > last) continue;
      const from = Math.max(b.prompt.line, first);
      const to = Math.min(end, last);
      if (to < from) continue;
      out.push({
        block: b,
        top: g.top + (from - first) * g.cell,
        height: (to - from + 1) * g.cell,
        exit: b.exitCode,
        ended: !!b.end,
      });
    }
    if (
      !sameRows(
        untrack(() => rows),
        out,
      )
    )
      rows = out;
  });

  const hovered = $derived.by(() => {
    if (hoverLine === null) return null;
    return (
      rows.find(
        (r) => r.block.prompt.line <= hoverLine! && hoverLine! <= blocks.lastLine(r.block),
      ) ?? null
    );
  });

  function lineAt(clientY: number): number | null {
    const g = geometry();
    if (!g) return null;
    const row = Math.floor((clientY - g.screenTop) / g.cell);
    if (row < 0 || row >= term.rows) return null;
    return term.buffer.active.viewportY + row;
  }

  $effect(() => {
    const onMove = (e: MouseEvent) => {
      if ((e.target as HTMLElement | null)?.closest?.(".blk-tools")) return;
      hoverLine = lineAt(e.clientY);
    };
    const onLeave = () => (hoverLine = null);
    const onMenu = (e: MouseEvent) => {
      const line = lineAt(e.clientY);
      const block = line === null ? undefined : blocks.blockAt(line);
      if (!block?.output) return;
      e.preventDefault();
      const items: ContextMenuItem[] = [];
      if (term.hasSelection()) {
        const sel = term.getSelection();
        items.push({ label: "Copy", shortcut: "⌘C", action: () => onCopy(sel) }, { divider: true });
      }
      items.push(...blockItems(block));
      // Keys (Esc) must reach the menu, not the shell.
      term.blur();
      menu = { x: e.clientX, y: e.clientY, items };
    };
    wrap.addEventListener("mousemove", onMove);
    wrap.addEventListener("mouseleave", onLeave);
    wrap.addEventListener("contextmenu", onMenu);
    return () => {
      wrap.removeEventListener("mousemove", onMove);
      wrap.removeEventListener("mouseleave", onLeave);
      wrap.removeEventListener("contextmenu", onMenu);
    };
  });

  function closeMenu() {
    menu = null;
    term.focus();
  }

  function blockItems(block: CommandBlock): ContextMenuItem[] {
    return [
      { label: "Copy Output", action: () => copy(block, "output") },
      { label: "Copy Command", action: () => copy(block, "command") },
      { label: "Copy Command and Output", action: () => copy(block, "all") },
      { divider: true },
      { label: "Select Output Block", action: () => onSelect(block) },
      { label: "Save Output…", action: () => onSave(block) },
    ];
  }

  function copy(block: CommandBlock, what: "output" | "command" | "all") {
    const text =
      what === "output"
        ? blocks.outputText(block)
        : what === "command"
          ? blocks.commandText(block)
          : blocks.allText(block);
    onCopy(text);
    copied = what;
    clearTimeout(copiedTimer);
    copiedTimer = setTimeout(() => (copied = null), 1200);
  }

  function status(b: CommandBlock): string {
    const cmd = blocks.commandText(b);
    const state =
      b.exitCode === null
        ? b.end
          ? ""
          : "Running"
        : b.exitCode === 0
          ? "Succeeded"
          : `Exit code ${b.exitCode}`;
    return (
      [cmd, state].filter(Boolean).join(" · ") + "\nClick to select the command and its output"
    );
  }
</script>

{#each rows as r (r.block.id)}
  <button
    type="button"
    class="blk-stripe"
    class:fail={r.block.exitCode !== null && r.block.exitCode !== 0}
    class:running={!r.block.end}
    class:sel={r.block.id === selectedId}
    class:hover={hovered?.block.id === r.block.id}
    style:top={`${r.top}px`}
    style:height={`${r.height}px`}
    title={status(r.block)}
    aria-label="Select command output"
    onclick={() => onSelect(r.block)}
  ></button>
{/each}

{#if hovered && !menu}
  {@const b = hovered.block}
  <div class="blk-tools" style:top={`${Math.max(hovered.top, 0) + 2}px`}>
    {#if b.exitCode !== null && b.exitCode !== 0}
      <span class="blk-code" title="Exit code">✗ {b.exitCode}</span>
    {/if}
    <button type="button" class="blk-btn" onclick={() => copy(b, "output")}>
      {copied === "output" ? "Copied" : "Copy Output"}
    </button>
    <button type="button" class="blk-btn" onclick={() => copy(b, "command")}>
      {copied === "command" ? "Copied" : "Copy Command"}
    </button>
    <button type="button" class="blk-btn" title="Command and output" onclick={() => copy(b, "all")}>
      {copied === "all" ? "Copied" : "Copy All"}
    </button>
    <button type="button" class="blk-btn" title="Save output to a file" onclick={() => onSave(b)}>
      Save…
    </button>
  </div>
{/if}

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={closeMenu} />
{/if}

<style>
  .blk-stripe {
    position: absolute;
    left: 2px;
    width: 5px;
    padding: 0;
    border: 0;
    border-radius: 2px;
    background: transparent;
    cursor: var(--cursor-action);
    z-index: 3;
  }

  .blk-stripe::before {
    content: "";
    position: absolute;
    top: 1px;
    bottom: 1px;
    left: 1px;
    width: 2px;
    border-radius: 1px;
    background: color-mix(in srgb, var(--text-muted) 45%, transparent);
  }

  .blk-stripe.running::before {
    background: var(--accent);
  }

  .blk-stripe.fail::before {
    background: var(--red);
  }

  .blk-stripe.hover::before,
  .blk-stripe:hover::before {
    width: 3px;
    background: var(--text-muted);
  }

  .blk-stripe.fail.hover::before,
  .blk-stripe.fail:hover::before {
    background: var(--red);
  }

  .blk-stripe.sel::before {
    width: 3px;
    background: var(--accent);
  }

  .blk-tools {
    position: absolute;
    right: 16px;
    z-index: 4;
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 2px;
    border-radius: 5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.3);
    font-size: 11px;
  }

  .blk-btn {
    height: 20px;
    padding: 0 7px;
    border: 0;
    border-radius: 3px;
    background: transparent;
    color: var(--text-muted);
    font: inherit;
    cursor: var(--cursor-action);
    white-space: nowrap;
  }

  .blk-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .blk-code {
    padding: 0 6px;
    color: var(--red);
    font-variant-numeric: tabular-nums;
  }
</style>
