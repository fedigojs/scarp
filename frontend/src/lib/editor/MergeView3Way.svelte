<script lang="ts">
  import { onDestroy } from "svelte";
  import { EditorState, RangeSetBuilder, StateField, type Text } from "@codemirror/state";
  import {
    Decoration,
    type DecorationSet,
    EditorView,
    WidgetType,
    highlightActiveLine,
    keymap,
    lineNumbers,
  } from "@codemirror/view";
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
  let syncScroll = $state(true);
  let syncing = false;

  interface ParsedChunk {
    index: number;
    from: number; // doc offset of start of <<<<<<< line
    to: number; // doc offset of end of >>>>>>> line (including trailing newline if any)
    startLine: number;
    sepLine: number;
    endLine: number;
    oursBody: string;
    theirsBody: string;
  }

  function parseDocChunks(doc: Text): ParsedChunk[] {
    const chunks: ParsedChunk[] = [];
    let i = 1;
    const total = doc.lines;
    while (i <= total) {
      const line = doc.line(i);
      if (line.text.startsWith("<<<<<<< ") || line.text === "<<<<<<<") {
        let sepLine = -1;
        let endLine = -1;
        for (let j = i + 1; j <= total; j++) {
          const t = doc.line(j).text;
          if (sepLine === -1 && t === "=======") {
            sepLine = j;
          } else if (sepLine !== -1 && (t.startsWith(">>>>>>> ") || t === ">>>>>>>")) {
            endLine = j;
            break;
          }
        }
        if (sepLine !== -1 && endLine !== -1) {
          const from = line.from;
          const endLineObj = doc.line(endLine);
          const to = endLine < total ? endLineObj.to + 1 : endLineObj.to;

          const oursFrom = doc.line(i + 1).from;
          const oursTo = sepLine > i + 1 ? doc.line(sepLine - 1).to + 1 : oursFrom;
          const oursBody = sepLine > i + 1 ? doc.sliceString(oursFrom, oursTo) : "";

          const theirsFrom = sepLine < endLine ? doc.line(sepLine + 1).from : endLineObj.from;
          const theirsTo = endLine > sepLine + 1 ? doc.line(endLine - 1).to + 1 : theirsFrom;
          const theirsBody = endLine > sepLine + 1 ? doc.sliceString(theirsFrom, theirsTo) : "";

          chunks.push({
            index: chunks.length,
            from,
            to,
            startLine: i,
            sepLine,
            endLine,
            oursBody,
            theirsBody,
          });
          i = endLine + 1;
          continue;
        }
      }
      i++;
    }
    return chunks;
  }

  function countMarkerLines(text: string): number {
    let count = 0;
    for (const line of text.split("\n")) {
      if (
        line.startsWith("<<<<<<< ") ||
        line === "<<<<<<<" ||
        line === "=======" ||
        line.startsWith(">>>>>>> ") ||
        line === ">>>>>>>"
      ) {
        count++;
      }
    }
    return count;
  }

  let parsedCount = $derived((resultText.match(/^<<<<<<<(?: |$)/gm) ?? []).length);
  let hasAnyMarkers = $derived(countMarkerLines(resultText) > 0);
  let isDirty = $derived(resultText !== activeConflict.conflict.workingContent);

  let oursLabel = $derived(activeConflict.conflict.context?.oursLabel || "Local (Ours)");
  let theirsLabel = $derived(activeConflict.conflict.context?.theirsLabel || "Incoming (Theirs)");
  let ctx = $derived(activeConflict.conflict.context);

  function resolveChunkByOffset(
    view: EditorView,
    chunkIndex: number,
    choice: "ours" | "theirs" | "both" | "none"
  ) {
    const chunks = parseDocChunks(view.state.doc);
    const ch = chunks[chunkIndex];
    if (!ch) return;
    let insert = "";
    if (choice === "ours") insert = ch.oursBody;
    else if (choice === "theirs") insert = ch.theirsBody;
    else if (choice === "both") insert = ch.oursBody + ch.theirsBody;
    view.dispatch({
      changes: { from: ch.from, to: ch.to, insert },
    });
    view.focus();
  }

  class ConflictActionWidget extends WidgetType {
    chunkIndex: number;
    leftLbl: string;
    rightLbl: string;

    constructor(chunkIndex: number, leftLbl: string, rightLbl: string) {
      super();
      this.chunkIndex = chunkIndex;
      this.leftLbl = leftLbl;
      this.rightLbl = rightLbl;
    }

    eq(other: ConflictActionWidget): boolean {
      return (
        this.chunkIndex === other.chunkIndex &&
        this.leftLbl === other.leftLbl &&
        this.rightLbl === other.rightLbl
      );
    }

    toDOM(view: EditorView): HTMLElement {
      const bar = document.createElement("div");
      bar.className = "cm-conflict-bar";

      const tag = document.createElement("span");
      tag.className = "cm-cb-tag";
      tag.textContent = `Conflict #${this.chunkIndex + 1}`;
      bar.appendChild(tag);

      const mkBtn = (label: string, cls: string, choice: "ours" | "theirs" | "both" | "none") => {
        const b = document.createElement("button");
        b.type = "button";
        b.className = `cm-cb-btn ${cls}`;
        b.textContent = label;
        b.onmousedown = (e) => e.preventDefault();
        b.onclick = (e) => {
          e.preventDefault();
          e.stopPropagation();
          resolveChunkByOffset(view, this.chunkIndex, choice);
        };
        return b;
      };

      bar.appendChild(mkBtn(`« Accept ${this.leftLbl}`, "ours", "ours"));
      bar.appendChild(mkBtn("Accept Both", "both", "both"));
      bar.appendChild(mkBtn(`Accept ${this.rightLbl} »`, "theirs", "theirs"));
      bar.appendChild(mkBtn("× Discard", "discard", "none"));

      return bar;
    }

    ignoreEvent(): boolean {
      return false;
    }
  }

  const markerLineDeco = Decoration.line({ class: "cm-conflict-marker" });
  const oursLineDeco = Decoration.line({ class: "cm-conflict-ours" });
  const theirsLineDeco = Decoration.line({ class: "cm-conflict-theirs" });

  function buildConflictDecorations(doc: Text, leftShort: string, rightShort: string): DecorationSet {
    const builder = new RangeSetBuilder<Decoration>();
    const chunks = parseDocChunks(doc);
    for (const ch of chunks) {
      const startObj = doc.line(ch.startLine);
      builder.add(
        startObj.from,
        startObj.from,
        Decoration.widget({
          widget: new ConflictActionWidget(ch.index, leftShort, rightShort),
          block: true,
          side: -1,
        })
      );
      builder.add(startObj.from, startObj.from, markerLineDeco);
      for (let ln = ch.startLine + 1; ln < ch.sepLine; ln++) {
        const l = doc.line(ln);
        builder.add(l.from, l.from, oursLineDeco);
      }
      const sepObj = doc.line(ch.sepLine);
      builder.add(sepObj.from, sepObj.from, markerLineDeco);
      for (let ln = ch.sepLine + 1; ln < ch.endLine; ln++) {
        const l = doc.line(ln);
        builder.add(l.from, l.from, theirsLineDeco);
      }
      const endObj = doc.line(ch.endLine);
      builder.add(endObj.from, endObj.from, markerLineDeco);
    }
    return builder.finish();
  }

  function conflictDecorationsExtension(leftShort: string, rightShort: string) {
    return StateField.define<DecorationSet>({
      create(state) {
        return buildConflictDecorations(state.doc, leftShort, rightShort);
      },
      update(decos, tr) {
        if (tr.docChanged) {
          return buildConflictDecorations(tr.state.doc, leftShort, rightShort);
        }
        return decos;
      },
      provide: (f) => EditorView.decorations.from(f),
    });
  }

  function setResultDoc(next: string) {
    resultText = next;
    if (!resultView) return;
    resultView.dispatch({
      changes: { from: 0, to: resultView.state.doc.length, insert: next },
    });
  }

  function jumpToConflict(dir: -1 | 1) {
    if (!resultView) return;
    const chunks = parseDocChunks(resultView.state.doc);
    if (chunks.length === 0) return;
    const curPos = resultView.state.selection.main.head;
    let target: ParsedChunk | undefined;
    if (dir === 1) {
      target = chunks.find((c) => c.from > curPos + 1) ?? chunks[0];
    } else {
      for (let i = chunks.length - 1; i >= 0; i--) {
        if (chunks[i].from < curPos - 1) {
          target = chunks[i];
          break;
        }
      }
      if (!target) target = chunks[chunks.length - 1];
    }
    resultView.dispatch({
      selection: { anchor: target.from },
      effects: EditorView.scrollIntoView(target.from, { y: "center" }),
    });
    resultView.focus();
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
    const re = /^<<<<<<<(?: [^\n]*)?\n([\s\S]*?)^=======\n([\s\S]*?)^>>>>>>>(?: [^\n]*)?(?:\n|$)/gm;
    const next = resultText.replace(re, (_m, oursBody: string, theirsBody: string) => {
      if (choice === "ours") return oursBody;
      if (choice === "theirs") return theirsBody;
      return oursBody + theirsBody;
    });
    setResultDoc(next);
  }

  function resetDraft() {
    setResultDoc(activeConflict.conflict.workingContent);
  }

  function attachScrollSync(source: EditorView, targets: () => Array<EditorView | null>) {
    const dom = source.scrollDOM;
    const handler = () => {
      if (!syncScroll || syncing) return;
      syncing = true;
      const top = dom.scrollTop;
      for (const t of targets()) {
        if (t && t !== source) {
          t.scrollDOM.scrollTop = top;
        }
      }
      requestAnimationFrame(() => {
        syncing = false;
      });
    };
    dom.addEventListener("scroll", handler, { passive: true });
    return () => dom.removeEventListener("scroll", handler);
  }

  let cleanupScrolls: Array<() => void> = [];

  function destroyViews() {
    for (const fn of cleanupScrolls) fn();
    cleanupScrolls = [];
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

    const leftShort = cf.context?.state === "rebasing" ? "Target" : "Left";
    const rightShort = cf.context?.state === "rebasing" ? "Commit" : "Right";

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
          conflictDecorationsExtension(leftShort, rightShort),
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

    const getAll = () => [oursView, resultView, theirsView];
    cleanupScrolls = [
      attachScrollSync(oursView, getAll),
      attachScrollSync(resultView, getAll),
      attachScrollSync(theirsView, getAll),
    ];

    // Auto-scroll to first conflict block immediately on open (like PyCharm).
    const firstChunks = parseDocChunks(resultView.state.doc);
    if (firstChunks.length > 0) {
      resultView.dispatch({
        effects: EditorView.scrollIntoView(firstChunks[0].from, { y: "center" }),
      });
    }
  });

  onDestroy(() => {
    destroyViews();
  });
