<script lang="ts">
  // Read-only view of an Excel workbook: one sheet at a time, with the sheet tabs below.
  import * as PreviewService from "../../../bindings/scarp/internal/preview/service";
  import type { Sheet } from "../../../bindings/scarp/internal/spreadsheet/models";
  import { cleanErr } from "../state/errorText";
  import TableGrid from "./TableGrid.svelte";

  interface Props {
    workspaceRoot: string;
    filePath: string;
    /** Changes when the file changed on disk. */
    version: number;
  }

  let { workspaceRoot, filePath, version }: Props = $props();

  let wanted = $state("");
  let sheet = $state.raw<Sheet | null>(null);
  let error = $state("");
  let loading = $state(false);

  $effect(() => {
    void version;
    const name = wanted;
    let stale = false;
    loading = true;
    PreviewService.ReadSpreadsheet(workspaceRoot, filePath, name)
      .then((got) => {
        if (stale) return;
        sheet = got;
        error = "";
      })
      .catch((err) => {
        if (stale) return;
        sheet = null;
        error = cleanErr(err);
      })
      .finally(() => {
        if (!stale) loading = false;
      });
    return () => {
      stale = true;
    };
  });

  let rows = $derived((sheet?.rows ?? []) as string[][]);
</script>

<div class="sheet-view">
  {#if error}
    <div class="msg">
      <h3>Cannot show this workbook</h3>
      <p>{error}</p>
    </div>
  {:else if !sheet}
    <div class="msg"><p>Reading workbook...</p></div>
  {:else}
    {#if sheet.error}
      <div class="msg"><p>{sheet.error}</p></div>
    {:else if rows.length === 0}
      <div class="msg"><p>This sheet is empty.</p></div>
    {:else}
      {#key sheet.name}
        <TableGrid {rows} headerRow={false} truncated={sheet.truncated} />
      {/key}
    {/if}
    <div class="sheets" role="tablist" aria-label="Sheets" aria-busy={loading}>
      {#each sheet.sheets ?? [] as s, i (i)}
        <button
          type="button"
          role="tab"
          class="sheet"
          class:active={s.name === (wanted || sheet.name)}
          class:hidden-sheet={s.hidden}
          aria-selected={s.name === (wanted || sheet.name)}
          title={s.hidden ? `${s.name} (hidden in Excel)` : s.name}
          onclick={() => (wanted = s.name)}
        >
          {s.name}
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .sheet-view {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }

  .msg {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 0 24px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12px;
  }

  .msg h3 {
    margin: 0;
    font-size: 14px;
    color: var(--text-primary);
  }

  .msg p {
    margin: 0;
    user-select: text;
  }

  .sheets {
    display: flex;
    flex-shrink: 0;
    overflow-x: auto;
    background: var(--bg-bar);
    border-top: 1px solid var(--border-subtle);
  }

  .sheet {
    height: 26px;
    padding: 0 12px;
    max-width: 220px;
    flex-shrink: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11.5px;
    color: var(--text-secondary);
    background: transparent;
    border: none;
    border-right: 1px solid var(--border-subtle);
    cursor: var(--cursor-action);
  }

  .sheet:hover {
    background: var(--bg-hover);
  }

  .sheet.active {
    color: var(--text-primary);
    background: var(--bg-active);
    box-shadow: inset 0 2px 0 var(--accent);
  }

  .hidden-sheet {
    font-style: italic;
    opacity: 0.65;
  }
</style>
