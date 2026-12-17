<script lang="ts">
  import { keys } from "../ui/keys";
  import { destructiveReason } from "../database/review";
  // A query console in a tab of the Database tool window: one database session, a database
  // and schema picker, auto-commit or manual transactions, and a result tab for every
  // statement that returns rows plus an Output log for the rest.
  import { onDestroy, onMount, untrack } from "svelte";
  import { Compartment, EditorState } from "@codemirror/state";
  import { EditorView, keymap, lineNumbers, highlightActiveLine } from "@codemirror/view";
  import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
  import { autocompletion, completionKeymap } from "@codemirror/autocomplete";
  import { sql, MySQL, PostgreSQL, SQLite, type SQLNamespace } from "@codemirror/lang-sql";
  import DbGrid from "./DbGrid.svelte";
  import DbIcon from "./DbIcon.svelte";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import { scarpTheme } from "../editor/theme";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type { QueryResult, SessionInfo } from "../../../bindings/scarp/internal/database/models";
  import { connColor, envInfo, isPasswordRequired } from "../database/env";
  import { consoleTextKey, dbStore, errText, type DbTabInfo } from "../database/dbStore.svelte";
  import { splitStatements, statementAt, toCSV, toJSON } from "../database/sqlSplit";
  import "../database/dbui.css";

  interface Props {
    tabId: string;
    info: DbTabInfo;
    active: boolean;
  }
  let { tabId, info, active }: Props = $props();

  interface ResultTab {
    id: number;
    statement: string;
    result: QueryResult;
    filter: string;
  }
  interface OutputLine {
    time: string;
    statement: string;
    message: string;
    ok: boolean;
  }

  const n =
    Number(
      untrack(() => tabId)
        .split(":")
        .pop(),
    ) || 1;
  const conn = $derived(dbStore.conn(info.connId));
  const color = $derived(connColor(conn));

  let database = $state(untrack(() => info.database));
  let schema = $state(untrack(() => info.schema));
  let databases = $state<string[]>([]);
  let schemas = $state<string[]>([]);
  let session = $state<SessionInfo | null>(null);
  let running = $state<string | null>(null);
  let maxRows = $state(500);
  let results = $state<ResultTab[]>([]);
  let output = $state<OutputLine[]>([]);
  let shown = $state<number>(0); // result tab id, 0 = Output
  let resultSeq = 0;
  let editorPct = $state(45);

  let editorHost: HTMLDivElement | undefined = $state();
  let view: EditorView | null = null;
  const lang = new Compartment();
  let lastInbox = untrack(() => info.inboxSeq ?? 0);

  onMount(() => {
    void start();
    view = new EditorView({
      parent: editorHost!,
      state: EditorState.create({
        doc: localStorage.getItem(consoleTextKey(info.connId, n)) ?? "",
        extensions: [
          lineNumbers(),
          highlightActiveLine(),
          history(),
          autocompletion(),
          lang.of(sql()),
          scarpTheme,
          EditorView.lineWrapping,
          keymap.of([
            { key: "Mod-Enter", run: () => (void runCurrent(), true) },
            { key: "Shift-Mod-Enter", run: () => (void runAll(), true) },
            ...completionKeymap,
            ...defaultKeymap,
            ...historyKeymap,
            indentWithTab,
          ]),
          EditorView.updateListener.of((u) => {
            if (u.docChanged)
              localStorage.setItem(consoleTextKey(info.connId, n), u.state.doc.toString());
          }),
          EditorView.theme({
            "&": { height: "100%", fontSize: "12.5px" },
            ".cm-scroller": { fontFamily: "var(--font-mono)" },
          }),
        ],
      }),
    });
    if (info.inbox && lastInbox) appendSQL(info.inbox);
    dbStore.guards.set(tabId, () =>
      session?.inTx
        ? `This console has an open transaction (${session.pending} statement(s)). Closing the tab rolls it back.`
        : "",
    );
  });

  onDestroy(() => {
    dbStore.guards.delete(tabId);
    if (running) void DatabaseService.CancelQuery(running);
    if (session) void DatabaseService.CloseSession(session.id);
    view?.destroy();
  });

  // New SQL sent from the explorer ("Generate SELECT", "Open Console" on a table, …).
  $effect(() => {
    const seq = info.inboxSeq ?? 0;
    if (seq <= lastInbox || !view) return;
    lastInbox = seq;
    untrack(() => {
      if (info.database !== database && info.database) void switchDatabase(info.database);
      if (info.schema !== schema && conn?.driver === "postgres") schema = info.schema;
      if (info.inbox) appendSQL(info.inbox);
    });
  });

  $effect(() => {
    if (active) queueMicrotask(() => view?.focus());
  });

  async function start() {
    await dbStore.ensureLoaded();
    const c = dbStore.conn(info.connId);
    if (!c) return;
    maxRows = c.defaultRowLimit || 500;
    await openSession();
    void loadPickers();
  }

  async function openSession() {
    try {
      session = await DatabaseService.OpenSession(info.connId, database);
    } catch (err) {
      log("", errText(err), false);
    }
    void configureLanguage();
  }

  async function loadPickers() {
    const c = conn;
    if (!c || c.driver === "sqlite") return;
    try {
      const list = (await DatabaseService.ListDatabases(c.id)) ?? [];
      databases = list.filter((d) => !d.system || d.name === database).map((d) => d.name);
      if (!database) database = list.find((d) => d.current)?.name ?? c.database ?? "";
      if (c.driver === "postgres") {
        schemas = ((await DatabaseService.ListSchemas(c.id, database)) ?? []).map((s) => s.name);
      }
    } catch (err) {
      const msg = errText(err);
      if (isPasswordRequired(msg)) dbStore.askPassword(c.id, () => void loadPickers());
    }
  }

  async function switchDatabase(next: string) {
    if (next === database) return;
    if (session?.inTx) {
      ide.notify("Commit or roll back the open transaction before switching the database");
      return;
    }
    if (session) void DatabaseService.CloseSession(session.id);
    session = null;
    database = next;
    dbStore.noteConsoleDatabase(tabId, next);
    schema = "";
    schemas = [];
    await openSession();
    if (conn?.driver === "postgres") {
      try {
        schemas = ((await DatabaseService.ListSchemas(info.connId, database)) ?? []).map(
          (s) => s.name,
        );
      } catch {
        schemas = [];
      }
    }
  }

  function dialect(driver: string) {
    return driver === "mysql" ? MySQL : driver === "sqlite" ? SQLite : PostgreSQL;
  }

  async function configureLanguage() {
    const c = conn;
    if (!c) return;
    let ns: SQLNamespace = {};
    try {
      const tables = await dbStore.loadSchema(c.id, database);
      const out: Record<string, string[]> = {};
      const preferred = schema || "public";
      for (const t of tables) {
        const cols = t.columns?.map((col) => col.name) ?? [];
        if (!t.schema || t.schema === preferred || t.schema === "main" || !out[t.name])
          out[t.name] = cols;
        if (t.schema && t.schema !== "main") out[`${t.schema}.${t.name}`] = cols;
      }
      ns = out;
    } catch {
      /* autocomplete is optional */
    }
    view?.dispatch({
      effects: lang.reconfigure(
        sql({ dialect: dialect(c.driver), schema: ns, upperCaseKeywords: true }),
      ),
    });
  }

  function appendSQL(text: string) {
    if (!view) return;
    const doc = view.state.doc.toString();
    const insert = (doc.trim() ? "\n\n" : "") + text;
    const from = view.state.doc.length;
    view.dispatch({
      changes: { from, insert },
      selection: { anchor: from + insert.length - text.length },
      scrollIntoView: true,
    });
    queueMicrotask(() => view?.focus());
  }

  // ---- running ----

  function log(statement: string, message: string, ok: boolean) {
    const time = new Date().toLocaleTimeString();
    output = [...output.slice(-199), { time, statement, message, ok }];
  }

  async function runCurrent() {
    if (!view) return;
    const sel = view.state.selection.main;
    const doc = view.state.doc.toString();
    let text: string;
    if (!sel.empty) text = doc.slice(sel.from, sel.to);
    else {
      const r = statementAt(doc, sel.head);
      text = r ? doc.slice(r.from, r.to) : "";
    }
    await execute(text);
  }

  async function runAll() {
    if (!view) return;
    await execute(view.state.doc.toString());
  }

  async function execute(text: string) {
    const all = text.trim();
    if (!all || running || !conn) return;
    if (!session) await openSession();
    if (!session) return;
    const statements = splitStatements(all)
      .map((r) => all.slice(r.from, r.to).trim())
      .filter(Boolean);
    if (statements.length === 0) return;
    if (conn.confirmDestructive) {
      for (const st of statements) {
        const reason = await destructiveReason(st, (q) => DatabaseService.ReviewStatement(q));
        if (!reason) continue;
        const ok = await confirmDelete({
          title: "Run Destructive Statement",
          message: reason,
          items: [st.replace(/\s+/g, " ").slice(0, 300)],
          detail:
            conn.env === "production"
              ? "This is a PRODUCTION connection."
              : "This cannot be undone.",
          confirmLabel: "Run",
        });
        if (!ok) return;
      }
    }
    const sid = session.id;
    const qid = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    running = qid;
    results = [];
    let lastRows = 0;
    try {
      for (const st of statements) {
        try {
          const res = await DatabaseService.SessionRun(sid, schema, qid, st, maxRows);
          if (!res?.result) continue;
          session = res.session;
          const r = res.result;
          if (r.kind === "rows") {
            const id = ++resultSeq;
            results = [...results, { id, statement: st, result: r, filter: "" }];
            lastRows = id;
            const count = r.rows?.length ?? 0;
            log(
              st,
              `${count} row${count === 1 ? "" : "s"}${r.truncated ? "+" : ""} in ${r.durationMs} ms`,
              true,
            );
          } else {
            log(
              st,
              `${r.rowsAffected >= 0 ? `${r.rowsAffected} row(s) affected` : "OK"} in ${r.durationMs} ms`,
              true,
            );
          }
        } catch (err) {
          const msg = errText(err);
          log(st, msg, false);
          if (isPasswordRequired(msg)) dbStore.askPassword(info.connId, () => void execute(text));
          lastRows = 0;
          break;
        }
      }
    } finally {
      running = null;
      shown = lastRows;
      if (session) void refreshSession();
    }
  }

  async function refreshSession() {
    if (!session) return;
    try {
      session = await DatabaseService.GetSession(session.id);
    } catch {
      /* keep the last state */
    }
  }

  function cancel() {
    if (running) void DatabaseService.CancelQuery(running);
  }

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
    try {
      session = await DatabaseService.EndTransaction(session.id, commit);
      log("", commit ? "Committed" : "Rolled back", true);
    } catch (err) {
      log("", errText(err), false);
    }
    shown = 0;
  }

  function closeResult(id: number) {
    results = results.filter((r) => r.id !== id);
    if (shown === id) shown = results[results.length - 1]?.id ?? 0;
  }

  async function copy(text: string, what: string) {
    try {
      await navigator.clipboard.writeText(text);
      ide.notify(`${what} copied`);
    } catch {
      ide.notify("Clipboard is not available");
    }
  }

  function startResize(e: MouseEvent) {
    const host = (e.currentTarget as HTMLElement).parentElement!;
    const rect = host.getBoundingClientRect();
    const move = (ev: MouseEvent) => {
      editorPct = Math.min(85, Math.max(12, ((ev.clientY - rect.top) / rect.height) * 100));
    };
    const up = () => {
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", up);
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", up);
  }

  const current = $derived(results.find((r) => r.id === shown) ?? null);
  const currentRows = $derived.by(() => {
    if (!current) return [];
    const rows = (current.result.rows ?? []).map((r) => r ?? []);
    const q = current.filter.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter((r) => r.some((v) => v !== null && v.toLowerCase().includes(q)));
  });
</script>

<div class="console" style:--conn-color={color || "transparent"}>
  {#if conn?.env}
    <div class="dbt-env" style:background={color}>
      {envInfo(conn.env).label.toUpperCase()} · {conn.name}
    </div>
  {/if}
  <div class="dbt-bar">
    {#if running}
      <button
        type="button"
        class="dbt-btn red"
        title="Cancel the running statement"
        onclick={cancel}
      >
        <DbIcon name="stop" />
      </button>
    {:else}
      <button
        type="button"
        class="dbt-btn green"
        title={keys("Run the statement under the cursor or the selection (⌘↵)")}
        disabled={!conn}
        onclick={() => void runCurrent()}
      >
        <DbIcon name="run" />
      </button>
      <button
        type="button"
        class="dbt-btn green"
        title={keys("Run all statements (⇧⌘↵)")}
        disabled={!conn}
        onclick={() => void runAll()}
      >
        <DbIcon name="run-all" />
      </button>
    {/if}
    <span class="dbt-sep"></span>
    <select
      class="dbt-select"
      title="Transaction mode: Auto commits every statement; Manual collects them until Commit"
      value={session?.manual ? "manual" : "auto"}
      disabled={!session || session.inTx}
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
        disabled={!session.inTx || !!running}
        onclick={() => void endTx(true)}
      >
        <DbIcon name="commit" /> Commit
      </button>
      <button
        type="button"
        class="dbt-btn labeled red"
        title="Roll back the transaction"
        disabled={!session.inTx || !!running}
        onclick={() => void endTx(false)}
      >
        <DbIcon name="rollback" /> Rollback
      </button>
      {#if session.inTx}
        <span class="dbt-muted tx">{session.pending} pending</span>
      {/if}
    {/if}
    <span class="dbt-sep"></span>
    {#if conn && conn.driver !== "sqlite"}
      <select
        class="dbt-select"
        title="Database the console runs in"
        value={database}
        disabled={!!running}
        onchange={(e) => void switchDatabase((e.currentTarget as HTMLSelectElement).value)}
      >
        {#if !databases.includes(database)}
          <option value={database}>{database || "default database"}</option>
        {/if}
        {#each databases as d (d)}<option value={d}>{d}</option>{/each}
      </select>
      {#if conn.driver === "postgres"}
        <select
          class="dbt-select"
          title="Schema searched first (search_path)"
          value={schema}
          onchange={(e) => {
            schema = (e.currentTarget as HTMLSelectElement).value;
            void configureLanguage();
          }}
        >
          <option value="">default schema</option>
          {#if schema && !schemas.includes(schema)}<option value={schema}>{schema}</option>{/if}
          {#each schemas as s (s)}<option value={s}>{s}</option>{/each}
        </select>
      {/if}
    {/if}
    <select class="dbt-select" title="Most rows to fetch per result" bind:value={maxRows}>
      {#each [100, 500, 1000, 5000, 10000] as m (m)}<option value={m}>{m} rows</option>{/each}
    </select>
    <span class="dbt-spacer"></span>
    {#if conn?.readOnly}
      <span class="dbt-badge ro" title="Statements run in a read-only transaction">READ-ONLY</span>
    {/if}
    {#if !conn}<span class="dbt-muted">The connection was removed</span>{/if}
  </div>

  <div class="split">
    <div class="editor" style:height="{editorPct}%" bind:this={editorHost}></div>
    <button type="button" class="h-resizer" aria-label="Resize" onmousedown={startResize}></button>
    <div class="results">
      <div class="rtabs" role="tablist">
        <button
          type="button"
          role="tab"
          class="rtab"
          class:active={shown === 0}
          aria-selected={shown === 0}
          onclick={() => (shown = 0)}
        >
          Output
        </button>
        {#each results as r, i (r.id)}
          <div class="rtab" class:active={shown === r.id}>
            <button
              type="button"
              role="tab"
              class="rtab-main"
              aria-selected={shown === r.id}
              title={r.statement}
              onclick={() => (shown = r.id)}
              onauxclick={(e) => {
                if (e.button === 1) closeResult(r.id);
              }}
            >
              Result {results.length > 1 ? i + 1 : ""}
            </button>
            <button type="button" class="rtab-x" title="Close" onclick={() => closeResult(r.id)}>
              ×
            </button>
          </div>
        {/each}
        {#if running}<span class="running"><span class="spinner"></span> Running…</span>{/if}
      </div>
      {#if current}
        {@const r = current.result}
        <div class="status">
          <span class="ok">
            {r.rows?.length ?? 0} row{(r.rows?.length ?? 0) === 1 ? "" : "s"}
          </span>
          {#if r.truncated}<span class="warn">first {r.rows?.length ?? 0} shown</span>{/if}
          <span class="dbt-muted">{r.durationMs} ms</span>
          <span class="dbt-muted stmt" title={current.statement}>
            {current.statement.replace(/\s+/g, " ").slice(0, 100)}
          </span>
          <span class="dbt-spacer"></span>
          <input class="dbt-input filter" placeholder="Filter rows…" bind:value={current.filter} />
          <button
            type="button"
            class="dbt-btn labeled"
            title="Copy the rows as CSV"
            onclick={() => void copy(toCSV(r.columns ?? [], currentRows), "CSV")}
          >
            CSV
          </button>
          <button
            type="button"
            class="dbt-btn labeled"
            title="Copy the rows as JSON"
            onclick={() => void copy(toJSON(r.columns ?? [], currentRows), "JSON")}
          >
            JSON
          </button>
        </div>
        <DbGrid columns={r.columns ?? []} columnTypes={r.columnTypes ?? []} rows={currentRows} />
      {:else}
        <div class="output">
          {#each output as line, i (i)}
            <div class="line" class:bad={!line.ok}>
              <span class="time">{line.time}</span>
              <span class="msg">{line.message}</span>
              {#if line.statement}
                <span class="st" title={line.statement}>
                  {line.statement.replace(/\s+/g, " ").slice(0, 160)}
                </span>
              {/if}
            </div>
          {:else}
            <div class="empty">
              Write SQL above and press {keys("⌘↵")} to run the statement under the cursor, or {keys(
                "⇧⌘↵",
              )} to run them all. Each SELECT gets its own result tab; everything else is logged here.
            </div>
          {/each}
        </div>
      {/if}
    </div>
  </div>
</div>

<style>
  .console {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
    box-shadow: inset 0 2px 0 var(--conn-color);
  }
  .ro {
    color: #e8a33d;
  }
  .tx {
    margin-left: 4px;
  }
  .split {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .editor {
    min-height: 60px;
    overflow: hidden;
    flex: none;
  }
  .h-resizer {
    flex: none;
    height: 5px;
    border: none;
    border-top: 1px solid var(--border-subtle);
    background: transparent;
    cursor: row-resize;
    padding: 0;
  }
  .results {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .rtabs {
    display: flex;
    align-items: stretch;
    gap: 0;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    flex: none;
    overflow-x: auto;
  }
  .rtab {
    display: flex;
    align-items: center;
    border: none;
    border-right: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    padding: 0 10px;
    height: 26px;
    cursor: var(--cursor-action);
    white-space: nowrap;
  }
  div.rtab {
    padding: 0 0 0 10px;
  }
  .rtab.active {
    color: var(--text-bright);
    box-shadow: inset 0 -2px 0 var(--accent);
  }
  .rtab-main {
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: var(--cursor-action);
    padding: 0;
  }
  .rtab-x {
    border: none;
    background: transparent;
    color: var(--text-muted);
    cursor: var(--cursor-action);
    padding: 0 8px;
    font-size: 13px;
  }
  .rtab-x:hover {
    color: var(--text-bright);
  }
  .running {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 10px;
    color: var(--text-muted);
  }
  .status {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 3px 8px;
    border-bottom: 1px solid var(--border-subtle);
    flex: none;
  }
  .stmt {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    min-width: 0;
  }
  .filter {
    width: 180px;
  }
  .ok {
    color: var(--green);
    font-weight: 600;
  }
  .warn {
    color: #e8a33d;
  }
  .output {
    flex: 1;
    overflow: auto;
    padding: 4px 0;
    font-family: var(--font-mono);
    font-size: 12px;
    user-select: text;
  }
  .line {
    display: flex;
    gap: 10px;
    padding: 2px 10px;
    align-items: baseline;
  }
  .line .time {
    color: var(--text-muted);
    flex: none;
  }
  .line .msg {
    color: var(--green);
    flex: none;
    max-width: 60%;
    white-space: pre-wrap;
  }
  .line.bad .msg {
    color: var(--red);
  }
  .line .st {
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .empty {
    padding: 12px;
    color: var(--text-muted);
    font-family: var(--font-ui);
    line-height: 1.6;
  }
  .spinner {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    border: 2px solid var(--text-muted);
    border-top-color: transparent;
    animation: spin 0.8s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
