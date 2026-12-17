<script lang="ts">
  // The quick filter of one column, opened from its header: a checklist of the column's
  // values with counts, and for numbers and dates a From/To range. Apply applies it.
  import { onMount } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import type { ColumnValues } from "../../../bindings/scarp/internal/database/models";
  import type { ColumnFilter, ColumnKind } from "../database/tableFilter";

  interface Props {
    column: string;
    kind: ColumnKind;
    x: number;
    y: number;
    current: ColumnFilter | undefined;
    fetch: (search: string, range: boolean) => Promise<ColumnValues | null>;
    onApply: (f: ColumnFilter | null) => void;
    onClose: () => void;
  }
  let { column, kind, x, y, current, fetch, onApply, onClose }: Props = $props();

  const hasRange = $derived(kind === "number" || kind === "date");
  // svelte-ignore state_referenced_locally
  let tab = $state<"values" | "range">(current?.type === "range" ? "range" : "values");
  let search = $state("");
  let loading = $state(true);
  let error = $state("");
  let values = $state<Array<{ value: string | null; count: number }>>([]);
  let more = $state(false);
  let min = $state<string | null>(null);
  let max = $state<string | null>(null);

  // Checklist state: every value but `marked` (except = true), or only `marked`.
  // svelte-ignore state_referenced_locally
  let except = $state(current?.type === "values" ? current.except : true);
  // svelte-ignore state_referenced_locally
  const marked = new SvelteSet<string | null>(current?.type === "values" ? current.values : []);
  // svelte-ignore state_referenced_locally
  let from = $state(current?.type === "range" ? current.from : "");
  // svelte-ignore state_referenced_locally
  let to = $state(current?.type === "range" ? current.to : "");

  let timer: ReturnType<typeof setTimeout> | undefined;
  let seq = 0;

  onMount(() => {
    void load(true);
    return () => clearTimeout(timer);
  });

  async function load(withRange = false) {
    const n = ++seq;
    loading = true;
    error = "";
    try {
      const res = await fetch(search.trim(), withRange && hasRange);
      if (n !== seq || !res) return;
      values = (res.values ?? []).map((v) => ({ value: v.value, count: v.count }));
      more = res.more;
      if (withRange) {
        min = res.min;
        max = res.max;
      }
    } catch (err) {
      if (n === seq) error = err instanceof Error ? err.message : String(err);
    } finally {
      if (n === seq) loading = false;
    }
  }

  function onSearch() {
    clearTimeout(timer);
    timer = setTimeout(() => void load(), 200);
  }

  function checked(v: string | null): boolean {
    return except ? !marked.has(v) : marked.has(v);
  }

  function toggle(v: string | null) {
    if (marked.has(v)) marked.delete(v);
    else marked.add(v);
  }

  function all(on: boolean) {
    marked.clear();
    except = on;
  }

  /** Days ago as a local "YYYY-MM-DD HH:MM:SS". */
  function ago(days: number): string {
    const d = new Date(Date.now() - days * 86400000);
    const p = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
  }

  function apply() {
    if (tab === "range") {
      onApply(from.trim() || to.trim() ? { type: "range", from, to } : null);
      return;
    }
    if (except && marked.size === 0) onApply(null);
    else onApply({ type: "values", except, values: [...marked] });
  }

  const nothingChecked = $derived(tab === "values" && !except && marked.size === 0);
</script>

<button type="button" class="backdrop" aria-label="Close" onclick={onClose}></button>
<div
  class="dbt-pop cf"
  style:left="{Math.min(x, window.innerWidth - 300)}px"
  style:top="{y}px"
  role="dialog"
  aria-label="Filter {column}"
  tabindex="-1"
  onkeydown={(e) => {
    if (e.key === "Escape") onClose();
    if (e.key === "Enter" && !nothingChecked) apply();
  }}
