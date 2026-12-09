<script lang="ts">
  import { onDestroy } from "svelte";
  import { EditorState } from "@codemirror/state";
  import { EditorView, lineNumbers, highlightActiveLine, keymap } from "@codemirror/view";
  import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
  import { scarpTheme } from "./theme";
  import { getLanguageExtension } from "./languages";
  import { ide, type ActiveConflictTab } from "../state/ide.svelte";

  interface Props {
    activeConflict: ActiveConflictTab;
  }

  let { activeConflict }: Props = $props();

  let oursHost: HTMLDivElement | undefined = $state();
  let resultHost: HTMLDivElement | undefined = $state();
  let theirsHost: HTMLDivElement | undefined = $state();

  let oursView: EditorView | null = null;
  let resultView: EditorView | null = null;
  let theirsView: EditorView | null = null;

  let resultText = $state("");

  let remainingMarkers = $derived(
    (resultText.match(/^<<<<<<< /gm) ?? []).length
  );

  function setResultDoc(next: string) {
    resultText = next;
    if (!resultView) return;
    resultView.dispatch({
      changes: { from: 0, to: resultView.state.doc.length, insert: next },
    });
  }

  function resolveFirstChunk(choice: "ours" | "theirs" | "both") {
    const re = /^<<<<<<< [^\n]*\n([\s\S]*?)^=======\n([\s\S]*?)^>>>>>>> [^\n]*(?:\n|$)/m;
    const next = resultText.replace(re, (_m, oursBody: string, theirsBody: string) => {
      if (choice === "ours") return oursBody;
      if (choice === "theirs") return theirsBody;
      return oursBody + theirsBody;
    });
    setResultDoc(next);
  }

  function resolveAll(choice: "ours" | "theirs" | "both") {
    if (choice === "ours" && activeConflict.conflict.oursContent) {
      setResultDoc(activeConflict.conflict.oursContent);
      return;
    }
    if (choice === "theirs" && activeConflict.conflict.theirsContent) {
      setResultDoc(activeConflict.conflict.theirsContent);
      return;
    }
    const re = /^<<<<<<< [^\n]*\n([\s\S]*?)^=======\n([\s\S]*?)^>>>>>>> [^\n]*(?:\n|$)/gm;
    const next = resultText.replace(re, (_m, oursBody: string, theirsBody: string) => {
      if (choice === "ours") return oursBody;
      if (choice === "theirs") return theirsBody;
      return oursBody + theirsBody;
    });
    setResultDoc(next);
  }

  function destroyViews() {
    oursView?.destroy();
    resultView?.destroy();
    theirsView?.destroy();
    oursView = null;
    resultView = null;
    theirsView = null;
  }

  $effect(() => {
    const cf = activeConflict.conflict;
    resultText = cf.workingContent;

    if (!oursHost || !resultHost || !theirsHost) return;
    destroyViews();

    const langExts = getLanguageExtension(cf.language);
    const roExts = [
      lineNumbers(),
      EditorView.editable.of(false),
      EditorState.readOnly.of(true),
      scarpTheme,
      ...langExts,
    ];

    oursView = new EditorView({
      parent: oursHost,
      state: EditorState.create({ doc: cf.oursContent, extensions: roExts }),
    });

    resultView = new EditorView({
      parent: resultHost,
      state: EditorState.create({
        doc: cf.workingContent,
        extensions: [
          lineNumbers(),
          highlightActiveLine(),
          history(),
          keymap.of([...defaultKeymap, ...historyKeymap]),
          scarpTheme,
          ...langExts,
          EditorView.updateListener.of((u) => {
            if (u.docChanged) {
              resultText = u.state.doc.toString();
            }
          }),
        ],
      }),
    });

    theirsView = new EditorView({
      parent: theirsHost,
      state: EditorState.create({ doc: cf.theirsContent, extensions: roExts }),
    });
  });

  onDestroy(() => {
    destroyViews();
  });
</script>

