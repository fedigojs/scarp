<script lang="ts">
  import { keys } from "../ui/keys";
  import { onDestroy, onMount } from "svelte";
  import {
    Compartment,
    EditorState,
    Prec,
    StateEffect,
    StateField,
    type Extension,
  } from "@codemirror/state";
  import { vim, Vim } from "@replit/codemirror-vim";
  import {
    Decoration,
    type DecorationSet,
    EditorView,
    GutterMarker,
    gutter,
    hoverTooltip,
    keymap,
    lineNumbers,
    highlightActiveLine,
    highlightActiveLineGutter,
    drawSelection,
    dropCursor,
    rectangularSelection,
    crosshairCursor,
  } from "@codemirror/view";
  import {
    copyLineDown,
    defaultKeymap,
    deleteLine,
    history,
    historyKeymap,
    indentWithTab,
    moveLineDown,
    moveLineUp,
    toggleComment,
  } from "@codemirror/commands";
  import {
    bracketMatching,
    foldGutter,
    foldKeymap,
    indentOnInput,
    indentUnit,
  } from "@codemirror/language";
  import {
    closeBrackets,
    closeBracketsKeymap,
    autocompletion,
    completeAnyWord,
    completionKeymap,
    type CompletionContext,
    type CompletionResult,
  } from "@codemirror/autocomplete";
  import {
    search,
    searchKeymap,
    highlightSelectionMatches,
    openSearchPanel,
    selectNextOccurrence,
  } from "@codemirror/search";
  import { setDiagnostics, type Diagnostic as CMDiagnostic } from "@codemirror/lint";
  import { scarpTheme } from "./theme";
  import { getLanguageExtension, getLanguageMeta, languageKey } from "./languages";
  import { indentGuidesExtension } from "./indentGuides";
  import ContextMenu, { type ContextMenuItem } from "../components/ContextMenu.svelte";
  import { buildGutterMenu, isBreakpointClick } from "./gutterMenu";
  import { lineBlameExtension, lineBlameField, setLineBlame } from "./lineBlame";
  import type { BlameLine, GutterHunk } from "../../../bindings/scarp/internal/git/models";
  import type { CompletionItem, Diagnostic } from "../../../bindings/scarp/internal/lsp/models";
  import { ide, type EditorJump } from "../state/ide.svelte";
  import { scratchExtFor } from "../state/scratchPaths";

  // Map Vim :w to the IDE save command (defined once per app).
  const vimGlobal = globalThis as { __scarpVimExDefined?: boolean };
  if (!vimGlobal.__scarpVimExDefined) {
    vimGlobal.__scarpVimExDefined = true;
    Vim.defineEx("write", "w", () => void ide.saveActiveTab());
  }

  export interface CursorInfo {
    line: number;
    col: number;
    selectedChars: number;
    lineCount: number;
  }

  interface Props {
    tabId: string;
    content: string;
    language: string;
    version: number;
    docRev?: number;
    blameLines?: BlameLine[];
    blameEnabled?: boolean;
    /** Blame for the caret-line annotation; empty while that setting is off. */
    lineBlameLines?: BlameLine[];
    lineBlameEnabled?: boolean;
    /** The document has unsaved edits, so blame of the file on disk does not fit it. */
    lineBlameDirty?: boolean;
    gutterHunks?: GutterHunk[];
    diagnostics?: Diagnostic[];
    pendingJump?: EditorJump | null;
    onBlameClick?: (hash: string) => void;
    onRevertGutterHunk?: (patch: string) => void;
    onOpenFileDiff?: () => void;
    onFormat?: () => void;
    onLSPComplete?: (
      filePath: string,
      language: string,
      line0: number,
      char0: number,
    ) => Promise<CompletionItem[]>;
    onLSPHover?: (
      filePath: string,
      language: string,
      line0: number,
      char0: number,
    ) => Promise<string>;
    onLSPDefinition?: (filePath: string, language: string, line0: number, char0: number) => void;
    onChange: (tabId: string, nextContent: string) => void;
    onCursorChange: (info: CursorInfo) => void;
    onSave: () => void;
  }

  let {
    tabId,
    content,
    language,
    version,
    docRev = 0,
    blameLines = [],
    blameEnabled = false,
    lineBlameLines = [],
    lineBlameEnabled = false,
    lineBlameDirty = false,
    gutterHunks = [],
    diagnostics = [],
    pendingJump = null,
    onBlameClick,
    onRevertGutterHunk,
    onOpenFileDiff,
    onFormat,
    onLSPComplete,
    onLSPHover,
    onLSPDefinition,
    onChange,
    onCursorChange,
    onSave,
  }: Props = $props();

  let editorCtx = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  let hostEl: HTMLDivElement | undefined = $state();
  let view: EditorView | null = null;

  const blameCompartment = new Compartment();
  const lineBlameCompartment = new Compartment();
  const vcsGutterCompartment = new Compartment();
  const runDebugCompartment = new Compartment();
  const settingsCompartment = new Compartment();

  class BreakpointMarker extends GutterMarker {
    toDOM() {
      const dot = document.createElement("span");
      dot.className = "cm-scarp-bp-dot";
      dot.title = "Breakpoint (click to remove)";
      return dot;
    }
  }

  class TestPlayMarker extends GutterMarker {
    testName: string;
    suiteName: string;
    forTabId: string;
    lang: string;
    hasBp: boolean;

    constructor(
      testName: string,
      suiteName: string,
      forTabId: string,
      lang: string,
      hasBp: boolean,
    ) {
      super();
      this.testName = testName;
      this.suiteName = suiteName;
      this.forTabId = forTabId;
      this.lang = lang;
      this.hasBp = hasBp;
    }

    eq(other: TestPlayMarker) {
      return (
        this.testName === other.testName &&
        this.suiteName === other.suiteName &&
        this.hasBp === other.hasBp
      );
    }

    toDOM() {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = this.hasBp ? "cm-scarp-run-btn with-bp" : "cm-scarp-run-btn";
      btn.textContent = "▶";
      btn.title = `Run ${this.testName} (right-click to Debug)`;
      btn.onclick = (e) => {
        e.preventDefault();
        e.stopPropagation();
        void ide.runTests({
          filePath: this.forTabId,
          language: this.lang,
          testName: this.testName,
          suiteName: this.suiteName,
        });
      };
      btn.oncontextmenu = (e) => {
        e.preventDefault();
        e.stopPropagation();
        void ide.startDebug({
          filePath: this.forTabId,
          language: this.lang,
          mode: "test",
          testName: this.testName,
          suiteName: this.suiteName,
        });
      };
      return btn;
    }
  }

  const bpMarkerInstance = new BreakpointMarker();
  const bpLineDeco = Decoration.line({ class: "cm-scarp-bp-line" });
  const debugPausedLineDeco = Decoration.line({ class: "cm-scarp-debug-paused" });

  function buildRunDebugExtension(
    forTabId: string,
    lang: string,
    bpLines: number[],
    tests: Array<{ line: number; name: string; suite: string }>,
    pausedLine: number | null,
  ): Extension {
    const bpSet = new Set(bpLines);
    const testByLine = new Map<number, { name: string; suite: string }>();
    for (const t of tests) {
      if (!testByLine.has(t.line)) testByLine.set(t.line, { name: t.name, suite: t.suite });
    }

    const exts: Extension[] = [
      gutter({
        class: "cm-scarp-run-gutter",
        renderEmptyElements: true,
        lineMarker(v, line) {
          const lineNo = v.state.doc.lineAt(line.from).number;
          const t = testByLine.get(lineNo);
          const hasBp = bpSet.has(lineNo);
          if (t) {
            return new TestPlayMarker(t.name, t.suite, forTabId, lang, hasBp);
          }
          if (hasBp) {
            return bpMarkerInstance;
          }
          return null;
        },
        domEventHandlers: {
          mousedown(v, line, event) {
            const e = event as MouseEvent;
            if (!isBreakpointClick(e)) return false;
            if ((e.target as HTMLElement)?.closest(".cm-scarp-run-btn")) return false;
            const lineNo = v.state.doc.lineAt(line.from).number;
            void ide.toggleBreakpoint(forTabId, lineNo);
            return true;
          },
          contextmenu: (v, line, event) =>
            openGutterContextMenu(event as MouseEvent, v, line.from, forTabId),
        },
      }),
    ];

    if (bpLines.length > 0 || (pausedLine !== null && pausedLine >= 1)) {
      exts.push(
        EditorView.decorations.compute(["doc"], (state) => {
          const ranges: Array<ReturnType<typeof bpLineDeco.range>> = [];
          const sorted = [...bpSet].sort((a, b) => a - b);
          for (const ln of sorted) {
            if (ln >= 1 && ln <= state.doc.lines && ln !== pausedLine) {
              ranges.push(bpLineDeco.range(state.doc.line(ln).from));
            }
          }
          if (pausedLine !== null && pausedLine >= 1 && pausedLine <= state.doc.lines) {
            ranges.push(debugPausedLineDeco.range(state.doc.line(pausedLine).from));
          }
          ranges.sort((a, b) => a.from - b.from);
          return Decoration.set(ranges);
        }),
      );
    }

    return exts;
  }

  // Cmd+Hover link underline for Go to Declaration / Usages
  const setCmdLinkEffect = StateEffect.define<{ from: number; to: number } | null>();
  const cmdLinkMark = Decoration.mark({ class: "cm-scarp-cmd-link" });
  const cmdLinkField = StateField.define<DecorationSet>({
    create() {
      return Decoration.none;
    },
    update(decos, tr) {
      for (const e of tr.effects) {
        if (e.is(setCmdLinkEffect)) {
          if (!e.value || e.value.from >= e.value.to) return Decoration.none;
          return Decoration.set([cmdLinkMark.range(e.value.from, e.value.to)]);
        }
      }
      if (tr.docChanged) return Decoration.none;
      return decos;
    },
    provide: (f) => EditorView.decorations.from(f),
  });

  function identRangeAt(state: EditorState, pos: number): { from: number; to: number } | null {
    const line = state.doc.lineAt(pos);
    const text = line.text;
    let idx = pos - line.from;
    if (idx < 0 || idx > text.length) return null;
    const isIdent = (ch: string) => /[A-Za-z0-9_$]/.test(ch);
    if (idx === text.length || !isIdent(text[idx])) {
      if (idx > 0 && isIdent(text[idx - 1])) idx--;
      else return null;
    }
    let start = idx;
    while (start > 0 && isIdent(text[start - 1])) start--;
    let end = idx + 1;
    while (end < text.length && isIdent(text[end])) end++;
    const word = text.slice(start, end);
    if (word.length < 2 || /^\d+$/.test(word)) return null;
    return { from: line.from + start, to: line.from + end };
  }

  let activeCmdRange: { from: number; to: number } | null = null;
  function updateCmdLink(v: EditorView, next: { from: number; to: number } | null) {
    if (activeCmdRange?.from === next?.from && activeCmdRange?.to === next?.to) {
      return;
    }
    activeCmdRange = next;
    v.dispatch({ effects: setCmdLinkEffect.of(next) });
  }

  let activeHunkPopover = $state<{ hunk: GutterHunk; x: number; y: number } | null>(null);

  class VCSGutterMarker extends GutterMarker {
    hunk: GutterHunk;
    onInspect: (hunk: GutterHunk, x: number, y: number) => void;

    constructor(hunk: GutterHunk, onInspect: (hunk: GutterHunk, x: number, y: number) => void) {
      super();
      this.hunk = hunk;
      this.onInspect = onInspect;
    }

    toDOM() {
      const el = document.createElement("div");
      el.className = `scarp-vcs-mark vcs-${this.hunk.kind}`;
      el.title =
        this.hunk.kind === "added"
          ? "Added line(s) — click to inspect or revert"
          : this.hunk.kind === "deleted"
            ? "Deleted line(s) — click to inspect or revert"
            : "Modified line(s) — click to inspect or revert";
      el.onclick = (e) => {
        e.preventDefault();
        e.stopPropagation();
        const rect = el.getBoundingClientRect();
        this.onInspect(this.hunk, rect.right + 6, rect.top);
      };
      return el;
    }
  }

  function buildVCSGutterExtension(hunks: GutterHunk[]): Extension {
    if (!hunks || hunks.length === 0) return [];
    const byLine = new Map<number, GutterHunk>();
    for (const h of hunks) {
      for (let ln = h.startLine; ln <= h.endLine; ln++) {
        byLine.set(ln, h);
      }
    }
    return gutter({
      class: "cm-scarp-vcs",
      lineMarker(v, line) {
        const lineNo = v.state.doc.lineAt(line.from).number;
        const h = byLine.get(lineNo);
        if (!h) return null;
        return new VCSGutterMarker(h, (hunk, x, y) => {
          activeHunkPopover = { hunk, x, y };
        });
      },
      domEventHandlers: {
        contextmenu: (v, line, event) =>
          openGutterContextMenu(event as MouseEvent, v, line.from, mountedTabId),
      },
    });
  }

  function buildSettingsExtension(forTabId: string): Extension {
    const s = ide.settings;
    const lh = s.editorLineHeight || 1.5;
    // .editorconfig (per file) wins over the global indentation settings.
    const indent = ide.effectiveIndent(forTabId);
    const exts: Extension[] = [
      EditorState.tabSize.of(indent.tabSize),
      indentUnit.of(indent.insertSpaces ? " ".repeat(indent.indentSize) : "\t"),
      EditorView.theme({
        "&": {
          fontSize: `${s.editorFontSize || 13}px`,
          fontFamily: s.editorFontFamily || "SF Mono, Menlo, Monaco, Consolas, monospace",
        },
        ".cm-content": {
          fontFamily: s.editorFontFamily || "SF Mono, Menlo, Monaco, Consolas, monospace",
          lineHeight: String(lh),
        },
        ".cm-line": {
          lineHeight: String(lh),
        },
        ".cm-gutters": {
          fontSize: `${Math.max(10, (s.editorFontSize || 13) - 1)}px`,
          lineHeight: String(lh),
        },
      }),
    ];
    if (s.editorKeymap === "vim") {
      // Must take precedence over all other keymaps; status panel shows the current mode.
      exts.unshift(Prec.highest(vim({ status: true })));
    }
    if (s.showLineNumbers) {
      exts.push(
        lineNumbers({
          domEventHandlers: {
            mousedown(v, line, event) {
              const e = event as MouseEvent;
              if (!isBreakpointClick(e)) return false;
              const lineNo = v.state.doc.lineAt(line.from).number;
              void ide.toggleBreakpoint(forTabId, lineNo);
              return true;
            },
            contextmenu: (v, line, event) =>
              openGutterContextMenu(event as MouseEvent, v, line.from, forTabId),
          },
        }),
      );
      if (s.highlightActiveLine !== false) {
        exts.push(highlightActiveLineGutter());
      }
    }
    if (s.highlightActiveLine !== false) {
      exts.push(highlightActiveLine());
    }
    if (s.autoCloseBrackets !== false) {
      exts.push(closeBrackets());
    }
    if (s.wordWrap) {
      exts.push(EditorView.lineWrapping);
    }
    return exts;
  }

  class BlameMarker extends GutterMarker {
    info: BlameLine;
    isContinuation: boolean;
    onClick?: (hash: string) => void;

    constructor(info: BlameLine, isContinuation: boolean, onClick?: (hash: string) => void) {
      super();
      this.info = info;
      this.isContinuation = isContinuation;
      this.onClick = onClick;
    }

    toDOM() {
      const el = document.createElement("div");
      el.className = this.isContinuation ? "scarp-blame-cell cont" : "scarp-blame-cell";
      el.title = `${this.info.shortHash} · ${this.info.author} (${this.info.relDate})\n${this.info.summary}`;
      if (!this.isContinuation) {
        const authorShort = this.info.author.split(" ")[0].slice(0, 10);
        // Commit metadata comes from the repository (untrusted), so never build it as HTML.
        for (const [cls, text] of [
          ["bh", this.info.shortHash],
          ["ba", authorShort],
          ["bd", this.info.relDate],
        ]) {
          const span = document.createElement("span");
          span.className = cls;
          span.textContent = text;
          el.appendChild(span);
        }
      }
      if (this.info.hash && !/^0+$/.test(this.info.hash) && this.onClick) {
        el.style.cursor = "pointer";
        el.onclick = () => this.onClick?.(this.info.hash);
      }
      return el;
    }
  }

  function buildBlameExtension(enabled: boolean, lines: BlameLine[]): Extension {
    if (!enabled || lines.length === 0) return [];
    const byLine = new Map<number, BlameLine>();
    for (const b of lines) {
      byLine.set(b.line, b);
    }
    return gutter({
      class: "cm-scarp-blame",
      lineMarker: (v, line) => {
        const lineNo = v.state.doc.lineAt(line.from).number;
        const info = byLine.get(lineNo);
        if (!info) return null;
        const prev = byLine.get(lineNo - 1);
        const isCont = !!prev && prev.hash === info.hash;
        return new BlameMarker(info, isCont, onBlameClick);
      },
      domEventHandlers: {
        contextmenu: (v, line, event) =>
          openGutterContextMenu(event as MouseEvent, v, line.from, mountedTabId),
      },
    });
  }

  interface CachedTabState {
    state: EditorState;
    scrollTop: number;
    scrollLeft: number;
    version: number;
    /** languageKey() the state was built with; a change rebuilds the state. */
    langKey: string;
  }

  const stateCache = new Map<string, CachedTabState>();
  let mountedTabId: string | null = null;
  let suppressChange = false;
  let lastHandledJumpSeq = 0;

  function emitCursor(state: EditorState) {
    const sel = state.selection.main;
    const line = state.doc.lineAt(sel.head);
    onCursorChange({
      line: line.number,
      col: sel.head - line.from + 1,
      selectedChars: Math.abs(sel.to - sel.from),
      lineCount: state.doc.lines,
    });
  }

  function applyDiagnosticsToView(diags: Diagnostic[]) {
    if (!view) return;
    const doc = view.state.doc;
    const cmDiags: CMDiagnostic[] = [];
    for (const d of diags) {
      if (d.line < 1 || d.line > doc.lines) continue;
      const startLine = doc.line(d.line);
      const from = Math.min(startLine.to, startLine.from + Math.max(0, d.col - 1));
      const endLineNo = Math.min(doc.lines, Math.max(d.line, d.endLine || d.line));
      const endLine = doc.line(endLineNo);
      let to = Math.min(endLine.to, endLine.from + Math.max(0, d.endCol - 1));
      if (to <= from) to = Math.min(startLine.to, from + 1);

      cmDiags.push({
        from,
        to,
        severity: d.severity === "error" ? "error" : d.severity === "warning" ? "warning" : "info",
        message: d.source ? `[${d.source}] ${d.message}` : d.message,
      });
    }
    view.dispatch(setDiagnostics(view.state, cmDiags));
  }

  function createLSPCompletionSource(forTabId: string, lang: string) {
    return async (ctx: CompletionContext): Promise<CompletionResult | null> => {
      const word = ctx.matchBefore(/[\w$]+/);
      const prevChar = ctx.state.sliceDoc(Math.max(0, ctx.pos - 1), ctx.pos);
      if (!word && !ctx.explicit && prevChar !== "." && prevChar !== ":") {
        return null;
      }

      // 1. Try live LSP completion first when available.
      if (onLSPComplete) {
        const lineObj = ctx.state.doc.lineAt(ctx.pos);
        const line0 = lineObj.number - 1;
        const char0 = ctx.pos - lineObj.from;
        const items = await onLSPComplete(forTabId, lang, line0, char0);
        if (items && items.length > 0) {
          return {
            from: word ? word.from : ctx.pos,
            options: items.map((it) => ({
              label: it.label,
              type: it.kind || "text",
              detail: it.detail || undefined,
              apply: it.insertText || it.label,
            })),
          };
        }
      }

      // 2. Fallback: words from current file + fast background workspace symbol index (works even without LSP or on Remote SSH!).
      if (!word || word.text.length < 2) {
        return ctx.explicit ? completeAnyWord(ctx) : null;
      }
      const seen = new Set<string>();
      const options: Array<{ label: string; type?: string; detail?: string }> = [];

      const localWords = await completeAnyWord(ctx);
      if (localWords) {
        for (const opt of localWords.options) {
          if (opt.label === word.text || seen.has(opt.label)) continue;
          seen.add(opt.label);
          options.push({ label: opt.label, type: "text" });
        }
      }

      if (!ide.activeProject?.remoteHost) {
        const syms = await ide.searchWorkspaceSymbols(word.text);
        for (const sym of syms.slice(0, 20)) {
          if (seen.has(sym.name)) continue;
          seen.add(sym.name);
          options.push({
            label: sym.name,
            type: sym.kind || "function",
            detail: sym.relPath.split("/").pop(),
          });
        }
      }

      if (options.length === 0) return null;
      return { from: word.from, options };
    };
  }

  function startNewLineBelow(v: EditorView): boolean {
    const head = v.state.selection.main.head;
    const line = v.state.doc.lineAt(head);
    const indentMatch = line.text.match(/^[ \t]*/);
    const indent = indentMatch ? indentMatch[0] : "";
    const insertPos = line.to;
    v.dispatch({
      changes: { from: insertPos, to: insertPos, insert: "\n" + indent },
      selection: { anchor: insertPos + 1 + indent.length },
      scrollIntoView: true,
    });
    return true;
  }

  function toggleSelectionCase(v: EditorView): boolean {
    const changes: Array<{ from: number; to: number; insert: string }> = [];
    for (const r of v.state.selection.ranges) {
      if (r.empty) continue;
      const txt = v.state.sliceDoc(r.from, r.to);
      const next = txt === txt.toUpperCase() ? txt.toLowerCase() : txt.toUpperCase();
      changes.push({ from: r.from, to: r.to, insert: next });
    }
    if (changes.length === 0) return false;
    v.dispatch({ changes });
    return true;
  }

  function smartToggleComment(v: EditorView, lang: string): boolean {
    if (toggleComment(v)) return true;
    const token = getLanguageMeta(lang).lineComment;
    if (!token) return false;

    const sel = v.state.selection.main;
    const firstLine = v.state.doc.lineAt(sel.from).number;
    const lastLine = v.state.doc.lineAt(sel.to).number;
    const lines = [];
    for (let ln = firstLine; ln <= lastLine; ln++) {
      lines.push(v.state.doc.line(ln));
    }
    const allCommented = lines.every(
      (l) => l.text.trim() === "" || l.text.trimStart().startsWith(token),
    );
    const changes = lines
      .filter((l) => l.text.trim() !== "")
      .map((l) => {
        const leading = l.text.length - l.text.trimStart().length;
        if (allCommented) {
          const rest = l.text.slice(leading);
          const cut = rest.startsWith(token + " ") ? token.length + 1 : token.length;
          return { from: l.from + leading, to: l.from + leading + cut, insert: "" };
        }
        return { from: l.from + leading, to: l.from + leading, insert: token + " " };
      });
    if (changes.length === 0) return false;
    v.dispatch({ changes });
    return true;
  }

  function openGutterContextMenu(
    e: MouseEvent,
    v: EditorView,
    pos: number,
    forTabId: string | null,
  ): boolean {
    e.preventDefault();
    const tab = forTabId ? ide.tabs.find((t) => t.id === forTabId) : undefined;
    if (!tab) return true;
    activeHunkPopover = null;
    const line = v.state.doc.lineAt(pos).number;
    const relPath = tab.relPath;
    const items = buildGutterMenu(
      {
        line,
        relPath,
        isRepo: !!ide.gitStatus?.isRepo,
        isRemote: !!tab.remoteHost || !!tab.scratch,
        isDirty: tab.dirty,
        blameEnabled,
        blame: blameLines,
        hunks: gutterHunks,
        hasBreakpoint: (ide.breakpointsByFile[tab.id] ?? []).includes(line),
        showLineNumbers: ide.settings.showLineNumbers,
        webLinks: ide.settings.gitWebLinks,
      },
      {
        toggleBlame: () => void ide.toggleBlame(),
        showCommit: (ln) => void ide.showCommitForLine(relPath, ln),
        copyCommitHash: (ln) => void ide.copyCommitHashForLine(relPath, ln),
        showChanges: (hunk) => {
          activeHunkPopover = { hunk, x: e.clientX + 6, y: e.clientY };
        },
        toggleBreakpoint: (ln) => void ide.toggleBreakpoint(tab.id, ln),
        copyText: (text) => {
          void navigator.clipboard?.writeText(text);
          ide.notify(`Copied ${text}`);
        },
        toggleLineNumbers: () =>
          void ide.saveSettings({ showLineNumbers: !ide.settings.showLineNumbers }),
        openWebLink: (ln) => void ide.fileWebLink(relPath, ln, ln, "open"),
        copyWebLink: (ln) => void ide.fileWebLink(relPath, ln, ln, "copy"),
      },
    );
    editorCtx = { x: e.clientX, y: e.clientY, items };
    return true;
  }

  function openEditorContextMenu(e: MouseEvent, v: EditorView, forTabId: string, lang: string) {
    e.preventDefault();
    const pos = v.posAtCoords({ x: e.clientX, y: e.clientY });
    if (pos !== null) {
      const sel = v.state.selection.main;
      if (pos < sel.from || pos > sel.to) {
        v.dispatch({ selection: { anchor: pos } });
      }
    }
    const head = v.state.selection.main.head;
    const lineObj = v.state.doc.lineAt(head);
    const line0 = lineObj.number - 1;
    const char0 = head - lineObj.from;
    const activeTab = ide.tabs.find((t) => t.id === forTabId);
    const isRemote = !!activeTab?.remoteHost;
    // Files with no local project behind them: no language server, tests or debugger.
    const noProject = isRemote || !!activeTab?.scratch;
    const hasSelection = !v.state.selection.main.empty;

    const items: ContextMenuItem[] = [
      {
        label: "Go to Declaration / Usages",
        shortcut: "⌘B",
        disabled: noProject || !onLSPDefinition,
        action: () => onLSPDefinition?.(forTabId, lang, line0, char0),
      },
      {
        label: "Find Usages",
        shortcut: "⇧F12",
        disabled: noProject,
        action: () => void ide.lspFindReferences(forTabId, lang, line0, char0),
      },
      {
        label: "Quick Fix / Auto-Import...",
        shortcut: "⌥↵",
        disabled: noProject,
        action: () => void ide.openQuickFix(forTabId, lang, line0, char0),
      },
      { divider: true },
      {
        label: "Rename Symbol...",
        shortcut: "⇧F6",
        disabled: noProject,
        action: () => ide.openRenameSymbol(forTabId, lang, line0, char0),
      },
      {
        label: "Extract Function / Method...",
        shortcut: "⌥⌘M",
        disabled: noProject,
        action: () => {
          const sel = v.state.selection.main;
          const sLn = v.state.doc.lineAt(sel.from).number;
          const eLn = v.state.doc.lineAt(sel.to).number;
          ide.openExtractFunction(forTabId, lang, sLn, eLn);
        },
      },
      {
        label: "Extract Variable...",
        shortcut: "⌥⌘V",
        disabled: noProject || !hasSelection,
        action: () => {
          const sel = v.state.selection.main;
          const sObj = v.state.doc.lineAt(sel.from);
          const eObj = v.state.doc.lineAt(sel.to);
          if (sObj.number !== eObj.number) {
            ide.notify("Select a single-line expression for Extract Variable");
            return;
          }
          ide.openExtractVariable(
            forTabId,
            lang,
            sObj.number,
            sel.from - sObj.from,
            sel.to - sObj.from,
          );
        },
      },
      {
        label: "Move Symbol to File...",
        shortcut: "F6",
        disabled: noProject,
        action: () => {
          const idr = identRangeAt(v.state, head);
          const symName = idr ? v.state.sliceDoc(idr.from, idr.to) : "";
          ide.openMoveSymbol(forTabId, lang, symName, lineObj.number);
        },
      },
      { divider: true },
      {
        label: (ide.breakpointsByFile[forTabId] ?? []).includes(lineObj.number)
          ? "Remove Breakpoint"
          : "Add Breakpoint",
        shortcut: "⌘F8",
        disabled: noProject,
        action: () => void ide.toggleBreakpoint(forTabId, lineObj.number),
      },
      ...(lang === "go" || lang === "python" || lang === "typescript" || lang === "javascript"
        ? [
            {
              label: "Run Tests in File",
              disabled: noProject,
              action: () => void ide.runTests({ filePath: forTabId, language: lang }),
            } as ContextMenuItem,
          ]
        : []),
      ...(lang === "go" ||
      lang === "python" ||
      lang === "typescript" ||
      lang === "tsx" ||
      lang === "javascript" ||
      lang === "jsx"
        ? [
            {
              label: "Debug Current File",
              disabled: noProject,
              action: () => void ide.startDebug({ filePath: forTabId, language: lang }),
            } as ContextMenuItem,
            {
              label: "Profile CPU (Hotspots)",
              disabled: noProject,
              action: () => void ide.runProfile("cpu"),
            } as ContextMenuItem,
            {
              label: "Profile Memory (Allocations)",
              disabled: noProject,
              action: () => void ide.runProfile("memory"),
            } as ContextMenuItem,
          ]
        : []),
      { divider: true },
      {
        label: "Format File",
        shortcut: "⌥⌘L",
        disabled: !onFormat,
        action: () => onFormat?.(),
      },
      {
        label: "Toggle Line Comment",
        shortcut: "⌘/",
        action: () => {
          smartToggleComment(v, lang);
          v.focus();
        },
      },
      {
        label: "Find & Replace...",
        shortcut: "⌘R",
        action: () => {
          openSearchPanel(v);
        },
      },
      { divider: true },
      {
        label: "Cut",
        shortcut: "⌘X",
        disabled: !hasSelection,
        action: () => {
          const s = v.state.selection.main;
          const text = v.state.sliceDoc(s.from, s.to);
          void navigator.clipboard?.writeText(text);
          v.dispatch({ changes: { from: s.from, to: s.to, insert: "" } });
          v.focus();
        },
      },
      {
        label: "Copy",
        shortcut: "⌘C",
        disabled: !hasSelection,
        action: () => {
          const s = v.state.selection.main;
          void navigator.clipboard?.writeText(v.state.sliceDoc(s.from, s.to));
          v.focus();
        },
      },
      {
        label: "Paste",
        shortcut: "⌘V",
        action: () => {
          void navigator.clipboard?.readText().then((txt) => {
            if (!txt) return;
            const s = v.state.selection.main;
            v.dispatch({
              changes: { from: s.from, to: s.to, insert: txt },
              selection: { anchor: s.from + txt.length },
            });
            v.focus();
          });
        },
      },
      ...(ide.settings.scratchesEnabled
        ? [
            {
              label: "New Scratch from Selection...",
              disabled: !hasSelection,
              action: () => {
                const s = v.state.selection.main;
                ide.scratches.newFile({
                  content: v.state.sliceDoc(s.from, s.to),
                  ext: scratchExtFor(activeTab?.name ?? ""),
                });
              },
            } as ContextMenuItem,
          ]
        : []),
      ...(activeTab?.scratch
        ? [
            {
              label: "Local History (Show & Revert)...",
              action: () => void ide.openFileHistory(activeTab.relPath, "local"),
            } as ContextMenuItem,
          ]
        : []),
      { divider: true },
      ...(ide.gitStatus?.isRepo && !noProject && activeTab
        ? [
            {
              label: ide.blameEnabled ? "Hide Git Blame (Annotate)" : "Show Git Blame (Annotate)",
              action: () => void ide.toggleBlame(),
            },
            {
              label: "Compare with HEAD (Diff)",
              action: () => void ide.openWorkingDiff(activeTab.relPath, false),
            },
            {
              label: "Local History (Show & Revert)...",
              action: () => void ide.openFileHistory(activeTab.relPath, "local"),
            },
            ...(ide.settings.gitWebLinks
              ? (() => {
                  const sel = v.state.selection.main;
                  const from = v.state.doc.lineAt(sel.from).number;
                  // A selection ending at the start of a line does not include that line.
                  const endPos =
                    sel.to > sel.from && v.state.doc.lineAt(sel.to).from === sel.to
                      ? sel.to - 1
                      : sel.to;
                  const to = v.state.doc.lineAt(endPos).number;
                  return [
                    {
                      label: "Open in Browser",
                      action: () => void ide.fileWebLink(activeTab.relPath, from, to, "open"),
                    },
                    {
                      label: "Copy Web Link",
                      action: () => void ide.fileWebLink(activeTab.relPath, from, to, "copy"),
                    },
                  ];
                })()
              : []),
            { divider: true } as ContextMenuItem,
          ]
        : []),
      {
        label: "Copy Relative Path",
        disabled: !activeTab,
        action: () => {
          if (activeTab) {
            void navigator.clipboard?.writeText(activeTab.relPath);
            ide.notify(`Copied ${activeTab.relPath}`);
          }
        },
      },
    ];
    editorCtx = { x: e.clientX, y: e.clientY, items };
  }

  function createLSPHoverExtension(forTabId: string, lang: string): Extension {
    return hoverTooltip(
      async (v, pos) => {
        if (!onLSPHover) return null;
        const lineObj = v.state.doc.lineAt(pos);
        const text = await onLSPHover(forTabId, lang, lineObj.number - 1, pos - lineObj.from);
        if (!text) return null;
        return {
          pos,
          above: true,
          create() {
            const dom = document.createElement("div");
            dom.className = "scarp-hover-tip";
            dom.textContent = text;
            return { dom };
          },
        };
        // CodeMirror waits 300ms by default before asking; the language server's
        // own reply time comes on top of that.
      },
      { hoverTime: 100 },
    );
  }

  // .http files: ▶ in the gutter next to each request line, ⌘↵ sends the request at the cursor.
  const HTTP_REQUEST_LINE = /^\s*(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TRACE|CONNECT)\s+\S/;

  class HttpSendMarker extends GutterMarker {
    forTabId: string;
    line: number;
    constructor(forTabId: string, line: number) {
      super();
      this.forTabId = forTabId;
      this.line = line;
    }
    eq(other: HttpSendMarker) {
      return other.line === this.line && other.forTabId === this.forTabId;
    }
    toDOM() {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "cm-scarp-run-btn";
      btn.textContent = "▶";
      btn.title = keys("Send request (⌘↵)");
      btn.onclick = (e) => {
        e.preventDefault();
        e.stopPropagation();
        ide.requestHttpSend(this.forTabId, this.line);
      };
      return btn;
    }
  }

  function buildHttpExtension(forTabId: string): Extension {
    return [
      gutter({
        class: "cm-scarp-run-gutter",
        lineMarker(v, line) {
          const ln = v.state.doc.lineAt(line.from);
          return HTTP_REQUEST_LINE.test(ln.text) ? new HttpSendMarker(forTabId, ln.number) : null;
        },
        lineMarkerChange: (update) => update.docChanged,
      }),
      Prec.high(
        keymap.of([
          {
            key: "Mod-Enter",
            run(v) {
              ide.requestHttpSend(forTabId, v.state.doc.lineAt(v.state.selection.main.head).number);
              return true;
            },
          },
        ]),
      ),
    ];
  }

  function createEditorState(doc: string, lang: string, forTabId: string): EditorState {
    return EditorState.create({
      doc,
      extensions: [
        blameCompartment.of(buildBlameExtension(blameEnabled, blameLines)),
        lineBlameField,
        lineBlameCompartment.of(lineBlameEnabled ? lineBlameExtension(onBlameClick) : []),
        settingsCompartment.of(buildSettingsExtension(forTabId)),
        runDebugCompartment.of(
          buildRunDebugExtension(
            forTabId,
            lang,
            ide.breakpointsByFile[forTabId] ?? [],
            ide.testsByFile[forTabId] ?? [],
            ide.debugPausedLoc?.file === forTabId ? ide.debugPausedLoc.line : null,
          ),
        ),
        lang === "http" ? buildHttpExtension(forTabId) : [],
        foldGutter(),
        vcsGutterCompartment.of(buildVCSGutterExtension(gutterHunks)),
        indentGuidesExtension(),
        cmdLinkField,
        history(),
        drawSelection(),
        dropCursor(),
        EditorState.allowMultipleSelections.of(true),
        EditorView.clickAddsSelectionRange.of((e) => e.altKey),
        indentOnInput(),
        bracketMatching(),
        autocompletion({
          override: [createLSPCompletionSource(forTabId, lang)],
        }),
        createLSPHoverExtension(forTabId, lang),
        rectangularSelection(),
        crosshairCursor(),
        highlightSelectionMatches(),
        search({ top: true }),
        EditorView.domEventHandlers({
          contextmenu(e, v) {
            openEditorContextMenu(e, v, forTabId, lang);
            return true;
          },
          mousemove(e, v) {
            if ((e.metaKey || e.ctrlKey) && onLSPDefinition) {
              const pos = v.posAtCoords({ x: e.clientX, y: e.clientY });
              const range = pos !== null ? identRangeAt(v.state, pos) : null;
              updateCmdLink(v, range);
            } else if (activeCmdRange) {
              updateCmdLink(v, null);
            }
            return false;
          },
          mouseleave(_e, v) {
            if (activeCmdRange) updateCmdLink(v, null);
            return false;
          },
          keyup(e, v) {
            if (activeCmdRange && (e.key === "Meta" || e.key === "Control")) {
              updateCmdLink(v, null);
            }
            return false;
          },
          blur(_e, v) {
            if (activeCmdRange) updateCmdLink(v, null);
            return false;
          },
          mousedown(e, v) {
            if ((e.metaKey || e.ctrlKey) && e.button === 0 && onLSPDefinition) {
              const pos = v.posAtCoords({ x: e.clientX, y: e.clientY });
              if (pos !== null) {
                e.preventDefault();
                updateCmdLink(v, null);
                const lineObj = v.state.doc.lineAt(pos);
                onLSPDefinition(forTabId, lang, lineObj.number - 1, pos - lineObj.from);
                return true;
              }
            }
            return false;
          },
        }),
        keymap.of([
          {
            key: "Mod-s",
            run: () => {
              onSave();
              return true;
            },
          },
          {
            key: "Alt-Mod-l",
            run: () => {
              if (!onFormat) return false;
              onFormat();
              return true;
            },
          },
          {
            key: "Mod-d",
            run: copyLineDown,
          },
          {
            key: "Mod-Backspace",
            run: deleteLine,
          },
          {
            key: "Shift-Enter",
            run: startNewLineBelow,
          },
          {
            key: "Shift-Alt-ArrowUp",
            run: moveLineUp,
          },
          {
            key: "Shift-Alt-ArrowDown",
            run: moveLineDown,
          },
          {
            key: "Mod-r",
            run: openSearchPanel,
          },
          {
            key: "Ctrl-g",
            run: selectNextOccurrence,
          },
          {
            key: "Mod-F8",
            run: (v) => {
              const lineNo = v.state.doc.lineAt(v.state.selection.main.head).number;
              void ide.toggleBreakpoint(forTabId, lineNo);
              return true;
            },
          },
          {
            key: "Mod-Shift-u",
            run: toggleSelectionCase,
          },
          {
            key: "Mod-/",
            run: (v) => smartToggleComment(v, lang),
          },
          {
            key: "Alt-Enter",
            run: (v) => {
              const head = v.state.selection.main.head;
              const lineObj = v.state.doc.lineAt(head);
              void ide.openQuickFix(forTabId, lang, lineObj.number - 1, head - lineObj.from);
              return true;
            },
          },
          {
            key: "Alt-Mod-m",
            run: (v) => {
              const sel = v.state.selection.main;
              const sLn = v.state.doc.lineAt(sel.from).number;
              const eLn = v.state.doc.lineAt(sel.to).number;
              ide.openExtractFunction(forTabId, lang, sLn, eLn);
              return true;
            },
          },
          {
            key: "Alt-Mod-v",
            run: (v) => {
              const sel = v.state.selection.main;
              if (sel.empty) {
                ide.notify(keys("Select an expression first for Extract Variable (⌥⌘V)"));
                return true;
              }
              const sObj = v.state.doc.lineAt(sel.from);
              const eObj = v.state.doc.lineAt(sel.to);
              if (sObj.number !== eObj.number) return true;
              ide.openExtractVariable(
                forTabId,
                lang,
                sObj.number,
                sel.from - sObj.from,
                sel.to - sObj.from,
              );
              return true;
            },
          },
          {
            key: "F6",
            run: (v) => {
              const head = v.state.selection.main.head;
              const lineObj = v.state.doc.lineAt(head);
              const idr = identRangeAt(v.state, head);
              const symName = idr ? v.state.sliceDoc(idr.from, idr.to) : "";
              ide.openMoveSymbol(forTabId, lang, symName, lineObj.number);
              return true;
            },
          },
          {
            key: "Mod-b",
            run: (v) => {
              if (!onLSPDefinition) return false;
              const head = v.state.selection.main.head;
              const lineObj = v.state.doc.lineAt(head);
              onLSPDefinition(forTabId, lang, lineObj.number - 1, head - lineObj.from);
              return true;
            },
          },
          {
            key: "F12",
            run: (v) => {
              if (!onLSPDefinition) return false;
              const head = v.state.selection.main.head;
              const lineObj = v.state.doc.lineAt(head);
              onLSPDefinition(forTabId, lang, lineObj.number - 1, head - lineObj.from);
              return true;
            },
          },
          ...closeBracketsKeymap,
          ...defaultKeymap,
          ...searchKeymap,
          ...historyKeymap,
          ...foldKeymap,
          ...completionKeymap,
          indentWithTab,
        ]),
        scarpTheme,
        ...getLanguageExtension(lang),
        EditorView.updateListener.of((update) => {
          if (update.docChanged && !suppressChange) {
            onChange(forTabId, update.state.doc.toString());
          }
          if (update.selectionSet || update.docChanged) {
            emitCursor(update.state);
          }
        }),
      ],
    });
  }

  function saveCurrentTabCache() {
    if (!view || !mountedTabId) return;
    const existing = stateCache.get(mountedTabId);
    stateCache.set(mountedTabId, {
      state: view.state,
      scrollTop: view.scrollDOM.scrollTop,
      scrollLeft: view.scrollDOM.scrollLeft,
      version: existing?.version ?? 0,
      langKey: existing?.langKey ?? "",
    });
  }

  function loadTab(nextTabId: string, nextContent: string, nextLang: string, nextVersion: number) {
    if (!view) return;

    if (mountedTabId && mountedTabId !== nextTabId) {
      saveCurrentTabCache();
    }

    const cached = stateCache.get(nextTabId);
    let nextState: EditorState;
    let scrollTop = 0;
    let scrollLeft = 0;

    if (cached && cached.version === nextVersion && cached.langKey === languageKey(nextLang)) {
      nextState = cached.state;
      scrollTop = cached.scrollTop;
      scrollLeft = cached.scrollLeft;
    } else {
      nextState = createEditorState(nextContent, nextLang, nextTabId);
      stateCache.set(nextTabId, {
        state: nextState,
        scrollTop: 0,
        scrollLeft: 0,
        version: nextVersion,
        langKey: languageKey(nextLang),
      });
    }

    suppressChange = true;
    view.setState(nextState);
    view.dispatch({
      effects: [
        blameCompartment.reconfigure(buildBlameExtension(blameEnabled, blameLines)),
        lineBlameCompartment.reconfigure(lineBlameEnabled ? lineBlameExtension(onBlameClick) : []),
        ...lineBlameEffects(lineBlameLines, lineBlameDirty),
      ],
    });
    suppressChange = false;
    mountedTabId = nextTabId;

    applyDiagnosticsToView(diagnostics);

    requestAnimationFrame(() => {
      if (!view) return;
      view.scrollDOM.scrollTop = scrollTop;
      view.scrollDOM.scrollLeft = scrollLeft;
      view.focus();
    });

    emitCursor(nextState);
  }

  function applyJump(jump: EditorJump) {
    if (!view || jump.filePath !== mountedTabId) return;
    const doc = view.state.doc;
    const lineNo = Math.min(doc.lines, Math.max(1, jump.line));
    const lineObj = doc.line(lineNo);
    const pos = Math.min(lineObj.to, lineObj.from + Math.max(0, jump.col - 1));
    view.dispatch({
      selection: { anchor: pos },
      effects: EditorView.scrollIntoView(pos, { y: "center" }),
    });
    view.focus();
  }

  export function pruneCache(openTabIds: Set<string>) {
    for (const key of stateCache.keys()) {
      if (!openTabIds.has(key)) stateCache.delete(key);
    }
  }

  export function focusEditor() {
    view?.focus();
  }

  onMount(() => {
    if (!hostEl) return;
    view = new EditorView({
      state: createEditorState(content, language, tabId),
      parent: hostEl,
    });
    mountedTabId = tabId;
    stateCache.set(tabId, {
      state: view.state,
      scrollTop: 0,
      scrollLeft: 0,
      version,
      langKey: languageKey(language),
    });
    applyDiagnosticsToView(diagnostics);
    emitCursor(view.state);
    view.focus();
  });

  $effect(() => {
    const id = tabId;
    const ver = version;
    const lang = language;
    const doc = content;
    void docRev;

    if (!view) return;
    const cached = stateCache.get(id);
    if (
      mountedTabId !== id ||
      !cached ||
      cached.version !== ver ||
      cached.langKey !== languageKey(lang)
    ) {
      loadTab(id, doc, lang, ver);
      return;
    }
    // Live-sync when the same file is open in Split Editor and edited from the sibling pane!
    const currentDoc = view.state.doc.toString();
    if (currentDoc !== doc) {
      suppressChange = true;
      const head = Math.min(view.state.selection.main.head, doc.length);
      view.dispatch({
        changes: { from: 0, to: currentDoc.length, insert: doc },
        selection: { anchor: head },
      });
      suppressChange = false;
    }
  });

  $effect(() => {
    // Re-apply editor settings live whenever any editor preference changes
    void ide.settings.editorFontSize;
    void ide.settings.editorFontFamily;
    void ide.settings.editorLineHeight;
    void ide.settings.tabSize;
    void ide.settings.insertSpaces;
    void ide.settings.wordWrap;
    void ide.settings.showLineNumbers;
    void ide.settings.highlightActiveLine;
    void ide.settings.autoCloseBrackets;
    void ide.settings.editorKeymap;
    void ide.editorConfigs[tabId];
    if (!view) return;
    view.dispatch({
      effects: settingsCompartment.reconfigure(buildSettingsExtension(tabId)),
    });
  });

  $effect(() => {
    // Resolve .editorconfig for the file shown in this editor.
    const id = tabId;
    if (id) void ide.loadEditorConfig(id);
  });

  $effect(() => {
    const hunks = gutterHunks;
    activeHunkPopover = null;
    if (!view) return;
    view.dispatch({
      effects: vcsGutterCompartment.reconfigure(buildVCSGutterExtension(hunks)),
    });
  });

  /**
   * Blame describes the file on disk. With unsaved edits its line numbers would point at the
   * wrong lines, so it is applied only to a clean document; the field keeps mapping the blame it
   * already has through the edits, and saving loads a fresh one.
   */
  function lineBlameEffects(lines: BlameLine[], dirty: boolean) {
    return dirty ? [] : [setLineBlame.of(lines)];
  }

  $effect(() => {
    const enabled = lineBlameEnabled;
    if (!view) return;
    view.dispatch({
      effects: lineBlameCompartment.reconfigure(enabled ? lineBlameExtension(onBlameClick) : []),
    });
  });

  $effect(() => {
    const lines = lineBlameLines;
    const dirty = lineBlameDirty;
    const id = tabId;
    if (!view || id !== mountedTabId) return;
    const effects = lineBlameEffects(lines, dirty);
    if (effects.length) view.dispatch({ effects });
  });

  $effect(() => {
    const enabled = blameEnabled;
    const lines = blameLines;
    if (!view) return;
    view.dispatch({
      effects: blameCompartment.reconfigure(buildBlameExtension(enabled, lines)),
    });
  });

  $effect(() => {
    const id = tabId;
    const lang = language;
    const bps = ide.breakpointsByFile[id] ?? [];
    const tests = ide.testsByFile[id] ?? [];
    const pausedLine = ide.debugPausedLoc?.file === id ? ide.debugPausedLoc.line : null;
    if (!view) return;
    view.dispatch({
      effects: runDebugCompartment.reconfigure(
        buildRunDebugExtension(id, lang, bps, tests, pausedLine),
      ),
    });
  });

  $effect(() => {
    const diags = diagnostics;
    if (!view) return;
    applyDiagnosticsToView(diags);
  });

  $effect(() => {
    const jump = pendingJump;
    if (!jump || jump.seq === lastHandledJumpSeq) return;
    if (jump.filePath === mountedTabId && view) {
      lastHandledJumpSeq = jump.seq;
      requestAnimationFrame(() => applyJump(jump));
    }
  });

  onDestroy(() => {
    view?.destroy();
    view = null;
    stateCache.clear();
  });
