<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { Compartment, EditorState, type Extension } from "@codemirror/state";
  import {
    EditorView,
    GutterMarker,
    gutter,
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
  } from "@codemirror/language";
  import { closeBrackets, closeBracketsKeymap, autocompletion, completionKeymap } from "@codemirror/autocomplete";
  import { search, searchKeymap, highlightSelectionMatches } from "@codemirror/search";
  import { scarpTheme } from "./theme";
  import { getLanguageExtension } from "./languages";
  import type { BlameLine } from "../../../bindings/scarp/internal/git/models";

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
    onBlameClick?: (hash: string) => void;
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
    onBlameClick,
    onChange,
    onCursorChange,
    onSave,
  }: Props = $props();

  let hostEl: HTMLDivElement | undefined = $state();
  let view: EditorView | null = null;

  const blameCompartment = new Compartment();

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

  function createEditorState(doc: string, lang: string, forTabId: string): EditorState {
    return EditorState.create({
      doc,
      extensions: [
        blameCompartment.of(buildBlameExtension(blameEnabled, blameLines)),
        lineNumbers(),
        highlightActiveLineGutter(),
        highlightActiveLine(),
        history(),
        foldGutter(),
        drawSelection(),
        dropCursor(),
        EditorState.allowMultipleSelections.of(true),
        indentOnInput(),
        bracketMatching(),
        closeBrackets(),
        autocompletion(),
        rectangularSelection(),
        crosshairCursor(),
        highlightSelectionMatches(),
        search({ top: true }),
        keymap.of([
          {
            key: "Mod-s",
            run: () => {
              onSave();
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

    requestAnimationFrame(() => {
      if (!view) return;
      view.scrollDOM.scrollTop = scrollTop;
      view.scrollDOM.scrollLeft = scrollLeft;
      view.focus();
    });

    emitCursor(nextState);
  }

  export function pruneCache(openTabIds: Set<string>) {
    for (const key of stateCache.keys()) {
      if (!openTabIds.has(key)) {
        stateCache.delete(key);
      }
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
    const enabled = blameEnabled;
    const lines = blameLines;
    if (!view) return;
    view.dispatch({
      effects: blameCompartment.reconfigure(buildBlameExtension(enabled, lines)),
    });
  });

  onDestroy(() => {
    view?.destroy();
    view = null;
    stateCache.clear();
  });
</script>

<div class="editor-host" bind:this={hostEl}></div>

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
</style>