</script>

<div class="merge-shell">
  <div class="merge-header">
    <div class="left">
      <span class="badge">3-WAY MERGE</span>
      <span class="path" title={activeConflict.relPath}>{activeConflict.relPath}</span>
      {#if ctx?.state === "rebasing" && ctx.rebaseTotal > 0}
        <span class="step-pill" title={ctx.commitSubject}>
          Rebase {ctx.rebaseStep}/{ctx.rebaseTotal}
        </span>
      {/if}
      {#if hasAnyMarkers}
        <span class="conflict-cnt">
          {parsedCount > 0 ? `${parsedCount} conflict${parsedCount === 1 ? "" : "s"} left` : "Unresolved markers left"}
        </span>
      {:else}
        <span class="clean-cnt">✓ All conflicts resolved — click Apply to save</span>
      {/if}
    </div>

    <div class="right">
      {#if parsedCount > 0}
        <button type="button" class="mbtn" title="Previous Conflict" onclick={() => jumpToConflict(-1)}>
          ↑ Prev
        </button>
        <button type="button" class="mbtn" title="Next Conflict" onclick={() => jumpToConflict(1)}>
          ↓ Next
        </button>
        <span class="sep"></span>
      {/if}

      <button type="button" class="mbtn" onclick={() => resolveAll("ours")}>
        All Left
      </button>
      <button type="button" class="mbtn" onclick={() => resolveAll("theirs")}>
        All Right
      </button>

      {#if isDirty}
        <button type="button" class="mbtn" title="Revert in-memory edits" onclick={resetDraft}>
          Reset
        </button>
      {/if}

      <button
        type="button"
        class="mbtn"
        title="Discard edits without writing to disk and return to Conflicts"
        onclick={() => ide.closeConflict(true)}
      >
        Cancel
      </button>

      {#if ctx?.state && ctx.state !== "normal"}
        <button
          type="button"
          class="mbtn danger"
          disabled={ide.gitBusy}
          title="Abort the entire rebase/merge and restore all files to before it started"
          onclick={() => void ide.abortCurrentOperation()}
        >
          Abort {ctx.state === "rebasing"
            ? "Rebase"
            : ctx.state === "merging"
              ? "Merge"
              : ctx.state === "cherry-picking"
                ? "Cherry-Pick"
                : "Revert"}
        </button>
      {/if}

      <button
        type="button"
        class="mbtn primary"
        disabled={hasAnyMarkers || ide.gitBusy}
        title={hasAnyMarkers
          ? "Resolve all conflict blocks before applying (nothing is written to disk until Apply)"
          : "Write clean file to disk and mark conflict as resolved"}
        onclick={() => void ide.resolveConflict(activeConflict.relPath, resultText, true)}
      >
        Apply &amp; Resolve
      </button>
    </div>
  </div>

  <div class="col-headers">
    <div class="col-hdr local">{oursLabel}</div>
    <div class="col-hdr result">
      <span>RESULT</span>
      <span class="draft-note">in-memory buffer — not written to disk until Apply</span>
    </div>
    <div class="col-hdr remote">
      <span>{theirsLabel}</span>
      {#if ctx?.commitSubject}
        <span class="sub-note" title={ctx.commitSubject}>— {ctx.commitSubject}</span>
      {/if}
    </div>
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
    height: 36px;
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
    gap: 6px;
    min-width: 0;
  }

  .right {
    flex-shrink: 0;
  }

  .badge {
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.05em;
    padding: 1px 5px;
    border-radius: 3px;
    background: rgba(222, 93, 104, 0.2);
    color: var(--red);
    flex-shrink: 0;
  }

  .path {
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .step-pill {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 1px 6px;
    border-radius: 3px;
    background: rgba(107, 158, 255, 0.16);
    color: #82b1ff;
    flex-shrink: 0;
  }

  .conflict-cnt {
    font-size: 11px;
    color: var(--dirty);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .clean-cnt {
    font-size: 11px;
    color: var(--green);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .sep {
    width: 1px;
    height: 14px;
    background: var(--border-subtle);
  }

  .mbtn {
    height: 23px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .mbtn:hover:not(:disabled) {
    background: var(--bg-hover);
  }

  .mbtn.primary {
    background: #366bd6;
    border-color: transparent;
    color: #ffffff;
    font-weight: 600;
  }

  .mbtn.primary:hover:not(:disabled) {
    background: #4278e6;
  }

  .mbtn.danger {
    color: #f08992;
    border-color: rgba(222, 93, 104, 0.5);
  }

  .mbtn.danger:hover:not(:disabled) {
    background: rgba(222, 93, 104, 0.2);
    color: #ffffff;
  }

  .mbtn:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .col-headers {
    height: 24px;
    display: grid;
    grid-template-columns: 1fr 1.25fr 1fr;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.03em;
    flex-shrink: 0;
  }

  .col-hdr {
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    overflow: hidden;
    color: var(--text-muted);
  }

  .col-hdr + .col-hdr {
    border-left: 1px solid var(--border-subtle);
  }

  .col-hdr.local {
    color: #6b9eff;
  }

  .col-hdr.result {
    color: var(--text-primary);
  }

  .col-hdr.remote {
    color: #b994ff;
  }

  .draft-note,
  .sub-note {
    font-weight: 400;
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .three-cols {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 1fr 1.25fr 1fr;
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

  /* Inline PyCharm Conflict Chunk Decorations & Action Bar */
  .col.mid :global(.cm-conflict-bar) {
    display: flex;
    align-items: center;
    gap: 5px;
    padding: 3px 8px;
    background: #232732;
    border-top: 1px solid #3c4356;
    border-bottom: 1px solid #323848;
    font-family: var(--font-ui);
    font-size: 11px;
    user-select: none;
  }

  .col.mid :global(.cm-cb-tag) {
    font-size: 10px;
    font-weight: 600;
    color: #f08992;
    margin-right: 4px;
  }

  .col.mid :global(.cm-cb-btn) {
    height: 19px;
    padding: 0 7px;
    border-radius: 3px;
    border: 1px solid #3c4356;
    background: #1a1d24;
    color: #d6dce8;
    font-size: 10.5px;
    cursor: pointer;
  }

  .col.mid :global(.cm-cb-btn.ours:hover) {
    background: rgba(78, 142, 247, 0.25);
    border-color: #6b9eff;
    color: #ffffff;
  }

  .col.mid :global(.cm-cb-btn.theirs:hover) {
    background: rgba(167, 126, 242, 0.25);
    border-color: #b994ff;
    color: #ffffff;
  }

  .col.mid :global(.cm-cb-btn.both:hover) {
    background: rgba(79, 184, 120, 0.24);
    border-color: #4fb878;
    color: #ffffff;
  }

  .col.mid :global(.cm-cb-btn.discard:hover) {
    background: rgba(222, 93, 104, 0.24);
    border-color: #de5d68;
    color: #ffffff;
  }

  .col.mid :global(.cm-conflict-marker) {
    background: rgba(222, 93, 104, 0.14);
    color: #d4828b;
  }

  .col.mid :global(.cm-conflict-ours) {
    background: rgba(78, 142, 247, 0.13);
  }

  .col.mid :global(.cm-conflict-theirs) {
    background: rgba(167, 126, 242, 0.14);
  }
</style>
