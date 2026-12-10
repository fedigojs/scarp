<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { Compartment, EditorState, StateEffect, StateField, type Extension } from "@codemirror/state";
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
    defaultKeymap,
    history,
    historyKeymap,
    indentWithTab,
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
    completionKeymap,
    type CompletionContext,
    type CompletionResult,
  } from "@codemirror/autocomplete";
  import { search, searchKeymap, highlightSelectionMatches } from "@codemirror/search";
  import { lintGutter, setDiagnostics, type Diagnostic as CMDiagnostic } from "@codemirror/lint";
  import { scarpTheme } from "./theme";
  import { getLanguageExtension } from "./languages";
  import type { BlameLine, GutterHunk } from "../../../bindings/scarp/internal/git/models";
  import type { CompletionItem, Diagnostic } from "../../../bindings/scarp/internal/lsp/models";
  import { ide, type EditorJump } from "../state/ide.svelte";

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
    blameLines?: BlameLine[];
    blameEnabled?: boolean;
    gutterHunks?: GutterHunk[];
    diagnostics?: Diagnostic[];
    pendingJump?: EditorJump | null;
    onBlameClick?: (hash: string) => void;
    onRevertGutterHunk?: (patch: string) => void;
    onOpenFileDiff?: () => void;
    onLSPComplete?: (filePath: string, language: string, line0: number, char0: number) => Promise<CompletionItem[]>;
    onLSPHover?: (filePath: string, language: string, line0: number, char0: number) => Promise<string>;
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
    blameLines = [],
    blameEnabled = false,
    gutterHunks = [],
    diagnostics = [],
    pendingJump = null,
    onBlameClick,
    onRevertGutterHunk,
    onOpenFileDiff,
    onLSPComplete,
    onLSPHover,
    onLSPDefinition,
    onChange,
    onCursorChange,
    onSave,
  }: Props = $props();

  let hostEl: HTMLDivElement | undefined = $state();
  let view: EditorView | null = null;

  const blameCompartment = new Compartment();
  const vcsGutterCompartment = new Compartment();
  const settingsCompartment = new Compartment();

  // JetBrains-style Cmd+Hover link underline for Go to Declaration / Usages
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
    if (
      activeCmdRange?.from === next?.from &&
      activeCmdRange?.to === next?.to
    ) {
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
    });
  }

  function buildSettingsExtension(): Extension {
    const s = ide.settings;
    const lh = s.editorLineHeight || 1.5;
    const exts: Extension[] = [
      EditorState.tabSize.of(s.tabSize || 2),
      indentUnit.of(s.insertSpaces ? " ".repeat(s.tabSize || 2) : "\t"),
      EditorView.theme({
        "&": {
          fontSize: `${s.editorFontSize || 13}px`,
          fontFamily: s.editorFontFamily || "JetBrains Mono, SF Mono, Menlo, monospace",
        },
        ".cm-content": {
          fontFamily: s.editorFontFamily || "JetBrains Mono, SF Mono, Menlo, monospace",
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
    if (s.showLineNumbers) {
      exts.push(lineNumbers());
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

    constructor(
      info: BlameLine,
      isContinuation: boolean,
      onClick?: (hash: string) => void
    ) {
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
        el.innerHTML = `<span class="bh">${this.info.shortHash}</span><span class="ba">${authorShort}</span><span class="bd">${this.info.relDate}</span>`;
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
    });
  }

  interface CachedTabState {
    state: EditorState;
    scrollTop: number;
    scrollLeft: number;
    version: number;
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
      if (!onLSPComplete) return null;
      const word = ctx.matchBefore(/[\w$]+/);
      if (!word && !ctx.explicit) {
        // Also trigger on `.` or `::`
        const prevChar = ctx.state.sliceDoc(Math.max(0, ctx.pos - 1), ctx.pos);
        if (prevChar !== "." && prevChar !== ":") return null;
      }

      const lineObj = ctx.state.doc.lineAt(ctx.pos);
      const line0 = lineObj.number - 1;
      const char0 = ctx.pos - lineObj.from;

      const items = await onLSPComplete(forTabId, lang, line0, char0);
      if (!items || items.length === 0) return null;

      return {
        from: word ? word.from : ctx.pos,
        options: items.map((it) => ({
          label: it.label,
          type: it.kind || "text",
          detail: it.detail || undefined,
          apply: it.insertText || it.label,
        })),
      };
    };
  }

  function createLSPHoverExtension(forTabId: string, lang: string): Extension {
    return hoverTooltip(async (v, pos) => {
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
    });
  }

  function createEditorState(doc: string, lang: string, forTabId: string): EditorState {
    return EditorState.create({
      doc,
      extensions: [
        blameCompartment.of(buildBlameExtension(blameEnabled, blameLines)),
        vcsGutterCompartment.of(buildVCSGutterExtension(gutterHunks)),
        settingsCompartment.of(buildSettingsExtension()),
        cmdLinkField,
        lintGutter(),
        history(),
        foldGutter(),
        drawSelection(),
        dropCursor(),
        EditorState.allowMultipleSelections.of(true),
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

    if (cached && cached.version === nextVersion) {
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
      });
    }

    suppressChange = true;
    view.setState(nextState);
    view.dispatch({
      effects: blameCompartment.reconfigure(buildBlameExtension(blameEnabled, blameLines)),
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

    if (!view) return;
    const cached = stateCache.get(id);
    if (mountedTabId !== id || !cached || cached.version !== ver) {
      loadTab(id, doc, lang, ver);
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
    if (!view) return;
    view.dispatch({
      effects: settingsCompartment.reconfigure(buildSettingsExtension()),
    });
  });

  $effect(() => {
    const hunks = gutterHunks;
    activeHunkPopover = null;
    if (!view) return;
    view.dispatch({
      effects: vcsGutterCompartment.reconfigure(buildVCSGutterExtension(hunks)),
    });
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
    color: #d8dde8;
  }

  .editor-host :global(.cm-scarp-blame) {
    background: #111317;
    border-right: 1px solid #21252d;
    min-width: 168px;
    max-width: 168px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: #6c758a;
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
    background: rgba(78, 142, 247, 0.14);
    color: #d8dde8;
  }

  .editor-host :global(.scarp-blame-cell .bh) {
    color: #4e8ef7;
    width: 48px;
    flex-shrink: 0;
  }

  .editor-host :global(.scarp-blame-cell .ba) {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .editor-host :global(.scarp-blame-cell .bd) {
    color: #555e72;
    font-size: 10px;
    flex-shrink: 0;
  }

  /* PyCharm-style Git Gutter Bars */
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
    cursor: pointer;
    transition: width 0.08s;
  }

  .editor-host :global(.scarp-vcs-mark:hover) {
    width: 5px;
    margin-left: 0;
  }

  .editor-host :global(.scarp-vcs-mark.vcs-added) {
    background: #4fb878;
  }

  .editor-host :global(.scarp-vcs-mark.vcs-modified) {
    background: #4e8ef7;
  }

  .editor-host :global(.scarp-vcs-mark.vcs-deleted) {
    height: 6px;
    width: 5px;
    margin-top: 7px;
    background: #de5d68;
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
    background: #1e2128;
    border: 1px solid #3a4152;
    border-radius: 6px;
    box-shadow: 0 14px 36px rgba(0, 0, 0, 0.72);
    overflow: hidden;
  }

  .hp-hdr {
    height: 28px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    gap: 8px;
    background: #252933;
    border-bottom: 1px solid #303644;
    flex-shrink: 0;
  }

  .hp-kind {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 700;
    text-transform: uppercase;
  }

  .hp-kind.k-added {
    color: #4fb878;
  }

  .hp-kind.k-modified {
    color: #6b9eff;
  }

  .hp-kind.k-deleted {
    color: #f08992;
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
    background: #2c313d;
    border: 1px solid #3f4657;
    color: var(--text-primary);
  }

  .hp-btn:hover {
    background: #363c4b;
  }

  .hp-btn.danger {
    color: #f08992;
    border-color: rgba(222, 93, 104, 0.45);
  }

  .hp-btn.danger:hover {
    background: #b83a46;
    color: #ffffff;
  }

  .hp-old {
    margin: 0;
    padding: 8px 10px;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.45;
    background: rgba(222, 93, 104, 0.08);
    color: #f2b8be;
    user-select: text;
  }

  .hp-note {
    padding: 8px 10px;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  :global(.cm-scarp-cmd-link) {
    color: #6ea8ff !important;
    text-decoration: underline;
    text-underline-offset: 2px;
    cursor: pointer !important;
  }
</style>
