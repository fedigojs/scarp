<script lang="ts">
  // The WHERE field of a table tab: completion of columns, operators and frequent values,
  // and the table's filter history. Nothing here applies a filter by itself: Enter does.
  import type { ColumnInfo, ColumnValue } from "../../../bindings/scarp/internal/database/models";
  import DbIcon from "./DbIcon.svelte";
  import {
    columnKind,
    completionContext,
    ident,
    OPERATORS,
    sqlLiteral,
    type CompletionContext,
  } from "../database/tableFilter";

  interface Props {
    value: string;
    driver: string;
    meta: ColumnInfo[];
    placeholder: string;
    history: string[];
    fetchValues: (column: string, search: string) => Promise<ColumnValue[]>;
    onApply: () => void;
    onClear: () => void;
    onPickHistory: (cond: string) => void;
    onClearHistory: () => void;
  }
  let {
    value = $bindable(),
    driver,
    meta,
    placeholder,
    history,
    fetchValues,
    onApply,
    onClear,
    onPickHistory,
    onClearHistory,
  }: Props = $props();

  type Item = { label: string; hint: string; insert: string; from: number };

  let inputEl: HTMLInputElement | undefined = $state();
  let items = $state<Item[]>([]);
  let selected = $state(-1);
  let open = $state(false);
  let showHistory = $state(false);
  let pos = $state({ x: 0, y: 0, w: 0 });
  let reqSeq = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const columnNames = $derived(meta.map((m) => m.name));

  function place() {
    const r = inputEl?.getBoundingClientRect();
    if (r) pos = { x: r.left, y: r.bottom + 2, w: r.width };
  }

  function close() {
    open = false;
    items = [];
    selected = -1;
    clearTimeout(timer);
    reqSeq++;
  }

  /** Recomputes the suggestions for the text before the caret. */
  function suggest(explicit = false) {
    if (!inputEl) return;
    showHistory = false;
    const caret = inputEl.selectionStart ?? value.length;
    const before = value.slice(0, caret);
    const ctx = completionContext(before, columnNames);
    const from = caret - ctx.prefix.length - (ctx.kind === "value" && ctx.quoted ? 1 : 0);
    const p = ctx.prefix.toLowerCase();
    let next: Item[] = [];
    switch (ctx.kind) {
      case "column":
        next = meta
          .filter((m) => m.name.toLowerCase().includes(p.replace(/^["`]/, "")))
          .sort(
            (a, b) => +!a.name.toLowerCase().startsWith(p) - +!b.name.toLowerCase().startsWith(p),
          )
          .map((m) => ({ label: m.name, hint: m.type, insert: ident(driver, m.name) + " ", from }));
        break;
      case "operator":
        next = OPERATORS.filter(
          (o) =>
            (o.label !== "ILIKE" || driver === "postgres") && o.label.toLowerCase().startsWith(p),
        ).map((o) => ({ label: o.label, hint: o.hint, insert: o.insert, from }));
        break;
      case "is":
        next = ["NULL", "NOT NULL"]
          .filter((x) => x.toLowerCase().startsWith(p))
          .map((x) => ({ label: x, hint: "", insert: x + " ", from }));
        break;
      case "logic":
        next = ["AND", "OR"]
          .filter((x) => p && x.toLowerCase().startsWith(p))
          .map((x) => ({ label: x, hint: "", insert: x + " ", from }));
        break;
      case "value":
        loadValues(ctx, from, before);
        return;
    }
    show(next, explicit || ctx.prefix !== "" || ctx.kind !== "logic");
    if (next.length === 1 && next[0].label.toLowerCase() === p && ctx.kind !== "column") close();
  }

  function show(next: Item[], visible: boolean) {
    items = next;
    selected = -1;
    open = visible && next.length > 0;
    if (open) place();
  }

  function loadValues(
    ctx: Extract<CompletionContext, { kind: "value" }>,
    from: number,
    before: string,
  ) {
    if (!ctx.column) return show([], false);
    const kind = columnKind(meta.find((m) => m.name === ctx.column)?.type ?? "");
    if (kind === "binary") return show([], false);
    const search = ctx.prefix.replace(/^%+|%+$/g, "");
    const inList =
      /\(\s*('(?:[^']|'')*'\s*,\s*|[^,()']+,\s*)*$/.test(before) && /\bin\s*\(/i.test(before);
    const seq = ++reqSeq;
    clearTimeout(timer);
    timer = setTimeout(async () => {
      try {
        const vals = await fetchValues(ctx.column, search);
        if (seq !== reqSeq) return;
        const like = /\b(i?like)\s*'?[^']*$/i.test(before);
        show(
          vals.map((v) => {
            let lit = sqlLiteral(driver, v.value, kind);
            if (like && v.value !== null) lit = sqlLiteral(driver, v.value, "text");
            return {
              label: v.value === null ? "NULL" : lit,
              hint: `${v.count}`,
              insert: lit + (inList ? "" : " "),
              from,
            };
          }),
          true,
        );
      } catch {
        if (seq === reqSeq) show([], false);
      }
    }, 150);
  }

  function accept(i: number) {
    const it = items[i];
    if (!it || !inputEl) return;
    const caret = inputEl.selectionStart ?? value.length;
    value = value.slice(0, it.from) + it.insert + value.slice(caret);
    const at = it.from + it.insert.length;
    close();
    queueMicrotask(() => {
      inputEl?.focus();
      inputEl?.setSelectionRange(at, at);
      suggest();
    });
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === " " && e.ctrlKey) {
      e.preventDefault();
      suggest(true);
      return;
    }
    if (open) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const n = items.length;
        selected = e.key === "ArrowDown" ? (selected + 1) % n : (selected - 1 + n) % n;
        return;
      }
      if (e.key === "Tab" || (e.key === "Enter" && selected >= 0)) {
        e.preventDefault();
        accept(Math.max(0, selected));
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        close();
        return;
      }
    }
    if (e.key === "Tab" && !value.trim() && placeholder) {
      // Tab in an empty field takes the example, to edit before applying.
      e.preventDefault();
      value = placeholder;
      return;
    }
    if (e.key === "Enter") {
      e.preventDefault();
      close();
      onApply();
    } else if (e.key === "Escape" && value) {
      e.preventDefault();
      close();
      onClear();
    }
  }

  function toggleHistory() {
    close();
    showHistory = !showHistory;
    if (showHistory) place();
  }
