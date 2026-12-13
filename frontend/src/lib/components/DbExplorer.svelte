<script lang="ts">
  // Database explorer tree: connection → databases → schemas →
  // tables / views / routines / … → columns, keys, indexes, foreign keys, triggers.
  // Every level loads when it is first opened.
  import Dialog from "../ui/Dialog.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import { SvelteSet } from "svelte/reactivity";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete, confirmDeleteWithOption } from "../state/confirm.svelte";
  import DbIcon from "./DbIcon.svelte";
  import type {
    OpenConsoleRequest as ConsoleRequest,
    OpenTableRequest,
  } from "../database/dbStore.svelte";
  import { CLIENT_NAMES, dbStore } from "../database/dbStore.svelte";
  import "../database/dbui.css";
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
    /** Databases of a connection were dropped. */
    ondropped?: (c: Connection, names: string[]) => void;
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
    ondropped,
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
  // Databases picked with ⌘/⇧-click, all of one connection.
  const dbSel = new SvelteSet<string>();
  let dbSelConn = $state("");
  let dbAnchor = "";
  let dropper = $state<{ conn: Connection; filter: string; picked: SvelteSet<string> } | null>(
    null,
  );
  type DropItem = {
    name: string;
    state: "pending" | "running" | "done" | "failed" | "skipped";
    error: string;
  };
  let dropRun = $state<{
    conn: Connection;
    items: DropItem[];
    done: boolean;
    stop: boolean;
  } | null>(null);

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

  function onRowClick(e: MouseEvent, r: Row) {
    if (r.kind === "db" && r.conn && (e.metaKey || e.ctrlKey || e.shiftKey)) {
      pickDb(e, r);
      return;
    }
    dbSel.clear();
    if (r.kind === "db" && r.conn) {
      dbSelConn = r.conn.id;
      dbSel.add(r.db!);
      dbAnchor = r.db!;
    }
    toggle(r);
  }

  /** ⌘-click adds or removes one database, ⇧-click picks the range from the last one. */
  function pickDb(e: MouseEvent, r: Row) {
    selectedKey = r.key;
    if (dbSelConn !== r.conn!.id) {
      dbSel.clear();
      dbSelConn = r.conn!.id;
      dbAnchor = "";
    }
    if (e.shiftKey && dbAnchor) {
      const names = rows
        .filter((x) => x.kind === "db" && x.conn?.id === dbSelConn)
        .map((x) => x.db!);
      const a = names.indexOf(dbAnchor);
      const b = names.indexOf(r.db!);
      if (a >= 0 && b >= 0) {
        if (!(e.metaKey || e.ctrlKey)) dbSel.clear();
        for (const n of names.slice(Math.min(a, b), Math.max(a, b) + 1)) dbSel.add(n);
        return;
      }
    }
    if (dbSel.has(r.db!)) dbSel.delete(r.db!);
    else dbSel.add(r.db!);
    dbAnchor = r.db!;
  }

  function onTreeKey(e: KeyboardEvent) {
    if ((e.key !== "Delete" && e.key !== "Backspace") || dbSel.size === 0) return;
    const c = connections.find((x) => x.id === dbSelConn);
    if (!c || c.readOnly) return;
    e.preventDefault();
    void dropDatabases(c, [...dbSel]);
  }

  // ---- dropping databases ----

  function dbInfo(c: Connection, name: string): DatabaseInfo | undefined {
    return (dbs[c.id] ?? []).find((d) => d.name === name);
  }

  function globMatch(name: string, filter: string): boolean {
    const f = filter.trim();
    if (!f) return true;
    if (!/[*?]/.test(f)) return name.toLowerCase().includes(f.toLowerCase());
    const re = f
      .split("")
      .map((ch) => (ch === "*" ? ".*" : ch === "?" ? "." : ch.replace(/[.+^${}()|[\]\\]/g, "\\$&")))
      .join("");
    return new RegExp(`^${re}$`, "i").test(name);
  }

  function openDropper(c: Connection, picked: string[] = []) {
    dropper = { conn: c, filter: "", picked: new SvelteSet(picked) };
    if (!dbs[c.id]) void loadDbs(c);
  }

  async function dropDatabases(c: Connection, names: string[]) {
    if (c.readOnly) return ide.notify("The connection is read-only");
    const blocked = names.filter((n) => dbInfo(c, n)?.protected);
    const ok = names.filter((n) => !dbInfo(c, n)?.protected);
    if (ok.length === 0) {
      const n = blocked[0];
      return ide.notify(`${n} cannot be dropped: ${dbInfo(c, n)?.protected ?? "protected"}`);
    }
    const size = (n: string) => Math.max(0, dbInfo(c, n)?.sizeBytes ?? 0);
    const total = ok.reduce((sum, n) => sum + size(n), 0);
    const prod = c.env === "production";
    const one = ok.length === 1;
    const ans = await confirmDeleteWithOption({
      title: one ? "Drop Database" : `Drop ${ok.length} Databases`,
      message: one
        ? `This permanently deletes the database ${ok[0]} on ${c.name}, with all its schemas, tables and data.`
        : `This permanently deletes ${ok.length} databases on ${c.name}, with all their schemas, tables and data.`,
      items: ok.map((n) => (bytes(size(n)) ? `${n}  ·  ${bytes(size(n))}` : n)),
      detail: [
        total > 0 && !one ? `Total size: ${bytes(total)}.` : "",
        blocked.length ? `Skipped, protected: ${blocked.join(", ")}.` : "",
        prod ? "This is a PRODUCTION connection." : "This cannot be undone.",
      ]
        .filter(Boolean)
        .join(" "),
      confirmLabel: one ? "Drop" : `Drop ${ok.length}`,
      option:
        c.driver === "postgres"
          ? {
              label: "Terminate active connections",
              hint: "Closes other sessions that use the database (DROP DATABASE … WITH (FORCE)).",
            }
          : undefined,
      typeToConfirm: prod ? (one ? ok[0] : String(ok.length)) : undefined,
    });
    if (!ans.ok) return;
    dropper = null;
    dbSel.clear();
    dropRun = {
      conn: c,
      items: ok.map((name) => ({ name, state: "pending", error: "" })),
      done: false,
      stop: false,
    };
    const run = dropRun;
    for (const it of run.items) {
      if (run.stop) {
        it.state = "skipped";
        continue;
      }
      it.state = "running";
      try {
        const [res] = (await DatabaseService.DropDatabases(c.id, [it.name], ans.option)) ?? [];
        it.error = res?.error ?? "";
        it.state = it.error ? "failed" : "done";
      } catch (err) {
        it.error = errText(err);
        it.state = "failed";
      }
    }
    run.done = true;
    const dropped = run.items.filter((i) => i.state === "done").map((i) => i.name);
    if (dropped.length) {
      ondropped?.(c, dropped);
      onchanged();
    }
    refreshConnection(c);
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

  const activeConn = $derived(connections.find((c) => c.id === activeId) ?? null);

  function newConsole(c: Connection) {
    onconsole({ conn: c, database: "", schema: "", newTab: true });
  }

  function disconnect(c: Connection) {
    void DatabaseService.Disconnect(c.id);
    refreshConnection(c);
    expanded.delete(k("c", c.id));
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

  /** "Drop Database…" for one database, or for the whole ⌘/⇧ selection it belongs to. */
  function dropDbItem(c: Connection, name: string): ContextMenuItem {
    const many = dbSelConn === c.id && dbSel.has(name) && dbSel.size > 1;
    if (!many) {
      dbSel.clear();
      dbSelConn = c.id;
      dbSel.add(name);
      dbAnchor = name;
    }
    const names = many ? [...dbSel] : [name];
    const why = c.readOnly
      ? "read-only connection"
      : many
        ? ""
        : (dbInfo(c, name)?.protected ?? "");
    return {
      label: `${many ? `Drop ${names.length} Databases…` : "Drop Database…"}${why ? ` (${why})` : ""}`,
      danger: true,
      disabled: !!why,
      action: () => void dropDatabases(c, names),
    };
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
        { label: "New Console", action: () => newConsole(c) },
        { label: `Open ${CLIENT_NAMES[c.driver]}`, action: () => void dbStore.openClient(c) },
        ...(c.ssh?.enabled && c.driver !== "sqlite"
          ? [{ label: "Open SSH Terminal", action: () => dbStore.openSSHTerminal(c) }]
          : []),
        { label: "Refresh", action: () => refreshConnection(c) },
        ...(c.driver === "sqlite"
          ? []
          : [
              { label: "Choose Databases…", action: () => openChooser(c) },
              {
                label: c.readOnly ? "Drop Databases… (read-only connection)" : "Drop Databases…",
                danger: true,
                disabled: c.readOnly,
                action: () => openDropper(c),
              },
            ]),
        { divider: true },
        { label: "Edit Connection…", action: () => onedit(c) },
        { label: "Duplicate", action: () => onduplicate(c) },
        { label: "Disconnect", action: () => disconnect(c) },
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
        {
          label: `Open ${CLIENT_NAMES[c.driver]}`,
          action: () => void dbStore.openClient(c, r.db!),
        },
        { label: "Copy Name", action: () => void copy(r.db!) },
        { divider: true },
        { label: "Choose Databases…", action: () => openChooser(c) },
        { divider: true },
        dropDbItem(c, r.db!),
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
  <div class="dbt-bar">
    <button type="button" class="dbt-btn" title="New connection" onclick={onnew}>
      <DbIcon name="plus" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Refresh the selected connection"
      disabled={!activeConn}
      onclick={() => activeConn && refreshConnection(activeConn)}
    >
      <DbIcon name="refresh" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="New query console for the selected connection"
      disabled={!activeConn}
      onclick={() => activeConn && newConsole(activeConn)}
    >
      <DbIcon name="new-console" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Choose which databases the tree shows"
      disabled={!activeConn || activeConn.driver === "sqlite"}
      onclick={() => activeConn && openChooser(activeConn)}
    >
      <DbIcon name="databases" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Edit the selected connection"
      disabled={!activeConn}
      onclick={() => activeConn && onedit(activeConn)}
    >
      <DbIcon name="edit" />
    </button>
    <button
      type="button"
      class="dbt-btn"
      title="Disconnect the selected connection"
      disabled={!activeConn}
      onclick={() => activeConn && disconnect(activeConn)}
    >
      <DbIcon name="disconnect" />
    </button>
    <span class="dbt-spacer"></span>
    {#if foundCount > 0}
      <button
        type="button"
        class="dbt-btn labeled found"
        title="Database settings found in this project"
        onclick={() => onshowfound?.()}
      >
        ⤓ {foundCount}
      </button>
    {/if}
    <button type="button" class="dbt-btn" title="Collapse all" onclick={() => expanded.clear()}>
      <DbIcon name="collapse" />
    </button>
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
  <div class="tree" role="tree" tabindex="-1" onkeydown={onTreeKey}>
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
            (r.kind === "conn" && r.conn?.id === activeId && !selectedKey) ||
            (r.kind === "db" && dbSelConn === r.conn?.id && dbSel.has(r.db!))}
          style:padding-left="{4 + r.depth * 14}px"
          style:--conn-color={color || "transparent"}
          title={r.title ??
            (r.kind === "conn" && r.conn
              ? r.conn.driver === "sqlite"
                ? r.conn.file
                : `${r.conn.user}@${r.conn.host}:${r.conn.port}/${r.conn.database}`
              : undefined)}
          onclick={(e) => onRowClick(e, r)}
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

{#if dropper}
  {@const all = dbs[dropper.conn.id] ?? []}
  {@const shown = all.filter((d) => globMatch(d.name, dropper!.filter))}
  {@const pickedSize = all
    .filter((d) => dropper!.picked.has(d.name))
    .reduce((sum, d) => sum + Math.max(0, d.sizeBytes), 0)}
  <Dialog
    title="Drop Databases on {dropper.conn.name}"
    width={480}
    onclose={() => (dropper = null)}
  >
    <div class="drop-filter">
      <input
        class="dlg-input"
        bind:value={dropper.filter}
        placeholder="Filter, e.g. test_* (wildcards * ?)"
        spellcheck="false"
      />
      <button
        type="button"
        class="dlg-btn"
        onclick={() => {
          for (const d of shown) if (!d.protected) dropper!.picked.add(d.name);
        }}
      >
        Select All Matching
      </button>
      <button type="button" class="dlg-btn" onclick={() => dropper!.picked.clear()}>Clear</button>
    </div>
    <div class="dlg-list drop-list">
      <div class="dlg-list-items">
        {#each shown as d (d.name)}
          <label
            class="dlg-list-item"
            class:locked={!!d.protected}
            title={d.protected || undefined}
          >
            <input
              type="checkbox"
              disabled={!!d.protected}
              checked={dropper.picked.has(d.name)}
              onchange={(e) => {
                if ((e.currentTarget as HTMLInputElement).checked) dropper!.picked.add(d.name);
                else dropper!.picked.delete(d.name);
              }}
            />
            <span>{d.name}</span>
            {#if d.protected}<span class="muted">{d.protected}</span>{/if}
            <span class="muted right">{bytes(d.sizeBytes)}</span>
          </label>
        {:else}
          <div class="dlg-empty">
            {loading.has(k("c", dropper.conn.id))
              ? "Loading…"
              : errors[k("c", dropper.conn.id)] || (all.length ? "No matches" : "No databases")}
          </div>
        {/each}
      </div>
    </div>
    <span class="dlg-hint">
      {dropper.picked.size} selected{pickedSize > 0 ? ` · ${bytes(pickedSize)}` : ""}. System
      databases and the connection's own database cannot be dropped.
    </span>
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => (dropper = null)}>Cancel</button>
      <button
        type="button"
        class="dlg-btn danger"
        disabled={dropper!.picked.size === 0}
        onclick={() => void dropDatabases(dropper!.conn, [...dropper!.picked])}
      >
        Drop {dropper!.picked.size || ""}…
      </button>
    {/snippet}
  </Dialog>
{/if}

{#if dropRun}
  {@const done = dropRun.items.filter((i) => i.state === "done").length}
  {@const failed = dropRun.items.filter((i) => i.state === "failed").length}
  <Dialog
    title={dropRun.done
      ? `Dropped ${done} of ${dropRun.items.length}`
      : `Dropping databases… ${done + failed + 1}/${dropRun.items.length}`}
    width={480}
    onclose={() => {
      if (dropRun?.done) dropRun = null;
    }}
  >
    <div class="dlg-list drop-list">
      <div class="dlg-list-items">
        {#each dropRun.items as it (it.name)}
          <div class="drop-item {it.state}">
            <span class="state">
              {it.state === "done"
                ? "✓"
                : it.state === "failed"
                  ? "✗"
                  : it.state === "running"
                    ? "…"
                    : it.state === "skipped"
                      ? "–"
                      : "·"}
            </span>
            <span class="name">{it.name}</span>
            {#if it.error}<span class="err">{it.error}</span>{/if}
            {#if it.state === "skipped"}<span class="muted">stopped</span>{/if}
          </div>
        {/each}
      </div>
    </div>
    {#if dropRun.done && failed > 0}
      <span class="dlg-hint">{failed} failed; the rest were dropped.</span>
    {/if}
    {#snippet footer()}
      {#if dropRun!.done}
        <button type="button" class="dlg-btn primary" onclick={() => (dropRun = null)}>
          Close
        </button>
      {:else}
        <button
          type="button"
          class="dlg-btn"
          disabled={dropRun!.stop}
          onclick={() => (dropRun!.stop = true)}
        >
          Stop After Current
        </button>
      {/if}
    {/snippet}
  </Dialog>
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
  .drop-filter {
    display: flex;
    gap: 6px;
    margin-bottom: 8px;
  }
  .drop-filter .dlg-input {
    flex: 1;
  }
  .drop-list .dlg-list-items {
    max-height: 320px;
  }
  .locked {
    opacity: 0.55;
  }
  .drop-item {
    display: flex;
    gap: 8px;
    align-items: baseline;
    padding: 3px 10px;
    font-size: 12px;
  }
  .drop-item .state {
    width: 12px;
    text-align: center;
  }
  .drop-item.done .state {
    color: var(--green);
  }
  .drop-item.failed .state,
  .drop-item .err {
    color: var(--red);
  }
  .drop-item .err {
    font-size: 11px;
    overflow-wrap: anywhere;
  }
  .drop-item .muted {
    color: var(--text-muted);
  }
  .explorer {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .found {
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
