<script lang="ts">
  import { keys } from "../ui/keys";
  // A table or view in a tab of the Database tool window: pages of rows with sorting and a
  // WHERE filter, and for tables with a primary key, editing. Edits collect locally
  // (changed cells, new and deleted rows are highlighted) until Submit sends them in one
  // transaction.
  import { onDestroy, onMount, untrack } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import Dialog from "../ui/Dialog.svelte";
  import DbIcon from "./DbIcon.svelte";
  import DbWhereInput from "./DbWhereInput.svelte";
  import DbColumnFilter from "./DbColumnFilter.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete, plural } from "../state/confirm.svelte";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type {
    CellValue,
    ChangeSet,
    ColumnInfo,
    SessionInfo,
    TableData,
  } from "../../../bindings/scarp/internal/database/models";
  import { connColor, envInfo, isPasswordRequired } from "../database/env";
  import { dbStore, errText, type DbTabInfo } from "../database/dbStore.svelte";
  import { qualifiedName, quoteIdent, toCSV, toJSON } from "../database/sqlSplit";
  import {
    columnFilterSQL,
    columnKind,
    exampleCondition,
    joinConditions,
    loadHistory,
    pushHistory,
    saveHistory,
    type ColumnFilter,
    type ColumnKind,
  } from "../database/tableFilter";
  import "../database/dbui.css";

  interface Props {
    tabId: string;
    info: DbTabInfo;
    active: boolean;
  }
  let { tabId, info, active }: Props = $props();

  type Cell = string | null;
  /** A displayed row: a new (not yet inserted) row or a row of the loaded page. */
  type DRow = { kind: "new" | "row"; idx: number };

  const conn = $derived(dbStore.conn(info.connId));
  const color = $derived(connColor(conn));
  const table = untrack(() => info.table ?? "");
  const schema = untrack(() => info.schema);
  const database = untrack(() => info.database);

  let session = $state<SessionInfo | null>(null);
  let data = $state<TableData | null>(null);
  let meta = $state<ColumnInfo[]>([]);
  let keyColumns = $state<string[]>(untrack(() => info.keyColumns ?? []));
  let error = $state("");
  let submitError = $state("");
  let loading = $state(false);
  let busy = $state(false);
  let where = $state("");
  let appliedWhere = $state("");
  /** Quick filters set from column headers, ANDed with the typed condition. */
  let colFilters = $state<Record<string, ColumnFilter>>({});
  let colFilterOpen = $state<{ column: string; x: number; y: number } | null>(null);
  let history = $state<string[]>(
    untrack(() => loadHistory(info.connId, info.database, info.schema, info.table ?? "")),
  );
  let sort = $state<{ column: string; desc: boolean } | null>(null);
  let offset = $state(0);
  let limit = $state(100);
  let total = $state(-1);

  // Pending changes.
  let edits = $state<Record<number, Record<number, CellValue>>>({});
  const deleted = new SvelteSet<number>();
  let inserts = $state<Array<Record<number, CellValue>>>([]);
  let failedRow = $state<DRow | null>(null);

  // Selection (display coordinates) and the cell being edited.
  let sel = $state<{ ar: number; ac: number; fr: number; fc: number } | null>(null);
  let editing = $state<{ r: number; c: number; text: string } | null>(null);
  let valueEditor = $state<{ text: string; isNull: boolean } | null>(null);
  let preview = $state<string[] | null>(null);
  let menu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  let dragging = false;
  let gridEl: HTMLDivElement | undefined = $state();

  const columns = $derived(data?.columns ?? []);
  const columnTypes = $derived(data?.columnTypes ?? []);
  const rows = $derived((data?.rows ?? []).map((r) => (r ?? []) as Cell[]));
  const clipped = $derived(new Set(data?.clipped ?? []));
  const metaByName = $derived(new Map(meta.map((m) => [m.name, m])));
  const display = $derived<DRow[]>([
    ...inserts.map((_, idx) => ({ kind: "new" as const, idx })),
    ...rows.map((_, idx) => ({ kind: "row" as const, idx })),
  ]);
  const hasNext = $derived(!!data?.truncated);
  const driver = $derived(conn?.driver ?? "postgres");
  const filterConds = $derived(
    Object.entries(colFilters).map(([col, f]) => columnFilterSQL(driver, col, kindOf(col), f)),
  );
  /** The condition the page is read with: the typed one and the column filters. */
  const effectiveWhere = $derived(joinConditions([appliedWhere, ...filterConds]));
  const example = $derived.by(() => {
    if (!meta.length) return "";
    const first = rows[0];
    const row = first ? Object.fromEntries(columns.map((c, i) => [c, first[i]])) : null;
    return exampleCondition(driver, meta, keyColumns, row);
  });

  const readOnlyReason = $derived.by(() => {
    if (conn?.readOnly) return "read-only connection";
    if (info.objKind && info.objKind !== "table")
      return `${info.objKind === "matview" ? "materialized view" : info.objKind}`;
    if (meta.length > 0 && keyColumns.length === 0) return "no primary key";
    return "";
  });
  const canEdit = $derived(!readOnlyReason && !!data && meta.length > 0);
  const pendingCount = $derived(
    Object.values(edits).reduce((n, row) => n + Object.keys(row).length, 0) +
      deleted.size +
      inserts.length,
  );

  onMount(() => {
    void start();
    dbStore.guards.set(tabId, () => {
      if (pendingCount > 0)
        return `${plural(pendingCount, "unsaved change")} in ${table} will be lost.`;
      if (session?.inTx)
        return `The tab has an open transaction (${session.pending} statement(s)). Closing it rolls the transaction back.`;
      return "";
    });
    const up = () => (dragging = false);
    window.addEventListener("mouseup", up);
    return () => window.removeEventListener("mouseup", up);
  });

  onDestroy(() => {
    dbStore.guards.delete(tabId);
    if (session) void DatabaseService.CloseSession(session.id);
  });

  $effect(() => {
    if (active) queueMicrotask(() => gridEl?.focus({ preventScroll: true }));
  });

  async function start() {
    await dbStore.ensureLoaded();
    try {
      session = await DatabaseService.OpenSession(info.connId, database);
    } catch (err) {
      error = errText(err);
      return;
    }
    await Promise.all([loadMeta(), load(true)]);
  }

  async function loadMeta() {
    try {
      const d = await DatabaseService.GetTableDetails(info.connId, database, schema, table);
      meta = d?.columns ?? [];
      const keys = meta.filter((m) => m.primaryKey).map((m) => m.name);
      if (keys.length) keyColumns = keys;
    } catch {
      meta = [];
    }
  }

  async function load(count = false) {
    if (!session) return;
    loading = true;
    error = "";
    try {
      const res = await DatabaseService.SessionTableData(session.id, {
        database,
        schema,
        table,
        where: effectiveWhere,
        orderBy: sort?.column ?? "",
        desc: sort?.desc ?? false,
        offset,
        limit,
        count,
      });
      data = res;
      if (count && res) total = res.total;
      clearPending();
    } catch (err) {
      const msg = errText(err);
      if (isPasswordRequired(msg)) dbStore.askPassword(info.connId, () => void load(count));
      error = msg;
    } finally {
      loading = false;
    }
  }

  function clearPending() {
    edits = {};
    deleted.clear();
    inserts = [];
    failedRow = null;
    submitError = "";
    editing = null;
  }

  /** Asks before an action that would throw away unsaved edits. */
  async function discardOk(): Promise<boolean> {
    if (pendingCount === 0) return true;
    return confirmDelete({
      title: "Discard Changes",
      message: `${plural(pendingCount, "unsaved change")} in ${table} will be lost.`,
      confirmLabel: "Discard",
    });
  }

  async function reload() {
    if (await discardOk()) void load(true);
  }

  async function applyFilter() {
    if (!(await discardOk())) return;
    appliedWhere = where.trim();
    offset = 0;
    rememberFilter();
    void load(true);
  }

  function rememberFilter() {
    if (!effectiveWhere) return;
    history = pushHistory(history, effectiveWhere);
    saveHistory(info.connId, database, schema, table, history);
  }

  function kindOf(col: string): ColumnKind {
    const ci = columns.indexOf(col);
    return columnKind(metaByName.get(col)?.type ?? columnTypes[ci] ?? "");
  }

  /** Applies a quick column filter (null removes it). */
  async function setColumnFilter(col: string, f: ColumnFilter | null) {
    colFilterOpen = null;
    if (!(await discardOk())) return;
    const next = { ...colFilters };
    if (f) next[col] = f;
    else delete next[col];
    colFilters = next;
    offset = 0;
    rememberFilter();
    void load(true);
  }

  async function clearColumnFilters() {
    if (!(await discardOk())) return;
    colFilters = {};
    offset = 0;
    void load(true);
  }

  /** Re-applies a filter from the history; it replaces the column filters. */
  async function pickHistory(cond: string) {
    if (!(await discardOk())) return;
    where = cond;
    colFilters = {};
    await applyFilter();
  }

  async function clearHistory() {
    const ok = await confirmDelete({
      title: "Clear Filter History",
      message: `Remove ${plural(history.length, "recent filter")} of ${table}?`,
      confirmLabel: "Clear",
    });
    if (!ok) return;
    history = [];
    saveHistory(info.connId, database, schema, table, history);
  }

  /** Values of a column for completion: the most frequent ones matching the typed text. */
  async function completionValues(column: string, search: string) {
    if (!session) return [];
    const res = await DatabaseService.SessionColumnValues(session.id, {
      schema,
      table,
      column,
      where: "",
      search,
      limit: 30,
      range: false,
    });
    return res?.values ?? [];
  }

  /** Values of a column for its quick filter, within the other filters of the tab. */
  function columnValues(column: string) {
    return async (search: string, range: boolean) => {
      if (!session) return null;
      const others = Object.entries(colFilters)
        .filter(([c]) => c !== column)
        .map(([c, f]) => columnFilterSQL(driver, c, kindOf(c), f));
      return DatabaseService.SessionColumnValues(session.id, {
        schema,
        table,
        column,
        where: joinConditions([appliedWhere, ...others]),
        search,
        limit: 300,
        range,
      });
    };
  }

  function openColumnFilter(e: MouseEvent, column: string) {
    e.stopPropagation();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    colFilterOpen = { column, x: r.left, y: r.bottom + 2 };
  }

  async function toggleSort(column: string) {
    if (!(await discardOk())) return;
    if (sort?.column !== column) sort = { column, desc: false };
    else if (!sort.desc) sort = { column, desc: true };
    else sort = null;
    offset = 0;
    void load();
  }

  async function goTo(next: number) {
    if (!(await discardOk())) return;
    offset = Math.max(0, next);
    void load();
  }

  const rangeText = $derived.by(() => {
    if (!data) return "";
    if (rows.length === 0) return total === 0 ? "No rows" : `No rows at ${offset + 1}`;
    const to = offset + rows.length;
    const of = total >= 0 ? ` of ${total.toLocaleString()}` : hasNext ? " of many" : "";
    return `${(offset + 1).toLocaleString()}–${to.toLocaleString()}${of}`;
  });

  // ---- cell values ----

  function original(d: DRow, c: number): Cell {
    return d.kind === "row" ? (rows[d.idx]?.[c] ?? null) : null;
  }

  function pending(d: DRow, c: number): CellValue | undefined {
    return d.kind === "new" ? inserts[d.idx]?.[c] : edits[d.idx]?.[c];
  }

  /** The value shown in a cell: the pending one, else the loaded one. */
  function shownValue(d: DRow, c: number): { text: string; kind: "null" | "default" | "value" } {
    const p = pending(d, c);
    if (p) {
      if (p.null) return { text: "NULL", kind: "null" };
      if (p.default) return { text: "DEFAULT", kind: "default" };
      return { text: p.text, kind: "value" };
    }
    if (d.kind === "new") return { text: "DEFAULT", kind: "default" };
    const v = original(d, c);
    return v === null ? { text: "NULL", kind: "null" } : { text: v, kind: "value" };
  }

  function lockedColumn(c: number): boolean {
    return (
      /bytea|blob|binary/i.test(columnTypes[c] ?? "") ||
      /bytea|blob|binary/i.test(metaByName.get(columns[c])?.type ?? "")
    );
  }

  function cellLock(d: DRow, c: number): string {
    if (!canEdit) return readOnlyReason || "read-only";
    if (lockedColumn(c)) return "binary column";
    if (d.kind === "row" && clipped.has(d.idx * columns.length + c))
      return "value too long to edit here";
    if (d.kind === "row" && deleted.has(d.idx)) return "row is deleted";
    return "";
  }

  function sameAsOriginal(d: DRow, c: number, v: CellValue): boolean {
    if (d.kind === "new" || v.default) return false;
    const o = original(d, c);
    return v.null ? o === null : o !== null && o === v.text;
  }

  /** Puts a value into cells; returns how many cells took it. */
  function setCells(cells: Array<[number, number]>, v: CellValue): number {
    let n = 0;
    const nextEdits = { ...edits };
    const nextInserts = inserts.map((r) => ({ ...r }));
    for (const [r, c] of cells) {
      const d = display[r];
      if (!d || cellLock(d, c)) continue;
      if (v.default && conn?.driver === "sqlite" && d.kind === "row") continue;
      n++;
      if (d.kind === "new") {
        nextInserts[d.idx][c] = v;
        continue;
      }
      const row = { ...(nextEdits[d.idx] ?? {}) };
      if (sameAsOriginal(d, c, v)) delete row[c];
      else row[c] = v;
      if (Object.keys(row).length) nextEdits[d.idx] = row;
      else delete nextEdits[d.idx];
    }
    edits = nextEdits;
    inserts = nextInserts;
    failedRow = null;
    return n;
  }

  // ---- selection ----

  const rect = $derived(
    sel
      ? {
          r1: Math.min(sel.ar, sel.fr),
          r2: Math.max(sel.ar, sel.fr),
          c1: Math.min(sel.ac, sel.fc),
          c2: Math.max(sel.ac, sel.fc),
        }
      : null,
  );

  function inSel(r: number, c: number): boolean {
    return !!rect && r >= rect.r1 && r <= rect.r2 && c >= rect.c1 && c <= rect.c2;
  }

  function selectedCells(): Array<[number, number]> {
    if (!rect) return [];
    const out: Array<[number, number]> = [];
    for (let r = rect.r1; r <= rect.r2; r++)
      for (let c = rect.c1; c <= rect.c2; c++) out.push([r, c]);
    return out;
  }

  function selectedRows(): number[] {
    if (!rect) return [];
    const out: number[] = [];
    for (let r = rect.r1; r <= Math.min(rect.r2, display.length - 1); r++) out.push(r);
    return out;
  }

  function onCellDown(e: MouseEvent, r: number, c: number) {
    if (e.button !== 0) {
      if (!inSel(r, c)) sel = { ar: r, ac: c, fr: r, fc: c };
      return;
    }
    if (editing && (editing.r !== r || editing.c !== c)) commitEdit();
    if (e.shiftKey && sel) sel = { ...sel, fr: r, fc: c };
    else sel = { ar: r, ac: c, fr: r, fc: c };
    dragging = true;
  }

  function onCellEnter(r: number, c: number) {
    if (dragging && sel) sel = { ...sel, fr: r, fc: c };
  }

  function onRowNumberDown(e: MouseEvent, r: number) {
    if (editing) commitEdit();
    const last = Math.max(0, columns.length - 1);
    if (e.shiftKey && sel) sel = { ar: sel.ar, ac: 0, fr: r, fc: last };
    else sel = { ar: r, ac: 0, fr: r, fc: last };
    dragging = true;
  }

  function moveFocus(dr: number, dc: number, extend: boolean) {
    if (!sel) {
      if (display.length) sel = { ar: 0, ac: 0, fr: 0, fc: 0 };
      return;
    }
    const fr = Math.min(Math.max(0, sel.fr + dr), display.length - 1);
    const fc = Math.min(Math.max(0, sel.fc + dc), columns.length - 1);
    sel = extend ? { ...sel, fr, fc } : { ar: fr, ac: fc, fr, fc };
    queueMicrotask(() =>
      gridEl
        ?.querySelector(`td[data-r="${fr}"][data-c="${fc}"]`)
        ?.scrollIntoView({ block: "nearest", inline: "nearest" }),
    );
  }

  // ---- editing ----

  function startEdit(text?: string) {
    if (!sel) return;
    const r = sel.fr;
    const c = sel.fc;
    const d = display[r];
    if (!d) return;
    const lock = cellLock(d, c);
    if (lock) {
      ide.notify(`Cannot edit: ${lock}`);
      return;
    }
    const v = shownValue(d, c);
    editing = { r, c, text: text ?? (v.kind === "value" ? v.text : "") };
  }

  function commitEdit(move = 0) {
    const e = editing;
    if (!e) return;
    editing = null;
    const d = display[e.r];
    if (!d) return;
    const cur = shownValue(d, e.c);
    const changed = cur.kind !== "value" || cur.text !== e.text;
    const targets: Array<[number, number]> =
      inSel(e.r, e.c) && selectedCells().length > 1 ? selectedCells() : [[e.r, e.c]];
    if (changed || targets.length > 1)
      setCells(targets, { null: false, default: false, text: e.text });
    if (move) moveFocus(move, 0, false);
    gridEl?.focus({ preventScroll: true });
  }

  function cancelEdit() {
    editing = null;
    gridEl?.focus({ preventScroll: true });
  }

  function openValueEditor() {
    if (!sel) return;
    const d = display[sel.fr];
    if (!d) return;
    const v = shownValue(d, sel.fc);
    valueEditor = { text: v.kind === "value" ? v.text : "", isNull: v.kind === "null" };
  }

  function applyValueEditor(v: CellValue) {
    valueEditor = null;
    const targets = selectedCells();
    const lock = sel ? cellLock(display[sel.fr], sel.fc) : "";
    if (lock) return ide.notify(`Cannot edit: ${lock}`);
    setCells(targets, v);
    gridEl?.focus({ preventScroll: true });
  }

  function setNull() {
    setCells(selectedCells(), { null: true, default: false, text: "" });
  }

  function setDefault() {
    if (conn?.driver === "sqlite" && selectedRows().some((r) => display[r]?.kind === "row")) {
      ide.notify("SQLite cannot set an existing row's column to DEFAULT");
    }
    setCells(selectedCells(), { null: false, default: true, text: "" });
  }

  function revertSelected() {
    const nextEdits = { ...edits };
    const nextInserts = inserts.map((r) => ({ ...r }));
    for (const [r, c] of selectedCells()) {
      const d = display[r];
      if (!d) continue;
      if (d.kind === "new") delete nextInserts[d.idx][c];
      else if (nextEdits[d.idx]) {
        const row = { ...nextEdits[d.idx] };
        delete row[c];
        if (Object.keys(row).length) nextEdits[d.idx] = row;
        else delete nextEdits[d.idx];
      }
    }
    for (const r of selectedRows()) {
      const d = display[r];
      if (d?.kind === "row") deleted.delete(d.idx);
    }
    edits = nextEdits;
    inserts = nextInserts;
  }

  async function revertAll() {
    if (pendingCount === 0) return;
    const ok = await confirmDelete({
      title: "Revert Changes",
      message: `Throw away ${plural(pendingCount, "unsaved change")} in ${table}?`,
      confirmLabel: "Revert",
    });
    if (ok) clearPending();
  }

  function addRow() {
    if (!canEdit) return;
    inserts = [{}, ...inserts];
    sel = { ar: 0, ac: 0, fr: 0, fc: 0 };
    queueMicrotask(() => gridEl?.scrollTo({ top: 0 }));
    gridEl?.focus({ preventScroll: true });
  }

  function duplicateRows() {
    if (!canEdit) return;
    const copies: Array<Record<number, CellValue>> = [];
    for (const r of selectedRows()) {
      const d = display[r];
      if (!d) continue;
      const row: Record<number, CellValue> = {};
      columns.forEach((col, c) => {
        // Keys and generated values get fresh defaults.
        if (keyColumns.includes(col) || lockedColumn(c)) return;
        const v = shownValue(d, c);
        if (v.kind === "default") return;
        row[c] = {
          null: v.kind === "null",
          default: false,
          text: v.kind === "value" ? v.text : "",
        };
      });
      copies.push(row);
    }
    if (!copies.length) return;
    inserts = [...copies, ...inserts];
    sel = { ar: 0, ac: 0, fr: copies.length - 1, fc: Math.max(0, columns.length - 1) };
  }

  function deleteRows() {
    if (!canEdit) return;
    const rs = selectedRows();
    if (!rs.length) return;
    const pageRows = rs.map((r) => display[r]).filter((d) => d?.kind === "row");
    const allDeleted = pageRows.length > 0 && pageRows.every((d) => deleted.has(d.idx));
    for (const d of pageRows) {
      if (allDeleted) deleted.delete(d.idx);
      else deleted.add(d.idx);
    }
    const dropNew = new Set(
      rs
        .map((r) => display[r])
        .filter((d) => d?.kind === "new")
        .map((d) => d.idx),
    );
    if (dropNew.size) {
      inserts = inserts.filter((_, i) => !dropNew.has(i));
      sel = null;
    }
  }

  // ---- clipboard ----

  function tsvCell(v: Cell): string {
    return v === null ? "" : /[\t\n\r"]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
  }

  async function copySelection() {
    if (!rect) return;
    const lines: string[] = [];
    for (let r = rect.r1; r <= rect.r2; r++) {
      const d = display[r];
      if (!d) continue;
      const cells: string[] = [];
      for (let c = rect.c1; c <= rect.c2; c++) {
        const v = shownValue(d, c);
        cells.push(tsvCell(v.kind === "null" ? null : v.kind === "default" ? "" : v.text));
      }
      lines.push(cells.join("\t"));
    }
    await copy(lines.join("\n"), lines.length > 1 || rect.c2 > rect.c1 ? "Cells" : "Value");
  }

  function parseTSV(text: string): string[][] {
    const out: string[][] = [];
    let row: string[] = [];
    let cell = "";
    let quoted = false;
    for (let i = 0; i < text.length; i++) {
      const ch = text[i];
      if (quoted) {
        if (ch === '"' && text[i + 1] === '"') {
          cell += '"';
          i++;
        } else if (ch === '"') quoted = false;
        else cell += ch;
      } else if (ch === '"' && cell === "") quoted = true;
      else if (ch === "\t") {
        row.push(cell);
        cell = "";
      } else if (ch === "\n" || ch === "\r") {
        if (ch === "\r" && text[i + 1] === "\n") i++;
        row.push(cell);
        out.push(row);
        row = [];
        cell = "";
      } else cell += ch;
    }
    if (cell !== "" || row.length) {
      row.push(cell);
      out.push(row);
    }
    return out;
  }

  async function paste() {
    if (!canEdit || !sel || !rect) return;
    let text: string;
    try {
      text = await navigator.clipboard.readText();
    } catch {
      return ide.notify("Clipboard is not available");
    }
    const grid = parseTSV(text);
    if (!grid.length) return;
    // One value into a selected range fills every selected cell.
    if (grid.length === 1 && grid[0].length === 1 && selectedCells().length > 1) {
      setCells(selectedCells(), { null: false, default: false, text: grid[0][0] });
      return;
    }
    const top = rect.r1;
    const left = rect.c1;
    const extra = top + grid.length - display.length;
    let n = 0;
    grid.forEach((line, i) => {
      line.forEach((v, j) => {
        const c = left + j;
        if (c < columns.length && top + i < display.length)
          n += setCells([[top + i, c]], { null: false, default: false, text: v });
      });
    });
    ide.notify(
      `Pasted ${plural(n, "cell")}` +
        (extra > 0 ? `; ${plural(extra, "row")} did not fit (add rows first with +)` : ""),
    );
  }

  function literal(d: DRow, c: number): string {
    const v = shownValue(d, c);
    if (v.kind === "null") return "NULL";
    if (v.kind === "default") return "DEFAULT";
    return `'${v.text.replace(/'/g, "''")}'`;
  }

  function copyAsInsert() {
    const drv = conn?.driver ?? "postgres";
    const target = qualifiedName(drv, schema, table);
    const cols = columns.map((c) => quoteIdent(drv, c)).join(", ");
    const stmts = selectedRows().map((r) => {
      const vals = columns.map((_, c) => literal(display[r], c)).join(", ");
      return `INSERT INTO ${target} (${cols}) VALUES (${vals});`;
    });
    void copy(stmts.join("\n"), stmts.length > 1 ? "INSERT statements" : "INSERT statement");
  }

  function copyAsUpdate() {
    const drv = conn?.driver ?? "postgres";
    const target = qualifiedName(drv, schema, table);
    const keyIdx = keyColumns.map((k) => columns.indexOf(k)).filter((i) => i >= 0);
    if (!keyIdx.length) return ide.notify("The table has no primary key");
    const stmts = selectedRows()
      .filter((r) => display[r]?.kind === "row")
      .map((r) => {
        const d = display[r];
        const sets = columns
          .map((col, c) => (keyIdx.includes(c) ? "" : `${quoteIdent(drv, col)} = ${literal(d, c)}`))
          .filter(Boolean)
          .join(", ");
        const cond = keyIdx
          .map((c) => {
            const o = original(d, c);
            return o === null
              ? `${quoteIdent(drv, columns[c])} IS NULL`
              : `${quoteIdent(drv, columns[c])} = '${o.replace(/'/g, "''")}'`;
          })
          .join(" AND ");
        return `UPDATE ${target} SET ${sets} WHERE ${cond};`;
      });
    void copy(stmts.join("\n"), stmts.length > 1 ? "UPDATE statements" : "UPDATE statement");
  }

  async function filterByValue() {
    if (!sel) return;
    const d = display[sel.fr];
    if (!d || d.kind !== "row") return;
    const drv = conn?.driver ?? "postgres";
    const col = quoteIdent(drv, columns[sel.fc]);
    const v = original(d, sel.fc);
    where = v === null ? `${col} IS NULL` : `${col} = '${v.replace(/'/g, "''")}'`;
    await applyFilter();
  }

  async function copy(text: string, what: string) {
    try {
      await navigator.clipboard.writeText(text);
      ide.notify(`${what} copied`);
    } catch {
      ide.notify("Clipboard is not available");
    }
  }

  // ---- submit ----

  /** The change set, and which displayed row each change came from (to point at failures). */
  function buildChangeSet(): { cs: ChangeSet; origin: Record<string, DRow[]> } {
    const keyOf = (idx: number) =>
      Object.fromEntries(keyColumns.map((k) => [k, rows[idx]?.[columns.indexOf(k)] ?? null]));
    const origin: Record<string, DRow[]> = { delete: [], update: [], insert: [] };
    const deletes = [...deleted]
      .sort((a, b) => a - b)
      .map((idx) => {
        origin.delete.push({ kind: "row", idx });
        return keyOf(idx);
      });
    const updates = Object.entries(edits)
      .filter(([idx]) => !deleted.has(Number(idx)))
      .map(([idx, row]) => {
        origin.update.push({ kind: "row", idx: Number(idx) });
        return {
          key: keyOf(Number(idx)),
          set: Object.fromEntries(Object.entries(row).map(([c, v]) => [columns[Number(c)], v])),
        };
      });
    const ins = inserts.map((row, idx) => {
      origin.insert.push({ kind: "new", idx });
      return {
        values: Object.fromEntries(Object.entries(row).map(([c, v]) => [columns[Number(c)], v])),
      };
    });
    return {
      cs: { schema, table, keyColumns, deletes, updates, inserts: ins },
      origin,
    };
  }

  async function showPreview() {
    if (!session || pendingCount === 0) return;
    try {
      preview = (await DatabaseService.PreviewTableChanges(session.id, buildChangeSet().cs)) ?? [];
    } catch (err) {
      submitError = errText(err);
    }
  }

  async function submit() {
    if (!session || pendingCount === 0 || busy) return;
    if (editing) commitEdit();
    const { cs, origin } = buildChangeSet();
    const prod = conn?.env === "production";
    if ((cs.deletes?.length ?? 0) > 0 || prod) {
      let statements: string[];
      try {
        statements = (await DatabaseService.PreviewTableChanges(session.id, cs)) ?? [];
      } catch (err) {
        submitError = errText(err);
        return;
      }
      const nDel = cs.deletes?.length ?? 0;
      const ok = await confirmDelete({
        title: nDel > 0 ? `Delete ${plural(nDel, "Row")}` : "Submit Changes",
        message:
          nDel > 0
            ? `This deletes ${plural(nDel, "row")} from ${table}${statements.length > nDel ? ` and applies ${plural(statements.length - nDel, "other change")}` : ""}.`
            : `Apply ${plural(statements.length, "change")} to ${table}?`,
        items: statements,
        detail: prod
          ? "This is a PRODUCTION connection."
          : session.manual
            ? "The changes join the open transaction; Commit makes them permanent."
            : "This cannot be undone.",
        confirmLabel: nDel > 0 ? "Delete and Submit" : "Submit",
      });
      if (!ok) return;
    }
    busy = true;
    submitError = "";
    try {
      const res = await DatabaseService.ApplyTableChanges(session.id, cs);
      if (!res) return;
      session = res.session;
      if (res.error) {
        submitError = res.error;
        const d = origin[res.failedKind]?.[res.failedIndex];
        if (d) {
          failedRow = d;
          const r = display.findIndex((x) => x.kind === d.kind && x.idx === d.idx);
          if (r >= 0) sel = { ar: r, ac: 0, fr: r, fc: Math.max(0, columns.length - 1) };
        }
        return;
      }
      ide.notify(
        `${table}: ${plural(res.applied, "change")} ${session.manual ? "applied (not committed yet)" : "saved"}`,
      );
      clearPending();
      await load(true);
    } catch (err) {
      submitError = errText(err);
    } finally {
      busy = false;
    }
  }

  // ---- transactions ----

  async function setManual(manual: boolean) {
    if (!session) return;
    try {
      session = await DatabaseService.SetSessionManual(session.id, manual);
    } catch (err) {
      ide.notify(errText(err));
    }
  }

  async function endTx(commit: boolean) {
    if (!session) return;
    if (!commit) {
      const ok = await confirmDelete({
        title: "Roll Back Transaction",
        message: `Undo ${plural(session.pending, "statement")} of the open transaction?`,
        confirmLabel: "Roll Back",
      });
      if (!ok) return;
    }
    try {
      session = await DatabaseService.EndTransaction(session.id, commit);
      ide.notify(commit ? "Transaction committed" : "Transaction rolled back");
      await load(true);
    } catch (err) {
      submitError = errText(err);
    }
  }

  // ---- keyboard and menu ----

  function onKey(e: KeyboardEvent) {
    if (editing || valueEditor) return;
    const mod = e.metaKey || e.ctrlKey;
    const k = e.key;
    if (mod && k === "Enter") {
      e.preventDefault();
      void submit();
    } else if (mod && e.altKey && (k === "n" || k === "N" || e.code === "KeyN")) {
      e.preventDefault();
      setNull();
    } else if (mod && e.altKey && (k === "d" || k === "D" || e.code === "KeyD")) {
      e.preventDefault();
      setDefault();
    } else if (mod && e.altKey && (k === "z" || k === "Z" || e.code === "KeyZ")) {
      e.preventDefault();
      revertSelected();
    } else if (mod && k === "Backspace") {
      e.preventDefault();
      deleteRows();
    } else if (mod && (k === "c" || k === "C")) {
      e.preventDefault();
      void copySelection();
    } else if (mod && (k === "v" || k === "V")) {
      e.preventDefault();
      void paste();
    } else if (mod && (k === "a" || k === "A")) {
      e.preventDefault();
      if (display.length) sel = { ar: 0, ac: 0, fr: display.length - 1, fc: columns.length - 1 };
    } else if (k === "Enter" && e.shiftKey) {
      e.preventDefault();
      openValueEditor();
    } else if (k === "Enter" || k === "F2") {
      e.preventDefault();
      startEdit();
    } else if (k === "ArrowUp" || k === "ArrowDown" || k === "ArrowLeft" || k === "ArrowRight") {
      e.preventDefault();
      const dr = k === "ArrowUp" ? -1 : k === "ArrowDown" ? 1 : 0;
      const dc = k === "ArrowLeft" ? -1 : k === "ArrowRight" ? 1 : 0;
      moveFocus(dr, dc, e.shiftKey);
    } else if (k === "Tab") {
      e.preventDefault();
      moveFocus(0, e.shiftKey ? -1 : 1, false);
    } else if (k === "Escape") {
      sel = null;
    } else if ((k === "Delete" || k === "Backspace") && sel) {
      e.preventDefault();
      startEdit("");
    } else if (k.length === 1 && !mod && !e.altKey && sel) {
      e.preventDefault();
      startEdit(k);
    }
  }

  function openMenu(e: MouseEvent, r: number, c: number) {
    e.preventDefault();
    if (!inSel(r, c)) sel = { ar: r, ac: c, fr: r, fc: c };
    const d = display[r];
    const editable = canEdit && !!d && !cellLock(d, c);
    const nRows = selectedRows().length;
    const rowsLabel = nRows > 1 ? `${nRows} Rows` : "Row";
    menu = {
      x: e.clientX,
      y: e.clientY,
      items: [
        { label: "Edit", shortcut: "↵", disabled: !editable, action: () => startEdit() },
        { label: "Open in Value Editor", shortcut: "⇧↵", action: openValueEditor },
        { label: "Set NULL", shortcut: "⌥⌘N", disabled: !editable, action: setNull },
        { label: "Set DEFAULT", shortcut: "⌥⌘D", disabled: !editable, action: setDefault },
        {
          label: "Revert Selected",
          shortcut: "⌥⌘Z",
          disabled: pendingCount === 0,
          action: revertSelected,
        },
        { divider: true },
        { label: "Add Row", disabled: !canEdit, action: addRow },
        { label: `Duplicate ${rowsLabel}`, disabled: !canEdit, action: duplicateRows },
        {
          label:
            d?.kind === "row" && deleted.has(d.idx)
              ? `Restore ${rowsLabel}`
              : `Delete ${rowsLabel}`,
          shortcut: "⌘⌫",
          danger: true,
          disabled: !canEdit,
          action: deleteRows,
        },
        { divider: true },
        { label: "Copy", shortcut: "⌘C", action: () => void copySelection() },
        { label: "Paste", shortcut: "⌘V", disabled: !canEdit, action: () => void paste() },
        { label: "Copy as INSERT", action: copyAsInsert },
        { label: "Copy as UPDATE", disabled: keyColumns.length === 0, action: copyAsUpdate },
        { divider: true },
        {
          label: "Filter by This Value",
          disabled: d?.kind !== "row",
          action: () => void filterByValue(),
        },
      ],
    };
  }

  function rowClass(d: DRow): string {
    if (d.kind === "new") return "new";
    if (deleted.has(d.idx)) return "deleted";
    return "";
  }

  function isNumericType(t: string): boolean {
    return /int|numeric|decimal|real|double|float|serial|money/.test(t);
  }

  function headerTitle(col: string, ci: number): string {
    const m = metaByName.get(col);
    if (!m) return columnTypes[ci] ?? "";
    return [
      `${m.type}${m.nullable ? "" : " NOT NULL"}`,
      m.default ? `DEFAULT ${m.default}` : "",
      m.foreignKey ? `→ ${m.foreignKey}` : "",
      m.comment,
    ]
      .filter(Boolean)
      .join("\n");
  }

  function focusInput(el: HTMLInputElement) {
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
  }
</script>

<div class="tv" style:--conn-color={color || "transparent"}>
  {#if conn?.env}
    <div class="dbt-env" style:background={color}>
      {envInfo(conn.env).label.toUpperCase()} · {conn.name}
    </div>
  {/if}
  <div class="dbt-bar">
    <button
      type="button"
      class="dbt-btn"
      title="Reload"
      disabled={loading || !session}
      onclick={() => void reload()}
    >
      <DbIcon name="refresh" />
    </button>
    <span class="dbt-sep"></span>
    <button
      type="button"
      class="dbt-btn"
      title="First page"
      disabled={offset === 0 || loading}
      onclick={() => void goTo(0)}
    >
      <DbIcon name="first" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Previous page"
      disabled={offset === 0 || loading}
      onclick={() => void goTo(offset - limit)}
    >
      <DbIcon name="prev" />
    </button>
    <span class="range">{rangeText}</span>
    <button
      type="button"
      class="dbt-btn"
      title="Next page"
      disabled={!hasNext || loading}
      onclick={() => void goTo(offset + limit)}
    >
      <DbIcon name="next" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Last page"
      disabled={!hasNext || total < 0 || loading}
      onclick={() => void goTo(Math.floor((total - 1) / limit) * limit)}
    >
      <DbIcon name="last" />
    </button>
    <select
      class="dbt-select"
      bind:value={limit}
      onchange={() => void goTo(0)}
      title="Rows per page"
    >
      {#each [50, 100, 500, 1000] as n (n)}<option value={n}>{n} rows</option>{/each}
    </select>
    <span class="dbt-sep"></span>
    <button type="button" class="dbt-btn" title="Add row" disabled={!canEdit} onclick={addRow}>
      <DbIcon name="plus" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title={keys("Delete selected rows (⌘⌫)")}
      disabled={!canEdit || !sel}
      onclick={deleteRows}
    >
      <DbIcon name="minus" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Duplicate selected rows"
      disabled={!canEdit || !sel}
      onclick={duplicateRows}
    >
      <DbIcon name="duplicate" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Revert all changes"
      disabled={pendingCount === 0}
      onclick={() => void revertAll()}
    >
      <DbIcon name="revert" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Preview the SQL of the changes"
      disabled={pendingCount === 0}
      onclick={() => void showPreview()}
    >
      <DbIcon name="preview" />
    </button>
    <button
      type="button"
      class="dbt-btn labeled green"
      class:on={pendingCount > 0}
      title={keys("Submit the changes (⌘↵)")}
      disabled={pendingCount === 0 || busy}
      onclick={() => void submit()}
    >
      <DbIcon name="submit" /> Submit{pendingCount > 0 ? ` (${pendingCount})` : ""}
    </button>
    <span class="dbt-sep"></span>
    <select
      class="dbt-select"
      title="Transaction mode: Auto commits each Submit; Manual collects them until Commit"
      value={session?.manual ? "manual" : "auto"}
      disabled={!session || session.inTx || !canEdit}
      onchange={(e) => void setManual((e.currentTarget as HTMLSelectElement).value === "manual")}
    >
      <option value="auto">Tx: Auto</option>
      <option value="manual">Tx: Manual</option>
    </select>
    {#if session?.manual}
      <button
        type="button"
        class="dbt-btn labeled green"
        title="Commit the transaction"
        disabled={!session.inTx}
        onclick={() => void endTx(true)}
      >
        <DbIcon name="commit" /> Commit
      </button>
      <button
        type="button"
        class="dbt-btn labeled red"
        title="Roll back the transaction"
        disabled={!session.inTx}
        onclick={() => void endTx(false)}
      >
        <DbIcon name="rollback" /> Rollback
      </button>
    {/if}
    <span class="dbt-sep"></span>
    <span class="where-lbl">WHERE</span>
    <DbWhereInput
      bind:value={where}
      {driver}
      {meta}
      placeholder={example}
      {history}
      fetchValues={completionValues}
      onApply={() => void applyFilter()}
      onClear={() => {
        where = "";
        void applyFilter();
      }}
      onPickHistory={(c) => void pickHistory(c)}
      onClearHistory={() => void clearHistory()}
    />
    <span class="dbt-sep"></span>
    <button
      type="button"
      class="dbt-btn labeled"
      title="Copy the page as CSV"
      disabled={!rows.length}
      onclick={() => void copy(toCSV(columns, rows), "CSV")}
    >
      CSV
    </button>
    <button
      type="button"
      class="dbt-btn labeled"
      title="Copy the page as JSON"
      disabled={!rows.length}
      onclick={() => void copy(toJSON(columns, rows), "JSON")}
    >
      JSON
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Open this query in a console"
      disabled={!data?.statement || !conn}
      onclick={() =>
        conn &&
        dbStore.openConsole({
          conn,
          database,
          schema: conn.driver === "postgres" ? schema : "",
          sql: data!.statement.replace(/ LIMIT \d+ OFFSET \d+$/, ` LIMIT ${limit}`) + ";",
        })}
    >
      <DbIcon name="console" />
    </button>
    {#if readOnlyReason}
      <span class="dbt-badge ro" title="Editing is off for this tab">
        READ-ONLY: {readOnlyReason}
      </span>
    {/if}
  </div>
  {#if filterConds.length}
    <div class="chips">
      <DbIcon name="filter" size={13} />
      {#each Object.keys(colFilters) as col, i (col)}
        <span class="chip" title={filterConds[i]}>
          <button type="button" class="chip-text" onclick={(e) => openColumnFilter(e, col)}>
            {filterConds[i] || col}
          </button>
          <button
            type="button"
            class="chip-x"
            title="Remove this filter"
            onclick={() => void setColumnFilter(col, null)}
          >
            ×
          </button>
        </span>
      {/each}
      <button type="button" class="dbt-btn labeled" onclick={() => void clearColumnFilters()}>
        Clear filters
      </button>
    </div>
  {/if}
  {#if submitError}
    <div class="submit-error">
      <span>{submitError}</span>
      <button type="button" class="dbt-btn" title="Dismiss" onclick={() => (submitError = "")}>
        ×
      </button>
    </div>
  {/if}
  {#if error}
    <pre class="error">{error}</pre>
  {:else if data}
    <div
      class="grid-wrap"
      bind:this={gridEl}
      tabindex="0"
      role="grid"
      aria-label="{table} data"
      onkeydown={onKey}
    >
      <table class="grid">
        <thead>
          <tr>
            <th class="rn">#</th>
            {#each columns as col, ci (ci)}
              <th title={headerTitle(col, ci)}>
                <button type="button" class="sort-btn" onclick={() => void toggleSort(col)}>
                  {#if keyColumns.includes(col)}<span class="pk">🔑</span>{/if}{col}<span
                    class="ctype"
                  >
                    {metaByName.get(col)?.type ?? columnTypes[ci] ?? ""}
                  </span>
                  <span class="arrow">{sort?.column === col ? (sort.desc ? "▼" : "▲") : ""}</span>
                </button>
                {#if kindOf(col) !== "binary"}
                  <button
                    type="button"
                    class="funnel"
                    class:active={!!colFilters[col]}
                    title={colFilters[col]
                      ? "Column filter is on: change it"
                      : "Filter by this column"}
                    onclick={(e) => openColumnFilter(e, col)}
                  >
                    <DbIcon name="filter" size={12} />
                  </button>
                {/if}
              </th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each display as d, r (d.kind + d.idx)}
            <tr
              class={rowClass(d)}
              class:failed={failedRow?.kind === d.kind && failedRow.idx === d.idx}
            >
              <td
                class="rn"
                class:rsel={!!rect && r >= rect.r1 && r <= rect.r2}
                onmousedown={(e) => onRowNumberDown(e, r)}
              >
                {d.kind === "new" ? "+" : deleted.has(d.idx) ? "−" : offset + d.idx + 1}
              </td>
              {#each columns as _col, c (c)}
                {@const v = shownValue(d, c)}
                {@const changed = !!pending(d, c)}
                <td
                  data-r={r}
                  data-c={c}
                  class:sel={inSel(r, c)}
                  class:focus={sel?.fr === r && sel?.fc === c}
                  class:changed
                  class:null={v.kind === "null"}
                  class:dflt={v.kind === "default"}
                  class:num={v.kind === "value" && isNumericType(columnTypes[c] ?? "")}
                  class:clip={d.kind === "row" && clipped.has(d.idx * columns.length + c)}
                  title={v.kind === "value" && v.text.length > 60 ? v.text.slice(0, 2000) : ""}
                  onmousedown={(e) => onCellDown(e, r, c)}
                  onmouseenter={() => onCellEnter(r, c)}
                  ondblclick={() => startEdit()}
                  oncontextmenu={(e) => openMenu(e, r, c)}
                >
                  {#if editing && editing.r === r && editing.c === c}
                    <input
                      class="cell-input"
                      bind:value={editing.text}
                      use:focusInput
                      spellcheck="false"
                      onblur={() => commitEdit()}
                      onkeydown={(e) => {
                        e.stopPropagation();
                        if (e.key === "Enter" && e.shiftKey) {
                          e.preventDefault();
                          const t = editing!.text;
                          editing = null;
                          valueEditor = { text: t, isNull: false };
                        } else if (e.key === "Enter") {
                          e.preventDefault();
                          commitEdit(1);
                        } else if (e.key === "Escape") {
                          e.preventDefault();
                          cancelEdit();
                        } else if (e.key === "Tab") {
                          e.preventDefault();
                          commitEdit();
                          moveFocus(0, e.shiftKey ? -1 : 1, false);
                        }
                      }}
                    />
                  {:else}
                    {v.text}
                  {/if}
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
      {#if display.length === 0}
        <div class="empty">
          {rangeText || "No rows"}{canEdit ? " · press + to add a row" : ""}
        </div>
      {/if}
    </div>
  {:else}
    <div class="empty">Loading…</div>
  {/if}
  <div class="footer">
    {#if pendingCount > 0}
      <span class="pend">
        {plural(pendingCount, "pending change")}: {Object.keys(edits).length} edited, {inserts.length}
        new, {deleted.size} deleted
      </span>
    {/if}
    {#if session?.inTx}
      <span class="pend">Transaction open · {plural(session.pending, "statement")}</span>
    {/if}
    <span class="dbt-spacer"></span>
    {#if rect && (rect.r2 > rect.r1 || rect.c2 > rect.c1)}
      <span class="dbt-muted">
        {(rect.r2 - rect.r1 + 1) * (rect.c2 - rect.c1 + 1)} cells selected
      </span>
    {/if}
    <span class="dbt-muted">
      {database ? `${database} · ` : ""}{schema ? `${schema}.` : ""}{table}
    </span>
  </div>
</div>

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => (menu = null)} />
{/if}

{#if valueEditor}
  <Dialog
    title="Value Editor"
    width={620}
    onclose={() => (valueEditor = null)}
    onsubmit={() => applyValueEditor({ null: false, default: false, text: valueEditor!.text })}
  >
    <!-- svelte-ignore a11y_autofocus -->
    <textarea
      class="dlg-textarea value-text"
      bind:value={valueEditor.text}
      spellcheck="false"
      autofocus
      readonly={!canEdit}
      placeholder={valueEditor.isNull ? "NULL" : ""}
      onkeydown={(e) => {
        if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
          e.preventDefault();
          applyValueEditor({ null: false, default: false, text: valueEditor!.text });
        }
      }}></textarea>
    {#snippet footer()}
      <div class="dlg-footer-start">
        <button
          type="button"
          class="dlg-btn"
          title="Pretty-print JSON"
          onclick={() => {
            try {
              valueEditor!.text = JSON.stringify(JSON.parse(valueEditor!.text), null, 2);
            } catch {
              ide.notify("Not valid JSON");
            }
          }}
        >
          Format JSON
        </button>
        {#if canEdit}
          <button
            type="button"
            class="dlg-btn"
            onclick={() => applyValueEditor({ null: true, default: false, text: "" })}
          >
            Set NULL
          </button>
        {/if}
      </div>
      <button type="button" class="dlg-btn" onclick={() => (valueEditor = null)}>
        {canEdit ? "Cancel" : "Close"}
      </button>
      {#if canEdit}
        <button
          type="button"
          class="dlg-btn primary"
          onclick={() => applyValueEditor({ null: false, default: false, text: valueEditor!.text })}
        >
          Apply
        </button>
      {/if}
    {/snippet}
  </Dialog>
{/if}

{#if preview}
  <Dialog title="Pending Changes" width={720} onclose={() => (preview = null)}>
    <pre class="preview">{preview.join("\n")}</pre>
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => void copy(preview!.join("\n"), "SQL")}>
        Copy
      </button>
      <button type="button" class="dlg-btn" onclick={() => (preview = null)}>Close</button>
      <button
        type="button"
        class="dlg-btn primary"
        onclick={() => {
          preview = null;
          void submit();
        }}
      >
        Submit
      </button>
    {/snippet}
  </Dialog>
{/if}

{#if colFilterOpen}
  {@const col = colFilterOpen.column}
  <DbColumnFilter
    column={col}
    kind={kindOf(col)}
    x={colFilterOpen.x}
    y={colFilterOpen.y}
    current={colFilters[col]}
    fetch={columnValues(col)}
    onApply={(f) => void setColumnFilter(col, f)}
    onClose={() => (colFilterOpen = null)}
  />
{/if}

<style>
  .tv {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
    box-shadow: inset 0 2px 0 var(--conn-color);
  }
  .range {
    color: var(--text-secondary);
    padding: 0 4px;
    white-space: nowrap;
  }
  .where-lbl {
    font-family: var(--font-mono);
    color: var(--text-muted);
    margin-right: 4px;
  }
  .ro {
    color: #e8a33d;
    margin-left: 6px;
  }
  .submit-error {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 10px;
    color: var(--red);
    background: color-mix(in srgb, var(--red) 12%, transparent);
    border-bottom: 1px solid var(--border-subtle);
    white-space: pre-wrap;
  }
  .submit-error span {
    flex: 1;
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
  .grid-wrap {
    flex: 1;
    overflow: auto;
    min-height: 0;
    outline: none;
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
    user-select: none;
    cursor: default;
  }
  .grid th {
    position: sticky;
    top: 0;
    background: var(--bg-surface);
    color: var(--text-bright);
    font-weight: 600;
    z-index: 1;
    padding: 0;
  }
  .funnel {
    position: absolute;
    right: 2px;
    top: 50%;
    transform: translateY(-50%);
    display: inline-flex;
    padding: 2px;
    border: none;
    border-radius: 3px;
    background: var(--bg-surface);
    color: var(--text-muted);
    cursor: var(--cursor-action);
    opacity: 0;
  }
  .grid th:hover .funnel,
  .funnel.active {
    opacity: 1;
  }
  .funnel:hover {
    background: var(--bg-hover);
    color: var(--text-bright);
  }
  .funnel.active {
    color: var(--accent);
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px;
    padding: 3px 8px;
    border-bottom: 1px solid var(--border-subtle);
    color: var(--accent);
  }
  .chip {
    display: inline-flex;
    align-items: center;
    max-width: 420px;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, transparent);
    background: color-mix(in srgb, var(--accent) 12%, transparent);
    border-radius: 10px;
    overflow: hidden;
  }
  .chip-text,
  .chip-x {
    border: none;
    background: transparent;
    color: var(--text-primary);
    font: inherit;
    cursor: var(--cursor-action);
    padding: 1px 4px 1px 8px;
  }
  .chip-text {
    font-family: var(--font-mono);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .chip-x {
    padding: 1px 7px 1px 2px;
    color: var(--text-muted);
  }
  .chip-x:hover {
    color: var(--text-bright);
  }
  .sort-btn {
    display: flex;
    align-items: center;
    width: 100%;
    padding: 3px 22px 3px 10px;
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
  .rn {
    color: var(--text-muted);
    text-align: right !important;
    background: var(--bg-surface);
    position: sticky;
    left: 0;
    cursor: var(--cursor-action) !important;
  }
  .grid th.rn {
    z-index: 2;
    padding: 3px 10px;
  }
  .rn.rsel {
    color: var(--text-bright);
    background: var(--bg-hover);
  }
  .num {
    text-align: right !important;
    color: #d19a66;
  }
  .null,
  .dflt {
    color: var(--text-muted);
    font-style: italic;
  }
  .clip {
    opacity: 0.7;
  }
  td.changed {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
  }
  tr.new td:not(.rn) {
    background: color-mix(in srgb, var(--green) 12%, transparent);
  }
  tr.new td.rn {
    color: var(--green);
  }
  tr.deleted td:not(.rn) {
    background: color-mix(in srgb, var(--red) 12%, transparent);
    text-decoration: line-through;
    color: var(--text-muted);
  }
  tr.deleted td.rn {
    color: var(--red);
  }
  tr.failed td {
    box-shadow:
      inset 0 -1px 0 var(--red),
      inset 0 1px 0 var(--red);
  }
  td.sel {
    background: color-mix(in srgb, var(--accent) 30%, transparent) !important;
  }
  td.focus {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }
  td:has(.cell-input) {
    padding: 0;
  }
  .cell-input {
    width: 100%;
    min-width: 120px;
    box-sizing: border-box;
    padding: 3px 9px;
    border: none;
    outline: 2px solid var(--accent);
    outline-offset: -2px;
    background: var(--bg-input);
    color: var(--text-bright);
    font: inherit;
  }
  .footer {
    display: flex;
    gap: 12px;
    align-items: center;
    padding: 2px 10px;
    border-top: 1px solid var(--border-subtle);
    font-size: 11px;
    flex: none;
  }
  .pend {
    color: var(--accent);
  }
  .value-text {
    width: 100%;
    min-height: 260px;
    font-family: var(--font-mono);
    font-size: 12px;
    box-sizing: border-box;
  }
  .preview {
    margin: 0;
    max-height: 420px;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 11.5px;
    white-space: pre-wrap;
    user-select: text;
  }
</style>
