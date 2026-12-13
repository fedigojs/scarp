// Helpers for the table view's filters: column kinds, SQL literals, the WHERE example,
// completion context, quick column filters and the per-table filter history.

import type { ColumnInfo } from "../../../bindings/scarp/internal/database/models";
import { quoteIdent } from "./sqlSplit";

export type ColumnKind = "number" | "date" | "bool" | "text" | "binary";

export function columnKind(type: string): ColumnKind {
  const t = type.toLowerCase();
  if (/bytea|blob|binary/.test(t)) return "binary";
  if (/interval/.test(t)) return "text"; // before /int/
  if (/^bool|^bit\(1\)|tinyint\(1\)/.test(t)) return "bool";
  if (/int|numeric|decimal|real|double|float|serial|money/.test(t)) return "number";
  if (/date|time/.test(t)) return "date";
  return "text";
}

const RESERVED = new Set(
  (
    "all and any as asc between by case check column constraint create cross default desc " +
    "distinct do else end except false fetch for foreign from full grant group having in " +
    "index inner insert interval into is join key left like limit natural not null offset on " +
    "or order outer primary references right select set some table then to true union unique " +
    "user using values when where with"
  ).split(" "),
);

/** A column name as typed by a person: bare when it can be, quoted otherwise. */
export function ident(driver: string, name: string): string {
  const bare = driver === "postgres" ? /^[a-z_][a-z0-9_$]*$/ : /^[A-Za-z_][A-Za-z0-9_$]*$/;
  return bare.test(name) && !RESERVED.has(name.toLowerCase()) ? name : quoteIdent(driver, name);
}

