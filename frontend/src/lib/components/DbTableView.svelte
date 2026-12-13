<script lang="ts">
  // One table or view opened from the database explorer: pages of rows with sorting and a
  // WHERE filter, like a DataGrip data editor (read-only).
  import { onMount } from "svelte";
  import DbGrid from "./DbGrid.svelte";
  import { ide } from "../state/ide.svelte";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type { Connection, TableData } from "../../../bindings/scarp/internal/database/models";
  import { isPasswordRequired } from "../database/env";
  import { toCSV, toJSON } from "../database/sqlSplit";

  interface Props {
    conn: Connection;
    database: string;
    schema: string;
    table: string;
    keyColumns?: string[];
    /** Put SQL into the console. */
    onconsole: (sql: string) => void;
    onpasswordrequired: (retry: () => void) => void;
  }

  let {
    conn,
    database,
    schema,
    table,
    keyColumns = [],
    onconsole,
    onpasswordrequired,
  }: Props = $props();

  let data = $state<TableData | null>(null);
  let error = $state("");
  let loading = $state(false);
  let where = $state("");
  let appliedWhere = $state("");
  let sort = $state<{ column: string; desc: boolean } | null>(null);
  let offset = $state(0);
  let limit = $state(100);
  let total = $state(-1);

  onMount(() => void load(true));

  function errText(err: unknown): string {
    return String((err as { message?: string })?.message ?? err).replace(/^Error:\s*/, "");
  }

  async function load(count = false) {
    loading = true;
    error = "";
    try {
      const res = await DatabaseService.GetTableData(conn.id, {
        database,
        schema,
        table,
        where: appliedWhere,
        orderBy: sort?.column ?? "",
        desc: sort?.desc ?? false,
        offset,
        limit,
        count,
      });
      data = res;
      if (count && res) total = res.total;
    } catch (err) {
      const msg = errText(err);
      if (isPasswordRequired(msg)) onpasswordrequired(() => void load(count));
      error = msg;
      data = null;
    } finally {
      loading = false;
    }
  }

  function applyFilter() {
    appliedWhere = where.trim();
    offset = 0;
    void load(true);
  }

  function toggleSort(column: string) {
    if (sort?.column !== column) sort = { column, desc: false };
    else if (!sort.desc) sort = { column, desc: true };
    else sort = null;
    offset = 0;
    void load();
  }

  function page(delta: number) {
    offset = Math.max(0, offset + delta * limit);
    void load();
  }

  function lastPage() {
    if (total < 0) return;
    offset = Math.max(0, Math.floor((total - 1) / limit) * limit);
    void load();
  }

  const rows = $derived((data?.rows ?? []).map((r) => r ?? []));
  const hasNext = $derived(!!data?.truncated);
  const rangeText = $derived.by(() => {
    if (!data) return "";
    if (rows.length === 0) return total === 0 ? "No rows" : `No rows at ${offset + 1}`;
    const to = offset + rows.length;
    const of = total >= 0 ? ` of ${total.toLocaleString()}` : hasNext ? " of many" : "";
    return `${(offset + 1).toLocaleString()}–${to.toLocaleString()}${of}`;
  });

  async function copy(text: string, what: string) {
    try {
      await navigator.clipboard.writeText(text);
      ide.notify(`${what} copied`);
    } catch {
      ide.notify("Clipboard is not available");
    }
  }
</script>

<div class="tv">
  <div class="bar">
    <button
      type="button"
      class="tb"
      title="Reload"
      disabled={loading}
      onclick={() => void load(true)}
    >
      ⟳
    </button>
    <span class="pager">
      <button
        type="button"
        class="tb"
        title="First page"
        disabled={offset === 0 || loading}
        onclick={() => {
          offset = 0;
          void load();
        }}
      >
        ⇤
      </button>
      <button
        type="button"
        class="tb"
        title="Previous page"
        disabled={offset === 0 || loading}
        onclick={() => page(-1)}
      >
        ‹
      </button>
      <span class="range">{rangeText}</span>
      <button
        type="button"
        class="tb"
        title="Next page"
        disabled={!hasNext || loading}
        onclick={() => page(1)}
      >
        ›
      </button>
      <button
        type="button"
        class="tb"
        title="Last page"
        disabled={!hasNext || total < 0 || loading}
        onclick={lastPage}
      >
        ⇥
      </button>
    </span>
    <select
      class="limit"
      bind:value={limit}
      onchange={() => {
        offset = 0;
        void load();
      }}
      title="Rows per page"
    >
      {#each [50, 100, 500, 1000] as n (n)}<option value={n}>{n}</option>{/each}
    </select>
    <span class="where-lbl">WHERE</span>
    <input
      class="where"
      bind:value={where}
      placeholder="e.g. status = 'paid' AND total > 100   (Enter to apply)"
      spellcheck="false"
      onkeydown={(e) => {
        if (e.key === "Enter") applyFilter();
        if (e.key === "Escape" && where) {
          where = "";
          applyFilter();
        }
      }}
    />
    {#if data && rows.length > 0}
      <button
        type="button"
        class="link"
        onclick={() => void copy(toCSV(data!.columns ?? [], rows), "CSV")}
      >
        CSV
      </button>
      <button
        type="button"
        class="link"
        onclick={() => void copy(toJSON(data!.columns ?? [], rows), "JSON")}
      >
        JSON
      </button>
    {/if}
    {#if data?.statement}
      <button
        type="button"
        class="link"
        title="Open this query in the console"
        onclick={() =>
          onconsole(data!.statement.replace(/ LIMIT \d+ OFFSET \d+$/, ` LIMIT ${limit}`) + ";")}
      >
        Console
      </button>
    {/if}
  </div>
  {#if error}
    <pre class="error">{error}</pre>
  {:else if data}
    <DbGrid
      columns={data.columns ?? []}
      columnTypes={data.columnTypes ?? []}
      {rows}
      {offset}
      {sort}
      {keyColumns}
      onsort={toggleSort}
    />
  {:else}
    <div class="empty">Loading…</div>
  {/if}
</div>

<style>
  .tv {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 8px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .tb {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    font-size: 13px;
    padding: 1px 6px;
    border-radius: 3px;
  }
  .tb:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .tb:disabled {
    opacity: 0.35;
    cursor: default;
  }
  .pager {
    display: inline-flex;
    align-items: center;
  }
  .range {
    min-width: 90px;
    text-align: center;
    color: var(--text-secondary);
    font-variant-numeric: tabular-nums;
  }
  .limit,
  .where {
    background: var(--bg-editor);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 3px 6px;
  }
  .where {
    flex: 1;
    min-width: 120px;
    font-family: var(--font-mono);
    font-size: 11.5px;
  }
  .where-lbl {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent);
    font-weight: 600;
  }
  .link {
    border: none;
    background: transparent;
    color: var(--accent-text, var(--accent));
    cursor: pointer;
    font: inherit;
    padding: 0 2px;
  }
  .error {
    margin: 0;
    padding: 10px 12px;
    color: var(--red);
    font-family: var(--font-mono);
    white-space: pre-wrap;
    user-select: text;
  }
  .empty {
    padding: 14px;
    color: var(--text-muted);
  }
</style>
