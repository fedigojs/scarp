<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import DbConnectionDialog from "./DbConnectionDialog.svelte";
  import DbExplorer, { type ConsoleRequest, type OpenTableRequest } from "./DbExplorer.svelte";
  import DbTableView from "./DbTableView.svelte";
  import DbGrid from "./DbGrid.svelte";
  import { onDestroy, onMount } from "svelte";
  import { Compartment, EditorState } from "@codemirror/state";
  import { EditorView, keymap, lineNumbers, highlightActiveLine } from "@codemirror/view";
  import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
  import { autocompletion, completionKeymap } from "@codemirror/autocomplete";
  import { sql, MySQL, PostgreSQL, SQLite, type SQLNamespace } from "@codemirror/lang-sql";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import { scarpTheme } from "../editor/theme";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type {
    Connection,
    DetectedConnection,
    QueryResult,
    SchemaTable,
  } from "../../../bindings/scarp/internal/database/models";
  import { connColor, envInfo, isPasswordRequired } from "../database/env";
  import { splitStatements, statementAt, toCSV, toJSON } from "../database/sqlSplit";

  interface TableTab {
    key: string;
    conn: Connection;
    database: string;
    schema: string;
    table: string;
    kind: string;
    keyColumns: string[];
  }
  interface Target {
    database: string;
    schema: string;
  }

  let connections = $state<Connection[]>([]);
  let activeId = $state("");
  // Tables and columns per connection and database, for autocomplete.
  let completion = $state<Record<string, SchemaTable[]>>({});

  // Where console statements run, per connection; the toolbar pickers list the choices.
  let target = $state<Target>({ database: "", schema: "" });
  let targetDbs = $state<string[]>([]);
  let targetSchemas = $state<string[]>([]);

  // Main area: the console or an opened table.
  let tabs = $state<TableTab[]>([]);
  let activeTab = $state("console");
  let explorer: ReturnType<typeof DbExplorer> | undefined = $state();

  let running = $state<string | null>(null);
  let result = $state<QueryResult | null>(null);
  let resultError = $state("");
  let lastStatement = $state("");
  let maxRows = $state(500);
  let filter = $state("");

  // Connection dialog: the connection being edited, or a new one (with optional prefill).
  let dialog = $state<{
    initial: Connection | null;
    prefill: { conn: Partial<Connection>; password?: string } | null;
  } | null>(null);
  // "Ask on first connect" password prompt; retry runs once the password is accepted.
  let unlock = $state<{ conn: Connection; retry: () => void } | null>(null);
  let unlockPassword = $state("");
  let unlockError = $state("");
  let unlockBusy = $state(false);
  // Destructive statement confirmation.
  let confirmRun = $state<{ reason: string; run: () => void } | null>(null);
  // Connections found in the project's .env / compose files.
  let detected = $state<DetectedConnection[]>([]);
  let showDetected = $state(false);

  let editorHost: HTMLDivElement | undefined = $state();
  let view: EditorView | null = null;
  const langCompartment = new Compartment();

  const active = $derived(connections.find((c) => c.id === activeId) ?? null);
  const activeColor = $derived(connColor(active));
  const groups = $derived(
    [...new Set(connections.map((c) => c.group).filter((g) => g))].sort((a, b) =>
      a.localeCompare(b),
    ),
  );
  const freshDetected = $derived(detected.filter((d) => !d.exists));
  const CONSOLE_KEY = "scarp.db.console:";
  const TARGET_KEY = "scarp.db.target:";
  const ACTIVE_KEY = "scarp.db.active";

  onMount(() => {
    void loadConnections();
    view = new EditorView({
      parent: editorHost!,
      state: EditorState.create({
        doc: "",
        extensions: [
          lineNumbers(),
          highlightActiveLine(),
          history(),
          autocompletion(),
          langCompartment.of(sql()),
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
            if (u.docChanged && activeId) {
              localStorage.setItem(CONSOLE_KEY + activeId, u.state.doc.toString());
            }
          }),
          EditorView.theme({
            "&": { height: "100%", fontSize: "12.5px" },
            ".cm-scroller": { fontFamily: "var(--font-mono)" },
          }),
        ],
      }),
    });
  });

  onDestroy(() => {
    if (running) void DatabaseService.CancelQuery(running);
    view?.destroy();
  });

  function errText(err: unknown): string {
    return String((err as { message?: string })?.message ?? err).replace(/^Error:\s*/, "");
  }

  async function loadConnections() {
    try {
      connections = (await DatabaseService.ListConnections()) ?? [];
    } catch (err) {
      ide.notify(`Database connections: ${errText(err)}`);
      connections = [];
    }
    void detectProject();
    tabs = tabs
      .map((t) => ({ ...t, conn: connections.find((c) => c.id === t.conn.id) ?? t.conn }))
      .filter((t) => connections.some((c) => c.id === t.conn.id));
    if (!tabs.some((t) => t.key === activeTab)) activeTab = "console";
    const saved = localStorage.getItem(ACTIVE_KEY) ?? "";
    if (!connections.some((c) => c.id === activeId)) {
      selectConnection(connections.find((c) => c.id === saved)?.id ?? connections[0]?.id ?? "");
    }
  }

  function dialectFor(driver: string) {
    return driver === "mysql" ? MySQL : driver === "sqlite" ? SQLite : PostgreSQL;
  }

  const completionKey = (id: string, db: string) => `${id}\u0001${db}`;

  function sqlSchemaFor(id: string, db: string): SQLNamespace {
    const ns: Record<string, string[]> = {};
    const preferred = target.schema || "public";
    for (const t of completion[completionKey(id, db)] ?? []) {
      const cols = t.columns?.map((c) => c.name) ?? [];
      if (!t.schema || t.schema === preferred || t.schema === "main" || !ns[t.name])
        ns[t.name] = cols;
      if (t.schema && t.schema !== "main") ns[`${t.schema}.${t.name}`] = cols;
    }
    return ns;
  }

  function reconfigureLanguage() {
    const c = active;
    view?.dispatch({
      effects: langCompartment.reconfigure(
        sql({
          dialect: dialectFor(c?.driver ?? ""),
          schema: c ? sqlSchemaFor(c.id, target.database) : {},
          upperCaseKeywords: true,
        }),
      ),
    });
  }

  async function loadCompletion(id: string, db: string) {
    const key = completionKey(id, db);
    if (completion[key]) return reconfigureLanguage();
    try {
      completion = { ...completion, [key]: (await DatabaseService.GetSchemaIn(id, db)) ?? [] };
    } catch {
      /* autocomplete is optional; errors show when the user runs something */
    }
    if (id === activeId) reconfigureLanguage();
  }

  function selectConnection(id: string) {
    if (id === activeId && id) return;
    activeId = id;
    localStorage.setItem(ACTIVE_KEY, id);
    const text = id ? (localStorage.getItem(CONSOLE_KEY + id) ?? "") : "";
    view?.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text } });
    result = null;
    resultError = "";
    const c = connections.find((x) => x.id === id);
    maxRows = c?.defaultRowLimit || 500;
    let t: Target = { database: "", schema: "" };
    try {
      t = { ...t, ...JSON.parse(localStorage.getItem(TARGET_KEY + id) ?? "{}") };
    } catch {
      /* keep the default target */
    }
    target = t;
    targetDbs = [];
    targetSchemas = [];
    reconfigureLanguage();
    if (c) void loadTargets(c);
  }

  /** Fill the database and schema pickers; quiet on errors (the console shows them). */
  async function loadTargets(c: Connection) {
    if (c.driver === "sqlite") return void loadCompletion(c.id, "");
    try {
      const list = (await DatabaseService.ListDatabases(c.id)) ?? [];
      if (c.id !== activeId) return;
      targetDbs = list.filter((d) => !d.system || d.name === target.database).map((d) => d.name);
      if (!target.database) {
        target.database = list.find((d) => d.current)?.name ?? c.database ?? "";
      }
      if (c.driver === "postgres") await loadTargetSchemas(c);
    } catch {
      /* not connected yet */
    }
    void loadCompletion(c.id, target.database);
  }

  async function loadTargetSchemas(c: Connection) {
    try {
      const list = (await DatabaseService.ListSchemas(c.id, target.database)) ?? [];
      if (c.id === activeId) targetSchemas = list.map((s) => s.name);
    } catch {
      targetSchemas = [];
    }
  }

  /** Close what pointed at databases that were just dropped. */
  function databasesDropped(c: Connection, names: string[]) {
    tabs = tabs.filter((t) => !(t.conn.id === c.id && names.includes(t.database)));
    if (!tabs.some((t) => t.key === activeTab)) activeTab = "console";
    if (c.id === activeId) {
      targetDbs = targetDbs.filter((d) => !names.includes(d));
      if (names.includes(target.database)) setTarget({ database: "", schema: "" });
      return;
    }
    try {
      const saved = JSON.parse(localStorage.getItem(TARGET_KEY + c.id) ?? "{}") as Target;
      if (names.includes(saved.database)) localStorage.removeItem(TARGET_KEY + c.id);
    } catch {
      /* nothing saved */
    }
  }

  function setTarget(next: Partial<Target>) {
    const c = active;
    if (!c) return;
    const dbChanged = next.database !== undefined && next.database !== target.database;
    target = {
      ...target,
      ...next,
      ...(dbChanged && next.schema === undefined ? { schema: "" } : {}),
    };
    localStorage.setItem(TARGET_KEY + c.id, JSON.stringify(target));
    if (dbChanged) {
      targetSchemas = [];
      if (c.driver === "postgres") void loadTargetSchemas(c);
      void loadCompletion(c.id, target.database);
    } else reconfigureLanguage();
  }

  // ---- explorer requests ----

  function openConsole(r: ConsoleRequest) {
    if (r.conn.id !== activeId) selectConnection(r.conn.id);
    if (r.conn.driver !== "sqlite") {
      setTarget({ database: r.database, schema: r.schema });
      if (r.database && !targetDbs.includes(r.database)) targetDbs = [...targetDbs, r.database];
      if (r.schema && !targetSchemas.includes(r.schema))
        targetSchemas = [...targetSchemas, r.schema];
    }
    activeTab = "console";
    if (r.sql && view) {
      const doc = view.state.doc.toString();
      const insert = (doc.trim() ? "\n\n" : "") + r.sql;
      const from = view.state.doc.length;
      view.dispatch({
        changes: { from, insert },
        selection: { anchor: from + insert.length - r.sql.length },
        scrollIntoView: true,
      });
    }
    queueMicrotask(() => view?.focus());
  }

  function openTable(r: OpenTableRequest) {
    const key = [r.conn.id, r.database, r.schema, r.table].join("\u0001");
    if (!tabs.some((t) => t.key === key)) tabs = [...tabs, { key, ...r }];
    activeTab = key;
  }

  function closeTab(key: string) {
    const i = tabs.findIndex((t) => t.key === key);
    tabs = tabs.filter((t) => t.key !== key);
    if (activeTab === key) activeTab = tabs[Math.min(i, tabs.length - 1)]?.key ?? "console";
  }

  function tabLabel(t: TableTab): string {
    const where = t.conn.driver === "postgres" && t.schema !== "public" ? `${t.schema}.` : "";
    return where + t.table;
  }

  // ---- console ----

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
    await execute(view.state.doc.toString(), true);
  }

  async function execute(text: string, script = false, confirmed = false) {
    const statement = text.trim();
    if (!statement || !activeId || running) return;
    if (!confirmed && active?.confirmDestructive) {
      let reason = "";
      try {
        reason = await DatabaseService.ReviewStatement(statement);
      } catch {
        /* run without the check rather than block the console */
      }
      if (reason) {
        confirmRun = { reason, run: () => void execute(text, script, true) };
        return;
      }
    }
    const id = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    const where = { database: target.database, schema: target.schema };
    running = id;
    resultError = "";
    lastStatement = statement;
    try {
      if (script) {
        // Run statements one by one; show the last result.
        let last: QueryResult | null = null;
        for (const r of splitStatements(statement)) {
          last = await DatabaseService.RunQueryIn(
            activeId,
            where,
            id,
            statement.slice(r.from, r.to),
            maxRows,
          );
        }
        result = last;
      } else {
        result = await DatabaseService.RunQueryIn(activeId, where, id, statement, maxRows);
      }
      filter = "";
    } catch (err) {
      resultError = errText(err);
      result = null;
      if (isPasswordRequired(resultError)) {
        askPassword(activeId, () => void execute(text, script, true));
      }
    } finally {
      running = null;
    }
  }

  function cancel() {
    if (running) void DatabaseService.CancelQuery(running);
  }

  const visibleRows = $derived.by(() => {
    const rows = (result?.rows ?? []).map((r) => r ?? []);
    const q = filter.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter((r) => r.some((v) => v !== null && v.toLowerCase().includes(q)));
  });

  async function copy(text: string, what: string) {
    try {
      await navigator.clipboard.writeText(text);
      ide.notify(`${what} copied`);
    } catch {
      ide.notify("Clipboard is not available");
    }
  }

  // ---- connection dialog ----

  function newConnection(prefill: { conn: Partial<Connection>; password?: string } | null = null) {
    dialog = { initial: null, prefill };
  }

  function editConnection(c: Connection) {
    dialog = { initial: c, prefill: null };
  }

  async function onSaved(saved: Connection) {
    dialog = null;
    const prefix = saved.id + "\u0001";
    completion = Object.fromEntries(
      Object.entries(completion).filter(([key]) => !key.startsWith(prefix)),
    );
    await loadConnections();
    const fresh = connections.find((c) => c.id === saved.id);
    if (fresh) explorer?.refreshConnection(fresh);
    activeId = "";
    selectConnection(saved.id);
    void detectProject();
  }

  async function duplicateConnection(c: Connection) {
    try {
      const copy = await DatabaseService.DuplicateConnection(c.id);
      await loadConnections();
      if (copy) editConnection(copy);
    } catch (err) {
      ide.notify(`Duplicate failed: ${errText(err)}`);
    }
  }

  async function detectProject() {
    const root = ide.activeProjectRoot;
    if (!root) {
      detected = [];
      return;
    }
    try {
      detected = (await DatabaseService.DetectProjectConnections(root)) ?? [];
    } catch {
      detected = [];
    }
  }

  function addDetected(d: DetectedConnection) {
    showDetected = false;
    const { password, source: _s, exists: _e, ...conn } = d;
    void _s;
    void _e;
    newConnection({ conn, password });
  }

  // ---- "ask on first connect" passwords ----

  function askPassword(id: string, retry: () => void) {
    const conn = connections.find((c) => c.id === id);
    if (!conn || unlock) return;
    unlockPassword = "";
    unlockError = "";
    unlock = { conn, retry };
  }

  async function submitUnlock() {
    if (!unlock) return;
    unlockBusy = true;
    unlockError = "";
    try {
      await DatabaseService.Unlock(unlock.conn.id, unlockPassword);
      const retry = unlock.retry;
      const c = unlock.conn;
      unlock = null;
      unlockPassword = "";
      retry();
      if (c.id === activeId) void loadTargets(c);
    } catch (err) {
      unlockError = errText(err);
    } finally {
      unlockBusy = false;
    }
  }

  async function deleteConnection(c: Connection) {
    const id = c.id;
    const ok = await confirmDelete({
      title: "Delete Connection",
      message:
        "Delete this database connection? Its saved passwords and console text are removed too. The database itself is not touched.",
      items: [c.name || id],
    });
    if (!ok) return;
    try {
      await DatabaseService.DeleteConnection(id);
      localStorage.removeItem(CONSOLE_KEY + id);
      localStorage.removeItem(TARGET_KEY + id);
      if (activeId === id) activeId = "";
      await loadConnections();
    } catch (err) {
      ide.notify(`Delete failed: ${errText(err)}`);
    }
  }
