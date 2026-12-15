// Command blocks: the terminal output split into "one command + its output" pieces.
//
// The shell marks them itself (Go side: internal/terminal/integration.go) with OSC 133 sequences:
//   A  a prompt starts            B  the command line starts (after the prompt)
//   C  the command runs; its output starts; may carry cmdline_url=<percent-encoded command>
//   D  the command finished; D;<exit code>
// xterm's parser hands us each sequence whole even when it arrives split across writes, and
// markers follow their lines as the buffer scrolls; a marker dies with its line (scrollback
// trimmed, clear), and the block goes with it.

/** The parts of an xterm marker this module uses. */
export interface BlockMarker {
  readonly line: number;
  readonly isDisposed: boolean;
  dispose(): void;
  onDispose(cb: () => void): unknown;
}

interface BufferLineLike {
  readonly isWrapped: boolean;
  readonly length: number;
  getCell(x: number): { getChars(): string; isInverse(): number } | undefined;
  translateToString(trimRight?: boolean, startColumn?: number, endColumn?: number): string;
}

/** The parts of an xterm Terminal (browser or headless) this module uses. */
export interface BlockTerminal {
  readonly buffer: {
    readonly active: {
      readonly type: "normal" | "alternate";
      readonly cursorX: number;
      readonly length: number;
      getLine(y: number): BufferLineLike | undefined;
    };
  };
  readonly parser: {
    registerOscHandler(ident: number, cb: (data: string) => boolean): { dispose(): void };
    registerCsiHandler(
      id: { final: string },
      cb: (params: (number | number[])[]) => boolean,
    ): { dispose(): void };
  };
  registerMarker(cursorYOffset?: number): BlockMarker | undefined;
}

interface Point {
  marker: BlockMarker;
  x: number;
}

export interface CommandBlock {
  readonly id: number;
  /** First line of the prompt. */
  readonly prompt: BlockMarker;
  /** Where the typed command starts (bash only). */
  input: Point | null;
  /** First line of the output. null: still at the prompt. */
  output: Point | null;
  /** Where the output ended (the D mark). null: still running, or the shell sent none. */
  end: Point | null;
  /** The command line as the shell reported it. */
  command: string | null;
  exitCode: number | null;
}

/** Decodes the cmdline_url value: %XX escapes, raw UTF-8 for the rest. */
export function decodeCommandLine(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    // A stray % that isn't an escape: decode what we can.
    return value.replace(/%([0-9A-Fa-f]{2})/g, (_m, h: string) =>
      String.fromCharCode(parseInt(h, 16)),
    );
  }
}

export class CommandBlocks {
  private list: CommandBlock[] = [];
  private seq = 0;
  private hooks: { dispose(): void }[];
  private changed: () => void;

  constructor(
    private term: BlockTerminal,
    onChange: () => void = () => {},
  ) {
    this.changed = onChange;
    this.hooks = [
      term.parser.registerOscHandler(133, (data) => {
        this.handle(data);
        return true;
      }),
      // `clear` erases the screen (ED 2) and the scrollback (ED 3): the blocks are gone too.
      // Returning false lets xterm do the erase itself.
      term.parser.registerCsiHandler({ final: "J" }, (params) => {
        const mode = params[0];
        if ((mode === 2 || mode === 3) && term.buffer.active.type === "normal") this.reset();
        return false;
      }),
    ];
  }

  get blocks(): readonly CommandBlock[] {
    return this.list;
  }

  /** True once the shell has sent any mark: the terminal has blocks. */
  get active(): boolean {
    return this.seq > 0;
  }

  dispose() {
    for (const h of this.hooks) h.dispose();
    this.hooks = [];
    this.reset();
  }

  /** Forgets all blocks (terminal reset / restart). */
  reset() {
    if (this.list.length === 0) return;
    const old = this.list;
    this.list = [];
    for (const b of old) disposeBlock(b);
    this.changed();
  }

  private handle(data: string) {
    // Full-screen programs (vim, less) draw on the alternate screen; a nested shell there must
    // not cut the main screen's blocks.
    if (this.term.buffer.active.type === "alternate") return;
    const [kind, ...params] = data.split(";");
    switch (kind) {
      case "A":
        this.promptStart();
        break;
      case "B": {
        const b = this.current();
        if (b && !b.output) b.input = this.point() ?? b.input;
        break;
      }
      case "C":
        this.commandStart(params);
        break;
      case "D":
        this.commandEnd(params);
        break;
      default:
        return;
    }
    this.changed();
  }

  private current(): CommandBlock | undefined {
    return this.list[this.list.length - 1];
  }

  private point(): Point | null {
    const marker = this.term.registerMarker(0);
    return marker ? { marker, x: this.term.buffer.active.cursorX } : null;
  }

  private add(prompt: BlockMarker): CommandBlock {
    const block: CommandBlock = {
      id: ++this.seq,
      prompt,
      input: null,
      output: null,
      end: null,
      command: null,
      exitCode: null,
    };
    prompt.onDispose(() => this.drop(block));
    this.list.push(block);
    return block;
  }

  private drop(block: CommandBlock) {
    const i = this.list.indexOf(block);
    if (i < 0) return;
    this.list.splice(i, 1);
    disposeBlock(block);
    this.changed();
  }

  private promptStart() {
    const last = this.current();
    // A prompt that never ran anything (Enter on an empty line, Ctrl+C) is replaced.
    if (last && !last.output) this.drop(last);
    const marker = this.term.registerMarker(0);
    if (marker) this.add(marker);
  }

