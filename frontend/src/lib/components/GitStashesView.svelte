<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type { CommitFileChange, StashEntry } from "../../../bindings/scarp/internal/git/models";
  import FileIcon from "./FileIcon.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";

  interface Props {
    /** Number of uncommitted changes; the Stash button is off when there are none. */
    changeCount: number;
  }
  let { changeCount }: Props = $props();

  let stashes = $derived(ide.gitStashes);
  let expanded = $state<Record<string, boolean>>({});
  // Files per stash commit hash. A stash commit never changes, so this cache never goes stale.
  let files = $state<Record<string, CommitFileChange[]>>({});
  let menu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  let branchFor = $state<string | null>(null);
  let branchName = $state("");
  let branchInput = $state<HTMLInputElement | null>(null);

  $effect(() => {
    const root = ide.activeGitDir;
    if (!root) return;
    for (const st of stashes) {
      if (!st.hash || files[st.hash]) continue;
      const hash = st.hash;
      GitService.GetStashFiles(root, st.ref)
        .then((list) => (files[hash] = list ?? []))
        .catch(() => (files[hash] = []));
    }
  });

  $effect(() => {
    if (branchFor && branchInput) branchInput.focus();
  });

  function titleOf(st: StashEntry): string {
    return st.title || "Untitled stash";
  }

  function fileName(p: string): string {
    const i = p.lastIndexOf("/");
    return i === -1 ? p : p.slice(i + 1);
  }

  function dirName(p: string): string {
    const i = p.lastIndexOf("/");
    return i === -1 ? "" : p.slice(0, i);
  }

  function statusColor(code: string): string {
    switch (code) {
      case "A":
        return "var(--green)";
      case "D":
        return "var(--red)";
      case "R":
      case "C":
        return "var(--purple)";
      default:
        return "var(--blue)";
    }
  }

  function exactDate(iso: string): string {
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? "" : d.toLocaleString();
  }

  function startBranch(st: StashEntry) {
    branchFor = st.ref;
    branchName = st.title
      ? st.title
          .trim()
          .toLowerCase()
          .replace(/[^\w.-]+/g, "-")
      : "";
  }

  async function submitBranch() {
    const ref = branchFor;
    const name = branchName.trim();
    if (!ref || !name) return;
    if (await ide.stashBranch(ref, name)) {
      branchFor = null;
      branchName = "";
    }
  }

  function openMenu(e: MouseEvent, st: StashEntry) {
    e.preventDefault();
    e.stopPropagation();
    menu = {
      x: e.clientX,
      y: e.clientY,
      items: [
        { label: "Restore", action: () => void ide.stashPop(st.ref) },
        { label: "Apply (Keep in List)", action: () => void ide.stashApply(st.ref) },
        { label: "New Branch from Stash...", action: () => startBranch(st) },
        { label: "Show in Git Log", action: () => void ide.inspectStash(st.ref, titleOf(st)) },
        { divider: true },
        { label: "Drop...", danger: true, action: () => void ide.stashDrop(st.ref) },
      ],
    };
  }
</script>

