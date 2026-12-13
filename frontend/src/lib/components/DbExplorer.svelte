<script lang="ts" module>
  import type { Connection as Conn } from "../../../bindings/scarp/internal/database/models";

  export interface ConsoleRequest {
    conn: Conn;
    database: string;
    schema: string;
    sql?: string;
  }
  export interface OpenTableRequest {
    conn: Conn;
    database: string;
    schema: string;
    table: string;
    kind: string;
    keyColumns: string[];
  }
</script>

<script lang="ts">
  // Database explorer tree, modelled on DataGrip: connection → databases → schemas →
  // tables / views / routines / … → columns, keys, indexes, foreign keys, triggers.
  // Every level loads when it is first opened.
  import Dialog from "../ui/Dialog.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import { SvelteSet } from "svelte/reactivity";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type {
    Connection,
    DatabaseInfo,
    DbObject,
    SchemaInfo,
    TableDetails,
  } from "../../../bindings/scarp/internal/database/models";
  import { connColor, envInfo, isPasswordRequired } from "../database/env";
  import { qualifiedName, quoteIdent } from "../database/sqlSplit";

  interface Props {
    connections: Connection[];
    activeId: string;
    onselect: (id: string) => void;
    onedit: (c: Connection) => void;
    onduplicate: (c: Connection) => void;
    ondelete: (c: Connection) => void;
    onnew: () => void;
    onchanged: () => void;
    onopentable: (r: OpenTableRequest) => void;
    onconsole: (r: ConsoleRequest) => void;
    onpasswordrequired: (id: string, retry: () => void) => void;
    /** Connections found in the project's .env files and not added yet. */
    foundCount?: number;
    onshowfound?: () => void;
  }

  let {
    connections,
    activeId,
    onselect,
    onedit,
    onduplicate,
    ondelete,
    onnew,
    onchanged,
    onopentable,
    onconsole,
    onpasswordrequired,
    foundCount = 0,
    onshowfound,
  }: Props = $props();

  const SEP = "\u0001";
  const k = (...parts: string[]) => parts.join(SEP);

  let dbs = $state<Record<string, DatabaseInfo[]>>({});
  let schemas = $state<Record<string, SchemaInfo[]>>({});
  let objects = $state<Record<string, DbObject[]>>({});
  let details = $state<Record<string, TableDetails>>({});
  let errors = $state<Record<string, string>>({});
  const loading = new SvelteSet<string>();
  const expanded = new SvelteSet<string>();
  const collapsedGroups = new SvelteSet<string>();
  let query = $state("");
  let menu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  let chooser = $state<{ conn: Connection; all: boolean; picked: SvelteSet<string> } | null>(null);
  let selectedKey = $state("");

  const CATEGORIES: [string, string, string][] = [
    ["table", "tables", "▦"],
    ["view", "views", "◇"],
    ["matview", "materialized views", "◈"],
    ["function", "functions", "ƒ"],
    ["procedure", "procedures", "ƒ"],
    ["sequence", "sequences", "#"],
    ["type", "types", "T"],
    ["trigger", "triggers", "⚡"],
  ];

  function errText(err: unknown): string {
    return String((err as { message?: string })?.message ?? err).replace(/^Error:\s*/, "");
  }

  async function guarded<T>(key: string, connId: string, fn: () => Promise<T>, retry: () => void) {
    loading.add(key);
    errors = { ...errors, [key]: "" };
    try {
      return await fn();
    } catch (err) {
      const msg = errText(err);
      if (isPasswordRequired(msg)) {
        onpasswordrequired(connId, retry);
        errors = { ...errors, [key]: "Password required." };
      } else errors = { ...errors, [key]: msg };
      return null;
    } finally {
      loading.delete(key);
    }
  }

  async function loadDbs(c: Connection) {
    const key = k("c", c.id);
    const res = await guarded(
      key,
      c.id,
      () => DatabaseService.ListDatabases(c.id),
      () => void loadDbs(c),
    );
    if (res) dbs = { ...dbs, [c.id]: res };
    if (res && c.driver === "sqlite") void loadObjects(c, "", "main");
  }

  async function loadSchemas(c: Connection, db: string) {
    const key = k("d", c.id, db);
    const res = await guarded(
      key,
      c.id,
      () => DatabaseService.ListSchemas(c.id, db),
      () => void loadSchemas(c, db),
    );
    if (res) schemas = { ...schemas, [k(c.id, db)]: res };
  }

  async function loadObjects(c: Connection, db: string, schema: string) {
    const key = c.driver === "postgres" ? k("s", c.id, db, schema) : k("d", c.id, db);
    const res = await guarded(
      key,
      c.id,
      () => DatabaseService.ListObjects(c.id, db, schema),
      () => void loadObjects(c, db, schema),
    );
    if (res) objects = { ...objects, [k(c.id, db, schema)]: res };
  }

  async function loadDetails(c: Connection, db: string, schema: string, table: string) {
    const key = k("o", c.id, db, schema, table);
    const res = await guarded(
      key,
      c.id,
      () => DatabaseService.GetTableDetails(c.id, db, schema, table),
      () => void loadDetails(c, db, schema, table),
    );
    if (res) details = { ...details, [k(c.id, db, schema, table)]: res };
    return res;
  }

  /** Forget everything loaded under a connection and load its first level again. */
  export function refreshConnection(c: Connection) {
    const prefix = c.id + SEP;
    const drop = <T,>(m: Record<string, T>) =>
      Object.fromEntries(Object.entries(m).filter(([key]) => !key.startsWith(prefix)));
    const { [c.id]: _gone, ...restDbs } = dbs;
    void _gone;
    dbs = restDbs;
    schemas = drop(schemas);
    objects = drop(objects);
    details = drop(details);
    if (expanded.has(k("c", c.id))) void loadDbs(c);
  }

  function refreshObjects(c: Connection, db: string, schema: string) {
    const prefix = k(c.id, db, schema) + SEP;
    details = Object.fromEntries(
      Object.entries(details).filter(([key]) => !key.startsWith(prefix)),
    );
    void loadObjects(c, db, schema);
  }

  // ---- visible databases ----

  function visibleDbs(c: Connection): { list: DatabaseInfo[]; hidden: number } {
    const all = dbs[c.id] ?? [];
    let list: DatabaseInfo[];
    if (c.showAllDatabases) list = all;
    else if (c.visibleDatabases?.length)
      list = all.filter((d) => c.visibleDatabases!.includes(d.name));
    else if (c.database) list = all.filter((d) => d.name === c.database);
    else list = all.filter((d) => !d.system);
    return { list, hidden: all.length - list.length };
  }

  function openChooser(c: Connection) {
    const vis = visibleDbs(c).list.map((d) => d.name);
    chooser = { conn: c, all: !!c.showAllDatabases, picked: new SvelteSet(vis) };
    if (!dbs[c.id]) void loadDbs(c);
  }

  async function saveChooser() {
    if (!chooser) return;
    try {
      await DatabaseService.SetDatabaseFilter(chooser.conn.id, chooser.all, [...chooser.picked]);
      chooser = null;
      onchanged();
    } catch (err) {
      ide.notify(`Databases: ${errText(err)}`);
    }
  }

  // ---- rows ----

  type Row = {
    key: string;
    depth: number;
    kind: string; // conn | group | db | schema | cat | obj | folder | leaf | status | more
    label: string;
    icon?: string;
    meta?: string;
    expandable?: boolean;
    open?: boolean;
    conn?: Connection;
    db?: string;
    schema?: string;
    obj?: DbObject;
    cat?: string;
    status?: "loading" | "error" | "empty";
    title?: string;
    leafKind?: string;
  };

  function human(n: number): string {
    if (n < 1000) return String(n);
    if (n < 1e6) return `${(n / 1000).toFixed(n < 1e4 ? 1 : 0)}k`;
    if (n < 1e9) return `${(n / 1e6).toFixed(n < 1e7 ? 1 : 0)}M`;
    return `${(n / 1e9).toFixed(1)}G`;
  }

  function bytes(n: number): string {
    if (n < 0) return "";
    const u = ["B", "KB", "MB", "GB", "TB"];
    let i = 0;
    let v = n;
    while (v >= 1024 && i < u.length - 1) {
      v /= 1024;
      i++;
    }
    return `${v.toFixed(v < 10 && i > 0 ? 1 : 0)} ${u[i]}`;
  }

  const q = $derived(query.trim().toLowerCase());

  function statusRows(key: string, depth: number, empty: boolean, emptyText = "Empty"): Row[] {
    if (loading.has(key))
      return [{ key: key + ":l", depth, kind: "status", status: "loading", label: "Loading…" }];
    if (errors[key])
      return [{ key: key + ":e", depth, kind: "status", status: "error", label: errors[key] }];
    if (empty)
      return [{ key: key + ":0", depth, kind: "status", status: "empty", label: emptyText }];
    return [];
  }

  function objectRows(c: Connection, db: string, schema: string, depth: number): Row[] {
    const okey = k(c.id, db, schema);
    const parentKey = c.driver === "postgres" ? k("s", c.id, db, schema) : k("d", c.id, db);
    const list = objects[okey];
    if (!list) return statusRows(parentKey, depth, false);
    const out: Row[] = [];
    for (const [cat, label, icon] of CATEGORIES) {
      let items = list.filter((o) => o.kind === cat);
      if (q) items = items.filter((o) => o.name.toLowerCase().includes(q));
      if (items.length === 0) continue;
      const ckey = k("g", c.id, db, schema, cat);
      const open = q ? true : expanded.has(ckey);
      out.push({
        key: ckey,
        depth,
        kind: "cat",
        label,
        icon: "▸",
        meta: String(items.length),
        expandable: true,
        open,
        conn: c,
        db,
        schema,
        cat,
      });
      if (!open) continue;
      for (const o of items) {
        const key = k("o", c.id, db, schema, o.name, o.kind, o.ref);
        const hasDetails = o.kind === "table" || o.kind === "view" || o.kind === "matview";
        const isOpen = hasDetails && expanded.has(key);
        out.push({
          key,
          depth: depth + 1,
          kind: "obj",
          label: o.name,
          icon,
          meta:
            o.kind === "table" && o.rows > 0
              ? `~${human(o.rows)}`
              : o.kind === "function" || o.kind === "procedure"
                ? `(${o.detail})`
                : o.kind === "trigger" || o.kind === "type"
                  ? o.detail
                  : "",
          title: o.comment || undefined,
          expandable: hasDetails,
          open: isOpen,
          conn: c,
          db,
          schema,
          obj: o,
        });
        if (isOpen) out.push(...detailRows(c, db, schema, o, depth + 2));
      }
    }
    if (out.length === 0 && !loading.has(parentKey)) {
      return [
        {
          key: okey + ":0",
          depth,
          kind: "status",
          status: "empty",
          label: q ? "No matches" : "Empty",
        },
      ];
    }
    return out;
  }

  function detailRows(
    c: Connection,
    db: string,
    schema: string,
    o: DbObject,
    depth: number,
  ): Row[] {
    const d = details[k(c.id, db, schema, o.name)];
    const lkey = k("o", c.id, db, schema, o.name);
    if (!d) return statusRows(lkey, depth, false);
    const out: Row[] = [];
    const folders: [
      string,
      string,
      { name: string; meta: string; icon: string; title?: string }[],
    ][] = [
      [
        "columns",
        "columns",
        (d.columns ?? []).map((col) => ({
          name: col.name,
          meta: `${col.type}${col.nullable ? "" : " not null"}${col.foreignKey ? ` → ${col.foreignKey}` : ""}`,
          icon: col.primaryKey ? "🔑" : col.foreignKey ? "↗" : "▪",
          title:
            [col.default ? `default ${col.default}` : "", col.comment]
              .filter(Boolean)
              .join(" · ") || undefined,
        })),
      ],
      [
        "keys",
        "keys",
        (d.keys ?? []).map((x) => ({
          name: x.name,
          meta: `${x.kind} (${x.columns})`,
          icon: "🔑",
          title: x.definition,
        })),
      ],
      [
        "fks",
        "foreign keys",
        (d.foreignKeys ?? []).map((x) => ({
          name: x.name,
          meta: `(${x.columns}) ${x.definition.replace(/^FOREIGN KEY \([^)]*\)\s*/, "")}`,
          icon: "↗",
          title: x.definition,
        })),
      ],
      [
        "indexes",
        "indexes",
        (d.indexes ?? []).map((x) => ({
          name: x.name,
          meta: `${x.kind === "index" ? "" : x.kind + " "}(${x.columns})`,
          icon: "⊞",
          title: x.definition,
        })),
      ],
      [
        "triggers",
        "triggers",
        (d.triggers ?? []).map((x) => ({
          name: x.name,
          meta: "",
          icon: "⚡",
          title: x.definition,
        })),
      ],
    ];
    for (const [id, label, items] of folders) {
      if (items.length === 0) continue;
      const fkey = k("f", c.id, db, schema, o.name, id);
      const open = id === "columns" ? !expanded.has(fkey + ":closed") : expanded.has(fkey);
      out.push({
        key: fkey,
        depth,
        kind: "folder",
        label,
        icon: "▸",
        meta: String(items.length),
        expandable: true,
        open,
        conn: c,
        db,
        schema,
        obj: o,
        leafKind: id,
      });
      if (!open) continue;
      for (const it of items) {
        out.push({
          key: fkey + SEP + it.name,
          depth: depth + 1,
          kind: "leaf",
          label: it.name,
          meta: it.meta,
          icon: it.icon,
          title: it.title,
          conn: c,
          db,
          schema,
          obj: o,
          leafKind: id,
        });
      }
    }
    return out;
  }

  const rows = $derived.by(() => {
    const out: Row[] = [];
    const groups = [...new Set(connections.map((c) => c.group).filter((g) => g))].sort((a, b) =>
      a.localeCompare(b),
    );
    const buckets: [string, Connection[]][] = [];
    const loose = connections.filter((c) => !c.group);
    if (loose.length) buckets.push(["", loose]);
    for (const g of groups) buckets.push([g, connections.filter((c) => c.group === g)]);
    for (const [g, items] of buckets) {
      const base = g ? 1 : 0;
      if (g) {
        out.push({
          key: k("grp", g),
          depth: 0,
          kind: "group",
          label: g,
          meta: String(items.length),
          expandable: true,
          open: !collapsedGroups.has(g),
        });
        if (collapsedGroups.has(g)) continue;
      }
      for (const c of items) {
        const ckey = k("c", c.id);
        const open = expanded.has(ckey);
        out.push({
          key: ckey,
          depth: base,
          kind: "conn",
          label: c.name,
          conn: c,
          expandable: true,
          open,
        });
        if (!open) continue;
        const list = dbs[c.id];
        if (!list) {
          out.push(...statusRows(ckey, base + 1, false));
          continue;
        }
        if (c.driver === "sqlite") {
          out.push(...objectRows(c, "", "main", base + 1));
          continue;
        }
        const { list: shown, hidden } = visibleDbs(c);
        for (const d of shown) {
          const dkey = k("d", c.id, d.name);
          const dOpen = expanded.has(dkey);
          out.push({
            key: dkey,
            depth: base + 1,
            kind: "db",
            label: d.name,
            icon: "⛁",
            meta: bytes(d.sizeBytes),
            expandable: true,
            open: dOpen,
            conn: c,
            db: d.name,
            title: d.current ? "The connection's default database" : undefined,
          });
          if (!dOpen) continue;
          if (c.driver === "mysql") {
            out.push(...objectRows(c, d.name, d.name, base + 2));
            continue;
          }
          const sl = schemas[k(c.id, d.name)];
          if (!sl) {
            out.push(...statusRows(dkey, base + 2, false));
            continue;
          }
          if (sl.length === 0) out.push(...statusRows(dkey, base + 2, true, "No schemas"));
          for (const s of sl) {
            const skey = k("s", c.id, d.name, s.name);
            const sOpen = expanded.has(skey);
            out.push({
              key: skey,
              depth: base + 2,
              kind: "schema",
              label: s.name,
              icon: "▤",
              meta: s.tables ? `${s.tables} tables` : "",
              expandable: true,
              open: sOpen,
              conn: c,
              db: d.name,
              schema: s.name,
            });
            if (sOpen) out.push(...objectRows(c, d.name, s.name, base + 3));
          }
        }
        if (hidden > 0) {
          out.push({
            key: k("more", c.id),
            depth: base + 1,
            kind: "more",
            label: `${hidden} more database${hidden === 1 ? "" : "s"}…`,
            conn: c,
          });
        }
        if (shown.length === 0 && hidden === 0)
          out.push(...statusRows(ckey, base + 1, true, "No databases"));
      }
    }
    return out;
  });

  // ---- interaction ----

  function toggle(r: Row) {
    selectedKey = r.key;
    if (r.conn && r.conn.id !== activeId) onselect(r.conn.id);
    if (r.kind === "group") {
      if (collapsedGroups.has(r.label)) collapsedGroups.delete(r.label);
      else collapsedGroups.add(r.label);
      return;
    }
    if (r.kind === "more" && r.conn) return openChooser(r.conn);
    if (!r.expandable || !r.conn) return;
    // Columns start open: their "closed" marker is the toggle.
    const key = r.kind === "folder" && r.leafKind === "columns" ? r.key + ":closed" : r.key;
    const isOpen = r.open;
    if (r.kind === "folder" && r.leafKind === "columns") {
      if (isOpen) expanded.add(key);
      else expanded.delete(key);
      return;
    }
    if (r.kind === "cat" && q) return;
    if (isOpen) {
      expanded.delete(key);
      return;
    }
    expanded.add(key);
    const c = r.conn;
    if (r.kind === "conn" && !dbs[c.id]) void loadDbs(c);
    if (r.kind === "db") {
      if (c.driver === "mysql" && !objects[k(c.id, r.db!, r.db!)])
        void loadObjects(c, r.db!, r.db!);
      if (c.driver === "postgres" && !schemas[k(c.id, r.db!)]) void loadSchemas(c, r.db!);
    }
    if (r.kind === "schema" && !objects[k(c.id, r.db!, r.schema!)])
      void loadObjects(c, r.db!, r.schema!);
    if (r.kind === "obj" && !details[k(c.id, r.db!, r.schema!, r.obj!.name)]) {
      void loadDetails(c, r.db!, r.schema!, r.obj!.name);
    }
  }

  async function openData(r: Row) {
    if (!r.conn || !r.obj) return;
    const d =
      details[k(r.conn.id, r.db!, r.schema!, r.obj.name)] ??
      (await loadDetails(r.conn, r.db!, r.schema!, r.obj.name));
    onopentable({
      conn: r.conn,
      database: r.db!,
      schema: r.schema!,
      table: r.obj.name,
      kind: r.obj.kind,
      keyColumns: (d?.columns ?? []).filter((col) => col.primaryKey).map((col) => col.name),
    });
  }

  function onDblClick(r: Row) {
    if (r.kind === "obj" && r.obj && ["table", "view", "matview"].includes(r.obj.kind))
      void openData(r);
    else if (r.kind === "conn" && r.conn) onedit(r.conn);
  }

  function qn(r: Row): string {
    if (!r.conn || !r.obj) return "";
    return qualifiedName(r.conn.driver, r.conn.driver === "sqlite" ? "" : r.schema!, r.obj.name);
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      ide.notify(`Copied ${text.length > 40 ? text.slice(0, 40) + "…" : text}`);
    } catch {
      ide.notify("Clipboard is not available");
    }
  }

  function consoleFor(r: Row, sql?: string) {
    if (!r.conn) return;
    onconsole({
      conn: r.conn,
      database: r.db ?? "",
      schema: r.conn.driver === "postgres" ? (r.schema ?? "") : "",
      sql,
    });
  }

  async function generateSelect(r: Row) {
    const d =
      details[k(r.conn!.id, r.db!, r.schema!, r.obj!.name)] ??
      (await loadDetails(r.conn!, r.db!, r.schema!, r.obj!.name));
    const cols = (d?.columns ?? []).map((c) => quoteIdent(r.conn!.driver, c.name));
    const list = cols.length ? cols.join(",\n       ") : "*";
    consoleFor(r, `SELECT ${list}\nFROM ${qn(r)}\nLIMIT 100;`);
  }

  async function generateInsert(r: Row) {
    const d =
      details[k(r.conn!.id, r.db!, r.schema!, r.obj!.name)] ??
      (await loadDetails(r.conn!, r.db!, r.schema!, r.obj!.name));
    const cols = (d?.columns ?? []).filter(
      (c) =>
        !/^nextval\(|auto_increment/i.test(c.default) &&
        !(c.primaryKey && /identity|serial/i.test(c.type + c.default)),
    );
    if (!cols.length) return consoleFor(r, `INSERT INTO ${qn(r)} DEFAULT VALUES;`);
    const names = cols.map((c) => quoteIdent(r.conn!.driver, c.name)).join(", ");
    const vals = cols
      .map(
        (c, i) =>
          `    NULL${i < cols.length - 1 ? "," : ""} -- ${c.name} ${c.type}${c.nullable ? "" : " NOT NULL"}`,
      )
      .join("\n");
    consoleFor(r, `INSERT INTO ${qn(r)} (${names})\nVALUES (\n${vals}\n);`);
  }

  async function generateDDL(r: Row) {
    try {
      const ddl = await DatabaseService.GenerateDDL(
        r.conn!.id,
        r.db ?? "",
        r.schema ?? "",
        r.obj!.name,
        r.obj!.kind,
        r.obj!.ref,
      );
      consoleFor(r, ddl);
    } catch (err) {
      ide.notify(`DDL: ${errText(err)}`);
    }
  }

  function dropSQL(r: Row): string {
    const o = r.obj!;
    const drv = r.conn!.driver;
    const what: Record<string, string> = {
      table: "TABLE",
      view: "VIEW",
      matview: "MATERIALIZED VIEW",
      function: "FUNCTION",
      procedure: "PROCEDURE",
      sequence: "SEQUENCE",
      type: "TYPE",
      trigger: "TRIGGER",
    };
    let target = qn(r);
    if ((o.kind === "function" || o.kind === "procedure") && drv === "postgres")
      target += `(${o.ref})`;
    return `DROP ${what[o.kind] ?? "TABLE"} ${target};`;
  }

  async function drop(r: Row) {
    const sql = dropSQL(r);
    const ok = await confirmDelete({
      title: `Drop ${r.obj!.kind === "matview" ? "Materialized View" : r.obj!.kind[0].toUpperCase() + r.obj!.kind.slice(1)}`,
      message: `This permanently deletes the ${r.obj!.kind} and everything in it from ${r.db || r.conn!.name}.`,
      items: [sql],
      detail:
        r.conn!.env === "production"
          ? "This is a PRODUCTION connection."
          : "This cannot be undone.",
      confirmLabel: "Drop",
    });
    if (!ok) return;
    try {
      await DatabaseService.RunQueryIn(
        r.conn!.id,
        { database: r.db ?? "", schema: "" },
        "",
        sql,
        0,
      );
      ide.notify(`Dropped ${r.obj!.name}`);
      refreshObjects(r.conn!, r.db ?? "", r.schema ?? "main");
    } catch (err) {
      ide.notify(`Drop failed: ${errText(err)}`);
    }
  }

  function openMenu(e: MouseEvent, r: Row) {
    e.preventDefault();
    selectedKey = r.key;
    if (r.conn && r.conn.id !== activeId) onselect(r.conn.id);
    const c = r.conn;
    let items: ContextMenuItem[] = [];
    if (r.kind === "conn" && c) {
      items = [
        { label: "Open Console", action: () => consoleFor(r) },
        { label: "Refresh", action: () => refreshConnection(c) },
        ...(c.driver === "sqlite"
          ? []
          : [{ label: "Choose Databases…", action: () => openChooser(c) }]),
        { divider: true },
        { label: "Edit Connection…", action: () => onedit(c) },
        { label: "Duplicate", action: () => onduplicate(c) },
        {
          label: "Disconnect",
          action: () => {
            void DatabaseService.Disconnect(c.id);
            refreshConnection(c);
            expanded.delete(k("c", c.id));
          },
        },
        { divider: true },
        { label: "Delete Connection…", danger: true, action: () => ondelete(c) },
      ];
    } else if (r.kind === "db" && c) {
      items = [
        { label: "Open Console", action: () => consoleFor(r) },
        {
          label: "Refresh",
          action: () =>
            c.driver === "mysql" ? refreshObjects(c, r.db!, r.db!) : void loadSchemas(c, r.db!),
        },
        { label: "Copy Name", action: () => void copy(r.db!) },
        { divider: true },
        { label: "Choose Databases…", action: () => openChooser(c) },
      ];
    } else if (r.kind === "schema" && c) {
      items = [
        { label: "Open Console", action: () => consoleFor(r) },
        { label: "Refresh", action: () => refreshObjects(c, r.db!, r.schema!) },
        { label: "Copy Name", action: () => void copy(r.schema!) },
      ];
    } else if (r.kind === "cat" && c) {
      items = [
        { label: "Refresh", action: () => refreshObjects(c, r.db ?? "", r.schema ?? "main") },
      ];
    } else if (r.kind === "obj" && c && r.obj) {
      const o = r.obj;
      const isData = ["table", "view", "matview"].includes(o.kind);
      items = [
        ...(isData
          ? [
              { label: "Open Data", shortcut: "Double-click", action: () => void openData(r) },
              { label: "Open Console", action: () => consoleFor(r) },
              { divider: true },
              { label: "Generate SELECT", action: () => void generateSelect(r) },
              ...(o.kind === "table"
                ? [{ label: "Generate INSERT", action: () => void generateInsert(r) }]
                : []),
            ]
          : []),
        { label: "Generate DDL", action: () => void generateDDL(r) },
        { divider: true },
        { label: "Copy Name", action: () => void copy(o.name) },
        { label: "Copy Qualified Name", action: () => void copy(qn(r)) },
        { divider: true },
        {
          label: c.readOnly ? "Drop… (read-only connection)" : "Drop…",
          danger: true,
          disabled: c.readOnly,
          action: () => void drop(r),
        },
      ];
    } else if (r.kind === "leaf") {
      items = [{ label: "Copy Name", action: () => void copy(r.label) }];
      if (r.title) items.push({ label: "Copy Definition", action: () => void copy(r.title!) });
    }
    if (items.length) menu = { x: e.clientX, y: e.clientY, items };
  }
</script>

<div class="explorer">
  <div class="bar">
    <span class="title">Connections</span>
    {#if foundCount > 0}
      <button
        type="button"
        class="icon found"
        title="Database settings found in this project"
        onclick={() => onshowfound?.()}
      >
        ⤓ {foundCount}
      </button>
    {/if}
    <button type="button" class="icon" title="New connection" onclick={onnew}>＋</button>
  </div>
  {#if connections.length > 0}
    <div class="search">
      <input
        bind:value={query}
        placeholder="Filter tables, views, routines…"
        spellcheck="false"
        onkeydown={(e) => {
          if (e.key === "Escape") query = "";
        }}
      />
    </div>
  {/if}
  <div class="tree" role="tree">
    {#each rows as r (r.key)}
      {@const color = r.kind === "conn" ? connColor(r.conn) : ""}
      {#if r.kind === "status"}
        <div class="row status {r.status}" style:padding-left="{14 + r.depth * 14}px">
          {r.label}
        </div>
      {:else}
        <button
          type="button"
          role="treeitem"
          aria-selected={selectedKey === r.key}
          aria-expanded={r.expandable ? r.open : undefined}
          class="row {r.kind}"
          class:sel={selectedKey === r.key ||
            (r.kind === "conn" && r.conn?.id === activeId && !selectedKey)}
          style:padding-left="{4 + r.depth * 14}px"
          style:--conn-color={color || "transparent"}
          title={r.title ??
            (r.kind === "conn" && r.conn
              ? r.conn.driver === "sqlite"
                ? r.conn.file
                : `${r.conn.user}@${r.conn.host}:${r.conn.port}/${r.conn.database}`
              : undefined)}
          onclick={() => toggle(r)}
          ondblclick={() => onDblClick(r)}
          oncontextmenu={(e) => openMenu(e, r)}
        >
          <span class="caret">{r.expandable ? (r.open ? "▾" : "▸") : ""}</span>
          {#if r.kind === "conn" && r.conn}
            <span class="drv drv-{r.conn.driver}">
              {r.conn.driver === "postgres" ? "PG" : r.conn.driver === "mysql" ? "My" : "SL"}
            </span>
          {:else if r.kind === "cat" || r.kind === "folder"}
            <span class="ico folder">▭</span>
          {:else if r.icon}
            <span class="ico">{r.icon}</span>
          {/if}
          <span class="name">{r.label}</span>
          {#if r.kind === "conn" && r.conn}
            {#if r.conn.env}<span class="env-tag" style:color>
                {envInfo(r.conn.env).short}
              </span>{/if}
            {#if r.conn.ssh?.enabled}<span class="tag">SSH</span>{/if}
            {#if r.conn.readOnly}<span class="ro">RO</span>{/if}
          {/if}
          {#if r.meta}<span class="meta">{r.meta}</span>{/if}
        </button>
      {/if}
    {:else}
      <div class="empty">
        No connections yet.
        <button type="button" class="link" onclick={onnew}>Add PostgreSQL, MySQL or SQLite</button>
        {#if foundCount > 0}
          <button type="button" class="link" onclick={() => onshowfound?.()}>
            Import {foundCount} found in this project
          </button>
        {/if}
      </div>
    {/each}
  </div>
</div>

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => (menu = null)} />
{/if}

{#if chooser}
  {@const all = dbs[chooser.conn.id] ?? []}
  <Dialog
    title="Databases of {chooser.conn.name}"
    width={420}
    onclose={() => (chooser = null)}
    onsubmit={() => void saveChooser()}
  >
    <label class="dlg-check">
      <input type="checkbox" bind:checked={chooser.all} /> Show all databases
    </label>
    <div class="dlg-list choose" class:disabled={chooser.all}>
      <div class="dlg-list-items">
        {#each all as d (d.name)}
          <label class="dlg-list-item">
            <input
              type="checkbox"
              disabled={chooser.all}
              checked={chooser.all || chooser.picked.has(d.name)}
              onchange={(e) => {
                if ((e.currentTarget as HTMLInputElement).checked) chooser!.picked.add(d.name);
                else chooser!.picked.delete(d.name);
              }}
            />
            <span>{d.name}</span>
            {#if d.current}<span class="muted">default</span>{/if}
            {#if d.system}<span class="muted">system</span>{/if}
            <span class="muted right">{bytes(d.sizeBytes)}</span>
          </label>
        {:else}
          <div class="dlg-empty">
            {loading.has(k("c", chooser.conn.id))
              ? "Loading…"
              : errors[k("c", chooser.conn.id)] || "No databases"}
          </div>
        {/each}
      </div>
    </div>
    <span class="dlg-hint">
      Nothing picked: the connection's database, or all except system ones.
    </span>
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => (chooser = null)}>Cancel</button>
      <button type="button" class="dlg-btn primary" onclick={() => void saveChooser()}>
        Apply
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .explorer {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 8px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .title {
    flex: 1;
    font-weight: 600;
    color: var(--text-secondary);
  }
  .icon {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    font-size: 14px;
    padding: 0 6px;
  }
  .icon.found {
    font-size: 11px;
    color: var(--accent);
  }
  .empty .link {
    display: block;
  }
  .search {
    padding: 4px 6px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .search input {
    width: 100%;
    background: var(--bg-editor);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 3px 6px;
  }
  .tree {
    flex: 1;
    overflow: auto;
    padding: 2px 0;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 5px;
    width: 100%;
    min-width: max-content;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    padding-top: 2px;
    padding-bottom: 2px;
    padding-right: 8px;
    white-space: nowrap;
    box-shadow: inset 3px 0 0 var(--conn-color);
  }
  .row:hover {
    background: var(--bg-hover);
  }
  .row.sel {
    background: var(--bg-active);
  }
  .row.group {
    font-weight: 600;
    color: var(--text-secondary);
  }
  .row.status {
    cursor: default;
    color: var(--text-muted);
    white-space: normal;
    min-width: 0;
  }
  .row.status.error {
    color: var(--red);
    user-select: text;
  }
  .row.more {
    color: var(--accent);
  }
  .row.cat .name,
  .row.folder .name {
    color: var(--text-secondary);
  }
  .row.leaf {
    font-family: var(--font-mono);
    font-size: 11.5px;
  }
  .caret {
    width: 10px;
    color: var(--text-muted);
    flex: none;
    font-size: 10px;
  }
  .ico {
    flex: none;
    width: 14px;
    text-align: center;
    color: var(--text-muted);
    font-size: 11px;
  }
  .ico.folder {
    color: #c9a256;
  }
  .row.db .ico {
    color: #6f9fd8;
  }
  .row.schema .ico {
    color: #9b8bd4;
  }
  .meta {
    color: var(--text-muted);
    font-size: 11px;
    margin-left: 4px;
  }
  .row.leaf .meta {
    font-size: 11px;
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
  .ro {
    font-size: 9.5px;
    font-weight: 700;
    color: #e8a33d;
    border: 1px solid currentColor;
    border-radius: 3px;
    padding: 0 3px;
  }
  .empty {
    padding: 14px;
    color: var(--text-muted);
    line-height: 1.6;
  }
  .link {
    border: none;
    background: transparent;
    color: var(--accent-text, var(--accent));
    cursor: pointer;
    font: inherit;
    padding: 0;
  }
  .choose {
    height: 260px;
    margin: 8px 0;
  }
  .choose.disabled {
    opacity: 0.55;
  }
  .muted {
    color: var(--text-muted);
    font-size: 11px;
  }
  .right {
    margin-left: auto;
  }
</style>
