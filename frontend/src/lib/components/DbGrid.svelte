<script lang="ts">
  // Result grid shared by the SQL console and the table data view.

  interface Props {
    columns: string[];
    columnTypes?: string[];
    rows: Array<Array<string | null>>;
    /** Row number of the first row minus one (paging). */
    offset?: number;
    /** Sortable headers: the sorted column and direction, and what a click does. */
    sort?: { column: string; desc: boolean } | null;
    onsort?: (column: string) => void;
    /** Column names that are part of the primary key, marked in the header. */
    keyColumns?: string[];
  }

  let {
    columns,
    columnTypes = [],
    rows,
    offset = 0,
    sort = null,
    onsort,
    keyColumns = [],
  }: Props = $props();

  function isNumericType(t: string): boolean {
    return /int|numeric|decimal|real|double|float|serial|money/.test(t);
  }
</script>

<div class="grid-wrap">
  <table class="grid">
    <thead>
      <tr>
        <th class="rn">#</th>
        {#each columns as col, ci (ci)}
          <th title={columnTypes[ci] ?? ""} class:sortable={!!onsort}>
            {#if onsort}
              <button type="button" class="sort-btn" onclick={() => onsort?.(col)}>
                {#if keyColumns.includes(col)}<span class="pk">🔑</span>{/if}{col}<span
                  class="ctype"
                >
                  {columnTypes[ci] ?? ""}
                </span>
                <span class="arrow">
                  {sort?.column === col ? (sort.desc ? "▼" : "▲") : ""}
                </span>
              </button>
            {:else}
              {col}<span class="ctype">{columnTypes[ci] ?? ""}</span>
            {/if}
          </th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each rows as row, ri (ri)}
        <tr>
          <td class="rn">{offset + ri + 1}</td>
          {#each row as v, ci (ci)}
            {#if v === null}
              <td class="null">NULL</td>
            {:else}
              <td
                class:num={isNumericType(columnTypes[ci] ?? "")}
                title={v.length > 60 ? v.slice(0, 2000) : ""}
              >
                {v}
              </td>
            {/if}
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .grid-wrap {
    flex: 1;
    overflow: auto;
    min-height: 0;
  }
  .grid {
    border-collapse: separate;
    border-spacing: 0;
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .grid th,
  .grid td {
    padding: 3px 10px;
    border-right: 1px solid var(--border-subtle);
    border-bottom: 1px solid var(--border-subtle);
    white-space: nowrap;
    max-width: 420px;
    overflow: hidden;
    text-overflow: ellipsis;
    text-align: left;
    user-select: text;
  }
  .grid th {
    position: sticky;
    top: 0;
    background: var(--bg-surface);
    color: var(--text-bright);
    font-weight: 600;
    z-index: 1;
  }
  .grid th.sortable {
    padding: 0;
  }
  .sort-btn {
    display: flex;
    align-items: center;
    gap: 0;
    width: 100%;
    padding: 3px 10px;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    font-weight: 600;
    cursor: var(--cursor-action);
    text-align: left;
  }
  .sort-btn:hover {
    background: var(--bg-hover);
  }
  .arrow {
    margin-left: 6px;
    font-size: 9px;
    color: var(--accent);
    min-width: 8px;
  }
  .pk {
    font-size: 9px;
    margin-right: 4px;
  }
  .ctype {
    margin-left: 6px;
    font-weight: 400;
    font-size: 10px;
    color: var(--text-muted);
  }
  .grid tr:hover td {
    background: var(--bg-hover);
  }
  .rn {
    color: var(--text-muted);
    text-align: right !important;
    background: var(--bg-surface);
    position: sticky;
    left: 0;
  }
  .grid th.rn {
    z-index: 2;
  }
  .num {
    text-align: right !important;
    color: #d19a66;
  }
  .null {
    color: var(--text-muted);
    font-style: italic;
  }
</style>