<div class="stashes">
  <div class="top">
    <button
      type="button"
      class="stash-btn"
      disabled={changeCount === 0 || ide.gitBusy}
      title={changeCount === 0
        ? "Nothing to stash: the working tree is clean"
        : "Put your uncommitted changes aside and get a clean working tree"}
      onclick={() => ide.openStashModal([])}
    >
      Stash Changes...
    </button>
  </div>

  {#if stashes.length === 0}
    <div class="empty">
      <div class="empty-title">No stashes</div>
      <p>
        Stash temporarily shelves your uncommitted changes so you can switch tasks, then bring them
        back later.
      </p>
      <ol>
        <li><b>Stash</b> your changes. The working tree becomes clean.</li>
        <li>Switch branch, pull, or fix something else.</li>
        <li><b>Restore</b> the stash to get your changes back.</li>
      </ol>
    </div>
  {:else}
    <div class="list">
      {#each stashes as st (st.ref + st.hash)}
        {@const open = !!expanded[st.ref]}
        {@const list = files[st.hash]}
        <div
          class="stash-row"
          class:open
          role="button"
          tabindex="0"
          title={st.message}
          onclick={() => (expanded = { ...expanded, [st.ref]: !open })}
          oncontextmenu={(e) => openMenu(e, st)}
          onkeydown={(e) => {
            if (e.key === "Enter") expanded = { ...expanded, [st.ref]: !open };
          }}
        >
          <svg class="chev" class:open viewBox="0 0 12 12" width="11" height="11" fill="none">
            <path
              d="M4.25 2.5 7.75 6l-3.5 3.5"
              stroke="currentColor"
              stroke-width="1.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
          <div class="info">
            <div class="name" class:untitled={!st.title}>{titleOf(st)}</div>
            <div class="meta">
              {#if st.branch}<span class="branch">{st.branch}</span><span>·</span>{/if}
              <span title={exactDate(st.dateISO)}>{st.relDate}</span>
              {#if list}<span>·</span><span>
                  {list.length}
                  {list.length === 1 ? "file" : "files"}
                </span>{/if}
            </div>
            {#if !st.title && st.base}
              <div class="meta base" title="The commit this stash was made on top of">
                on top of “{st.base}”
              </div>
            {/if}
          </div>
          <div class="acts">
            <button
              type="button"
              class="act primary"
              disabled={ide.gitBusy}
              title="Bring these changes back into your working tree and remove the stash"
              onclick={(e) => {
                e.stopPropagation();
                void ide.stashPop(st.ref);
              }}
            >
              Restore
            </button>
            <button
              type="button"
              class="act more"
              title="More actions"
              aria-label="More actions"
              onclick={(e) => openMenu(e, st)}
            >
              ⋯
            </button>
          </div>
        </div>

        {#if branchFor === st.ref}
          <form
            class="branch-form"
            onsubmit={(e) => {
              e.preventDefault();
              void submitBranch();
            }}
          >
            <input
              bind:this={branchInput}
              bind:value={branchName}
              placeholder="New branch name"
              onkeydown={(e) => {
                if (e.key === "Escape") branchFor = null;
              }}
            />
            <button type="submit" class="act primary" disabled={!branchName.trim() || ide.gitBusy}>
              Create
            </button>
            <button type="button" class="act" onclick={() => (branchFor = null)}>Cancel</button>
            <div class="hint">
              Creates the branch from the commit the stash was made on, switches to it and restores
              the stash there.
            </div>
          </form>
        {/if}

        {#if open}
          {#if !list}
            <div class="note">Loading...</div>
          {:else if list.length === 0}
            <div class="note">No file changes in this stash.</div>
          {:else}
            {#each list as f (f.path)}
              <div
                class="file-row"
                role="button"
                tabindex="0"
                title="Show what this stash changes in {f.path}"
                onclick={() => void ide.openStashFileDiff(st.ref, f.path)}
                onkeydown={(e) => {
                  if (e.key === "Enter") void ide.openStashFileDiff(st.ref, f.path);
                }}
              >
                <FileIcon name={fileName(f.path)} size={15} />
                <span class="fname" style:color={statusColor(f.status)}>{fileName(f.path)}</span>
                <span class="fdir">{dirName(f.path)}</span>
                {#if f.additions || f.deletions}
                  <span class="nums">
                    {#if f.additions}<span class="add">+{f.additions}</span>{/if}
                    {#if f.deletions}<span class="del">−{f.deletions}</span>{/if}
                  </span>
                {/if}
                <span class="fcode" style:color={statusColor(f.status)}>{f.status}</span>
              </div>
            {/each}
          {/if}
        {/if}
      {/each}
    </div>
  {/if}
</div>

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => (menu = null)} />
{/if}

<style>
  .stashes {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }

  .top {
    padding: 8px;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .stash-btn {
    width: 100%;
    height: 26px;
    border-radius: 3px;
    font-size: 12px;
    font-weight: 500;
    background: var(--accent-fill);
    color: var(--on-accent);
  }

  .stash-btn:disabled {
    background: var(--bg-hover);
    color: var(--text-muted);
    cursor: default;
  }

  .empty {
    padding: 16px 14px;
    font-size: 12px;
    line-height: 1.5;
    color: var(--text-secondary);
  }

  .empty-title {
    font-weight: 600;
    color: var(--text-primary);
    margin-bottom: 6px;
  }

  .empty p {
    margin: 0 0 10px;
  }

  .empty ol {
    margin: 0;
    padding-left: 18px;
    color: var(--text-muted);
  }

  .empty li {
    margin-bottom: 4px;
  }

  .empty b {
    color: var(--text-secondary);
    font-weight: 600;
  }

  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 4px 0;
  }

  .stash-row {
    position: relative;
    display: flex;
    align-items: flex-start;
    gap: 6px;
    padding: 6px 8px 6px 8px;
    cursor: var(--cursor-action);
  }

  .stash-row:hover {
    background: var(--bg-hover);
  }

  .chev {
    margin-top: 3px;
    flex-shrink: 0;
    color: var(--text-muted);
    transition: transform 0.12s;
  }

  .chev.open {
    transform: rotate(90deg);
  }

  .info {
    flex: 1;
    min-width: 0;
  }

  .name {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .name.untitled {
    font-style: italic;
    color: var(--text-secondary);
  }

  .meta {
    display: flex;
    gap: 4px;
    margin-top: 2px;
    font-size: 11px;
    color: var(--text-muted);
    overflow: hidden;
    white-space: nowrap;
  }

  .meta.base {
    display: block;
    text-overflow: ellipsis;
  }

  .branch {
    color: var(--accent-text);
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 60%;
  }

  .acts {
    position: absolute;
    top: 5px;
    right: 6px;
    display: none;
    gap: 3px;
    padding-left: 12px;
    background: linear-gradient(to right, transparent, var(--bg-hover) 12px);
  }

  .stash-row:hover .acts,
  .stash-row:focus-within .acts {
    display: flex;
  }

  .act {
    height: 20px;
    padding: 0 7px;
    border-radius: 2px;
    font-size: 11px;
    color: var(--text-secondary);
    border: 1px solid var(--border-subtle);
  }

  .act:hover:not(:disabled) {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .act.primary {
    background: var(--accent-fill);
    color: var(--on-accent);
    border-color: transparent;
  }

  .act:disabled {
    opacity: 0.5;
    cursor: default;
  }

  .act.more {
    padding: 0 5px;
  }

  .branch-form {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    padding: 2px 8px 8px 25px;
  }

  .branch-form input {
    flex: 1;
    min-width: 0;
    height: 22px;
    padding: 0 6px;
    background: var(--bg-editor);
    border: 1px solid var(--border-strong);
    border-radius: 2px;
    font-size: 11.5px;
    outline: none;
  }

  .branch-form input:focus {
    border-color: var(--accent);
  }

  .hint {
    width: 100%;
    font-size: 11px;
    color: var(--text-muted);
    line-height: 1.4;
  }

  .note {
    padding: 2px 8px 6px 27px;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .file-row {
    height: 24px;
    padding: 0 8px 0 27px;
    display: flex;
    align-items: center;
    gap: 7px;
    cursor: var(--cursor-action);
    font-size: 12px;
  }

  .file-row:hover {
    background: var(--bg-hover);
  }

  .fname {
    font-weight: 500;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .fdir {
    color: var(--text-muted);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  .nums {
    font-family: var(--font-mono);
    font-size: 10.5px;
    display: flex;
    gap: 4px;
    flex-shrink: 0;
  }

  .add {
    color: var(--green);
  }

  .del {
    color: var(--red);
  }

  .fcode {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
    flex-shrink: 0;
  }
</style>
