<script lang="ts">
  // Reactions, and Edit / Delete for the user's own comments. While editing, the parent hides the
  // comment text (bind:editing) and this component shows the editor in its place.
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type { ReactionGroup } from "../../../bindings/scarp/internal/git/models";
  import { confirmDelete } from "../state/confirm.svelte";
  import { errText } from "../git/pullRequests";
  import { isOwn } from "../git/prViewer.svelte";

  interface Props {
    root: string;
    kind: string; // "issue" | "review" | "review-summary"
    id: number;
    nodeId: string;
    author: string;
    body: string;
    reactions: ReactionGroup[] | null;
    editing?: boolean | undefined;
    onupdated: () => void;
  }
  let {
    root,
    kind,
    id,
    nodeId,
    author,
    body,
    reactions,
    editing = $bindable(),
    onupdated,
  }: Props = $props();

  const EMOJI: [string, string][] = [
    ["THUMBS_UP", "👍"],
    ["THUMBS_DOWN", "👎"],
    ["LAUGH", "😄"],
    ["HOORAY", "🎉"],
    ["CONFUSED", "😕"],
    ["HEART", "❤️"],
    ["ROCKET", "🚀"],
    ["EYES", "👀"],
  ];
  const emoji = (c: string) => EMOJI.find(([k]) => k === c)?.[1] ?? c;

  let local = $state<ReactionGroup[] | null>(null);
  const shown = $derived(local ?? reactions ?? []);
  let picker = $state(false);
  let busy = $state("");
  let error = $state("");
  let draft = $state("");
  let editFrom = "";
  let stale = $state(false);

  const canEdit = $derived((kind === "issue" || kind === "review") && id > 0 && isOwn(author));

  async function react(content: string) {
    picker = false;
    if (!nodeId || busy) return;
    const on = !shown.find((r) => r.content === content)?.viewerHasReacted;
    busy = "react";
    error = "";
    try {
      local = (await GitService.SetPullRequestReaction(root, nodeId, content, on)) ?? [];
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }

  function startEdit() {
    draft = body;
    editFrom = body;
    stale = false;
    error = "";
    editing = true;
  }

  async function save() {
    busy = "save";
    error = "";
    try {
      await GitService.EditPullRequestComment(root, kind, id, draft, editFrom);
      editing = false;
      onupdated();
    } catch (err) {
      error = errText(err);
      stale = error.includes("changed on GitHub");
    } finally {
      busy = "";
    }
  }

  /** Someone edited it meanwhile: take their text as the new base, keep ours in the editor. */
  function overwriteTheirs() {
    editFrom = body;
    stale = false;
    onupdated();
  }

  async function remove() {
    const ok = await confirmDelete({
      title: "Delete Comment",
      message: "This comment will be deleted on GitHub for everyone.",
      items: [body.length > 120 ? `${body.slice(0, 120)}…` : body],
      detail: "This cannot be undone.",
    });
    if (!ok) return;
    busy = "delete";
    error = "";
    try {
      await GitService.DeletePullRequestComment(root, kind, id);
      onupdated();
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }
</script>

<svelte:window
  onmousedown={(e) => {
    if (picker && !(e.target as HTMLElement)?.closest?.(".pick-wrap")) picker = false;
  }}
/>

{#if editing}
  <div class="edit">
    {#if stale}
      <div class="warn">
        Someone changed this comment on GitHub while you were editing. Your text is still here.
        <button type="button" class="link" onclick={overwriteTheirs}>Load their version</button>
        then save again to replace it with yours.
      </div>
    {/if}
    <textarea
      rows="4"
      bind:value={draft}
      onkeydown={(e) => {
        if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
          e.preventDefault();
          void save();
        } else if (e.key === "Escape") {
          editing = false;
        }
      }}></textarea>
    <div class="row">
      <button
        type="button"
        class="btn primary"
        disabled={!draft.trim() || busy === "save"}
        onclick={() => void save()}
      >
        {busy === "save" ? "Saving…" : "Save"}
      </button>
      <button type="button" class="btn" onclick={() => (editing = false)}>Cancel</button>
    </div>
  </div>
{/if}
{#if error && !stale}<div class="err">{error}</div>{/if}
<div class="tools">
  {#each shown as r (r.content)}
    <button
      type="button"
      class="reaction"
      class:mine={r.viewerHasReacted}
      disabled={!nodeId || !!busy}
      title={r.viewerHasReacted ? "Remove your reaction" : "React"}
      onclick={() => void react(r.content)}
    >
      {emoji(r.content)} <span>{r.count}</span>
    </button>
  {/each}
  {#if nodeId}
    <span class="pick-wrap">
      <button
        type="button"
        class="icon"
        title="Add reaction"
        disabled={!!busy}
        onclick={() => (picker = !picker)}
      >
        ☺︎+
      </button>
      {#if picker}
        <span class="picker" role="menu">
          {#each EMOJI as [k, e] (k)}
            <button
              type="button"
              title={k.toLowerCase().replace("_", " ")}
              onclick={() => void react(k)}
            >
              {e}
            </button>
          {/each}
        </span>
      {/if}
    </span>
  {/if}
  {#if canEdit && !editing}
    <span class="own">
      <button type="button" class="link" disabled={!!busy} onclick={startEdit}>Edit</button>
      <button type="button" class="link danger" disabled={!!busy} onclick={() => void remove()}>
        {busy === "delete" ? "Deleting…" : "Delete"}
      </button>
    </span>
  {/if}
</div>

<style>
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
    margin-top: 4px;
  }
  .reaction {
    border: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    color: var(--text-primary);
    border-radius: 10px;
    padding: 0 6px;
    font: inherit;
    font-size: 11px;
    cursor: var(--cursor-action);
  }
  .reaction.mine {
    border-color: var(--accent);
    background: var(--accent-fill);
  }
  .icon {
    border: none;
    background: transparent;
    color: var(--text-muted);
    font-size: 11px;
    cursor: var(--cursor-action);
    padding: 0 4px;
  }
  .icon:hover:not(:disabled) {
    color: var(--text-primary);
  }
  .pick-wrap {
    position: relative;
  }
  .picker {
    position: absolute;
    z-index: 20;
    bottom: 18px;
    left: 0;
    display: flex;
    gap: 2px;
    padding: 4px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    border-radius: 6px;
    box-shadow: 0 4px 14px rgba(0, 0, 0, 0.35);
  }
  .picker button {
    border: none;
    background: transparent;
    font-size: 14px;
    cursor: var(--cursor-action);
    padding: 2px 3px;
    border-radius: 4px;
  }
  .picker button:hover {
    background: var(--bg-hover);
  }
  .own {
    margin-left: auto;
    display: flex;
    gap: 8px;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    padding: 0;
    font: inherit;
    font-size: 11px;
    cursor: var(--cursor-action);
  }
  .link.danger {
    color: #e06c6c;
  }
  .link:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .edit {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  textarea {
    background: var(--bg-editor);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 5px 8px;
    resize: vertical;
  }
  .row {
    display: flex;
    gap: 6px;
  }
  .btn {
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font: inherit;
    padding: 3px 10px;
    border-radius: 4px;
    cursor: var(--cursor-action);
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
  .btn:disabled {
    opacity: 0.5;
  }
  .warn {
    padding: 6px 8px;
    border: 1px solid #b8892f;
    border-radius: 4px;
    background: var(--bg-surface);
  }
  .err {
    color: #e06c6c;
    font-size: 11px;
  }
</style>
