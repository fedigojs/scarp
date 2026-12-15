// Decides whether a line found by the project search holds a real TODO-style
// marker. The search itself only matches the bare words, so prose, string
// literals and docs that merely mention "TODO" must be filtered out here.
//
// Rules:
//  - the marker has to sit inside a comment of the file's language, and the
//    comment leader must not be inside a quoted string;
//  - it must be an upper-case whole word followed by ":", "(", whitespace or
//    the end of the line;
//  - it must start the comment ("// TODO fix") or, further into the comment,
//    start a new thought ("// fast path, FIXME: slow", "// done. TODO tidy");
//  - Markdown: only inside <!-- --> or as "TODO:" at the start of a line
//    (optionally after a list bullet / checkbox).
// Each line is judged on its own, so markers inside multi-line comments are
// found only when the line starts with a comment leader (" * TODO").

export const TODO_TAGS = ["TODO", "FIXME", "HACK", "XXX", "BUG", "NOTE"] as const;
export type TodoTag = (typeof TODO_TAGS)[number];

/** Search query sent to the backend (Go RE2 / grep -E compatible). */
export const TODO_QUERY = `\\b(${TODO_TAGS.join("|")})\\b`;

export interface TodoMarker {
  tag: TodoTag;
  /** 0-based UTF-16 index of the marker in the line. */
  index: number;
  /** Comment text after the marker, without separators and comment closers. */
  text: string;
}

type Syntax = "c" | "hash" | "dash" | "semi" | "percent" | "markup" | "markdown" | "web" | "any";

interface Rules {
  line: string[];
  block: boolean; // "/*" opens a comment, " * " continues one
  markup: boolean; // "<!--"
  quotes: string;
}

const RULES: Record<Exclude<Syntax, "markdown">, Rules> = {
  c: { line: ["//"], block: true, markup: false, quotes: `"'\`` },
  hash: { line: ["#"], block: false, markup: false, quotes: `"'\`` },
  dash: { line: ["--"], block: true, markup: false, quotes: `"'` },
  semi: { line: [";"], block: false, markup: false, quotes: `"` },
  percent: { line: ["%"], block: false, markup: false, quotes: `"'` },
  markup: { line: [], block: false, markup: true, quotes: `"'` },
  web: { line: ["//"], block: true, markup: true, quotes: `"'\`` },
  any: { line: ["//", "#"], block: true, markup: true, quotes: `"'\`` },
};

const EXT: Record<string, Syntax> = {};
function reg(syntax: Syntax, exts: string) {
  for (const e of exts.split(" ")) EXT[e] = syntax;
}
reg(
  "c",
  "js mjs cjs jsx ts mts cts tsx go rs c h cc cpp cxx hpp hh m mm java kt kts scala groovy gradle swift cs fs dart zig proto css scss less sass jsonc json5 d v sol",
);
reg(
  "hash",
  "py pyi pyw sh bash zsh fish ksh rb rake pl pm r yaml yml toml cfg conf properties env cmake nix tf tfvars hcl ps1 psm1 ex exs nim cr jl coffee mk dockerfile makefile gitignore dockerignore editorconfig",
);
reg("dash", "sql psql lua hs elm ada");
reg("semi", "ini clj cljs cljc edn el lisp scm rkt asm s");
reg("percent", "tex sty erl hrl");
reg("markup", "html htm xhtml xml svg plist xsl vue astro");
reg("web", "svelte php");
reg("markdown", "md markdown mdx");

const NAMES: Record<string, Syntax> = {
  dockerfile: "hash",
  makefile: "hash",
  gnumakefile: "hash",
  rakefile: "hash",
  gemfile: "hash",
  brewfile: "hash",
  procfile: "hash",
  justfile: "hash",
  vagrantfile: "hash",
};

export function syntaxForPath(path: string): Syntax {
  const name = (path.split(/[\\/]/).pop() ?? path).toLowerCase();
  if (NAMES[name]) return NAMES[name];
  if (name.startsWith("dockerfile") || name.endsWith(".dockerfile")) return "hash";
  const dot = name.lastIndexOf(".");
  if (dot < 0) return "any";
  const ext = name.slice(dot + 1);
  if (dot === 0) return EXT[ext] ?? "hash"; // dotfiles: .gitignore, .env, .bashrc
  return EXT[ext] ?? "any";
}

const TAG_ALT = TODO_TAGS.join("|");
// Marker as a whole word, then ":", "(", whitespace or end of line.
const MARKER_RE = new RegExp(`(?<![A-Za-z0-9_])(${TAG_ALT})(?=[:(\\s]|$)`, "g");
// Marker that opens the comment body (after optional decoration like "*", "-", "@").
const LEADING_RE = new RegExp(`^[\\s*!/#;%\\-@]*(${TAG_ALT})(?=[:(\\s]|$)`);
const MD_LINE_RE = new RegExp(`^\\s*(?:[-*+]\\s+(?:\\[[ xX]\\]\\s+)?|\\d+[.)]\\s+)?(${TAG_ALT}):`);

