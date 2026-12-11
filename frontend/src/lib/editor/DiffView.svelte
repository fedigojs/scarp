<script lang="ts">
  import { onDestroy } from "svelte";
  import { EditorState } from "@codemirror/state";
  import { EditorView, lineNumbers } from "@codemirror/view";
  import { MergeView } from "@codemirror/merge";
  import { scarpTheme } from "./theme";
  import { getLanguageExtension } from "./languages";
  import { ide, type ActiveDiffTab } from "../state/ide.svelte";

  interface Props {
    activeDiff: ActiveDiffTab;
  }

  let { activeDiff }: Props = $props();

  let mode = $state<"side-by-side" | "hunks">("side-by-side");
  let mergeHostEl: HTMLDivElement | undefined = $state();
  let mergeView: MergeView | null = null;

  function mountMerge() {
    mergeView?.destroy();
    mergeView = null;
    if (!mergeHostEl || activeDiff.diff.isBinary) return;

    const commonExts = [
      lineNumbers(),
      EditorView.editable.of(false),
      EditorState.readOnly.of(true),
      scarpTheme,
      ...getLanguageExtension(activeDiff.diff.language),
    ];

    mergeView = new MergeView({
      parent: mergeHostEl,
      a: {
        doc: activeDiff.diff.oldContent,
        extensions: commonExts,
      },
      b: {
        doc: activeDiff.diff.newContent,
        extensions: commonExts,
      },
      highlightChanges: true,
      gutter: true,
      collapseUnchanged: { margin: 4, minSize: 8 },
    });
  }

  $effect(() => {
    // Re-mount MergeView whenever diff content or mode changes.
    const _key = `${activeDiff.kind}:${activeDiff.relPath}:${activeDiff.staged}:${activeDiff.commitHash}:${activeDiff.diff.oldContent.length}:${activeDiff.diff.newContent.length}:${mode}`;
    void _key;
    if (mode === "side-by-side" && mergeHostEl) {
      mountMerge();
    } else {
      mergeView?.destroy();
      mergeView = null;
    }
  });

  onDestroy(() => {
    mergeView?.destroy();
    mergeView = null;
  });
</script>

