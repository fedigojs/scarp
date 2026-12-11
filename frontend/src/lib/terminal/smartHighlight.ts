// Smart highlighting for plain terminal output.
//
// Many tools (log aggregators, Procfile runners, cloudflared, celery, docker compose logs piped
// through other programs...) print plain, uncolored text. This stream transformer adds ANSI
// colors to well-known patterns — log levels, timestamps, URLs, `[process]` prefixes,
// key=value pairs, PASS/FAIL markers — but only to text that the program did not color itself:
// as soon as an SGR color sequence is active, text passes through untouched until a reset.
// Full-screen apps (alternate screen: vim, htop, less) are never touched.

const RESET = "\x1b[0m";

// Colors use the 16-color ANSI palette so they follow the active Scarp terminal theme.
const C = {
  dim: "\x1b[90m",
  red: "\x1b[1;31m",
  yellow: "\x1b[33m",
  green: "\x1b[32m",
  cyan: "\x1b[36m",
  blue: "\x1b[34m",
  magenta: "\x1b[35m",
  url: "\x1b[4;34m",
  key: "\x1b[36m",
  string: "\x1b[32m",
};

// Distinct, stable colors for `[name]` prefixes (same process name -> same color).
const PREFIX_COLORS = [
  "\x1b[1;36m",
  "\x1b[1;35m",
  "\x1b[1;34m",
  "\x1b[1;33m",
  "\x1b[1;32m",
  "\x1b[1;96m",
  "\x1b[1;95m",
  "\x1b[1;94m",
];

function prefixColor(name: string): string {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return PREFIX_COLORS[h % PREFIX_COLORS.length];
}

const LEVEL_COLORS: Record<string, string> = {
  ERROR: C.red,
  ERR: C.red,
  FATAL: C.red,
  CRITICAL: C.red,
  CRIT: C.red,
  PANIC: C.red,
  EMERG: C.red,
  ALERT: C.red,
  FAIL: C.red,
  FAILED: C.red,
  FAILURE: C.red,
  WARN: C.yellow,
  WARNING: C.yellow,
  WRN: C.yellow,
  DEPRECATED: C.yellow,
  INFO: C.green,
  INF: C.green,
  NOTICE: C.green,
  PASS: C.green,
  PASSED: C.green,
  OK: C.green,
  SUCCESS: C.green,
  DONE: C.green,
  READY: C.green,
  DEBUG: C.dim,
  DBG: C.dim,
  TRACE: C.dim,
  TRC: C.dim,
};

// One combined pattern; the first matching named group decides the color.
const TOKEN_RE = new RegExp(
  [
    // URLs (also made clickable by the web-links addon)
    String.raw`(?<url>\bhttps?:\/\/[^\s"'<>()\[\]{}]+[^\s"'<>()\[\]{}.,;:!?])`,
    // ISO-8601 / common log timestamps: 2026-12-11T18:58:14Z, 2026-12-11 20:58:12,228
    String.raw`(?<ts>\b\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:[.,]\d{1,9})?(?:Z|[+-]\d{2}:?\d{2})?\b)`,
    // bare times 20:58:12.123
    String.raw`(?<time>\b\d{2}:\d{2}:\d{2}(?:[.,]\d{1,6})?\b)`,
    // level=error / severity="warn"
    String.raw`(?<lvlkv>\b(?:level|lvl|severity)=["']?(?<lvlval>[A-Za-z]+)["']?)`,
    // KEY=value (key part only), e.g. run_id=..., status=pass
    String.raw`(?<kv>\b[A-Za-z_][\w.-]*(?==(?!=)))`,
    // "double quoted strings"
    String.raw`(?<str>"[^"\n]{0,200}")`,
    // standalone level words in caps, or level-like markers such as INFO/MainProcess
    String.raw`(?<level>\b(?:ERROR|ERR|FATAL|CRITICAL|CRIT|PANIC|EMERG|ALERT|FAILURE|FAILED|FAIL|WARNING|WARN|WRN|DEPRECATED|INFO|INF|NOTICE|PASSED|PASS|SUCCESS|DEBUG|DBG|TRACE|TRC)\b)`,
    // check marks
    String.raw`(?<okmark>[✓✔])`,
    String.raw`(?<failmark>[✗✘×])`,
  ].join("|"),
  "g",
);

// `[worker] `, `[tunnel]`, `web.1 | ` style process prefixes at line start.
const PREFIX_RE = /^(\[[\w.:@/-]{1,40}\]|[\w.-]{1,30}(?:\.\d+)?\s+\|)/;

export interface HighlightOptions {
  /** true while the terminal shows the alternate screen (vim, htop...). */
  isAlternateScreen: () => boolean;
}

/** Splits terminal data into escape sequences and printable text. */
const SEQ_RE =
  /\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)?|[PX^_][^\x1b]*(?:\x1b\\)?|[@-Z\\-_]|.)/g;

