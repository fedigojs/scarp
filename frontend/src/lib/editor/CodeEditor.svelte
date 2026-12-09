<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { EditorState } from "@codemirror/state";
  import {
    EditorView,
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
    onChange: (tabId: string, nextContent: string) => void;
    onCursorChange: (info: CursorInfo) => void;
    onSave: () => void;
  }

  let {
    tabId,
    content,
    language,
    version,
    onChange,
    onCursorChange,
    onSave,
  }: Props = $props();

  let hostEl: HTMLDivElement | undefined = $state();
  let view: EditorView | null = null;

  // Cache EditorState + scroll position per open tab to preserve undo history & cursor across tab switches.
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
</style>