<div class="diff-shell">
  <div class="diff-header">
    <div class="left">
      <span class="badge">
        {activeDiff.kind === "commit"
          ? "COMMIT DIFF"
          : activeDiff.kind === "local"
            ? "LOCAL HISTORY"
            : activeDiff.staged
              ? "STAGED"
              : "WORKING"}
      </span>
      <span class="path">{activeDiff.diff.path}</span>
      <span class="sides">{activeDiff.diff.oldLabel} → {activeDiff.diff.newLabel}</span>
    </div>

    <div class="right">
      <div class="seg">
        <button
          type="button"
          class:active={mode === "side-by-side"}
          onclick={() => (mode = "side-by-side")}
        >
          Side-by-Side
        </button>
        <button type="button" class:active={mode === "hunks"} onclick={() => (mode = "hunks")}>
          Hunks ({(activeDiff.diff.hunks ?? []).length})
        </button>
      </div>

      {#if activeDiff.kind === "working"}
        {#if activeDiff.staged}
          <button
            type="button"
            class="act"
            onclick={() => void ide.unstageFiles([activeDiff.relPath])}
          >
            Unstage File
          </button>
        {:else}
          <button
            type="button"
            class="act primary"
            onclick={() => void ide.stageFiles([activeDiff.relPath])}
          >
            Stage File
          </button>
        {/if}
      {/if}

      {#if activeDiff.kind === "local" && activeDiff.snapshotId}
        <button
          type="button"
          class="act primary"
          onclick={() => void ide.restoreLocalSnapshot(activeDiff.relPath, activeDiff.snapshotId!)}
        >
          Restore Snapshot
        </button>
      {/if}

      <button
        type="button"
        class="act"
        onclick={() => void ide.openRelFile(activeDiff.relPath)}
        title="Open file for editing in a separate editor tab"
      >
        Edit File ↗
      </button>

      <button type="button" class="close" onclick={() => ide.closeDiff()} title="Close Diff (Esc)">
        ×
      </button>
    </div>
  </div>

  {#if activeDiff.diff.isBinary}
    <div class="empty">Binary file diff is not previewable as text.</div>
  {:else if mode === "side-by-side"}
    <div class="side-labels">
      <span>{activeDiff.diff.oldLabel}</span>
      <span>{activeDiff.diff.newLabel}</span>
    </div>
    <div class="merge-host" bind:this={mergeHostEl}></div>
  {:else}
    <div class="hunks-scroll">
      {#if (activeDiff.diff.hunks ?? []).length === 0}
        <div class="empty">No textual diff hunks (file may be untracked or empty).</div>
      {:else}
        {#each activeDiff.diff.hunks ?? [] as hunk (hunk.index)}
          <div class="hunk-card">
            <div class="hunk-bar">
              <span class="hunk-hdr">{hunk.header}</span>
              {#if activeDiff.kind === "working"}
                <div class="hunk-btns">
                  {#if activeDiff.staged}
                    <button
                      type="button"
                      class="hbtn"
                      onclick={() => void ide.unstageHunk(hunk.patch)}
                    >
                      Unstage Hunk
                    </button>
                  {:else}
                    <button
                      type="button"
                      class="hbtn primary"
                      onclick={() => void ide.stageHunk(hunk.patch)}
                    >
                      Stage Hunk
                    </button>
                    <button
                      type="button"
                      class="hbtn danger"
                      onclick={() => void ide.discardHunk(hunk.patch)}
                    >
                      Revert Hunk
                    </button>
                  {/if}
                </div>
              {/if}
            </div>
            <pre class="hunk-code">{#each hunk.lines as line}<div
                  class="hline"
                  class:add={line.startsWith("+")}
                  class:del={line.startsWith("-")}>{line || " "}</div>{/each}</pre>
          </div>
        {/each}
      {/if}
    </div>
  {/if}
</div>

<style>
  .diff-shell {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
    overflow: hidden;
  }

  .diff-header {
    height: 33px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .left,
  .right {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  /* When the editor gets narrow (both side panes open), the path gives way:
     it ends in an ellipsis, while the buttons keep their size and one line. */
  .left {
    flex: 1;
    min-width: 0;
  }

  .right {
    flex-shrink: 0;
  }

  .right button {
    white-space: nowrap;
  }

  .badge {
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.05em;
    padding: 1px 5px;
    border-radius: 2px;
    background: var(--accent-soft);
    color: var(--accent-text);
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

  .sides {
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .seg {
    display: inline-flex;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    overflow: hidden;
  }

  .seg button {
    height: 22px;
    padding: 0 8px;
    font-size: 11px;
    color: var(--text-muted);
    background: var(--bg-editor);
  }

  .seg button + button {
    border-left: 1px solid var(--border-subtle);
  }

  .seg button.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .act {
    height: 22px;
    padding: 0 8px;
    border-radius: var(--radius-sm);
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .act:hover {
    background: var(--bg-hover);
  }

  .act.primary {
    background: var(--accent-fill);
    border-color: transparent;
    color: var(--on-accent);
    font-weight: 500;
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

  .side-labels {
    height: 22px;
    display: grid;
    grid-template-columns: 1fr 1fr;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    font-size: 10.5px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .side-labels span {
    padding: 0 12px;
    display: flex;
    align-items: center;
  }

  .side-labels span + span {
    border-left: 1px solid var(--border-subtle);
  }

  .merge-host {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    -webkit-user-select: text;
    user-select: text;
  }

  /* MergeView scrolls as a whole: .cm-mergeView is the scroll container and
     both editors grow to their full content height (their own scrollers are
     overflow: visible). Capping the editors at 100% clipped everything below
     the first screen, leaving nothing to scroll. They only get a minimum
     height, so a short diff still fills the pane. */
  .merge-host :global(.cm-mergeView) {
    height: 100%;
  }

  .merge-host :global(.cm-mergeViewEditors) {
    min-height: 100%;
  }

  .merge-host :global(.cm-editor) {
    min-height: 100%;
  }

  /* Clean diff backgrounds instead of CodeMirror Merge's default text underlines */
  .merge-host :global(.cm-changedText),
  .merge-host :global(.cm-deletedText) {
    background: transparent !important;
    text-decoration: none !important;
  }

  .merge-host :global(.cm-merge-a .cm-changedLine) {
    background: rgba(224, 108, 117, 0.13) !important;
  }

  .merge-host :global(.cm-merge-a .cm-changedText) {
    background: rgba(224, 108, 117, 0.28) !important;
    border-radius: 2px;
  }

  .merge-host :global(.cm-merge-b .cm-changedLine) {
    background: rgba(99, 179, 110, 0.13) !important;
  }

  .merge-host :global(.cm-merge-b .cm-changedText) {
    background: rgba(99, 179, 110, 0.28) !important;
    border-radius: 2px;
  }

  .merge-host :global(.cm-merge-a .cm-changedLineGutter) {
    background: rgba(224, 108, 117, 0.45) !important;
  }

  .merge-host :global(.cm-merge-b .cm-changedLineGutter) {
    background: rgba(99, 179, 110, 0.45) !important;
  }

  .merge-host :global(.cm-mergeSpacer) {
    background: repeating-linear-gradient(
      -45deg,
      rgba(255, 255, 255, 0.015),
      rgba(255, 255, 255, 0.015) 6px,
      transparent 6px,
      transparent 12px
    );
  }

  .hunks-scroll {
    flex: 1;
    overflow: auto;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    -webkit-user-select: text;
    user-select: text;
  }

  .hunk-card {
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    background: var(--bg-surface);
    overflow: hidden;
  }

  .hunk-bar {
    height: 28px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-subtle);
  }

  .hunk-hdr {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--blue);
  }

  .hunk-btns {
    display: flex;
    gap: 6px;
  }

  .hbtn {
    height: 20px;
    padding: 0 7px;
    border-radius: 2px;
    font-size: 11px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .hbtn.primary {
    background: var(--accent-fill);
    border-color: transparent;
    color: var(--on-accent);
    font-weight: 500;
  }

  .hbtn.danger {
    color: var(--red);
    border-color: color-mix(in srgb, var(--red) 35%, transparent);
  }

  .hunk-code {
    margin: 0;
    padding: 6px 0;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.5;
    overflow-x: auto;
  }

  .hline {
    padding: 0 12px;
    white-space: pre;
    color: var(--text-secondary);
  }

  .hline.add {
    background: color-mix(in srgb, var(--green) 14%, transparent);
    color: var(--green);
  }

  .hline.del {
    background: color-mix(in srgb, var(--red) 14%, transparent);
    color: var(--red);
  }

  .empty {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 12.5px;
  }
</style>
