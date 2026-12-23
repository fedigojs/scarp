<script lang="ts">
  // Read-only grid for CSV text and workbook sheets. Only the cells on screen are in the DOM, so
  // files with hundreds of thousands of rows scroll smoothly.
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { keys } from "../ui/keys";
  import {
    MIN_COLUMN_WIDTH,
    columnCount,
    columnName,
    columnWidths,
    isNumeric,
    matchingRows,
    offsetIndex,
    toClipboardText,
  } from "./tableData";

  interface Props {
    rows: string[][];
    /** Whether the first row starts as the header. */
    headerRow: boolean;
    /** The file has more rows than these. */
    truncated?: boolean;
  }

  let { rows, headerRow, truncated = false }: Props = $props();

  const ROW_H = 23;
  const OVERSCAN = 8;

  let header = $state(untrack(() => headerRow));
  let filter = $state("");
  let rootEl: HTMLDivElement | undefined = $state();
  let filterEl: HTMLInputElement | undefined = $state();
  let scrollEl: HTMLDivElement | undefined = $state();
  let scrollTop = $state(0);
  let scrollLeft = $state(0);
  let viewW = $state(0);
  let viewH = $state(0);

  let firstRow = $derived(header ? 1 : 0);
  let columns = $derived(columnCount(rows));
  let matches = $derived(matchingRows(rows, filter, firstRow));
  let total = $derived(Math.max(0, rows.length - firstRow));
  let visibleCount = $derived(matches ? matches.length : total);

  /** Index in rows of the row at a position of the (filtered) grid. */
  function rowAt(pos: number): number {
    return matches ? matches[pos] : pos + firstRow;
  }

  // Widths the user dragged win over the automatic ones.
  let dragged = $state<Record<number, number>>({});
  let autoWidths = $derived(columnWidths(rows, columns));
  let widths = $derived(autoWidths.map((w, c) => dragged[c] ?? w));
  let offsets = $derived.by(() => {
    const out = [0];
    for (const w of widths) out.push(out[out.length - 1] + w);
    return out;
  });
  let numberW = $derived(String(rows.length).length * 7.3 + 18);

  let from = $derived(Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN));
  let to = $derived(Math.min(visibleCount, Math.ceil((scrollTop + viewH) / ROW_H) + OVERSCAN));
  let colFrom = $derived(Math.max(0, offsetIndex(offsets, scrollLeft) - 1));
  let colTo = $derived(Math.min(columns, offsetIndex(offsets, scrollLeft + viewW) + 2));
  let positions = $derived(Array.from({ length: Math.max(0, to - from) }, (_, i) => from + i));
  let cols = $derived(Array.from({ length: Math.max(0, colTo - colFrom) }, (_, i) => colFrom + i));

  // ---- Selection: a block of cells, in grid positions ----
  interface Pos {
    row: number;
    col: number;
  }
  let anchor = $state<Pos | null>(null);
  let focus = $state<Pos | null>(null);
  let selecting = false;

  let block = $derived(
    anchor && focus && focus.row < visibleCount && anchor.row < visibleCount
      ? {
          top: Math.min(anchor.row, focus.row),
          bottom: Math.max(anchor.row, focus.row),
          left: Math.min(anchor.col, focus.col),
          right: Math.max(anchor.col, focus.col),
        }
      : null,
  );
  let focusValue = $derived(block && focus ? (rows[rowAt(focus.row)]?.[focus.col] ?? "") : "");

  function clearSelection() {
    anchor = null;
    focus = null;
  }

  function cellUnder(e: MouseEvent): Pos | null {
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-cell]");
    if (!el) return null;
    const [row, col] = el.dataset.cell!.split(":").map(Number);
    return { row, col };
  }

  function onMouseDown(e: MouseEvent) {
    if (e.button !== 0) return;
    const at = cellUnder(e);
    if (!at) return;
    if (!e.shiftKey || !anchor) anchor = at;
    focus = at;
    selecting = true;
  }

  function onMouseMove(e: MouseEvent) {
    if (!selecting) return;
    if (!(e.buttons & 1)) {
      selecting = false;
      return;
    }
    const at = cellUnder(e);
    if (at) focus = at;
  }

  function show(at: Pos) {
    if (!scrollEl) return;
    const y = at.row * ROW_H;
    // The header row and the row numbers cover the edges of the scrolled area.
    const h = scrollEl.clientHeight - ROW_H;
    const w = scrollEl.clientWidth - numberW;
    if (y < scrollEl.scrollTop) scrollEl.scrollTop = y;
    else if (y + ROW_H > scrollEl.scrollTop + h) scrollEl.scrollTop = y + ROW_H - h;
    if (offsets[at.col] < scrollEl.scrollLeft) scrollEl.scrollLeft = offsets[at.col];
    else if (offsets[at.col + 1] > scrollEl.scrollLeft + w)
      scrollEl.scrollLeft = Math.min(offsets[at.col], offsets[at.col + 1] - w);
  }

  async function copy() {
    if (!block) return;
    const cells: string[][] = [];
    for (let r = block.top; r <= block.bottom; r++) {
      const row = rows[rowAt(r)];
      const line: string[] = [];
      for (let c = block.left; c <= block.right; c++) line.push(row[c] ?? "");
      cells.push(line);
    }
    try {
      await navigator.clipboard.writeText(toClipboardText(cells));
    } catch {
      ide.notify("Could not copy to the clipboard");
    }
  }

  const STEPS: Record<string, [number, number]> = {
    ArrowUp: [-1, 0],
    ArrowDown: [1, 0],
    ArrowLeft: [0, -1],
    ArrowRight: [0, 1],
  };

  function onGridKey(e: KeyboardEvent) {
    const mod = e.metaKey || e.ctrlKey;
    if (mod && e.code === "KeyC" && !e.shiftKey && !e.altKey) {
      if (!block) return;
      e.preventDefault();
      e.stopPropagation();
      void copy();
      return;
    }
    if (mod && e.code === "KeyA" && !e.shiftKey && !e.altKey) {
      e.preventDefault();
      e.stopPropagation();
      if (visibleCount && columns) {
        anchor = { row: 0, col: 0 };
        focus = { row: visibleCount - 1, col: columns - 1 };
      }
      return;
    }
    if (e.key === "Escape" && block) {
      e.preventDefault();
      e.stopPropagation();
      clearSelection();
      return;
    }
    if (e.altKey || !visibleCount || !columns) return;
    const page = Math.max(1, Math.floor(viewH / ROW_H) - 2);
    let step = STEPS[e.key];
    if (step && mod) step = [step[0] * visibleCount, step[1] * columns];
    if (e.key === "PageDown") step = [page, 0];
    if (e.key === "PageUp") step = [-page, 0];
    if (!step) return;
    e.preventDefault();
    e.stopPropagation();
    const at = focus && block ? focus : { row: 0, col: 0 };
    const next =
      focus && block
        ? {
            row: Math.max(0, Math.min(visibleCount - 1, at.row + step[0])),
            col: Math.max(0, Math.min(columns - 1, at.col + step[1])),
          }
        : at;
    focus = next;
    if (!e.shiftKey || !anchor) anchor = next;
    show(next);
  }

  // Also works right after the file opens, when nothing has the focus yet.
  function onWindowKey(e: KeyboardEvent) {
    if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey || e.code !== "KeyF") return;
    const at = document.activeElement;
    if (at && at !== document.body && !rootEl?.contains(at)) return;
    e.preventDefault();
    filterEl?.focus();
    filterEl?.select();
  }

  function onFilterKey(e: KeyboardEvent) {
    if (e.key !== "Escape") return;
    e.preventDefault();
    e.stopPropagation();
    filter = "";
    scrollEl?.focus();
  }

  // Positions mean other rows after a filter or header change.
  function rowsMoved() {
    clearSelection();
    if (scrollEl) scrollEl.scrollTop = 0;
  }

  function startResize(e: MouseEvent, col: number) {
    e.preventDefault();
    e.stopPropagation();
    const startX = e.clientX;
    const startW = widths[col];
    const onMove = (ev: MouseEvent) => {
      dragged = { ...dragged, [col]: Math.max(MIN_COLUMN_WIDTH, startW + ev.clientX - startX) };
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  function inBlock(row: number, col: number): boolean {
    return (
      !!block && row >= block.top && row <= block.bottom && col >= block.left && col <= block.right
    );
  }

  const count = (n: number, one: string) =>
    `${n.toLocaleString("en-US")} ${one}${n === 1 ? "" : "s"}`;
  let countText = $derived(
    (matches ? `${matches.length.toLocaleString("en-US")} of ` : "") +
      `${count(total, "row")}, ${count(columns, "column")}`,
  );
</script>

<svelte:window onkeydown={onWindowKey} />

<div class="table-view" bind:this={rootEl}>
  <div class="bar">
    <input
      bind:this={filterEl}
      bind:value={filter}
      class="filter"
      type="text"
      placeholder={keys("Filter rows (⌘F)")}
      aria-label="Filter rows"
      oninput={rowsMoved}
      onkeydown={onFilterKey}
    />
    <label class="opt">
      <input type="checkbox" bind:checked={header} onchange={rowsMoved} />
      First row is the header
    </label>
    <span class="count">{countText}</span>
    {#if truncated}
      <span class="warn">The sheet is too big: only its first rows are shown</span>
    {/if}
  </div>

  <div
    class="scroll"
    role="grid"
    aria-label="Table"
    aria-rowcount={visibleCount}
    aria-colcount={columns}
    tabindex="0"
    bind:this={scrollEl}
    bind:clientWidth={viewW}
    bind:clientHeight={viewH}
    onscroll={() => {
      scrollTop = scrollEl!.scrollTop;
      scrollLeft = scrollEl!.scrollLeft;
    }}
    onmousedown={onMouseDown}
    onmousemove={onMouseMove}
    onmouseup={() => (selecting = false)}
    onkeydown={onGridKey}
  >
    <div
      class="canvas"
      style:width={`${numberW + offsets[columns]}px`}
      style:height={`${(visibleCount + 1) * ROW_H}px`}
    >
      <div class="line head" role="row">
        <div class="num" style:width={`${numberW}px`}>{header && rows.length ? 1 : ""}</div>
        <div class="gap" style:width={`${offsets[colFrom]}px`}></div>
        {#each cols as c (c)}
          {@const title = header ? (rows[0]?.[c] ?? "") : columnName(c)}
          <div
            class="cell"
            class:letter={!header}
            role="columnheader"
            title={header ? `${columnName(c)}: ${title}` : undefined}
            style:width={`${widths[c]}px`}
          >
            {title}
            <span class="grip" role="presentation" onmousedown={(e) => startResize(e, c)}></span>
          </div>
        {/each}
      </div>

      {#each positions as pos (pos)}
        {@const index = rowAt(pos)}
        {@const row = rows[index] ?? []}
        <div class="line body" role="row" style:top={`${(pos + 1) * ROW_H}px`}>
          <div class="num" style:width={`${numberW}px`}>{index + 1}</div>
          <div class="gap" style:width={`${offsets[colFrom]}px`}></div>
          {#each cols as c (c)}
            {@const value = row[c] ?? ""}
            <div
              class="cell"
              class:right={isNumeric(value)}
              class:sel={inBlock(pos, c)}
              class:focus={!!block && focus?.row === pos && focus.col === c}
              role="gridcell"
              data-cell={`${pos}:${c}`}
              style:width={`${widths[c]}px`}
            >
              {value.length > 300 ? value.slice(0, 300) : value}
            </div>
          {/each}
        </div>
      {/each}
    </div>
  </div>

  {#if block && focus}
    <div class="value">
      <span class="ref">{columnName(focus.col)}{rowAt(focus.row) + 1}</span>
      <span class="text">{focusValue}</span>
    </div>
  {/if}
</div>

<style>
  .table-view {
    flex: 1;
    height: 100%;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
  }

  .bar {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 4px 10px;
    flex-shrink: 0;
    font-size: 11.5px;
    color: var(--text-secondary);
    border-bottom: 1px solid var(--border-subtle);
  }

  .filter {
    width: 200px;
    min-width: 80px;
    height: 21px;
    padding: 0 7px;
    font-size: 11.5px;
    color: var(--text-primary);
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: 3px;
  }

  .opt {
    display: flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
  }

  .count {
    color: var(--text-muted);
    white-space: nowrap;
  }

  .warn {
    color: #d8ad5e;
  }

  .scroll {
    flex: 1;
    min-height: 0;
    overflow: auto;
    outline: none;
    user-select: none;
    cursor: default;
  }

  .canvas {
    position: relative;
    min-width: 100%;
  }

  .line {
    display: flex;
    width: 100%;
    height: 23px;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 22px;
  }

  .head {
    position: sticky;
    top: 0;
    z-index: 2;
    background: var(--bg-surface);
    color: var(--text-bright);
    font-weight: 600;
  }

  .body {
    position: absolute;
    left: 0;
    color: var(--text-primary);
  }

  .body:hover {
    background: var(--bg-hover);
  }

  .num {
    position: sticky;
    left: 0;
    z-index: 1;
    flex-shrink: 0;
    box-sizing: border-box;
    padding: 0 8px;
    text-align: right;
    font-weight: 400;
    color: var(--text-muted);
    background: var(--bg-surface);
    border-right: 1px solid var(--border-strong);
    border-bottom: 1px solid var(--border-subtle);
  }

  .gap {
    flex-shrink: 0;
  }

  .cell {
    position: relative;
    flex-shrink: 0;
    box-sizing: border-box;
    padding: 0 8px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    border-right: 1px solid var(--border-subtle);
    border-bottom: 1px solid var(--border-subtle);
  }

  .cell.letter {
    text-align: center;
    font-weight: 400;
    color: var(--text-muted);
  }

  .cell.right {
    text-align: right;
  }

  .cell.sel {
    background: color-mix(in srgb, var(--accent) 20%, transparent);
  }

  .cell.focus {
    box-shadow: inset 0 0 0 1px var(--accent);
  }

  .grip {
    position: absolute;
    top: 0;
    right: 0;
    width: 6px;
    height: 100%;
    cursor: col-resize;
  }

  .value {
    display: flex;
    gap: 10px;
    max-height: 88px;
    padding: 4px 10px;
    overflow-y: auto;
    flex-shrink: 0;
    font-family: var(--font-mono);
    font-size: 12px;
    border-top: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .ref {
    flex-shrink: 0;
    color: var(--text-muted);
  }

  .text {
    min-width: 0;
    color: var(--text-primary);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: text;
  }
</style>
