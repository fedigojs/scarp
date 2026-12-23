/** Data side of the table view: CSV parsing, column sizes and names, copying. No DOM here. */

function extOf(path: string): string {
  const name = path.split(/[\\/]/).pop() ?? "";
  const dot = name.lastIndexOf(".");
  return dot < 0 ? "" : name.slice(dot + 1).toLowerCase();
}

export function isDelimitedText(path: string): boolean {
  return ["csv", "tsv"].includes(extOf(path));
}

/** Workbook formats internal/spreadsheet can read. */
export function isWorkbook(path: string): boolean {
  return ["xlsx", "xlsm", "xltx", "xltm"].includes(extOf(path));
}

/**
 * Splits delimited text into records (RFC 4180): quoted fields may hold delimiters, line breaks
 * and doubled quotes. An opening quote that is never closed is taken as an ordinary character,
 * so one stray quote cannot swallow the rest of the file.
 */
export function parseDelimited(text: string, delimiter: string, maxRecords = Infinity): string[][] {
  const rows: string[][] = [];
  const end = text.length;
  let pos = text.charCodeAt(0) === 0xfeff ? 1 : 0;
  let row: string[] = [];

  while (pos < end && rows.length < maxRecords) {
    let field = "";
    if (text[pos] === '"') {
      const quoted = readQuoted(text, pos);
      if (quoted) {
        field = quoted.value;
        pos = quoted.next;
      }
    }
    // The rest of the field, or all of it when there were no quotes.
    const from = pos;
    while (pos < end) {
      const ch = text[pos];
      if (ch === delimiter || ch === "\n" || ch === "\r") break;
      pos++;
    }
    row.push(field + text.slice(from, pos));

    if (text[pos] === delimiter) {
      pos++;
      // A delimiter at the very end of the file still starts one more, empty field.
      if (pos < end) continue;
      row.push("");
    } else if (text[pos] === "\r" && text[pos + 1] === "\n") {
      pos += 2;
    } else {
      pos++;
    }
    rows.push(row);
    row = [];
  }
  return rows;
}

function readQuoted(text: string, open: number): { value: string; next: number } | null {
  let value = "";
  let from = open + 1;
  for (;;) {
    const quote = text.indexOf('"', from);
    if (quote < 0) return null;
    value += text.slice(from, quote);
    if (text[quote + 1] !== '"') return { value, next: quote + 1 };
    value += '"';
    from = quote + 2;
  }
}

const DELIMITERS = [",", ";", "\t", "|"];
const SAMPLE_CHARS = 64 * 1024;
const SAMPLE_RECORDS = 30;

/** The delimiter that splits the first records most evenly; spreadsheets often save with ";". */
export function detectDelimiter(text: string, path = ""): string {
  const fallback = extOf(path) === "tsv" ? "\t" : ",";
  const sample = text.slice(0, SAMPLE_CHARS);
  let best = fallback;
  let bestScore = 0;
  for (const d of DELIMITERS) {
    const records = parseDelimited(sample, d, SAMPLE_RECORDS).filter((r) => r.length > 1 || r[0]);
    if (sample.length < text.length && records.length > 1) records.pop(); // may be cut
    const width = records[0]?.length ?? 0;
    if (width < 2) continue;
    const even = records.filter((r) => r.length === width).length / records.length;
    // Evenness decides; the number of columns only breaks ties.
    const score = even + Math.min(width, 100) / 10_000 + (d === fallback ? 0.00005 : 0);
    if (score > bestScore) {
      best = d;
      bestScore = score;
    }
  }
  return best;
}

export function columnCount(rows: string[][]): number {
  let n = 0;
  for (const r of rows) if (r.length > n) n = r.length;
  return n;
}

/** Spreadsheet column name: 0 -> A, 25 -> Z, 26 -> AA. */
export function columnName(index: number): string {
  let name = "";
  for (let n = index + 1; n > 0; n = Math.floor((n - 1) / 26)) {
    name = String.fromCharCode(65 + ((n - 1) % 26)) + name;
  }
  return name;
}

const NUMBER = /^[-+]?(\d{1,3}([ ,\u00a0\u202f]\d{3})+|\d+)?([.,]\d+)?([eE][-+]?\d+)?\s?%?$/;

/** Looks like a number, so it is aligned to the right. */
export function isNumeric(value: string): boolean {
  return value.length < 40 && /\d/.test(value) && NUMBER.test(value);
}

const CHAR_WIDTH = 7.3;
const CELL_PADDING = 18;
export const MIN_COLUMN_WIDTH = 48;
const MAX_AUTO_WIDTH = 380;

/** Column widths that fit the first rows and a sample of the rest. */
export function columnWidths(rows: string[][], columns: number): number[] {
  const longest = new Array<number>(columns).fill(0);
  const step = Math.max(1, Math.floor(rows.length / 500));
  for (let r = 0; r < rows.length; r += r < 200 ? 1 : step) {
    const row = rows[r];
    for (let c = 0; c < row.length; c++) {
      if (row[c].length > longest[c]) longest[c] = row[c].length;
    }
  }
  return longest.map((n) =>
    Math.round(Math.min(MAX_AUTO_WIDTH, Math.max(MIN_COLUMN_WIDTH, n * CHAR_WIDTH + CELL_PADDING))),
  );
}

/** Indexes of the rows with the text in any cell (ignoring case); null = all rows. */
export function matchingRows(rows: string[][], text: string, from: number): number[] | null {
  const needle = text.trim().toLowerCase();
  if (!needle) return null;
  const out: number[] = [];
  for (let r = from; r < rows.length; r++) {
    if (rows[r].some((cell) => cell.toLowerCase().includes(needle))) out.push(r);
  }
  return out;
}

/** Tab-separated text that spreadsheets paste back into the same cells. */
export function toClipboardText(cells: string[][]): string {
  // A single cell is copied as it is.
  if (cells.length === 1 && cells[0].length === 1) return cells[0][0];
  return cells
    .map((row) =>
      row.map((v) => (/["\t\r\n]/.test(v) ? `"${v.replaceAll('"', '""')}"` : v)).join("\t"),
    )
    .join("\n");
}

/** Index of the last offset that is <= value; offsets are ascending and start with 0. */
export function offsetIndex(offsets: number[], value: number): number {
  let lo = 0;
  let hi = offsets.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (offsets[mid] <= value) lo = mid;
    else hi = mid - 1;
  }
  return lo;
}
