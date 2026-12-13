<script lang="ts">
  // The Database tool window: the connection tree with its toolbar. Consoles and table data
  // open as tabs in the editor area (see DbTabsHost).
  import Dialog from "../ui/Dialog.svelte";
  import DbConnectionDialog from "./DbConnectionDialog.svelte";
  import DbExplorer from "./DbExplorer.svelte";
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type {
    Connection,
    DetectedConnection,
  } from "../../../bindings/scarp/internal/database/models";
  import { consoleTextKey, dbStore, errText } from "../database/dbStore.svelte";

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

  {#if dialog}
    <DbConnectionDialog
      initial={dialog.initial}
      prefill={dialog.prefill}
      {groups}
      onclose={() => (dialog = null)}
      onsaved={(c) => void onSaved(c)}
    />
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
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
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