>
  <div class="head">
    <span class="title">{column}</span>
    {#if hasRange}
      <span class="tabs">
        <button type="button" class:on={tab === "values"} onclick={() => (tab = "values")}>
          Values
        </button>
        <button type="button" class:on={tab === "range"} onclick={() => (tab = "range")}>
          Range
        </button>
      </span>
    {/if}
  </div>

  {#if tab === "values"}
    <input
      class="dbt-input search"
      placeholder="Search values"
      spellcheck="false"
      bind:value={search}
      oninput={onSearch}
    />
    <div class="bulk">
      <button type="button" class="link" onclick={() => all(true)}>Select all</button>
      <button type="button" class="link" onclick={() => all(false)}>Select none</button>
      {#if more}<span class="dbt-muted">most frequent shown</span>{/if}
    </div>
    <div class="vals">
      {#if error}
        <div class="err">{error}</div>
      {:else if loading && !values.length}
        <div class="dbt-muted pad">Loading…</div>
      {:else if !values.length}
        <div class="dbt-muted pad">No values</div>
      {/if}
      {#each values as v (v.value)}
        <label class="val">
          <input type="checkbox" checked={checked(v.value)} onchange={() => toggle(v.value)} />
          <span class="text" class:null={v.value === null}>{v.value ?? "NULL"}</span>
          <span class="count">{v.count}</span>
        </label>
      {/each}
    </div>
  {:else}
    <div class="range">
      <label>
        From
        <input class="dbt-input" bind:value={from} placeholder={min ?? ""} spellcheck="false" />
      </label>
      <label>
        To
        <input class="dbt-input" bind:value={to} placeholder={max ?? ""} spellcheck="false" />
      </label>
      <div class="dbt-muted">
        Smallest {min ?? "—"}, largest {max ?? "—"}. Leave a side empty for no limit.
      </div>
      {#if kind === "date"}
        <div class="presets">
          <button type="button" class="link" onclick={() => ((from = ago(1)), (to = ""))}>
            Last 24 hours
          </button>
          <button type="button" class="link" onclick={() => ((from = ago(7)), (to = ""))}>
            Last 7 days
          </button>
          <button type="button" class="link" onclick={() => ((from = ago(30)), (to = ""))}>
            Last 30 days
          </button>
        </div>
      {/if}
    </div>
  {/if}

  <div class="foot">
    {#if current}
      <button type="button" class="dbt-btn labeled" onclick={() => onApply(null)}>
        Clear Filter
      </button>
    {/if}
    <span class="dbt-spacer"></span>
    <button type="button" class="dbt-btn labeled" onclick={onClose}>Cancel</button>
    <button
      type="button"
      class="dbt-btn labeled on"
      disabled={nothingChecked}
      title={nothingChecked ? "Check at least one value" : "Apply the filter"}
      onclick={apply}
    >
      Apply
    </button>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 219;
    background: transparent;
    border: none;
    cursor: default;
  }
  .cf {
    width: 290px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .title {
    font-weight: 600;
    font-family: var(--font-mono);
    color: var(--text-bright);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tabs {
    margin-left: auto;
    display: inline-flex;
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    overflow: hidden;
  }
  .tabs button {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    padding: 2px 8px;
    cursor: var(--cursor-action);
  }
  .tabs button.on {
    background: var(--accent-fill, rgba(88, 148, 246, 0.2));
    color: var(--text-bright);
  }
  .bulk,
  .presets {
    display: flex;
    gap: 10px;
    align-items: center;
  }
  .link {
    border: none;
    background: none;
    padding: 0;
    color: var(--accent);
    font: inherit;
    cursor: var(--cursor-action);
  }
  .vals {
    max-height: 240px;
    overflow-y: auto;
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
  }
  .val {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 2px 6px;
    cursor: var(--cursor-action);
  }
  .val:hover {
    background: var(--bg-hover);
  }
  .text {
    font-family: var(--font-mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .text.null {
    font-style: italic;
    color: var(--text-muted);
  }
  .count {
    margin-left: auto;
    color: var(--text-muted);
    font-size: 11px;
  }
  .pad {
    padding: 6px;
  }
  .err {
    padding: 6px;
    color: var(--red);
    white-space: pre-wrap;
  }
  .range {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .range label {
    display: grid;
    grid-template-columns: 40px 1fr;
    align-items: center;
  }
  .range input {
    font-family: var(--font-mono);
  }
  .foot {
    display: flex;
    gap: 4px;
    align-items: center;
    padding-top: 4px;
    border-top: 1px solid var(--border-subtle);
  }
</style>