</script>

<div class="db">
  <aside class="side">
    <DbExplorer
      bind:this={explorer}
      {connections}
      {activeId}
      foundCount={freshDetected.length}
      onshowfound={() => (showDetected = true)}
      onselect={selectConnection}
      onedit={editConnection}
      onduplicate={(c) => void duplicateConnection(c)}
      ondelete={(c) => void deleteConnection(c)}
      onnew={() => newConnection()}
      onchanged={() => void loadConnections()}
      onopentable={openTable}
      onconsole={openConsole}
      onpasswordrequired={askPassword}
      ondropped={databasesDropped}
    />
  </aside>

  <section class="main" style:--conn-color={activeColor || "transparent"}>
    {#if active?.env}
      <div class="env-bar" style:background={activeColor}>
        {envInfo(active.env).label.toUpperCase()} · {active.name}
      </div>
    {/if}
    <div class="tabs" role="tablist">
      <button
        type="button"
        role="tab"
        class="tab"
        class:active={activeTab === "console"}
        aria-selected={activeTab === "console"}
        onclick={() => (activeTab = "console")}
      >
        <span class="tab-ico">▤</span> Console
      </button>
      {#each tabs as t (t.key)}
        <div
          class="tab"
          class:active={activeTab === t.key}
          style:--tab-color={connColor(t.conn) || "transparent"}
        >
          <button
            type="button"
            role="tab"
            class="tab-main"
            aria-selected={activeTab === t.key}
            title="{t.conn.name} · {t.database ? t.database + ' · ' : ''}{t.schema}.{t.table}"
            onclick={() => (activeTab = t.key)}
            onauxclick={(e) => {
              if (e.button === 1) closeTab(t.key);
            }}
          >
            <span class="tab-ico">{t.kind === "table" ? "▦" : "◇"}</span>{tabLabel(t)}
          </button>
          <button type="button" class="tab-x" title="Close" onclick={() => closeTab(t.key)}>
            ×
          </button>
        </div>
      {/each}
    </div>
    {#each tabs as t (t.key)}
      {#if activeTab === t.key}
        <div class="table-pane">
          <DbTableView
            conn={t.conn}
            database={t.database}
            schema={t.schema}
            table={t.table}
            keyColumns={t.keyColumns}
            onconsole={(q) =>
              openConsole({
                conn: t.conn,
                database: t.database,
                schema: t.conn.driver === "postgres" ? t.schema : "",
                sql: q,
              })}
            onpasswordrequired={(retry) => askPassword(t.conn.id, retry)}
          />
        </div>
      {/if}
    {/each}
    <div class="console" class:hidden={activeTab !== "console"}>
      <div class="toolbar">
        <select
          value={activeId}
          title="Connection"
          onchange={(e) => selectConnection((e.currentTarget as HTMLSelectElement).value)}
        >
          <option value="" disabled>Choose connection…</option>
          {#each connections as c (c.id)}
            <option value={c.id}>{c.env ? `[${envInfo(c.env).short}] ` : ""}{c.name}</option>
          {/each}
        </select>
        {#if active && active.driver !== "sqlite"}
          <select
            value={target.database}
            title="Database the console runs in"
            onchange={(e) => setTarget({ database: (e.currentTarget as HTMLSelectElement).value })}
          >
            {#if !targetDbs.includes(target.database)}
              <option value={target.database}>{target.database || "default database"}</option>
            {/if}
            {#each targetDbs as d (d)}<option value={d}>{d}</option>{/each}
          </select>
          {#if active.driver === "postgres"}
            <select
              value={target.schema}
              title="Schema searched first (search_path)"
              onchange={(e) => setTarget({ schema: (e.currentTarget as HTMLSelectElement).value })}
            >
              <option value="">default schema</option>
              {#if target.schema && !targetSchemas.includes(target.schema)}
                <option value={target.schema}>{target.schema}</option>
              {/if}
              {#each targetSchemas as s (s)}<option value={s}>{s}</option>{/each}
            </select>
          {/if}
        {/if}
        {#if running}
          <button type="button" class="btn danger" onclick={cancel}>■ Cancel</button>
        {:else}
          <button
            type="button"
            class="btn run"
            disabled={!activeId}
            onclick={() => void runCurrent()}
            title="Run statement under cursor or selection (⌘↵)"
          >
            ▶ Run
          </button>
          <button
            type="button"
            class="btn"
            disabled={!activeId}
            onclick={() => void runAll()}
            title="Run all statements (⇧⌘↵)"
          >
            Run all
          </button>
        {/if}
        <label class="rows-sel">
          Max rows
          <select bind:value={maxRows}>
            {#each [100, 500, 1000, 5000, 10000] as n (n)}
              <option value={n}>{n}</option>
            {/each}
          </select>
        </label>
        {#if active?.readOnly}<span
            class="ro big"
            title="Statements run in a read-only transaction"
          >
            READ-ONLY
          </span>{/if}
      </div>
      <div class="editor" bind:this={editorHost}></div>
      <div class="results">
        {#if running}
          <div class="status"><span class="spinner"></span> Running…</div>
        {:else if resultError}
          <pre class="error">{resultError}</pre>
        {:else if result}
          <div class="status">
            {#if result.kind === "rows"}
              <span class="ok">
                {result.rows?.length ?? 0} row{(result.rows?.length ?? 0) === 1 ? "" : "s"}
              </span>
              {#if result.truncated}<span class="warn">first {maxRows} shown</span>{/if}
            {:else}
              <span class="ok">
                {result.rowsAffected >= 0 ? `${result.rowsAffected} row(s) affected` : "OK"}
              </span>
            {/if}
            <span class="muted">{result.durationMs} ms</span>
            <span class="muted stmt" title={lastStatement}>
              {lastStatement.replace(/\s+/g, " ").slice(0, 80)}
            </span>
            <span class="spacer"></span>
            {#if result.kind === "rows" && (result.rows?.length ?? 0) > 0}
              <input class="filter" placeholder="Filter rows…" bind:value={filter} />
              <button
                type="button"
                class="link"
                onclick={() => void copy(toCSV(result!.columns ?? [], visibleRows), "CSV")}
              >
                CSV
              </button>
              <button
                type="button"
                class="link"
                onclick={() => void copy(toJSON(result!.columns ?? [], visibleRows), "JSON")}
              >
                JSON
              </button>
            {/if}
          </div>
          {#if result.kind === "rows"}
            <DbGrid
              columns={result.columns ?? []}
              columnTypes={result.columnTypes ?? []}
              rows={visibleRows}
            />
          {/if}
        {:else}
          <div class="empty">
            {#if activeId}
              Write SQL above and press ⌘↵. Double-click a table on the left to open its data;
              right-click for more.
            {:else}
              Add a connection to start.
            {/if}
          </div>
        {/if}
      </div>
    </div>
  </section>

  {#if dialog}
    <DbConnectionDialog
      initial={dialog.initial}
      prefill={dialog.prefill}
      {groups}
      onclose={() => (dialog = null)}
      onsaved={(c) => void onSaved(c)}
    />
  {/if}

  {#if unlock}
    <Dialog
      title="Password for {unlock.conn.name}"
      width={400}
      closeOnBackdrop={false}
      onclose={() => (unlock = null)}
      onsubmit={() => void submitUnlock()}
    >
      <div class="dlg-form">
        <label class="dlg-label" for="db-unlock">Password</label>
        <div class="dlg-field">
          <!-- svelte-ignore a11y_autofocus -->
          <input
            id="db-unlock"
            class="dlg-input"
            type="password"
            bind:value={unlockPassword}
            autocomplete="off"
            autofocus
            onkeydown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                void submitUnlock();
              }
            }}
          />
          <span class="dlg-hint">
            {unlock.conn.user}@{unlock.conn.host}. Kept in memory until Scarp quits.
          </span>
          {#if unlockError}<span class="dlg-hint err">{unlockError}</span>{/if}
        </div>
      </div>
      {#snippet footer()}
        <button type="button" class="dlg-btn" onclick={() => (unlock = null)}>Cancel</button>
        <button
          type="button"
          class="dlg-btn primary"
          disabled={unlockBusy}
          onclick={() => void submitUnlock()}
        >
          Connect
        </button>
      {/snippet}
    </Dialog>
  {/if}

  {#if confirmRun}
    <Dialog
      title="Run destructive statement?"
      width={440}
      role="alertdialog"
      onclose={() => (confirmRun = null)}
    >
      <p class="confirm-text">
        <b>{confirmRun.reason}</b><br />
        Connection: <span style:color={activeColor}>{active?.name}</span>
        {#if active?.env}({envInfo(active.env).label}){/if}
      </p>
      {#snippet footer()}
        <button type="button" class="dlg-btn" onclick={() => (confirmRun = null)}>Cancel</button>
        <button
          type="button"
          class="dlg-btn danger"
          onclick={() => {
            const run = confirmRun?.run;
            confirmRun = null;
            run?.();
          }}
        >
          Run anyway
        </button>
      {/snippet}
    </Dialog>
  {/if}

  {#if showDetected}
    <Dialog title="Found in this project" width={560} flush onclose={() => (showDetected = false)}>
      <div class="dlg-rows detected">
        {#each detected as d (d.source + d.database + d.port)}
          <div class="dlg-rowline">
            <span class="drv drv-{d.driver}">
              {d.driver === "postgres" ? "PG" : d.driver === "mysql" ? "My" : "SL"}
            </span>
            <span class="det-main">
              <span class="mono">
                {d.driver === "sqlite" ? d.file : `${d.user}@${d.host}:${d.port}/${d.database}`}
              </span>
              <span class="muted">{d.source}</span>
            </span>
            {#if d.exists}
              <span class="dlg-tag">Added</span>
            {:else}
              <button type="button" class="dlg-btn small" onclick={() => addDetected(d)}>
                Add…
              </button>
            {/if}
          </div>
        {:else}
          <div class="dlg-empty">No database settings found in .env or Compose files.</div>
        {/each}
      </div>
    </Dialog>
  {/if}
</div>

<style>
  .db {
    display: flex;
    height: 100%;
    min-height: 0;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
    position: relative;
  }
  .side {
    width: 260px;
    min-width: 200px;
    display: flex;
    flex-direction: column;
    border-right: 1px solid var(--border-subtle);
  }
  .toolbar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 8px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .drv {
    flex: none;
    font-size: 9.5px;
    font-weight: 700;
    padding: 0 4px;
    border-radius: 3px;
    color: #fff;
  }
  .ro {
    font-size: 9.5px;
    font-weight: 700;
    color: #e8a33d;
    border: 1px solid currentColor;
    border-radius: 3px;
    padding: 0 3px;
  }
  .ro.big {
    margin-left: auto;
    font-size: 10.5px;
    padding: 1px 6px;
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .toolbar select,
  .filter {
    background: var(--bg-editor);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 3px 6px;
  }
  .rows-sel {
    display: flex;
    gap: 6px;
    align-items: center;
    color: var(--text-muted);
  }
  .editor {
    height: 38%;
    min-height: 80px;
    border-bottom: 1px solid var(--border-subtle);
    overflow: hidden;
  }
  .results {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .status {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 5px 10px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .stmt {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    min-width: 0;
  }
  .spacer {
    flex: 1;
  }
  .ok {
    color: var(--green);
    font-weight: 600;
  }
  .warn {
    color: #e8a33d;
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
    line-height: 1.6;
  }
  .muted {
    color: var(--text-muted);
  }
  .err {
    color: var(--red);
  }
  .link {
    border: none;
    background: transparent;
    color: var(--accent-text, var(--accent));
    cursor: pointer;
    font: inherit;
    padding: 0;
  }
  .btn {
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font: inherit;
    padding: 3px 10px;
    border-radius: 4px;
    cursor: pointer;
  }
  .btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .btn.run {
    color: var(--green);
    font-weight: 600;
  }
  .btn.danger {
    color: var(--red);
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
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
  .env-bar {
    flex: none;
    padding: 2px 10px;
    font-size: 10.5px;
    font-weight: 700;
    letter-spacing: 0.5px;
    color: #fff;
  }
  .main {
    box-shadow: inset 0 2px 0 var(--conn-color);
  }
  .confirm-text {
    margin: 0;
    line-height: 1.6;
  }
  .detected {
    max-height: 360px;
  }
  .det-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    line-height: 1.3;
  }
  .det-main > span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .detected .dlg-rowline {
    height: 40px;
  }
  .mono {
    font-family: var(--font-mono);
  }
  .drv-postgres {
    background: #336791;
  }
  .drv-mysql {
    background: #c27c0e;
  }
  .drv-sqlite {
    background: #4a7a9c;
  }
  .tabs {
    display: flex;
    align-items: stretch;
    gap: 0;
    min-height: 27px;
    border-bottom: 1px solid var(--border-subtle);
    overflow-x: auto;
    flex: none;
  }
  .tab {
    display: flex;
    align-items: center;
    gap: 5px;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    padding: 0 10px;
    cursor: pointer;
    border-right: 1px solid var(--border-subtle);
    box-shadow: inset 0 2px 0 var(--tab-color, transparent);
    white-space: nowrap;
  }
  div.tab {
    padding: 0 2px 0 0;
    cursor: default;
  }
  .tab.active {
    background: var(--bg-active);
    color: var(--text-bright);
  }
  .tab-main {
    display: flex;
    align-items: center;
    gap: 5px;
    height: 100%;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    padding: 0 4px 0 10px;
    cursor: pointer;
  }
  .tab-ico {
    color: var(--text-muted);
    font-size: 11px;
  }
  .tab-x {
    border: none;
    background: transparent;
    color: var(--text-muted);
    cursor: pointer;
    font-size: 13px;
    padding: 0 4px;
    border-radius: 3px;
  }
  .tab-x:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .console,
  .table-pane {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .console.hidden {
    display: none;
  }

  /* Narrow tool window (left/right dock, small float): connections above, query below. */
  @container toolwin (max-width: 640px) {
    .db {
      flex-direction: column;
    }
    .side {
      width: 100%;
      min-width: 0;
      height: 38%;
      min-height: 90px;
      max-height: 80%;
      flex: none;
      resize: vertical;
      overflow: hidden;
      border-right: none;
      border-bottom: 1px solid var(--border-subtle);
    }
    .main {
      min-height: 0;
    }
  }
</style>
