/**
 * Splits SQL text into statements on top-level semicolons, skipping quoted strings, quoted
 * identifiers, comments and PostgreSQL dollar-quoted bodies. Returns [from, to) ranges.
 */
export function splitStatements(text: string): Array<{ from: number; to: number }> {
  const out: Array<{ from: number; to: number }> = [];
  let start = 0;
  let i = 0;
  const n = text.length;
  while (i < n) {
    const c = text[i];
    const next = text[i + 1];
    if (c === "-" && next === "-") {
      const nl = text.indexOf("\n", i);
      i = nl === -1 ? n : nl + 1;
      continue;
    }
    if (c === "#" && (i === 0 || text[i - 1] === "\n")) {
      // MySQL line comment at line start
      const nl = text.indexOf("\n", i);
      i = nl === -1 ? n : nl + 1;
      continue;
    }
    if (c === "/" && next === "*") {
      const end = text.indexOf("*/", i + 2);
      i = end === -1 ? n : end + 2;
      continue;
    }
    if (c === "'" || c === '"' || c === "`") {
      let j = i + 1;
      while (j < n) {
        if (text[j] === "\\" && c !== '"') {
          j += 2;
          continue;
        }
        if (text[j] === c) {
          if (text[j + 1] === c) {
            j += 2; // doubled quote escape
            continue;
          }
          break;
        }
        j++;
      }
      i = j + 1;
      continue;
    }
    if (c === "$") {
      const m = /^\$([A-Za-z_][A-Za-z0-9_]*)?\$/.exec(text.slice(i, i + 64));
      if (m) {
        const tag = m[0];
        const end = text.indexOf(tag, i + tag.length);
        i = end === -1 ? n : end + tag.length;
        continue;
      }
    }
    if (c === ";") {
      out.push({ from: start, to: i });
      start = i + 1;
    }
    i++;
  }
  out.push({ from: start, to: n });
  return out.filter((r) => text.slice(r.from, r.to).trim() !== "");
}

/** The statement containing (or nearest before) the cursor position. */
export function statementAt(text: string, pos: number): { from: number; to: number } | null {
  const parts = splitStatements(text);
  if (parts.length === 0) return null;
  for (const p of parts) {
    if (pos >= p.from && pos <= p.to + 1) return p;
  }
  let best = parts[0];
  for (const p of parts) if (p.from <= pos) best = p;
  return best;
}

export function quoteIdent(driver: string, name: string): string {
  if (driver === "mysql") return "`" + name.replace(/`/g, "``") + "`";
  return '"' + name.replace(/"/g, '""') + '"';
}

export function qualifiedName(driver: string, schema: string, table: string): string {
  if (driver === "sqlite" || (driver === "postgres" && schema === "public") || !schema) {
    return quoteIdent(driver, table);
  }
  return `${quoteIdent(driver, schema)}.${quoteIdent(driver, table)}`;
}

function csvCell(v: string | null): string {
  if (v === null) return "";
  return /[",\n\r]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
}

export function toCSV(columns: string[], rows: Array<Array<string | null>>): string {
  return [columns.map(csvCell).join(","), ...rows.map((r) => r.map(csvCell).join(","))].join("\n");
}

export function toJSON(columns: string[], rows: Array<Array<string | null>>): string {
  return JSON.stringify(
    rows.map((r) => Object.fromEntries(columns.map((c, i) => [c, r[i]]))),
    null,
    2,
  );
}
