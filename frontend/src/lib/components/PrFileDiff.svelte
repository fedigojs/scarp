<script lang="ts">
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type {
    DraftReviewComment,
    PullRequestFile,
    PullRequestReviewThread,
  } from "../../../bindings/scarp/internal/git/models";
  import { errText } from "../git/pullRequests";
  import { parseUnifiedPatch, type DiffRow } from "../git/prDiff";
  import PrThreadCard from "./PrThreadCard.svelte";

  interface Props {
    root: string;
    prNumber: number;
    file: PullRequestFile;
    threads: PullRequestReviewThread[];
    draftComments: DraftReviewComment[];
    showResolved: boolean;
    canReview: boolean;
    onAddDraft: (c: DraftReviewComment) => void;
    onRemoveDraft: (c: DraftReviewComment) => void;
    onThreadUpdated: () => void;
  }

  let {
    root,
    prNumber,
    file,
    threads,
    draftComments,
    showResolved,
    canReview,
    onAddDraft,
    onRemoveDraft,
    onThreadUpdated,
  }: Props = $props();

  const rows = $derived(parseUnifiedPatch(file.patch));

  // Inline comment composer anchored to a row (or Shift+Click range in the same hunk).
  let composeAnchor = $state<{
    hunkIndex: number;
    startLine: number;
    endLine: number;
    side: "LEFT" | "RIGHT";
    selectedCode: string;
  } | null>(null);
  let composeText = $state("");
  let composeBusy = $state(false);
  let composeError = $state("");

  const visibleThreads = $derived(showResolved ? threads : threads.filter((t) => !t.isResolved));

  function threadsAt(row: DiffRow): PullRequestReviewThread[] {
    if (!row.side || row.commentLine === null) return [];
    return visibleThreads.filter(
      (t) => !t.isOutdated && t.diffSide === row.side && t.line === row.commentLine,
    );
  }

  function draftsAt(row: DiffRow): DraftReviewComment[] {
    if (!row.side || row.commentLine === null) return [];
    return draftComments.filter((d) => d.side === row.side && d.line === row.commentLine);
  }

  // Threads that couldn't be placed on any current diff line (e.g. outdated or truncated patch).
  const unplacedThreads = $derived.by(() => {
    const placed: Record<string, true> = {};
    for (const r of rows) {
      for (const t of threadsAt(r)) placed[t.id] = true;
    }
    return visibleThreads.filter((t) => !placed[t.id]);
  });

  function isRowSelected(row: DiffRow): boolean {
    if (!composeAnchor || !row.side || row.commentLine === null) return false;
    return (
      row.hunkIndex === composeAnchor.hunkIndex &&
      row.side === composeAnchor.side &&
      row.commentLine >= composeAnchor.startLine &&
      row.commentLine <= composeAnchor.endLine
    );
  }

  function collectRangeCode(
    hunkIndex: number,
    side: "LEFT" | "RIGHT",
    lo: number,
    hi: number,
  ): string {
    return rows
      .filter(
        (r) =>
          r.hunkIndex === hunkIndex &&
          r.side === side &&
          r.commentLine !== null &&
          r.commentLine >= lo &&
          r.commentLine <= hi,
      )
      .map((r) => r.text)
      .join("\n");
  }

  function onLineClick(e: MouseEvent, row: DiffRow) {
    if (!canReview || !row.side || row.commentLine === null) return;
    composeError = "";
    if (
      e.shiftKey &&
      composeAnchor &&
      composeAnchor.hunkIndex === row.hunkIndex &&
      composeAnchor.side === row.side
    ) {
      const lo = Math.min(composeAnchor.startLine, row.commentLine);
      const hi = Math.max(composeAnchor.endLine, row.commentLine);
      composeAnchor = {
        hunkIndex: row.hunkIndex,
        startLine: lo,
        endLine: hi,
        side: row.side,
        selectedCode: collectRangeCode(row.hunkIndex, row.side, lo, hi),
      };
      return;
    }
    composeAnchor = {
      hunkIndex: row.hunkIndex,
      startLine: row.commentLine,
      endLine: row.commentLine,
      side: row.side,
      selectedCode: row.text,
    };
  }

  function insertSuggestion() {
    if (!composeAnchor) return;
    const block = `\`\`\`suggestion\n${composeAnchor.selectedCode}\n\`\`\`\n`;
    composeText = composeText ? `${composeText.trimEnd()}\n\n${block}` : block;
  }

  function buildDraft(): DraftReviewComment | null {
    if (!composeAnchor || !composeText.trim()) return null;
    const isRange = composeAnchor.startLine < composeAnchor.endLine;
    return {
      path: file.filename,
      line: composeAnchor.endLine,
      startLine: isRange ? composeAnchor.startLine : 0,
      side: composeAnchor.side,
      startSide: isRange ? composeAnchor.side : "",
      body: composeText.trim(),
    };
  }

  function queueDraft() {
    const draft = buildDraft();
    if (!draft) return;
    onAddDraft(draft);
    composeText = "";
    composeAnchor = null;
  }

  async function postSingleNow() {
    const draft = buildDraft();
    if (!draft || composeBusy) return;
    composeBusy = true;
    composeError = "";
    try {
      await GitService.CreatePullRequestLineComment(root, prNumber, draft);
      composeText = "";
      composeAnchor = null;
      onThreadUpdated();
    } catch (err) {
      composeError = errText(err);
    } finally {
      composeBusy = false;
    }
  }
