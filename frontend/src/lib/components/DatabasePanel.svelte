<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import DbConnectionDialog from "./DbConnectionDialog.svelte";
  import { onDestroy, onMount } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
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
  import { qualifiedName, splitStatements, statementAt, toCSV, toJSON } from "../database/sqlSplit";

  let connections = $state<Connection[]>([]);
  let activeId = $state("");
  let schemas = $state<Record<string, SchemaTable[]>>({});
  let schemaErrors = $state<Record<string, string>>({});
  const expandedConns = new SvelteSet<string>();
  const expandedTables = new SvelteSet<string>();
  let loadingSchema = $state("");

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
  const collapsedGroups = new SvelteSet<string>();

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
  const grouped = $derived.by(() => {
    const out: { group: string; items: Connection[] }[] = [];
    const loose = connections.filter((c) => !c.group);
    if (loose.length) out.push({ group: "", items: loose });
    for (const g of groups) out.push({ group: g, items: connections.filter((c) => c.group === g) });
    return out;
  });
  const freshDetected = $derived(detected.filter((d) => !d.exists));
  const CONSOLE_KEY = "scarp.db.console:";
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
    const saved = localStorage.getItem(ACTIVE_KEY) ?? "";
    if (!connections.some((c) => c.id === activeId)) {
      selectConnection(connections.find((c) => c.id === saved)?.id ?? connections[0]?.id ?? "");
    }
  }

  function dialectFor(driver: string) {
    return driver === "mysql" ? MySQL : driver === "sqlite" ? SQLite : PostgreSQL;
  }

  function sqlSchemaFor(id: string): SQLNamespace {
    const ns: Record<string, string[]> = {};
    for (const t of schemas[id] ?? []) {
      const cols = t.columns?.map((c) => c.name) ?? [];
      ns[t.name] = cols;
      if (t.schema && t.schema !== "public" && t.schema !== "main")
        ns[`${t.schema}.${t.name}`] = cols;
    }
    return ns;
  }

  function reconfigureLanguage() {
    const c = active;
    view?.dispatch({
      effects: langCompartment.reconfigure(
        sql({
          dialect: dialectFor(c?.driver ?? ""),
          schema: c ? sqlSchemaFor(c.id) : {},
          upperCaseKeywords: true,
        }),
      ),
    });
  }

  function selectConnection(id: string) {
    activeId = id;
    localStorage.setItem(ACTIVE_KEY, id);
    const text = id ? (localStorage.getItem(CONSOLE_KEY + id) ?? "") : "";
    view?.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text } });
    result = null;
    resultError = "";
    const c = connections.find((x) => x.id === id);
    maxRows = c?.defaultRowLimit || 500;
    reconfigureLanguage();
    if (id && !schemas[id]) void loadSchema(id);
  }

  async function loadSchema(id: string) {
    loadingSchema = id;
    schemaErrors = { ...schemaErrors, [id]: "" };
    try {
      schemas = { ...schemas, [id]: (await DatabaseService.GetSchema(id)) ?? [] };
      expandedConns.add(id);
    } catch (err) {
      const msg = errText(err);
      if (isPasswordRequired(msg)) {
        askPassword(id, () => void loadSchema(id));
        schemaErrors = { ...schemaErrors, [id]: "Password required." };
      } else schemaErrors = { ...schemaErrors, [id]: msg };
    } finally {
      loadingSchema = "";
      if (id === activeId) reconfigureLanguage();
    }
  }

  function toggleConn(id: string) {
    if (expandedConns.has(id)) expandedConns.delete(id);
    else {
      expandedConns.add(id);
      if (!schemas[id]) void loadSchema(id);
    }
    if (id !== activeId) selectConnection(id);
  }

  function toggleTable(key: string) {
    if (expandedTables.has(key)) expandedTables.delete(key);
    else expandedTables.add(key);
  }

  function openTable(c: Connection, t: SchemaTable) {
    if (c.id !== activeId) selectConnection(c.id);
    const q = `SELECT * FROM ${qualifiedName(c.driver, t.schema, t.name)} LIMIT 100;`;
    if (view) {
      const doc = view.state.doc.toString();
      const insert = (doc.trim() ? "\n\n" : "") + q;
      const from = view.state.doc.length;
      view.dispatch({
        changes: { from, insert },
        selection: { anchor: from + insert.length - q.length + 1 },
        scrollIntoView: true,
      });
    }
    void execute(q);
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
    running = id;
    resultError = "";
    lastStatement = statement;
    try {
      if (script) {
        // Run statements one by one; show the last result.
        let last: QueryResult | null = null;
        for (const r of splitStatements(statement)) {
          last = await DatabaseService.RunQuery(
            activeId,
            id,
            statement.slice(r.from, r.to),
            maxRows,
          );
        }
        result = last;
      } else {
        result = await DatabaseService.RunQuery(activeId, id, statement, maxRows);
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

  function isNumericType(t: string): boolean {
    return /int|numeric|decimal|real|double|float|serial|money/.test(t);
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
    await loadConnections();
    const { [saved.id]: _drop, ...rest } = schemas;
    void _drop;
    schemas = rest;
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

  async function disconnect(c: Connection) {
    await DatabaseService.Disconnect(c.id);
    const { [c.id]: _drop, ...rest } = schemas;
    void _drop;
    schemas = rest;
    expandedConns.delete(c.id);
    ide.notify(`Disconnected from ${c.name}`);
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

  function toggleGroup(g: string) {
    if (collapsedGroups.has(g)) collapsedGroups.delete(g);
    else collapsedGroups.add(g);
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
      unlock = null;
      unlockPassword = "";
      retry();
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
      if (activeId === id) activeId = "";
      await loadConnections();
    } catch (err) {
      ide.notify(`Delete failed: ${errText(err)}`);
    }
  }
</script>

<div class="db">
  <aside class="side">
    <div class="side-bar">
      <span class="side-title">Connections</span>
      {#if freshDetected.length > 0}
        <button
          type="button"
          class="icon found"
          title="Database settings found in this project"
          onclick={() => (showDetected = true)}
        >
          ⤓ {freshDetected.length}
        </button>
      {/if}
      <button type="button" class="icon" title="New connection" onclick={() => newConnection()}>
        ＋
      </button>
    </div>
    <div class="tree">
      {#if connections.length === 0}
        <div class="empty">
          No connections yet.
          <button type="button" class="link" onclick={() => newConnection()}>
            Add PostgreSQL, MySQL or SQLite
          </button>
          {#if freshDetected.length > 0}
            <button type="button" class="link" onclick={() => (showDetected = true)}>
              Import {freshDetected.length} found in this project
            </button>
          {/if}
        </div>
      {/if}
      {#each grouped as g (g.group)}
        {#if g.group}
          <button type="button" class="group-row" onclick={() => toggleGroup(g.group)}>
            <span class="caret">{collapsedGroups.has(g.group) ? "▸" : "▾"}</span>
            <span class="group-name">{g.group}</span>
            <span class="muted">{g.items.length}</span>
          </button>
        {/if}
        {#if !collapsedGroups.has(g.group)}
          {#each g.items as c (c.id)}
            {@const color = connColor(c)}
            <div
              class="conn"
              class:sel={c.id === activeId}
              class:grouped={!!g.group}
              style:--conn-color={color || "transparent"}
            >
              <button
                type="button"
                class="conn-main"
                onclick={() => toggleConn(c.id)}
                title={c.driver === "sqlite"
                  ? c.file
                  : `${c.user}@${c.host}:${c.port}/${c.database}`}
              >
                <span class="caret">{expandedConns.has(c.id) ? "▾" : "▸"}</span>
                <span class="drv drv-{c.driver}">
                  {c.driver === "postgres" ? "PG" : c.driver === "mysql" ? "My" : "SL"}
                </span>
                <span class="conn-name">{c.name}</span>
                {#if c.env}<span class="env-tag" style:color>{envInfo(c.env).short}</span>{/if}
                {#if c.ssh?.enabled}<span class="tag" title="Through SSH {c.ssh.host}">
                    SSH
                  </span>{/if}
                {#if c.readOnly}<span class="ro" title="Read-only connection">RO</span>{/if}
              </button>
              <span class="conn-acts">
                <button
                  type="button"
                  class="mini"
                  title="Refresh schema"
                  onclick={() => void loadSchema(c.id)}
                >
                  ⟳
                </button>
                <button type="button" class="mini" title="Edit" onclick={() => editConnection(c)}>
                  ✎
                </button>
                <button
                  type="button"
                  class="mini"
                  title="Duplicate"
                  onclick={() => void duplicateConnection(c)}
                >
                  ⧉
                </button>
                {#if schemas[c.id]}
                  <button
                    type="button"
                    class="mini"
                    title="Disconnect"
                    onclick={() => void disconnect(c)}
                  >
                    ⏏
                  </button>
                {/if}
                <button
                  type="button"
                  class="mini"
                  title="Delete"
                  onclick={() => void deleteConnection(c)}
                >
                  ✕
                </button>
              </span>
            </div>
            {#if expandedConns.has(c.id)}
              {#if loadingSchema === c.id}
                <div class="leaf muted">Loading…</div>
              {:else if schemaErrors[c.id]}
                <div class="leaf err">{schemaErrors[c.id]}</div>
              {:else}
                {#each schemas[c.id] ?? [] as t (`${t.schema}.${t.name}`)}
                  {@const key = `${c.id}:${t.schema}.${t.name}`}
                  <button
                    type="button"
                    class="table-row"
                    onclick={() => toggleTable(key)}
                    ondblclick={() => openTable(c, t)}
                    title="Double-click to query"
                  >
                    <span class="caret">{expandedTables.has(key) ? "▾" : "▸"}</span>
                    <span class="tbl-icon">{t.kind === "view" ? "◇" : "▦"}</span>
                    <span class="tbl-name">
                      {#if t.schema && t.schema !== "public" && t.schema !== "main" && c.driver === "postgres"}<span
                          class="muted"
                        >
                          {t.schema}.
                        </span>{/if}{t.name}
                    </span>
                  </button>
                  {#if expandedTables.has(key)}
                    {#each t.columns ?? [] as col (col.name)}
                      <div class="col-row">
                        <span class="col-key">{col.primaryKey ? "🔑" : ""}</span>
                        <span class="col-name">{col.name}</span>
                        <span class="col-type">{col.type}{col.nullable ? "" : " not null"}</span>
                      </div>
                    {/each}
                  {/if}
                {:else}
                  <div class="leaf muted">No tables.</div>
                {/each}
              {/if}
            {/if}
          {/each}
        {/if}
      {/each}
    </div>
  </aside>

  <section class="main" style:--conn-color={activeColor || "transparent"}>
    {#if active?.env}
      <div class="env-bar" style:background={activeColor}>
        {envInfo(active.env).label.toUpperCase()} · {active.name}
      </div>
    {/if}
    <div class="toolbar">
      <select
        value={activeId}
        onchange={(e) => selectConnection((e.currentTarget as HTMLSelectElement).value)}
      >
        <option value="" disabled>Choose connection…</option>
        {#each connections as c (c.id)}
          <option value={c.id}>{c.env ? `[${envInfo(c.env).short}] ` : ""}{c.name}</option>
        {/each}
      </select>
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
      {#if active?.readOnly}<span class="ro big" title="Statements run in a read-only transaction">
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
          <div class="grid-wrap">
            <table class="grid">
              <thead>
                <tr>
                  <th class="rn">#</th>
                  {#each result.columns ?? [] as col, ci (ci)}
                    <th title={result.columnTypes?.[ci] ?? ""}>
                      {col}<span class="ctype">{result.columnTypes?.[ci] ?? ""}</span>
                    </th>
                  {/each}
                </tr>
              </thead>
              <tbody>
                {#each visibleRows as row, ri (ri)}
                  <tr>
                    <td class="rn">{ri + 1}</td>
                    {#each row as v, ci (ci)}
                      {#if v === null}
                        <td class="null">NULL</td>
                      {:else}
                        <td
                          class:num={isNumericType(result.columnTypes?.[ci] ?? "")}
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
        {/if}
      {:else}
        <div class="empty">
          {#if activeId}
            Write SQL above and press ⌘↵. Double-click a table on the left to preview its rows.
          {:else}
            Add a connection to start.
          {/if}
        </div>
      {/if}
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
  .side-bar,
  .toolbar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 8px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .side-title {
    flex: 1;
    font-weight: 600;
    color: var(--text-secondary);
  }
  .tree {
    flex: 1;
    overflow: auto;
    padding: 2px 0;
  }
  .conn {
    display: flex;
    align-items: center;
  }
  .conn.sel {
    background: var(--bg-active);
  }
  .conn:hover .conn-acts,
  .conn:focus-within .conn-acts {
    display: flex;
  }
  .conn-main,
  .table-row {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    padding: 3px 6px;
  }
  .table-row {
    width: 100%;
    padding-left: 22px;
  }
  .table-row:hover,
  .conn:hover:not(.sel) {
    background: var(--bg-hover);
  }
  .conn-name,
  .tbl-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .conn-acts {
    display: none;
    flex: none;
    padding-right: 4px;
  }
  .mini {
    border: none;
    background: transparent;
    color: var(--text-muted);
    cursor: pointer;
    font-size: 11px;
    padding: 1px 4px;
    border-radius: 3px;
  }
  .mini:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .mini.danger {
    color: var(--red);
  }
  .caret {
    width: 10px;
    color: var(--text-muted);
    flex: none;
  }
  .drv {
    flex: none;
    font-size: 9.5px;
    font-weight: 700;
    padding: 0 4px;
    border-radius: 3px;
    color: #fff;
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
  .tbl-icon {
    color: var(--text-muted);
    flex: none;
  }
  .col-row {
    display: flex;
    gap: 6px;
    padding: 1px 6px 1px 50px;
    font-family: var(--font-mono);
    font-size: 11.5px;
  }
  .col-key {
    width: 14px;
    font-size: 9px;
  }
  .col-type {
    margin-left: auto;
    color: var(--text-muted);
    white-space: nowrap;
  }
  .leaf {
    padding: 3px 8px 3px 30px;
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
  }
  .num {
    text-align: right !important;
    color: #d19a66;
  }
  .null {
    color: var(--text-muted);
    font-style: italic;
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
  .icon {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    font-size: 14px;
    padding: 0 6px;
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
  .conn {
    box-shadow: inset 3px 0 0 var(--conn-color);
  }
  .conn.grouped .conn-main {
    padding-left: 14px;
  }
  .group-row {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    font-weight: 600;
    text-align: left;
    cursor: pointer;
    padding: 4px 6px 2px;
  }
  .group-row:hover {
    color: var(--text-primary);
  }
  .group-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .env-tag,
  .tag {
    flex: none;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.3px;
  }
  .tag {
    color: var(--text-muted);
  }
  .icon.found {
    font-size: 11px;
    color: var(--accent);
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