  private commandStart(params: string[]) {
    let block = this.current();
    if (!block || block.output) {
      // No prompt mark for this command (the screen was cleared under it): start here.
      const marker = this.term.registerMarker(0);
      if (!marker) return;
      block = this.add(marker);
    }
    block.output = this.point();
    for (const p of params) {
      if (p.startsWith("cmdline_url=")) block.command = decodeCommandLine(p.slice(12));
      else if (p.startsWith("cmdline=")) block.command = p.slice(8);
    }
  }

  private commandEnd(params: string[]) {
    const block = this.current();
    if (!block?.output || block.end) return;
    block.end = this.point();
    const code = params.length > 0 ? Number.parseInt(params[0], 10) : NaN;
    block.exitCode = Number.isFinite(code) ? code : null;
  }

  /** Last line of the block (inclusive). */
  lastLine(block: CommandBlock): number {
    if (block.end && !block.end.marker.isDisposed) {
      return block.end.x > 0 ? block.end.marker.line : block.end.marker.line - 1;
    }
    const i = this.list.indexOf(block);
    const next = this.list[i + 1];
    if (next) return next.prompt.line - 1;
    return lastNonEmptyLine(this.term, block.prompt.line);
  }

  /** The block shown on buffer line `line`, if any. */
  blockAt(line: number): CommandBlock | undefined {
    for (let i = this.list.length - 1; i >= 0; i--) {
      const b = this.list[i];
      if (b.prompt.line <= line) return line <= this.lastLine(b) ? b : undefined;
    }
    return undefined;
  }

  /** Blocks that ran a command (prompts still waiting for input don't count). */
  commands(): CommandBlock[] {
    return this.list.filter((b) => b.output);
  }

  /** The nearest command block above (dir -1) or below (dir 1) `line`. */
  neighbor(line: number, dir: -1 | 1): CommandBlock | undefined {
    const list = this.commands();
    if (dir < 0) {
      for (let i = list.length - 1; i >= 0; i--) if (list[i].prompt.line < line) return list[i];
      return undefined;
    }
    return list.find((b) => b.prompt.line > line);
  }

  /** The command's output as plain text. */
  outputText(block: CommandBlock): string {
    if (!block.output) return "";
    return this.text(block.output.marker.line, 0, block);
  }

  /** The command line: as the shell reported it, else as typed on screen. */
  commandText(block: CommandBlock): string {
    if (block.command !== null) return block.command.trim();
    if (block.input && block.output) {
      const last = block.output.marker.line - (block.output.x > 0 ? 0 : 1);
      return readLines(this.term, block.input.marker.line, last, block.input.x, -1).trim();
    }
    return "";
  }

  /** Prompt, command and output, as on screen. */
  allText(block: CommandBlock): string {
    return this.text(block.prompt.line, 0, block);
  }

  private text(from: number, fromX: number, block: CommandBlock): string {
    const last = this.lastLine(block);
    let endX = block.end && !block.end.marker.isDisposed && block.end.x > 0 ? block.end.x : -1;
    if (endX < 0) endX = eolMarkColumn(this.term, last);
    return trimTrailingBlankLines(readLines(this.term, from, last, fromX, endX));
  }
}

function disposeBlock(b: CommandBlock) {
  for (const m of [b.prompt, b.input?.marker, b.output?.marker, b.end?.marker]) {
    if (m && !m.isDisposed) m.dispose();
  }
}

/**
 * zsh prints an inverse "%" (or "#" for root) after output that didn't end with a newline,
 * before its precmd hooks run, so it lands inside the block. Returns its column on `y`, or -1.
 */
function eolMarkColumn(term: BlockTerminal, y: number): number {
  const line = term.buffer.active.getLine(y);
  if (!line) return -1;
  for (let x = line.length - 1; x >= 0; x--) {
    const cell = line.getCell(x);
    const ch = cell?.getChars() ?? "";
    if (ch === "" || ch === " ") continue;
    return (ch === "%" || ch === "#") && cell?.isInverse() ? x : -1;
  }
  return -1;
}

function lastNonEmptyLine(term: BlockTerminal, from: number): number {
  const buf = term.buffer.active;
  for (let y = buf.length - 1; y > from; y--) {
    if (buf.getLine(y)?.translateToString(true)) return y;
  }
  return from;
}

/**
 * Text of buffer lines first..last. Soft-wrapped rows are joined back into one line. fromX cuts
 * the first line, endX (when >= 0) the last one.
 */
export function readLines(
  term: BlockTerminal,
  first: number,
  last: number,
  fromX = 0,
  endX = -1,
): string {
  const buf = term.buffer.active;
  const out: string[] = [];
  for (let y = Math.max(0, first); y <= last && y < buf.length; y++) {
    const line = buf.getLine(y);
    if (!line) continue;
    const start = y === first ? fromX : 0;
    const end = y === last && endX >= 0 ? endX : undefined;
    // Keep trailing spaces of a row that wraps on: they are part of the text.
    const next = buf.getLine(y + 1);
    const wrapsOn = y < last && !!next?.isWrapped;
    const text = line.translateToString(!wrapsOn, start, end);
    if (line.isWrapped && y !== first && out.length > 0) out[out.length - 1] += text;
    else out.push(text);
  }
  return out.map((l) => l.replace(/\s+$/, "")).join("\n");
}

function trimTrailingBlankLines(s: string): string {
  return s.replace(/\n+$/, "");
}