/** A value as an SQL literal: numbers stay bare in number columns, the rest is quoted. */
export function sqlLiteral(driver: string, value: string | null, kind: ColumnKind): string {
  if (value === null) return "NULL";
  if (kind === "number" && /^-?\d+(\.\d+)?([eE][-+]?\d+)?$/.test(value)) return value;
  let v = value.replace(/'/g, "''");
  if (driver === "mysql") v = v.replace(/\\/g, "\\\\");
  return `'${v}'`;
}

const DATE_PREFERRED = ["created_at", "createdat", "created", "updated_at", "updatedat", "date"];

/** An example condition built from a real column of the table. */
export function exampleCondition(
  driver: string,
  meta: ColumnInfo[],
  keyColumns: string[],
  firstRow: Record<string, string | null> | null,
): string {
  const dates = meta.filter((m) => columnKind(m.type) === "date");
  const date =
    dates.find((m) => DATE_PREFERRED.includes(m.name.toLowerCase())) ??
    dates.find((m) => /created|updated|_at$|date/i.test(m.name)) ??
    dates[0];
  if (date) {
    const col = ident(driver, date.name);
    if (driver === "mysql") return `${col} > NOW() - INTERVAL 1 DAY`;
    if (driver === "sqlite") return `${col} > datetime('now', '-1 day')`;
    return `${col} > now() - interval '1 day'`;
  }
  const key = keyColumns[0] ?? meta.find((m) => m.name.toLowerCase() === "id")?.name;
  if (key) {
    const m = meta.find((x) => x.name === key);
    const kind = columnKind(m?.type ?? "");
    const v = firstRow?.[key];
    const lit = v != null ? sqlLiteral(driver, v, kind) : kind === "number" ? "1" : "'…'";
    return `${ident(driver, key)} = ${lit}`;
  }
  const text = meta.find((m) => columnKind(m.type) === "text");
  if (text) return `${ident(driver, text.name)} LIKE '%…%'`;
  return meta[0] ? `${ident(driver, meta[0].name)} IS NOT NULL` : "id > 100";
}

// ---- quick column filters ----

/** A filter set from a column header: a list of values, or a range. */
export type ColumnFilter =
  | { type: "values"; except: boolean; values: Array<string | null> }
  | { type: "range"; from: string; to: string };

export function columnFilterSQL(
  driver: string,
  column: string,
  kind: ColumnKind,
  f: ColumnFilter,
): string {
  const col = ident(driver, column);
  if (f.type === "range") {
    const parts: string[] = [];
    if (f.from.trim()) parts.push(`${col} >= ${sqlLiteral(driver, f.from.trim(), kind)}`);
    if (f.to.trim()) parts.push(`${col} <= ${sqlLiteral(driver, f.to.trim(), kind)}`);
    return parts.join(" AND ");
  }
  const hasNull = f.values.includes(null);
  const lits = f.values
    .filter((v): v is string => v !== null)
    .map((v) => sqlLiteral(driver, v, kind));
  const list = lits.length === 1 ? `= ${lits[0]}` : `IN (${lits.join(", ")})`;
  const notList = lits.length === 1 ? `<> ${lits[0]}` : `NOT IN (${lits.join(", ")})`;
  if (!f.except) {
    if (!lits.length) return hasNull ? `${col} IS NULL` : "1 = 0";
    return hasNull ? `(${col} ${list} OR ${col} IS NULL)` : `${col} ${list}`;
  }
  // Every value but the listed ones. NOT IN never matches NULL, so NULL rows stay only
  // when NULL is not among the excluded values.
  if (!lits.length) return hasNull ? `${col} IS NOT NULL` : "";
  return hasNull ? `${col} ${notList}` : `(${col} ${notList} OR ${col} IS NULL)`;
}

/** True when c is one parenthesized group, e.g. "(a OR b)" but not "(a) OR (b)". */
function isOneGroup(c: string): boolean {
  if (!c.startsWith("(")) return false;
  let depth = 0;
  let quote = "";
  for (let i = 0; i < c.length; i++) {
    const ch = c[i];
    if (quote) {
      if (ch === quote) quote = "";
      continue;
    }
    if (ch === "'" || ch === '"' || ch === "`") quote = ch;
    else if (ch === "(") depth++;
    else if (ch === ")" && --depth === 0) return i === c.length - 1;
  }
  return false;
}

/** Joins conditions with AND, wrapping each so OR inside one stays inside it. */
export function joinConditions(conds: string[]): string {
  const xs = conds.map((c) => c.trim()).filter(Boolean);
  if (xs.length <= 1) return xs[0] ?? "";
  return xs.map((c) => (/\bor\b/i.test(c) && !isOneGroup(c) ? `(${c})` : c)).join(" AND ");
}

// ---- history ----

const HISTORY_MAX = 20;

function historyKey(connId: string, database: string, schema: string, table: string): string {
  return `scarp.db.filters:${connId}:${database}:${schema}.${table}`;
}

export function loadHistory(connId: string, database: string, schema: string, table: string) {
  try {
    const raw = localStorage.getItem(historyKey(connId, database, schema, table));
    const v: unknown = raw ? JSON.parse(raw) : [];
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

export function saveHistory(
  connId: string,
  database: string,
  schema: string,
  table: string,
  items: string[],
) {
  try {
    const key = historyKey(connId, database, schema, table);
    if (items.length) localStorage.setItem(key, JSON.stringify(items.slice(0, HISTORY_MAX)));
    else localStorage.removeItem(key);
  } catch {
    // Storage full or off: history is a convenience.
  }
}

export function pushHistory(items: string[], cond: string): string[] {
  const c = cond.trim();
  if (!c) return items;
  return [c, ...items.filter((x) => x !== c)].slice(0, HISTORY_MAX);
}

// ---- completion ----

export type CompletionContext =
  | { kind: "column"; prefix: string }
  | { kind: "operator"; prefix: string; column: string }
  | { kind: "value"; prefix: string; column: string; quoted: boolean }
  | { kind: "is"; prefix: string }
  | { kind: "logic"; prefix: string };

type Tok = { t: "word" | "ident" | "str" | "num" | "op" | "punct"; v: string; open?: boolean };

function tokenize(s: string): Tok[] {
  const out: Tok[] = [];
  const re =
    /\s+|'(?:[^']|'')*('?)|"(?:[^"]|"")*("?)|`(?:[^`]|``)*(`?)|-?\d+(?:\.\d+)?|[A-Za-z_][A-Za-z0-9_$]*|<=|>=|<>|!=|=|<|>|[(),]|./gy;
  let m: RegExpExecArray | null;
  while ((m = re.exec(s))) {
    const v = m[0];
    if (/^\s/.test(v)) continue;
    if (v[0] === "'") out.push({ t: "str", v, open: !m[1] });
    else if (v[0] === '"' || v[0] === "`")
      out.push({
        t: "ident",
        v: v.slice(1, m[2] || m[3] ? -1 : undefined).replace(/""|``/g, (x) => x[0]),
        open: !(m[2] || m[3]),
      });
    else if (/^-?\d/.test(v)) out.push({ t: "num", v });
    else if (/^[A-Za-z_]/.test(v)) out.push({ t: "word", v });
    else if (/^[(),]$/.test(v)) out.push({ t: "punct", v });
    else out.push({ t: "op", v });
  }
  return out;
}

const COMPARE = new Set(["=", "<>", "!=", ">", "<", ">=", "<=", "like", "ilike", "between"]);
const LOGIC = new Set(["and", "or", "not", "where"]);

/** What to suggest for the text before the caret. */
export function completionContext(before: string, columns: string[]): CompletionContext {
  const toks = tokenize(before);
  const endsWithSpace = /\s$/.test(before) || before === "";
  let partial: Tok | null = null;
  const last = toks[toks.length - 1];
  if (!endsWithSpace && last && last.t !== "punct") partial = toks.pop() ?? null;
  // A closed string or a number directly before the caret is a finished value.
  if (partial && ((partial.t === "str" && !partial.open) || partial.t === "num")) {
    toks.push(partial);
    partial = null;
  }
  const prefix = partial ? (partial.t === "str" ? partial.v.slice(1) : partial.v) : "";
  const isCol = (t?: Tok) =>
    !!t &&
    (t.t === "ident" || t.t === "word") &&
    columns.some((c) => c.toLowerCase() === t.v.toLowerCase());
  const colName = (t: Tok) => columns.find((c) => c.toLowerCase() === t.v.toLowerCase()) ?? t.v;

  if (partial?.t === "str") {
    const col = valueColumn(toks, isCol);
    if (col) return { kind: "value", prefix, column: colName(col), quoted: true };
  }
  const p = toks[toks.length - 1];
  const pl = p?.v.toLowerCase();
  if (pl === "and" && betweenOpen(toks.slice(0, -1))) {
    const col = valueColumn(toks, isCol);
    return { kind: "value", prefix, column: col ? colName(col) : "", quoted: false };
  }
  if (!p || (p.t === "word" && LOGIC.has(pl!)) || (p.t === "punct" && p.v === "(" && !inList(toks)))
    return { kind: "column", prefix };
  if (
    isCol(p) &&
    !(p.t === "word" && toks.length >= 2 && toks[toks.length - 2].v.toLowerCase() === "is")
  )
    return { kind: "operator", prefix, column: colName(p) };
  if (pl === "is" || (pl === "not" && toks[toks.length - 2]?.v.toLowerCase() === "is"))
    return { kind: "is", prefix };
  const col = valueColumn(toks, isCol);
  if (col && (COMPARE.has(pl!) || (p.t === "punct" && (p.v === "(" || p.v === ","))))
    return { kind: "value", prefix, column: colName(col), quoted: false };
  return { kind: "logic", prefix };
}

/** True when the last BETWEEN has no AND yet. */
function betweenOpen(toks: Tok[]): boolean {
  for (let i = toks.length - 1; i >= 0; i--) {
    const v = toks[i].v.toLowerCase();
    if (v === "between") return true;
    if (v === "and" || v === "or") return false;
  }
  return false;
}

function inList(toks: Tok[]): boolean {
  return toks[toks.length - 2]?.v.toLowerCase() === "in";
}

/** The column a value being typed belongs to: the one before the operator or IN (. */
function valueColumn(toks: Tok[], isCol: (t?: Tok) => boolean): Tok | null {
  let depth = 0;
  for (let i = toks.length - 1; i >= 0; i--) {
    const t = toks[i];
    const v = t.v.toLowerCase();
    if (t.t === "punct" && t.v === ")") depth++;
    else if (t.t === "punct" && t.v === "(") {
      if (depth === 0 && toks[i - 1]?.v.toLowerCase() === "in") {
        let j = i - 2;
        if (toks[j]?.v.toLowerCase() === "not") j--;
        return isCol(toks[j]) ? toks[j] : null;
      }
      depth = Math.max(0, depth - 1);
    } else if (depth === 0 && (COMPARE.has(v) || (t.t === "op" && COMPARE.has(t.v)))) {
      let j = i - 1;
      if (toks[j]?.v.toLowerCase() === "not") j--;
      return isCol(toks[j]) ? toks[j] : null;
    } else if (depth === 0 && t.t === "word" && (v === "or" || v === "where")) return null;
    else if (depth === 0 && t.t === "word" && v === "and") {
      // AND belongs to BETWEEN … AND: keep looking; otherwise it starts a new condition.
      if (!betweenOpen(toks.slice(0, i))) return null;
    }
  }
  return null;
}

export const OPERATORS: Array<{ label: string; insert: string; hint: string }> = [
  { label: "=", insert: "= ", hint: "equals" },
  { label: "<>", insert: "<> ", hint: "not equal" },
  { label: ">", insert: "> ", hint: "" },
  { label: "<", insert: "< ", hint: "" },
  { label: ">=", insert: ">= ", hint: "" },
  { label: "<=", insert: "<= ", hint: "" },
  { label: "LIKE", insert: "LIKE '%", hint: "text pattern, % = anything" },
  { label: "ILIKE", insert: "ILIKE '%", hint: "pattern, any case" },
  { label: "IN (", insert: "IN (", hint: "one of a list" },
  { label: "NOT IN (", insert: "NOT IN (", hint: "none of a list" },
  { label: "BETWEEN", insert: "BETWEEN ", hint: "a AND b" },
  { label: "IS NULL", insert: "IS NULL ", hint: "" },
  { label: "IS NOT NULL", insert: "IS NOT NULL ", hint: "" },
];