</script>

<span class="wrap">
  <input
    bind:this={inputEl}
    class="dbt-input where"
    bind:value
    placeholder={placeholder ? `e.g. ${placeholder}` : "filter"}
    spellcheck="false"
    autocomplete="off"
    title="Filter rows. Enter applies, Esc clears, Ctrl+Space suggests, Tab in an empty field takes the example"
    oninput={() => suggest()}
    onkeydown={onKeydown}
    onblur={() => setTimeout(close, 120)}
  />
  <button
    type="button"
    class="dbt-btn"
    class:on={showHistory}
    title="Recent filters of this table"
    disabled={!history.length}
    onclick={toggleHistory}
  >
    <DbIcon name="history" />
  </button>
</span>

{#if open}
  <div
    class="dbt-pop list"
    style:left="{pos.x}px"
    style:top="{pos.y}px"
    style:min-width="{Math.min(pos.w, 360)}px"
    role="listbox"
  >
    {#each items as it, i (i)}
      <button
        type="button"
        class="dbt-pop-item"
        class:sel={i === selected}
        role="option"
        aria-selected={i === selected}
        onmousedown={(e) => {
          e.preventDefault();
          accept(i);
        }}
      >
        <span class="main">{it.label}</span><span class="hint">{it.hint}</span>
      </button>
    {/each}
  </div>
{/if}

{#if showHistory}
  <button type="button" class="backdrop" aria-label="Close" onclick={() => (showHistory = false)}
  ></button>
  <div class="dbt-pop list" style:left="{pos.x}px" style:top="{pos.y}px" style:width="{pos.w}px">
    <div class="dbt-pop-head">Recent filters: click to apply</div>
    {#each history as h (h)}
      <button
        type="button"
        class="dbt-pop-item"
        title={h}
        onclick={() => {
          showHistory = false;
          onPickHistory(h);
        }}
      >
        <span class="main">{h}</span>
      </button>
    {/each}
    <button
      type="button"
      class="dbt-pop-item clear"
      onclick={() => {
        showHistory = false;
        onClearHistory();
      }}
    >
      Clear History…
    </button>
  </div>
{/if}

<style>
  .wrap {
    display: inline-flex;
    flex: 1;
    min-width: 200px;
    gap: 2px;
  }
  .where {
    flex: 1;
    min-width: 160px;
    font-family: var(--font-mono);
  }
  .list {
    max-height: 260px;
    overflow-y: auto;
    padding: 3px 0;
  }
  .clear {
    border-top: 1px solid var(--border-subtle);
    color: var(--text-muted);
  }
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 219;
    background: transparent;
    border: none;
    cursor: default;
  }
</style>