/** Returns the marker on this line, or null when the line is not a TODO comment. */
export function findTodoMarker(path: string, line: string): TodoMarker | null {
  const syntax = syntaxForPath(path);
  if (syntax === "markdown") {
    const m = MD_LINE_RE.exec(line);
    if (m) {
      const index = m.index + m[0].length - m[1].length - 1;
      return marker(m[1] as TodoTag, index, line, line.length);
    }
    const open = line.indexOf("<!--");
    if (open < 0) return null;
    const close = line.indexOf("-->", open + 4);
    return markerInComment(line, open + 4, close < 0 ? line.length : close);
  }
  // Try each comment on the line: "/** @type {X} */ (y); // TODO ..." has two.
  for (let from = 0; from < line.length;) {
    const c = commentAt(line, RULES[syntax], from);
    if (!c) return null;
    const hit = markerInComment(line, c.start, c.end);
    if (hit || c.end >= line.length) return hit;
    from = c.end;
  }
  return null;
}

function markerInComment(line: string, bodyStart: number, bodyEnd: number): TodoMarker | null {
  const body = line.slice(bodyStart, bodyEnd);
  const lead = LEADING_RE.exec(body);
  if (lead) {
    return marker(lead[1] as TodoTag, bodyStart + lead[0].length - lead[1].length, line, bodyEnd);
  }
  // Deeper in the comment the marker must start a new thought: "TAG:" / "TAG(",
  // or a word after a sentence end, dash, "(" or a directive such as
  // "@ts-expect-error TODO". Quoted or code-spanned tags ("the "TODO:" prefix")
  // and words inside a sentence ("see the TODO panel") are prose about markers.
  for (const m of body.matchAll(MARKER_RE)) {
    const next = body[m.index + m[1].length];
    const prev = m.index > 0 ? body[m.index - 1] : " ";
    if (!/[\s(]/.test(prev)) continue;
    if (next === ":" || next === "(")
      return marker(m[1] as TodoTag, bodyStart + m.index, line, bodyEnd);
    const before = body.slice(0, m.index).trimEnd();
    const lastWord = before.split(/\s+/).pop() ?? "";
    if (/[.!?;:(\-\u2014]$/.test(before) || lastWord.startsWith("@")) {
      return marker(m[1] as TodoTag, bodyStart + m.index, line, bodyEnd);
    }
  }
  return null;
}

function marker(tag: TodoTag, index: number, line: string, end: number): TodoMarker {
  const text = line
    .slice(index + tag.length, end)
    .replace(/\s*(\*\/|-->|#\}|%\})\s*$/, "")
    .replace(/^[\s:-]+/, "")
    .trim();
  return { tag, index, text };
}

/**
 * The first comment at or after `from` whose leader is not inside a string:
 * `start` is just past the leader, `end` is where a block comment closes on this
 * line (or the line length). A quote only opens a string when it is closed later
 * on the same line, so Rust lifetimes ('a) and apostrophes in prose don't
 * swallow the rest of the line.
 */
function commentAt(
  line: string,
  rules: Rules,
  from: number,
): { start: number; end: number } | null {
  const closeAt = (closer: string, start: number) => {
    const i = line.indexOf(closer, start);
    return { start, end: i < 0 ? line.length : i };
  };
  // " * TODO" continuing a block comment.
  if (rules.block && from === 0) {
    const cont = /^\s*\*(?!\/)/.exec(line);
    if (cont) return closeAt("*/", cont[0].length);
  }
  for (let i = from; i < line.length; i++) {
    const ch = line[i];
    if (rules.quotes.includes(ch)) {
      const close = closingQuote(line, i);
      if (close > i) {
        i = close;
        continue;
      }
    }
    if (rules.block && line.startsWith("/*", i)) return closeAt("*/", i + 2);
    if (rules.markup && line.startsWith("<!--", i)) return closeAt("-->", i + 4);
    for (const lead of rules.line) {
      if (!line.startsWith(lead, i)) continue;
      // "#" and ";" start a comment only at line start or after whitespace
      // (shell "${#arr}", "a;b", URLs with "#anchor").
      if ((lead === "#" || lead === ";" || lead === "%") && i > 0 && !/\s/.test(line[i - 1])) {
        continue;
      }
      return { start: i + lead.length, end: line.length };
    }
  }
  return null;
}

function closingQuote(line: string, open: number): number {
  const q = line[open];
  for (let j = open + 1; j < line.length; j++) {
    if (line[j] === "\\" && q !== "`") {
      j++;
      continue;
    }
    if (line[j] === q) return j;
  }
  return -1;
}