</script>

<div class="editor-host" bind:this={hostEl}></div>

{#if editorCtx}
  <ContextMenu
    x={editorCtx.x}
    y={editorCtx.y}
    items={editorCtx.items}
    onClose={() => (editorCtx = null)}
  />
{/if}

{#if activeHunkPopover}
  {@const pop = activeHunkPopover}
  <button
    type="button"
    class="hunk-backdrop"
    aria-label="Close hunk preview"
    onclick={() => (activeHunkPopover = null)}
  ></button>
  <div
    class="hunk-popover"
    style:left={`${Math.min(pop.x, window.innerWidth - 420)}px`}
    style:top={`${Math.min(pop.y, window.innerHeight - 220)}px`}
  >
    <div class="hp-hdr">
      <span class={`hp-kind k-${pop.hunk.kind}`}>{pop.hunk.kind}</span>
      <span class="hp-lines">
        Ln {pop.hunk.startLine}{pop.hunk.endLine > pop.hunk.startLine ? `–${pop.hunk.endLine}` : ""}
      </span>
      <div class="hp-acts">
        {#if pop.hunk.patch && onRevertGutterHunk}
          <button
            type="button"
            class="hp-btn danger"
            onclick={() => {
              const patch = pop.hunk.patch;
              activeHunkPopover = null;
              onRevertGutterHunk(patch);
            }}
          >
            Revert Hunk
          </button>
        {/if}
        {#if onOpenFileDiff}
          <button
            type="button"
            class="hp-btn"
            onclick={() => {
              activeHunkPopover = null;
              onOpenFileDiff();
            }}
          >
            Full Diff
          </button>
        {/if}
      </div>
    </div>
    {#if (pop.hunk.oldLines ?? []).length > 0}
      <pre class="hp-old">{(pop.hunk.oldLines ?? []).join("\n")}</pre>
    {:else}
      <div class="hp-note">New line(s) added since HEAD.</div>
    {/if}
  </div>
{/if}

<style>
  .editor-host {
    width: 100%;
    height: 100%;
    overflow: hidden;
    -webkit-user-select: text;
    user-select: text;
  }

  .editor-host :global(.cm-editor) {
    height: 100%;
    outline: none;
  }

  .editor-host :global(.scarp-hover-tip) {
    max-width: 520px;
    max-height: 220px;
    overflow: auto;
    padding: 7px 10px;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.45;
    white-space: pre-wrap;
    color: var(--text-primary);
  }

  .editor-host :global(.cm-scarp-line-blame) {
    margin-left: 3em;
    color: var(--text-muted);
    opacity: 0.75;
    font-style: italic;
    white-space: pre;
    user-select: none;
  }

  .editor-host :global(.cm-scarp-line-blame.clickable:hover) {
    opacity: 1;
    text-decoration: underline;
    cursor: var(--cursor-action);
  }

  .editor-host :global(.cm-scarp-blame) {
    background: var(--bg-bar);
    border-right: 1px solid var(--border-subtle);
    min-width: 168px;
    max-width: 168px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .editor-host :global(.scarp-blame-cell) {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    height: 100%;
    overflow: hidden;
    white-space: nowrap;
  }

  .editor-host :global(.scarp-blame-cell:hover) {
    background: color-mix(in srgb, var(--accent) 14%, transparent);
    color: var(--text-primary);
  }

  .editor-host :global(.scarp-blame-cell .bh) {
    color: var(--accent-text);
    width: 48px;
    flex-shrink: 0;
  }

  .editor-host :global(.scarp-blame-cell .ba) {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .editor-host :global(.scarp-blame-cell .bd) {
    color: var(--text-muted);
    font-size: 10px;
    flex-shrink: 0;
  }

  /* Git Gutter Bars */
  .editor-host :global(.cm-scarp-vcs) {
    width: 6px;
    min-width: 6px;
    background: transparent;
  }

  .editor-host :global(.scarp-vcs-mark) {
    width: 3px;
    height: 100%;
    margin-left: 1px;
    border-radius: 1px;
    cursor: var(--cursor-action);
    transition: width 0.08s;
  }

  .editor-host :global(.scarp-vcs-mark:hover) {
    width: 5px;
    margin-left: 0;
  }

  .editor-host :global(.scarp-vcs-mark.vcs-added) {
    background: var(--green);
  }

  .editor-host :global(.scarp-vcs-mark.vcs-modified) {
    background: var(--accent-fill);
  }

  .editor-host :global(.scarp-vcs-mark.vcs-deleted) {
    height: 6px;
    width: 5px;
    margin-top: 7px;
    background: var(--red);
    clip-path: polygon(0 0, 100% 50%, 0 100%);
  }

  .hunk-backdrop {
    position: fixed;
    inset: 0;
    z-index: 130;
    cursor: default;
  }

  .hunk-popover {
    position: fixed;
    z-index: 140;
    width: min(400px, 80vw);
    max-height: 220px;
    display: flex;
    flex-direction: column;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 14px 36px var(--shadow-color);
    overflow: hidden;
  }

  .hp-hdr {
    height: 28px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    gap: 8px;
    background: var(--bg-active);
    border-bottom: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .hp-kind {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 700;
    text-transform: uppercase;
  }

  .hp-kind.k-added {
    color: var(--green);
  }

  .hp-kind.k-modified {
    color: var(--accent-text);
  }

  .hp-kind.k-deleted {
    color: var(--red);
  }

  .hp-lines {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .hp-acts {
    margin-left: auto;
    display: inline-flex;
    gap: 5px;
  }

  .hp-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 10.5px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .hp-btn:hover {
    background: var(--border-strong);
  }

  .hp-btn.danger {
    color: var(--red);
    border-color: color-mix(in srgb, var(--red) 45%, transparent);
  }

  .hp-btn.danger:hover {
    background: var(--red);
    color: var(--on-red);
  }

  .hp-old {
    margin: 0;
    padding: 8px 10px;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.45;
    background: color-mix(in srgb, var(--red) 8%, transparent);
    color: var(--red);
    -webkit-user-select: text;
    user-select: text;
  }

  .hp-note {
    padding: 8px 10px;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  :global(.cm-scarp-cmd-link) {
    color: var(--accent-text) !important;
    text-decoration: underline;
    text-underline-offset: 2px;
    cursor: var(--cursor-action) !important;
  }

  :global(.cm-scarp-run-gutter) {
    width: 14px;
    min-width: 14px;
    cursor: var(--cursor-action);
    -webkit-user-select: none;
    user-select: none;
  }

  :global(.cm-scarp-run-gutter .cm-gutterElement) {
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0 !important;
    position: relative;
  }

  :global(.cm-scarp-run-gutter .cm-gutterElement:empty:hover::after) {
    content: "";
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: color-mix(in srgb, var(--red) 45%, transparent);
    display: block;
  }

  :global(.cm-scarp-bp-dot) {
    width: 9px;
    height: 9px;
    border-radius: 50%;
    background: var(--red);
    box-shadow:
      0 0 0 1px color-mix(in srgb, var(--text-primary) 20%, transparent),
      0 0 6px color-mix(in srgb, var(--red) 55%, transparent);
    display: inline-block;
  }

  :global(.cm-scarp-bp-line) {
    background: color-mix(in srgb, var(--red) 8%, transparent);
  }

  :global(.cm-scarp-run-btn) {
    width: 13px;
    height: 13px;
    padding: 0;
    border: none;
    border-radius: 3px;
    background: transparent;
    color: var(--green);
    font-size: 9px;
    line-height: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: var(--cursor-action);
  }

  :global(.cm-scarp-run-btn:hover) {
    background: color-mix(in srgb, var(--green) 22%, transparent);
    color: var(--green);
  }

  :global(.cm-scarp-run-btn.with-bp) {
    background: color-mix(in srgb, var(--red) 28%, transparent);
    color: var(--green);
    border-radius: 50%;
  }

  :global(.cm-scarp-debug-paused) {
    background: color-mix(in srgb, var(--yellow) 22%, transparent) !important;
    box-shadow: inset 3px 0 0 var(--yellow);
  }
</style>
