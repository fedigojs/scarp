// Shared state of the database tool: saved connections, autocomplete schemas, the
// "ask on first connect" password prompt, and the console and table tabs of the tool window.

import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
import type { Connection, SchemaTable } from "../../../bindings/scarp/internal/database/models";
import { ide } from "../state/ide.svelte";
import { confirmDelete } from "../state/confirm.svelte";
import { isPasswordRequired } from "./env";

/** The command-line client of each driver. */
export const CLIENT_NAMES: Record<string, string> = {
  postgres: "psql",
  mysql: "mysql",
  sqlite: "sqlite3",
};

/** Homebrew commands that install each client. */
const INSTALL_COMMANDS: Record<string, string> = {
  postgres: "brew install libpq",
  mysql: "brew install mysql-client",
  sqlite: "brew install sqlite",
};

/** ssh arguments for a connection's SSH settings (~/.ssh/config still applies). */
export function sshArgs(conn: Connection): string[] {
  const t = conn.ssh;
  const args: string[] = [];
  if (t.port > 0) args.push("-p", String(t.port));
  if (t.auth === "key" && t.keyFile.trim()) args.push("-i", t.keyFile.trim());
  args.push(t.user.trim() ? `${t.user.trim()}@${t.host.trim()}` : t.host.trim());
  return args;
}

/** A console or table tab of the Database tool window. */
export interface DbTabInfo {
  kind: "console" | "table";
  connId: string;
  database: string;
  schema: string;
  /** Table tabs: the table or view and its primary key columns. */
  table?: string;
  objKind?: string;
  keyColumns?: string[];
  /** Console tabs: SQL to append; `inboxSeq` changes each time new SQL arrives. */
  inbox?: string;
  inboxSeq?: number;
}

export interface DbTab {
  id: string;
  name: string;
  info: DbTabInfo;
}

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
  private clientChecks = new Set<string>();
  private clientError: number | null = null;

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

  /** Opens a terminal tab with an SSH session to the connection's SSH host. */
  openSSHTerminal(conn: Connection) {
    if (!conn.ssh?.enabled || !conn.ssh.host.trim()) return;
    ide.openCommandTerminal({ title: `ssh: ${conn.name}`, program: "ssh", args: sshArgs(conn) });
  }

  /** Opens psql / mysql / sqlite3 for a connection in a terminal tab. The password reaches
   * the client through its environment, never the command line. */
  async openClient(conn: Connection, database = "") {
    // One check at a time per connection, so a double click shows one error.
    if (this.clientChecks.has(conn.id)) return;
    this.clientChecks.add(conn.id);
    try {
      await DatabaseService.CheckClient(conn.id);
    } catch (err) {
      const msg = errText(err);
      if (isPasswordRequired(msg)) {
        this.askPassword(conn.id, () => void this.openClient(conn, database));
        return;
      }
      if (this.clientError !== null) ide.removeNotification(this.clientError);
      const install = INSTALL_COMMANDS[conn.driver];
      this.clientError = ide.pushNotification({
        type: "error",
        title: `Cannot open ${CLIENT_NAMES[conn.driver] ?? "the client"}`,
        body: msg,
        group: "Database",
        actions:
          install && /not found/.test(msg)
            ? [
                {
                  label: "Copy Install Command",
                  run: () => void navigator.clipboard?.writeText(install),
                },
              ]
            : [],
      });
      return;
    } finally {
      this.clientChecks.delete(conn.id);
    }
    const name = CLIENT_NAMES[conn.driver] ?? "client";
    ide.openCommandTerminal({
      title: `${name}: ${conn.name}${database ? `/${database}` : ""}`,
      dbClient: { connId: conn.id, database },
    });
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

  // ---- tabs (consoles and tables, next to the tree) ----

  tabs = $state<DbTab[]>([]);
  activeTab = $state("");
  /** Tabs register a check returning a warning while they hold unsaved edits or a transaction. */
  guards = new Map<string, () => string>();

  private open(id: string, name: string, info: DbTabInfo) {
    const existing = this.tabs.find((t) => t.id === id);
    if (existing) {
      if (info.inbox) {
        existing.info = {
          ...existing.info,
          inbox: info.inbox,
          inboxSeq: (existing.info.inboxSeq ?? 0) + 1,
          ...(info.database || info.schema ? { database: info.database, schema: info.schema } : {}),
        };
      }
    } else {
      this.tabs = [...this.tabs, { id, name, info: { ...info, inboxSeq: info.inbox ? 1 : 0 } }];
    }
    this.activeTab = id;
  }

  /** Opens the connection's console (the active one, the last one, or a new one), appending SQL. */
  openConsole(r: OpenConsoleRequest) {
    const existing = this.tabs.filter(
      (t) => t.info.kind === "console" && t.info.connId === r.conn.id,
    );
    const active = existing.find((t) => t.id === this.activeTab);
    const reuse = r.newTab ? undefined : (active ?? existing[existing.length - 1]);
    const info: DbTabInfo = {
      kind: "console",
      connId: r.conn.id,
      database: r.database,
      schema: r.conn.driver === "postgres" ? r.schema : "",
      inbox: r.sql,
    };
    if (reuse) {
      this.open(reuse.id, reuse.name, { ...info, database: r.sql ? r.database : "" });
      return;
    }
    const used = new Set(existing.map((t) => Number(t.id.split(":").pop())));
    let n = 1;
    while (used.has(n)) n++;
    this.open(`console:${r.conn.id}:${n}`, n === 1 ? "Console" : `Console ${n}`, info);
  }

  openTable(r: OpenTableRequest) {
    const id = ["table", r.conn.id, r.database, r.schema, r.table].join(":");
    const name =
      r.conn.driver === "postgres" && r.schema && r.schema !== "public"
        ? `${r.schema}.${r.table}`
        : r.table;
    this.open(id, name, {
      kind: "table",
      connId: r.conn.id,
      database: r.database,
      schema: r.schema,
      table: r.table,
      objKind: r.kind,
      keyColumns: r.keyColumns,
    });
  }

  private remove(id: string) {
    const i = this.tabs.findIndex((t) => t.id === id);
    if (i < 0) return;
    this.tabs = this.tabs.filter((t) => t.id !== id);
    if (this.activeTab === id)
      this.activeTab = this.tabs[Math.min(i, this.tabs.length - 1)]?.id ?? "";
  }

  /** Closes a tab, asking first when it holds unsaved edits or an open transaction. */
  async closeTab(id: string) {
    const warning = this.guards.get(id)?.();
    if (warning) {
      const ok = await confirmDelete({
        title: "Close Tab",
        message: warning,
        confirmLabel: "Discard and Close",
      });
      if (!ok) return;
    }
    this.remove(id);
  }

  /** Closes the tabs of a connection (all, or those on the given databases) without asking. */
  closeTabs(connId: string, databases?: string[]) {
    for (const t of [...this.tabs]) {
      if (t.info.connId === connId && (!databases || databases.includes(t.info.database)))
        this.remove(t.id);
    }
  }
}

export const dbStore = new DbStore();
