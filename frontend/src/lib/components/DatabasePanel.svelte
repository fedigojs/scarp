<script lang="ts">
  // The Database tool window: the connection tree on the left, console and table tabs on
  // the right. Every tab stays mounted while another one is shown.
  import Dialog from "../ui/Dialog.svelte";
  import DbConnectionDialog from "./DbConnectionDialog.svelte";
  import DbExplorer from "./DbExplorer.svelte";
  import DbConsoleTab from "./DbConsoleTab.svelte";
  import DbTableView from "./DbTableView.svelte";
  import DbIcon from "./DbIcon.svelte";
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type {
    Connection,
    DetectedConnection,
  } from "../../../bindings/scarp/internal/database/models";
  import { consoleTextKey, dbStore, errText } from "../database/dbStore.svelte";
  import { connColor } from "../database/env";

  let activeId = $state("");
  let explorer: ReturnType<typeof DbExplorer> | undefined = $state();

  // Connection dialog: the connection being edited, or a new one (with optional prefill).
  let dialog = $state<{
    initial: Connection | null;
    prefill: { conn: Partial<Connection>; password?: string } | null;
  } | null>(null);
  // Connections found in the project's .env / compose files.
  let detected = $state<DetectedConnection[]>([]);
  let showDetected = $state(false);

  const connections = $derived(dbStore.connections);
  const groups = $derived(
    [...new Set(connections.map((c) => c.group).filter((g) => g))].sort((a, b) =>
      a.localeCompare(b),
    ),
  );
  const freshDetected = $derived(detected.filter((d) => !d.exists));
  const ACTIVE_KEY = "scarp.db.active";
  const SIDE_KEY = "scarp.db.sideWidth";
  let sideWidth = $state(Number(localStorage.getItem(SIDE_KEY)) || 280);

  // "Ask on first connect" password prompt.
  let password = $state("");
  let unlockError = $state("");
  let unlockBusy = $state(false);

  async function submitUnlock() {
    const u = dbStore.unlock;
    if (!u) return;
    unlockBusy = true;
    unlockError = "";
    try {
      await DatabaseService.Unlock(u.conn.id, password);
      dbStore.unlock = null;
      password = "";
      u.retry();
    } catch (err) {
      unlockError = errText(err);
    } finally {
      unlockBusy = false;
    }
  }

  function closeUnlock() {
    dbStore.unlock = null;
    password = "";
    unlockError = "";
  }

  function startResize(e: MouseEvent) {
    const startX = e.clientX;
    const start = sideWidth;
    const move = (ev: MouseEvent) => {
      sideWidth = Math.min(700, Math.max(180, start + ev.clientX - startX));
    };
    const up = () => {
      localStorage.setItem(SIDE_KEY, String(sideWidth));
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", up);
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", up);
  }

  onMount(() => void loadConnections());

  async function loadConnections() {
    await dbStore.loadConnections();
    void detectProject();
    if (!connections.some((c) => c.id === activeId)) {
      const saved = localStorage.getItem(ACTIVE_KEY) ?? "";
      selectConnection(connections.find((c) => c.id === saved)?.id ?? connections[0]?.id ?? "");
    }
  }

  function selectConnection(id: string) {
    activeId = id;
    localStorage.setItem(ACTIVE_KEY, id);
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
    dbStore.forgetSchema(saved.id);
    await loadConnections();
    const fresh = dbStore.conn(saved.id);
    if (fresh) explorer?.refreshConnection(fresh);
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

  async function deleteConnection(c: Connection) {
    const id = c.id;
    const ok = await confirmDelete({
      title: "Delete Connection",
      message:
        "Delete this database connection? Its saved passwords and console text are removed too, and its open tabs close. The database itself is not touched.",
      items: [c.name || id],
    });
    if (!ok) return;
    try {
      dbStore.closeTabs(id);
      await DatabaseService.DeleteConnection(id);
      for (let n = 1; n <= 20; n++) localStorage.removeItem(consoleTextKey(id, n));
      localStorage.removeItem(`scarp.db.target:${id}`);
      if (activeId === id) activeId = "";
      await loadConnections();
    } catch (err) {
      ide.notify(`Delete failed: ${errText(err)}`);
    }
  }
</script>

<div class="db">
  <aside class="side" style:width="{sideWidth}px">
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
      onopentable={(r) => dbStore.openTable(r)}
      onconsole={(r) => dbStore.openConsole(r)}
      onpasswordrequired={(id, retry) => dbStore.askPassword(id, retry)}
      ondropped={(c, names) => dbStore.closeTabs(c.id, names)}
    />
  </aside>
  <button type="button" class="v-resizer" aria-label="Resize" onmousedown={startResize}></button>

  <section class="main">
    {#if dbStore.tabs.length > 0}
      <div class="tabs" role="tablist">
        {#each dbStore.tabs as t (t.id)}
          {@const c = dbStore.conn(t.info.connId)}
          <div
            class="tab"
            class:active={dbStore.activeTab === t.id}
            style:--tab-color={connColor(c) || "transparent"}
          >
            <button
              type="button"
              role="tab"
              class="tab-main"
              aria-selected={dbStore.activeTab === t.id}
              title={t.info.kind === "console"
                ? `${c?.name ?? ""} · console`
                : `${c?.name ?? ""} · ${[t.info.database, t.info.schema, t.info.table].filter(Boolean).join(".")}`}
              onclick={() => (dbStore.activeTab = t.id)}
              onauxclick={(e) => {
                if (e.button === 1) void dbStore.closeTab(t.id);
              }}
            >
              <span class="tab-ico">
                <DbIcon name={t.info.kind === "console" ? "console" : "table"} size={13} />
              </span>
              {t.name}{#if t.info.kind === "console" && c}<span class="tab-conn">
                  {c.name}
                </span>{/if}
            </button>
            <button
              type="button"
              class="tab-x"
              title="Close"
              onclick={() => void dbStore.closeTab(t.id)}
            >
              ×
            </button>
          </div>
        {/each}
      </div>
    {/if}
    {#each dbStore.tabs as t (t.id)}
      <div class="pane" class:hidden={dbStore.activeTab !== t.id}>
        {#if t.info.kind === "console"}
          <DbConsoleTab tabId={t.id} info={t.info} active={dbStore.activeTab === t.id} />
        {:else}
          <DbTableView tabId={t.id} info={t.info} active={dbStore.activeTab === t.id} />
        {/if}
      </div>
    {:else}
      <div class="placeholder">
        {#if connections.length}
          Double-click a table to open its data, or open a console with
          <DbIcon name="new-console" size={13} /> on the toolbar.
        {:else}
          Add a connection with + to start.
        {/if}
      </div>
    {/each}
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

  {#if dbStore.unlock}
    <Dialog
      title="Password for {dbStore.unlock.conn.name}"
      width={400}
      closeOnBackdrop={false}
      onclose={closeUnlock}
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
            bind:value={password}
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
            {dbStore.unlock.conn.user}@{dbStore.unlock.conn.host}. Kept in memory until Scarp quits.
          </span>
          {#if unlockError}<span class="dlg-hint err">{unlockError}</span>{/if}
        </div>
      </div>
      {#snippet footer()}
        <button type="button" class="dlg-btn" onclick={closeUnlock}>Cancel</button>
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
  }
  .side {
    flex: none;
    min-width: 180px;
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .v-resizer {
    flex: none;
    width: 4px;
    border: none;
    border-left: 1px solid var(--border-subtle);
    background: transparent;
    cursor: col-resize;
    padding: 0;
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .tabs {
    display: flex;
    flex: none;
    height: 28px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    overflow-x: auto;
  }
  .tab {
    display: flex;
    align-items: center;
    border-right: 1px solid var(--border-subtle);
    box-shadow: inset 0 2px 0 var(--tab-color, transparent);
    white-space: nowrap;
    color: var(--text-secondary);
  }
  .tab.active {
    background: var(--bg-editor);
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
    cursor: var(--cursor-action);
  }
  .tab-ico {
    display: inline-flex;
    color: var(--accent);
  }
  .tab-conn {
    margin-left: 4px;
    color: var(--text-muted);
    font-size: 11px;
  }
  .tab-x {
    border: none;
    background: transparent;
    color: var(--text-muted);
    cursor: var(--cursor-action);
    font-size: 13px;
    padding: 0 6px;
  }
  .tab-x:hover {
    color: var(--text-bright);
  }
  .pane {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .pane > :global(*:first-child) {
    flex: 1;
    min-height: 0;
  }
  .pane.hidden {
    display: none;
  }
  .placeholder {
    padding: 16px;
    color: var(--text-muted);
    line-height: 1.7;
  }
  .err {
    color: var(--red);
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
  .muted {
    color: var(--text-muted);
  }
  .detected {
    max-height: 360px;
  }
  .det-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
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
</style>
