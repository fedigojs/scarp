<script lang="ts">
  import { keys } from "../ui/keys";
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type { PullRequestReviewThread } from "../../../bindings/scarp/internal/git/models";
  import { isExternalHttpUrl } from "../security/sanitize";
  import { errText, prMarkdown } from "../git/pullRequests";
  import { splitBodyWithSuggestions } from "../git/prDiff";
  import PrCommentTools from "./PrCommentTools.svelte";

  interface Props {
    root: string;
    prNumber: number;
    thread: PullRequestReviewThread;
    showPath?: boolean;
    onupdated: () => void;
  }

  let { root, prNumber, thread, showPath = false, onupdated }: Props = $props();

  let expanded = $state(false);
  let replying = $state(false);
  let replyText = $state("");
  let busy = $state("");
  let error = $state("");
  let appliedKey = $state<Record<string, boolean>>({});
  let editing = $state<Record<string, boolean>>({});

  const comments = $derived(thread.comments ?? []);
  const isCollapsed = $derived(thread.isResolved && !expanded);
  const firstCommentId = $derived(comments[0]?.id ?? 0);

  function ago(iso: string): string {
    if (!iso) return "";
    const s = Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 1000));
    if (s < 60) return "just now";
    if (s < 3600) return `${Math.floor(s / 60)}m ago`;
    if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
    return `${Math.floor(s / 86400)}d ago`;
  }

  function lineLabel(): string {
    const end = thread.line || thread.originalLine;
    if (!end) return "";
    if (thread.startLine && thread.startLine < end) {
      return `${thread.startLine}–${end}`;
    }
    return String(end);
  }

  function onMdClick(e: MouseEvent) {
    const a = (e.target as HTMLElement | null)?.closest("a");
    if (!a) return;
    e.preventDefault();
    const href = a.getAttribute("href") ?? "";
    if (isExternalHttpUrl(href)) void ide.openExternalURL(href);
  }

  async function openTargetFile() {
    if (!root || !thread.path) return;
    const abs = `${root}/${thread.path}`;
    const ln = thread.line || thread.originalLine || 1;
    await ide.openFileAt(abs, ln, 1);
  }

  async function toggleResolve() {
    if (!thread.id || busy) return;
    busy = "resolve";
    error = "";
    try {
      await GitService.SetPullRequestThreadResolved(root, thread.id, !thread.isResolved);
      if (thread.isResolved) expanded = true;
      onupdated();
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }

  async function sendReply() {
    const body = replyText.trim();
    if (!body || !firstCommentId || busy) return;
    busy = "reply";
    error = "";
    try {
      await GitService.ReplyToPullRequestThread(root, prNumber, firstCommentId, body);
      replyText = "";
      replying = false;
      onupdated();
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }

  async function applySuggestion(commentId: number, segIdx: number, code: string) {
    const endLine = thread.line || thread.originalLine;
    if (!endLine || busy) return;
    const key = `${commentId}:${segIdx}`;
    busy = `apply:${key}`;
    error = "";
    try {
      await GitService.ApplyPullRequestSuggestion(root, {
        path: thread.path,
        startLine: thread.startLine || 0,
        line: endLine,
        body: code,
      });
      appliedKey = { ...appliedKey, [key]: true };
      const project = ide.activeProject;
      if (project) {
        const openTab = project.tabs.find((t) => t.relPath === thread.path);
        if (openTab) await ide.reloadTab(openTab.id);
        await ide.refreshGit();
      }
      ide.pushNotification({
        type: "success",
        title: "Suggestion Applied",
        body: `Updated ${thread.path}:${lineLabel()} in working tree.`,
      });
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }
</script>

<div class="thread" class:resolved={thread.isResolved}>
  <div class="t-head">
    <div class="t-meta">
      {#if showPath}
        <button
          type="button"
          class="path-btn"
          title="Open file in editor"
          onclick={() => void openTargetFile()}
        >
          <code>{thread.path}{lineLabel() ? `:${lineLabel()}` : ""}</code>
        </button>
      {:else if lineLabel()}
        <span class="loc">
          Line {lineLabel()}{thread.diffSide === "LEFT" ? " (old)" : ""}
        </span>
      {/if}
      {#if thread.isOutdated}
        <span class="pill warn">Outdated</span>
      {/if}
      {#if thread.isResolved}
        <span class="pill ok">
          ✓ Resolved{thread.resolvedBy ? ` by ${thread.resolvedBy}` : ""}
        </span>
      {/if}
      {#if isCollapsed}
        <span class="muted">
          {comments.length}
          {comments.length === 1 ? "comment" : "comments"}
        </span>
      {/if}
    </div>
    <div class="t-acts">
      {#if thread.isResolved}
        <button type="button" class="link" onclick={() => (expanded = !expanded)}>
          {expanded ? "Hide" : "Show"}
        </button>
      {/if}
      {#if thread.id}
        <button
          type="button"
          class="t-btn"
          disabled={busy === "resolve"}
          onclick={() => void toggleResolve()}
        >
          {busy === "resolve"
            ? "Saving…"
            : thread.isResolved
              ? "Unresolve"
              : "Resolve conversation"}
        </button>
      {/if}
    </div>
  </div>

  {#if !isCollapsed}
    {#if error}
      <div class="t-err">{error}</div>
    {/if}

    <div class="t-comments">
      {#each comments as c (c.id || c.nodeId)}
        {@const segs = splitBodyWithSuggestions(c.body)}
        <div class="t-cmt">
          <div class="c-hdr">
            <b>{c.author}</b>
            <span class="muted">{ago(c.createdAt)}</span>
            {#if c.url}
              <button type="button" class="link" onclick={() => void ide.openExternalURL(c.url)}>
                GitHub
              </button>
            {/if}
          </div>

          {#if !editing[c.nodeId]}
            {#each segs as seg, si (si)}
              {#if seg.kind === "markdown"}
                <div class="md" role="presentation" onclick={onMdClick}>
                  <!-- eslint-disable-next-line svelte/no-at-html-tags -- sanitized with DOMPurify -->
                  {@html prMarkdown(seg.text)}
                </div>
              {:else}
                {@const aKey = `${c.id}:${seg.index}`}
                <div class="sug-card">
                  <div class="sug-hdr">
                    <span class="sug-title">Suggested change</span>
                    {#if appliedKey[aKey]}
                      <span class="sug-applied">✓ Applied to working tree</span>
                    {:else}
                      <button
                        type="button"
                        class="t-btn primary"
                        disabled={!!busy ||
                          thread.diffSide === "LEFT" ||
                          !(thread.line || thread.originalLine)}
                        title={thread.diffSide === "LEFT"
                          ? "Suggestions can only be applied to the new (RIGHT) side"
                          : `Apply suggested lines to ${thread.path}`}
                        onclick={() => void applySuggestion(c.id, seg.index, seg.code)}
                      >
                        {busy === `apply:${aKey}` ? "Applying…" : "Apply suggestion"}
                      </button>
                    {/if}
                  </div>
                  {#if seg.code === ""}
                    <div class="sug-del">(deletes line {lineLabel()})</div>
                  {:else}
                    <pre class="sug-code">{seg.code}</pre>
                  {/if}
                </div>
              {/if}
            {/each}
          {/if}
          <PrCommentTools
            {root}
            kind="review"
            id={c.id}
            nodeId={c.nodeId}
            author={c.author}
            body={c.body}
            reactions={c.reactions}
            bind:editing={editing[c.nodeId]}
            {onupdated}
          />
        </div>
      {/each}
    </div>

    {#if firstCommentId > 0}
      <div class="t-reply">
        {#if replying}
          <textarea
            rows="3"
            placeholder={keys("Write a reply (Markdown)… ⌘↵ to send")}
            bind:value={replyText}
            onkeydown={(e) => {
              if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                e.preventDefault();
                void sendReply();
              } else if (e.key === "Escape") {
                replying = false;
              }
            }}></textarea>
          <div class="r-row">
            <button
              type="button"
              class="t-btn primary"
              disabled={!replyText.trim() || busy === "reply"}
              onclick={() => void sendReply()}
            >
              {busy === "reply" ? "Sending…" : "Reply"}
            </button>
            <button type="button" class="t-btn" onclick={() => (replying = false)}>Cancel</button>
          </div>
        {:else}
          <button type="button" class="reply-prompt" onclick={() => (replying = true)}>
            Reply…
          </button>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .thread {
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg-panel);
    margin: 6px 0;
    overflow: hidden;
    font-family: var(--font-ui);
    font-size: 12px;
  }
  .thread.resolved {
    border-color: var(--border-subtle);
    opacity: 0.88;
  }
  .t-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 5px 10px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
  }
  .t-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    min-width: 0;
  }
  .t-acts {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }
  .path-btn {
    border: none;
    background: transparent;
    padding: 0;
    cursor: var(--cursor-action);
    color: var(--accent-text);
  }
  .path-btn:hover {
    text-decoration: underline;
  }
  .loc {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
  }
  .pill {
    font-size: 10px;
    padding: 1px 6px;
    border-radius: 9px;
    font-weight: 500;
  }
  .pill.ok {
    background: color-mix(in srgb, var(--green) 16%, transparent);
    color: var(--green);
  }
  .pill.warn {
    background: color-mix(in srgb, var(--orange) 18%, transparent);
    color: var(--orange);
  }
  .t-err {
    padding: 6px 10px;
    background: color-mix(in srgb, var(--red) 14%, transparent);
    color: var(--red);
    font-size: 11px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .t-comments {
    display: flex;
    flex-direction: column;
  }
  .t-cmt {
    padding: 8px 10px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .t-cmt:last-child {
    border-bottom: none;
  }
  .c-hdr {
    display: flex;
    align-items: center;
    gap: 7px;
    margin-bottom: 4px;
    font-size: 11.5px;
  }
  .md :global(p) {
    margin: 0 0 6px;
    line-height: 1.45;
  }
  .md :global(p:last-child) {
    margin-bottom: 0;
  }
  .md :global(pre) {
    background: var(--bg-editor);
    padding: 6px 8px;
    border-radius: 4px;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 11px;
    margin: 4px 0;
  }
  .md :global(code) {
    font-family: var(--font-mono);
    font-size: 11px;
  }
  .sug-card {
    margin: 6px 0;
    border: 1px solid color-mix(in srgb, var(--green) 35%, var(--border));
    border-radius: 5px;
    overflow: hidden;
    background: var(--bg-editor);
  }
  .sug-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 4px 8px;
    background: color-mix(in srgb, var(--green) 10%, var(--bg-surface));
    border-bottom: 1px solid var(--border-subtle);
  }
  .sug-title {
    font-size: 11px;
    font-weight: 600;
    color: var(--text-secondary);
  }
  .sug-applied {
    font-size: 11px;
    font-weight: 600;
    color: var(--green);
  }
  .sug-code {
    margin: 0;
    padding: 6px 10px;
    font-family: var(--font-mono);
    font-size: 11px;
    line-height: 1.45;
    color: var(--text-primary);
    background: color-mix(in srgb, var(--green) 8%, transparent);
    overflow: auto;
  }
  .sug-del {
    padding: 6px 10px;
    font-size: 11px;
    font-style: italic;
    color: var(--red);
  }
  .t-reply {
    padding: 6px 10px;
    background: var(--bg-surface);
    border-top: 1px solid var(--border-subtle);
  }
  .reply-prompt {
    width: 100%;
    text-align: left;
    padding: 4px 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-muted);
    font: inherit;
    font-size: 11.5px;
    cursor: var(--cursor-action);
  }
  .reply-prompt:hover {
    border-color: var(--accent);
    color: var(--text-secondary);
  }
  .t-reply textarea {
    width: 100%;
    box-sizing: border-box;
    padding: 6px 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
    resize: vertical;
  }
  .r-row {
    display: flex;
    gap: 6px;
    margin-top: 6px;
  }
  .t-btn {
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text-primary);
    border-radius: 4px;
    padding: 2px 8px;
    font: inherit;
    font-size: 11px;
    cursor: var(--cursor-action);
  }
  .t-btn:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .t-btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .t-btn.primary {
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
</style>