</script>

<div class="diff-wrap">
  {#if unplacedThreads.length > 0}
    <div class="unplaced">
      {#each unplacedThreads as t (t.id)}
        <PrThreadCard {root} {prNumber} thread={t} onupdated={onThreadUpdated} />
      {/each}
    </div>
  {/if}

  {#if rows.length === 0}
    <div class="muted pad">No textual diff (binary or too large).</div>
  {:else}
    <div class="diff-table">
      {#each rows as row, ri (ri)}
        {@const lineThreads = threadsAt(row)}
        {@const lineDrafts = draftsAt(row)}
        {@const showComposer =
          composeAnchor !== null &&
          row.hunkIndex === composeAnchor.hunkIndex &&
          row.side === composeAnchor.side &&
          row.commentLine === composeAnchor.endLine}
        <div class="d-row k-{row.kind}" class:sel={isRowSelected(row)}>
          <span class="gutter-add">
            {#if canReview && row.side && row.commentLine !== null}
              <button
                type="button"
                class="plus-btn"
                title="Comment on line {row.commentLine} (Shift+click another line for a range)"
                onclick={(e) => onLineClick(e, row)}
              >
                +
              </button>
            {/if}
          </span>
          <span class="ln">{row.oldLine ?? ""}</span>
          <span class="ln">{row.newLine ?? ""}</span>
          <span class="code">{row.raw}</span>
        </div>

        {#if lineThreads.length > 0}
          <div class="inline-slot">
            {#each lineThreads as t (t.id)}
              <PrThreadCard {root} {prNumber} thread={t} onupdated={onThreadUpdated} />
            {/each}
          </div>
        {/if}

        {#if lineDrafts.length > 0}
          <div class="inline-slot">
            {#each lineDrafts as d, di (di)}
              <div class="draft-card">
                <div class="draft-hdr">
                  <span class="draft-badge">Pending review comment</span>
                  <span class="muted">
                    {d.startLine ? `Lines ${d.startLine}–${d.line}` : `Line ${d.line}`}
                  </span>
                  <button type="button" class="link" onclick={() => onRemoveDraft(d)}>
                    Remove
                  </button>
                </div>
                <pre class="draft-body">{d.body}</pre>
              </div>
            {/each}
          </div>
        {/if}

        {#if showComposer && composeAnchor}
          <div class="inline-slot">
            <div class="composer">
              <div class="comp-hdr">
                <span>
                  Comment on
                  <b>
                    {composeAnchor.startLine < composeAnchor.endLine
                      ? `lines ${composeAnchor.startLine}–${composeAnchor.endLine}`
                      : `line ${composeAnchor.endLine}`}
                  </b>
                  {composeAnchor.side === "LEFT" ? " (old side)" : ""}
                </span>
                {#if composeAnchor.side === "RIGHT"}
                  <button
                    type="button"
                    class="link"
                    title="Insert a ```suggestion block pre-filled with the selected line(s)"
                    onclick={insertSuggestion}
                  >
                    ± Insert suggestion
                  </button>
                {/if}
              </div>
              {#if composeError}
                <div class="comp-err">{composeError}</div>
              {/if}
              <textarea
                rows="4"
                placeholder="Write a comment (Markdown)… Shift+click another line to select a range"
                bind:value={composeText}
                onkeydown={(e) => {
                  if (e.key === "Escape") composeAnchor = null;
                }}></textarea>
              <div class="comp-acts">
                <button
                  type="button"
                  class="c-btn primary"
                  disabled={!composeText.trim() || composeBusy}
                  onclick={queueDraft}
                  title="Queue into your pending review and submit all comments together"
                >
                  Add to review
                </button>
                <button
                  type="button"
                  class="c-btn"
                  disabled={!composeText.trim() || composeBusy}
                  onclick={() => void postSingleNow()}
                  title="Post this comment immediately on GitHub"
                >
                  {composeBusy ? "Posting…" : "Post single comment"}
                </button>
                <button
                  type="button"
                  class="c-btn"
                  onclick={() => {
                    composeAnchor = null;
                    composeError = "";
                  }}
                >
                  Cancel
                </button>
              </div>
            </div>
          </div>
        {/if}
      {/each}
    </div>
    {#if file.patchTruncated}
      <div class="muted pad">Diff truncated.</div>
    {/if}
  {/if}
</div>

<style>
  .diff-wrap {
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-editor);
  }
  .unplaced {
    padding: 4px 10px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
  }
  .diff-table {
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.5;
    overflow-x: auto;
  }
  .d-row {
    display: grid;
    grid-template-columns: 20px 38px 38px minmax(0, 1fr);
    align-items: stretch;
    white-space: pre;
  }
  .d-row:hover .plus-btn {
    opacity: 1;
  }
  .d-row.k-hunk {
    background: color-mix(in srgb, var(--accent) 12%, transparent);
    color: var(--accent-text);
  }
  .d-row.k-add {
    background: color-mix(in srgb, var(--green) 14%, transparent);
  }
  .d-row.k-del {
    background: color-mix(in srgb, var(--red) 14%, transparent);
  }
  .d-row.k-meta {
    color: var(--text-muted);
  }
  .d-row.sel {
    outline: 1px solid color-mix(in srgb, var(--accent) 60%, transparent);
    background: color-mix(in srgb, var(--accent) 20%, transparent);
  }
  .gutter-add {
    display: flex;
    align-items: center;
    justify-content: center;
    user-select: none;
  }
  .plus-btn {
    opacity: 0;
    width: 16px;
    height: 16px;
    padding: 0;
    border: none;
    border-radius: 3px;
    background: var(--accent);
    color: var(--accent-fg, #fff);
    font-size: 12px;
    font-weight: 700;
    line-height: 16px;
    cursor: var(--cursor-action);
    transition: opacity 0.1s;
  }
  .plus-btn:focus-visible {
    opacity: 1;
  }
  .ln {
    padding: 0 6px 0 2px;
    text-align: right;
    color: var(--text-muted);
    user-select: none;
    font-size: 10.5px;
    border-right: 1px solid color-mix(in srgb, var(--border-subtle) 65%, transparent);
  }
  .code {
    padding: 0 10px;
    overflow-x: visible;
  }
  .inline-slot {
    padding: 4px 12px 6px 26px;
    background: var(--bg-surface);
    border-top: 1px solid var(--border-subtle);
    border-bottom: 1px solid var(--border-subtle);
    white-space: normal;
  }
  .draft-card {
    border: 1px solid color-mix(in srgb, var(--yellow) 45%, var(--border));
    border-radius: 6px;
    background: var(--bg-panel);
    margin: 4px 0;
    overflow: hidden;
    font-family: var(--font-ui);
  }
  .draft-hdr {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 8px;
    background: color-mix(in srgb, var(--yellow) 12%, var(--bg-surface));
    border-bottom: 1px solid var(--border-subtle);
    font-size: 11px;
  }
  .draft-badge {
    font-weight: 600;
    color: var(--yellow);
  }
  .draft-body {
    margin: 0;
    padding: 6px 10px;
    font-family: var(--font-ui);
    font-size: 12px;
    white-space: pre-wrap;
  }
  .composer {
    border: 1px solid var(--accent);
    border-radius: 6px;
    background: var(--bg-panel);
    padding: 8px 10px;
    font-family: var(--font-ui);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .comp-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11.5px;
    color: var(--text-secondary);
  }
  .comp-err {
    font-size: 11px;
    color: var(--red);
  }
  .composer textarea {
    width: 100%;
    box-sizing: border-box;
    padding: 6px 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
    font-size: 12px;
    resize: vertical;
  }
  .comp-acts {
    display: flex;
    gap: 6px;
  }
  .c-btn {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text-primary);
    border-radius: 4px;
    padding: 3px 9px;
    font: inherit;
    font-size: 11.5px;
    cursor: var(--cursor-action);
  }
  .c-btn:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .c-btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .c-btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--accent-fg, #fff);
  }
  .link {
    border: none;
    background: transparent;
    color: var(--accent-text);
    font: inherit;
    font-size: 11px;
    cursor: var(--cursor-action);
    padding: 0;
  }
  .link:hover {
    text-decoration: underline;
  }
  .muted {
    color: var(--text-muted);
    font-size: 11px;
  }
  .pad {
    padding: 10px 12px;
  }
</style>
