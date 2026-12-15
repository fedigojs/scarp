// Right-click menu on the editor gutter (line numbers, annotations, change marks).
// Pure: CodeEditor feeds it the clicked line and the file's state, the store does the work.

export interface GutterMenuItem {
  label?: string;
  disabled?: boolean;
  divider?: boolean;
  action?: () => void;
}

export interface GutterBlameLine {
  line: number;
  hash: string;
  shortHash: string;
  author: string;
}

export interface GutterMenuHunk {
  startLine: number;
  endLine: number;
}

export interface GutterMenuInput<H extends GutterMenuHunk = GutterMenuHunk> {
  /** 1-based line the user right-clicked (not the cursor line). */
  line: number;
  relPath: string;
  isRepo: boolean;
  isRemote: boolean;
  /** Unsaved edits: blame is computed from the file on disk, so its line numbers may not match. */
  isDirty: boolean;
  blameEnabled: boolean;
  /** Blame of the file when annotations are on; empty otherwise. */
  blame: GutterBlameLine[];
  hunks: H[];
  hasBreakpoint: boolean;
  showLineNumbers: boolean;
  /** Settings → Git → Links to the Repository Website. */
  webLinks?: boolean;
}

export interface GutterMenuActions<H extends GutterMenuHunk = GutterMenuHunk> {
  toggleBlame: () => void;
  showCommit: (line: number) => void;
  copyCommitHash: (line: number) => void;
  showChanges: (hunk: H) => void;
  toggleBreakpoint: (line: number) => void;
  copyText: (text: string) => void;
  toggleLineNumbers: () => void;
  openWebLink?: (line: number) => void;
  copyWebLink?: (line: number) => void;
}

/** git blame reports lines that are not committed yet with an all-zero hash. */
export function isUncommittedHash(hash: string): boolean {
  return !hash || /^0+$/.test(hash);
}

export function blameAt<B extends GutterBlameLine>(blame: B[], line: number): B | null {
  return blame.find((b) => b.line === line) ?? null;
}

export function hunkAt<H extends GutterMenuHunk>(hunks: H[], line: number): H | null {
  return hunks.find((h) => line >= h.startLine && line <= h.endLine) ?? null;
}

/**
 * A gutter mousedown that should toggle a breakpoint. On macOS Ctrl+click is a right-click:
 * the browser sends mousedown with button 0 and ctrlKey, then contextmenu.
 */
export function isBreakpointClick(e: { button: number; ctrlKey: boolean }): boolean {
  return e.button === 0 && !e.ctrlKey;
}

export function buildGutterMenu<H extends GutterMenuHunk>(
  input: GutterMenuInput<H>,
  act: GutterMenuActions<H>,
): GutterMenuItem[] {
  const { line } = input;
  const items: GutterMenuItem[] = [];

  if (input.isRepo && !input.isRemote) {
    items.push({
      label: input.blameEnabled ? "Close Annotations" : "Annotate with Git Blame",
      action: act.toggleBlame,
    });

    const known = input.blameEnabled ? blameAt(input.blame, line) : null;
    const uncommitted = known !== null && isUncommittedHash(known.hash);
    const noCommit = input.isDirty || uncommitted;
    let commitLabel = `Show Commit for Line ${line}`;
    if (known && !uncommitted) commitLabel = `Show Commit ${known.shortHash} (${known.author})`;
    if (uncommitted) commitLabel = `Line ${line} Is Not Committed Yet`;
    if (input.isDirty) commitLabel = `Show Commit for Line ${line} (Save First)`;
    items.push({
      label: commitLabel,
      disabled: noCommit,
      action: () => act.showCommit(line),
    });
    items.push({
      label: "Copy Commit Hash",
      disabled: noCommit,
      action: () => act.copyCommitHash(line),
    });

    if (input.webLinks && act.openWebLink && act.copyWebLink) {
      const open = act.openWebLink;
      const copy = act.copyWebLink;
      items.push({ label: "Open Line in Browser", action: () => open(line) });
      items.push({ label: "Copy Web Link to Line", action: () => copy(line) });
    }

    const hunk = hunkAt(input.hunks, line);
    if (hunk) {
      items.push({ label: "Show Changes", action: () => act.showChanges(hunk) });
    }
    items.push({ divider: true });
  }

  if (!input.isRemote) {
    items.push({
      label: input.hasBreakpoint ? "Remove Breakpoint" : "Add Breakpoint",
      action: () => act.toggleBreakpoint(line),
    });
  }
  items.push({
    label: "Copy Reference",
    action: () => act.copyText(`${input.relPath}:${line}`),
  });
  items.push({ divider: true });
  items.push({
    label: input.showLineNumbers ? "Hide Line Numbers" : "Show Line Numbers",
    action: act.toggleLineNumbers,
  });
  return items;
}
