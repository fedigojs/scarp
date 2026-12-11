import type { IBufferLine, ILink, ILinkProvider, Terminal } from "@xterm/xterm";

// Makes `path/to/file.ext:12:5`, `./a.go:10`, `/abs/x.py:3` and Python's
// `File "x.py", line 12` clickable (click opens the file at that line in Scarp).

const PATH_LINE_RE =
  /(?<![\w/.~-])((?:~|\.{1,2})?\/?(?:[\w@.+-]+\/)*[\w@.+-]+\.[A-Za-z0-9]{1,8})(?::(\d+))?(?::(\d+))?(?![\w/])/g;
const PY_TRACE_RE = /File "([^"]+)", line (\d+)/g;

export interface FileLinkHandlers {
  /** Absolute directory the relative paths are resolved against (project root or terminal cwd). */
  baseDir: () => string;
  open: (absPath: string, line: number, col: number) => void;
}

function lineText(line: IBufferLine | undefined): string {
  return line ? line.translateToString(true) : "";
}

function resolvePath(base: string, p: string): string {
  if (p.startsWith("/")) return p;
  if (p.startsWith("~")) return p; // home-relative paths are left as typed
  const parts = base.replace(/\/+$/, "").split("/");
  for (const seg of p.split("/")) {
    if (!seg || seg === ".") continue;
    if (seg === "..") parts.pop();
    else parts.push(seg);
  }
  return parts.join("/") || "/";
}

export function createFileLinkProvider(term: Terminal, h: FileLinkHandlers): ILinkProvider {
  return {
    provideLinks(y: number, callback: (links: ILink[] | undefined) => void) {
      const text = lineText(term.buffer.active.getLine(y - 1));
      if (!text) return callback(undefined);
      const links: ILink[] = [];
      const add = (start: number, len: number, path: string, ln: number, col: number) => {
        links.push({
          range: { start: { x: start + 1, y }, end: { x: start + len, y } },
          text: text.slice(start, start + len),
          decorations: { underline: true, pointerCursor: true },
          activate: () => {
            h.open(resolvePath(h.baseDir(), path), ln, col);
          },
        });
      };

      PY_TRACE_RE.lastIndex = 0;
      let m: RegExpExecArray | null;
      while ((m = PY_TRACE_RE.exec(text)) !== null) {
        add(m.index, m[0].length, m[1], Number(m[2]) || 1, 1);
      }

      PATH_LINE_RE.lastIndex = 0;
      while ((m = PATH_LINE_RE.exec(text)) !== null) {
        const [full, path, ln, col] = m;
        // Require a line number or a path separator, so plain words like "README.md" in prose
        // or hostnames (region1.v2.argotunnel.com) don't all become links.
        if (!ln && !path.includes("/")) continue;
        if (/^\d+(\.\d+)+$/.test(path)) continue; // version numbers, IPs
        if (links.some((l) => m!.index + 1 >= l.range.start.x && m!.index + 1 <= l.range.end.x))
          continue;
        // URLs are handled by the web-links addon.
        const before = text.slice(Math.max(0, m.index - 3), m.index);
        if (before.endsWith("://") || /:\/\/\S*$/.test(text.slice(0, m.index))) continue;
        add(m.index, full.length, path, Number(ln) || 1, Number(col) || 1);
      }
      callback(links.length ? links : undefined);
    },
  };
}
