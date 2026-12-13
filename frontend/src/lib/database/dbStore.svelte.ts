// Shared state of the database tool: saved connections, autocomplete schemas, the
// "ask on first connect" password prompt, and opening consoles and tables as editor tabs.

import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
import type { Connection, SchemaTable } from "../../../bindings/scarp/internal/database/models";
import { ide, type DbTabInfo } from "../state/ide.svelte";

export interface OpenConsoleRequest {
  conn: Connection;
  database: string;
  schema: string;
  /** SQL appended to the console. */
  sql?: string;
  /** Always open another console instead of reusing one. */
  newTab?: boolean;
}

export interface OpenTableRequest {
  conn: Connection;
  database: string;
  schema: string;
  table: string;
  kind: string;
  keyColumns: string[];
}

export function errText(err: unknown): string {
  return String((err as { message?: string })?.message ?? err).replace(/^Error:\s*/, "");
}

/** localStorage key of a console's text. The first console keeps the old per-connection key. */
export function consoleTextKey(connId: string, n: number): string {
  return n <= 1 ? `scarp.db.console:${connId}` : `scarp.db.console:${connId}:${n}`;
}

class DbStore {
  connections = $state<Connection[]>([]);
  loaded = $state(false);
  /** Password prompt for "ask on first connect" connections; retry runs once it is accepted. */
  unlock = $state<{ conn: Connection; retry: () => void } | null>(null);
  private completion = $state<Record<string, SchemaTable[]>>({});
  private loading: Promise<void> | null = null;

  conn(id: string): Connection | null {
    return this.connections.find((c) => c.id === id) ?? null;
  }

  async loadConnections(): Promise<void> {
    try {
      this.connections = (await DatabaseService.ListConnections()) ?? [];
    } catch (err) {
      ide.notify(`Database connections: ${errText(err)}`);
      this.connections = [];
    }
    this.loaded = true;
  }

  ensureLoaded(): Promise<void> {
    if (this.loaded) return Promise.resolve();
    this.loading ??= this.loadConnections();
    return this.loading;
  }

  askPassword(id: string, retry: () => void) {
    const conn = this.conn(id);
    if (!conn || this.unlock) return;
    this.unlock = { conn, retry };
  }

  // ---- autocomplete ----

  private completionKey(id: string, db: string) {
    return `${id}\u0001${db}`;
  }

  cachedSchema(id: string, db: string): SchemaTable[] | undefined {
    return this.completion[this.completionKey(id, db)];
  }

  async loadSchema(id: string, db: string): Promise<SchemaTable[]> {
    const key = this.completionKey(id, db);
    const have = this.completion[key];
    if (have) return have;
    const list = (await DatabaseService.GetSchemaIn(id, db)) ?? [];
    this.completion = { ...this.completion, [key]: list };
    return list;
  }

  forgetSchema(id: string) {
    const prefix = id + "\u0001";
    this.completion = Object.fromEntries(
      Object.entries(this.completion).filter(([key]) => !key.startsWith(prefix)),
    );
  }

  // ---- editor tabs ----

  private consoleTabs(connId: string) {
    return (ide.activeProject?.tabs ?? []).filter(
      (t) => t.dbTab?.kind === "console" && t.dbTab.connId === connId,
    );
  }

  /** Opens the connection's console (the last one used, or a new one) and appends SQL to it. */
  openConsole(r: OpenConsoleRequest) {
    const existing = this.consoleTabs(r.conn.id);
    const active = existing.find((t) => t.id === ide.activeTabId);
    const reuse = r.newTab ? undefined : (active ?? existing[existing.length - 1]);
    const info: DbTabInfo = {
      kind: "console",
      connId: r.conn.id,
      database: r.database,
      schema: r.conn.driver === "postgres" ? r.schema : "",
      inbox: r.sql,
    };
    if (reuse) {
      // Keep the console's own database unless the request names one.
      ide.openDbTab(reuse.id, reuse.name, { ...info, database: r.sql ? r.database : "" });
      return;
    }
    const used = new Set(existing.map((t) => Number(t.id.split(":").pop())));
    let n = 1;
    while (used.has(n)) n++;
    const name = n === 1 ? `${r.conn.name}` : `${r.conn.name} (${n})`;
    ide.openDbTab(`db:console:${r.conn.id}:${n}`, name, info);
  }

  openTable(r: OpenTableRequest) {
    const id = ["db:table", r.conn.id, r.database, r.schema, r.table].join(":");
    const name =
      r.conn.driver === "postgres" && r.schema && r.schema !== "public"
        ? `${r.schema}.${r.table}`
        : r.table;
    ide.openDbTab(id, name, {
      kind: "table",
      connId: r.conn.id,
      database: r.database,
      schema: r.schema,
      table: r.table,
      objKind: r.kind,
      keyColumns: r.keyColumns,
    });
  }

  /** Closes the tabs of a connection (all, or those on the given databases) without asking. */
  closeTabs(connId: string, databases?: string[]) {
    ide.closeDbTabs(
      (info) => info.connId === connId && (!databases || databases.includes(info.database)),
    );
  }
}

export const dbStore = new DbStore();