/** An escape sequence cut off at the end of a chunk (completed by the next chunk). */
const INCOMPLETE_TAIL_RE = /\x1b(?:\[[0-?]*[ -/]*|\][^\x07\x1b]*\x1b?|[PX^_][^\x1b]*\x1b?)?$/;

export class SmartHighlighter {
  private sgrActive = false;
  private atLineStart = true;
  private pendingEsc = "";

  constructor(private readonly opts: HighlightOptions) {}

  reset() {
    this.sgrActive = false;
    this.atLineStart = true;
    this.pendingEsc = "";
  }

  /** Returns data with highlight escapes added. Never drops or reorders the original bytes. */
  transform(data: string): string {
    if (!data) return data;
    if (this.opts.isAlternateScreen()) {
      this.trackOnly(data);
      return data;
    }

    // An escape sequence split across chunks: glue it back before parsing.
    if (this.pendingEsc) {
      data = this.pendingEsc + data;
      this.pendingEsc = "";
    }
    const inc = INCOMPLETE_TAIL_RE.exec(data);
    if (inc) {
      this.pendingEsc = inc[0];
      data = data.slice(0, inc.index);
    }

    let out = "";
    let last = 0;
    SEQ_RE.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = SEQ_RE.exec(data)) !== null) {
      if (m.index > last) out += this.highlightText(data.slice(last, m.index));
      const seq = m[0];
      this.trackSgr(seq);
      out += seq;
      last = m.index + seq.length;
    }
    if (last < data.length) out += this.highlightText(data.slice(last));
    return out;
  }

  private trackOnly(data: string) {
    SEQ_RE.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = SEQ_RE.exec(data)) !== null) this.trackSgr(m[0]);
    const ch = data[data.length - 1];
    this.atLineStart = ch === "\n" || ch === "\r";
  }

  /**
   * Tracks whether the program has set its own foreground color. Parameters are parsed one by
   * one, so resets written as `ESC[00m` (oh-my-zsh's $reset_color), `ESC[0;10m` or `ESC[39m`
   * end it, and attributes such as bold or underline alone do not block highlighting.
   */
  private trackSgr(seq: string) {
    if (!seq.startsWith("\x1b[") || !seq.endsWith("m")) return;
    const body = seq.slice(2, -1);
    if (/[<=>?]/.test(body)) return; // private sequences such as ESC[>4;2m are not SGR
    const params = body === "" ? [0] : body.split(/[;:]/).map((p) => (p === "" ? 0 : Number(p)));
    for (let i = 0; i < params.length; i++) {
      const code = params[i];
      if (code === 0 || code === 39) {
        this.sgrActive = false;
      } else if ((code >= 30 && code <= 37) || (code >= 90 && code <= 97)) {
        this.sgrActive = true;
      } else if (code === 38) {
        this.sgrActive = true;
        // 38;5;n or 38;2;r;g;b: skip the color arguments
        i += params[i + 1] === 5 ? 2 : params[i + 1] === 2 ? 4 : 0;
      } else if (code === 48 || code === 58) {
        i += params[i + 1] === 5 ? 2 : params[i + 1] === 2 ? 4 : 0;
      }
    }
  }

  private highlightText(text: string): string {
    if (!text) return text;
    if (this.sgrActive) {
      this.atLineStart = /[\r\n]$/.test(text);
      return text;
    }
    let out = "";
    // Process line by line to detect process prefixes at the start of each line.
    const parts = text.split(/(\r\n|\n|\r)/);
    for (const part of parts) {
      if (part === "\n" || part === "\r\n" || part === "\r") {
        out += part;
        this.atLineStart = true;
        continue;
      }
      if (!part) continue;
      let line = part;
      let prefixOut = "";
      if (this.atLineStart) {
        const pm = PREFIX_RE.exec(line);
        if (pm) {
          const name = pm[1].replace(/[\[\]|\s]/g, "").replace(/\.\d+$/, "");
          prefixOut = prefixColor(name) + pm[1] + RESET;
          line = line.slice(pm[1].length);
        }
      }
      out += prefixOut + colorTokens(line);
      this.atLineStart = false;
    }
    return out;
  }
}

function colorTokens(line: string): string {
  if (line.length < 2) return line;
  let out = "";
  let last = 0;
  TOKEN_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = TOKEN_RE.exec(line)) !== null) {
    const g = m.groups || {};
    const tok = m[0];
    let color = "";
    if (g.url) color = C.url;
    else if (g.ts || g.time) color = C.dim;
    else if (g.lvlkv) {
      const lvl = (g.lvlval || "").toUpperCase();
      color = LEVEL_COLORS[lvl] || C.key;
    } else if (g.kv) color = C.key;
    else if (g.str) color = C.string;
    else if (g.level) color = LEVEL_COLORS[tok] || "";
    else if (g.okmark) color = C.green;
    else if (g.failmark) color = C.red;
    if (!color) continue;
    out += line.slice(last, m.index) + color + tok + RESET;
    last = m.index + tok.length;
  }
  return last === 0 ? line : out + line.slice(last);
}