<div class="merge-shell">
  <div class="merge-header">
    <div class="left">
      <span class="badge">3-WAY MERGE</span>
      <span class="path">{activeConflict.relPath}</span>
      {#if remainingMarkers > 0}
        <span class="conflict-cnt">{remainingMarkers} conflict{remainingMarkers === 1 ? "" : "s"} remaining</span>
      {:else}
        <span class="clean-cnt">All conflict markers resolved</span>
      {/if}
    </div>

    <div class="right">
      {#if remainingMarkers > 0}
        <button type="button" class="mbtn" onclick={() => resolveFirstChunk("ours")}>
          « Next Local
        </button>
        <button type="button" class="mbtn" onclick={() => resolveFirstChunk("both")}>
          Next Both
        </button>
        <button type="button" class="mbtn" onclick={() => resolveFirstChunk("theirs")}>
          Next Remote »
        </button>
        <span class="sep"></span>
      {/if}
      <button type="button" class="mbtn" onclick={() => resolveAll("ours")}>Accept All Local</button>
      <button type="button" class="mbtn" onclick={() => resolveAll("theirs")}>Accept All Remote</button>
      <button
        type="button"
        class="mbtn primary"
        disabled={remainingMarkers > 0 || ide.gitBusy}
        onclick={() => void ide.resolveConflict(activeConflict.relPath, resultText, true)}
      >
        Apply &amp; Stage
      </button>
      <button type="button" class="close" onclick={() => ide.closeConflict()} title="Close (Esc)">×</button>
    </div>
  </div>

  <div class="col-headers">
    <div class="col-hdr local">LOCAL (OURS)</div>
    <div class="col-hdr result">RESULT (EDITABLE)</div>
    <div class="col-hdr remote">REMOTE (THEIRS)</div>
  </div>

  <div class="three-cols">
    <div class="col" bind:this={oursHost}></div>
    <div class="col mid" bind:this={resultHost}></div>
    <div class="col" bind:this={theirsHost}></div>
  </div>
</div>

<style>
  .merge-shell {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
    overflow: hidden;
  }

  .merge-header {
    height: 34px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .left,
  .right {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }

  .badge {
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.05em;
    padding: 1px 5px;
    border-radius: 2px;
    background: rgba(222, 93, 104, 0.2);
    color: var(--red);
  }

  .path {
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .conflict-cnt {
    font-size: 11px;
    color: var(--dirty);
  }

  .clean-cnt {
    font-size: 11px;
    color: var(--green);
  }

  .sep {
    width: 1px;
    height: 14px;
    background: var(--border-subtle);
  }

  .mbtn {
    height: 22px;
    padding: 0 8px;
    border-radius: 2px;
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .mbtn:hover:not(:disabled) {
    background: var(--bg-hover);
  }

  .mbtn.primary {
    background: var(--green);
    border-color: transparent;
    color: #0b0e14;
    font-weight: 600;
  }

  .mbtn:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .close {
    width: 22px;
    height: 22px;
    border-radius: 2px;
    font-size: 15px;
    color: var(--text-muted);
  }

  .close:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .col-headers {
    height: 22px;
    display: grid;
    grid-template-columns: 1fr 1.15fr 1fr;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    font-size: 10px;
    font-weight: 600;
    letter-spacing: 0.06em;
    flex-shrink: 0;
  }

  .col-hdr {
    padding: 0 10px;
    display: flex;
    align-items: center;
    color: var(--text-muted);
  }

  .col-hdr + .col-hdr {
    border-left: 1px solid var(--border-subtle);
  }

  .col-hdr.local {
    color: var(--blue);
  }

  .col-hdr.result {
    color: var(--text-primary);
  }

  .col-hdr.remote {
    color: var(--purple);
  }

  .three-cols {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 1fr 1.15fr 1fr;
    overflow: hidden;
  }

  .col {
    min-width: 0;
    height: 100%;
    overflow: hidden;
    user-select: text;
  }

  .col + .col {
    border-left: 1px solid var(--border-subtle);
  }

  .col.mid {
    background: #0c0e11;
  }

  .col :global(.cm-editor) {
    height: 100%;
    outline: none;
  }
</style>
