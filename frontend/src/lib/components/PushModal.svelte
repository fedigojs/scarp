<script lang="ts">
  import { draggable } from "../actions/draggable";
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import CommitFileTree, { type FileTreeGroup } from "./CommitFileTree.svelte";
  import type { CommitFileChange } from "../../../bindings/scarp/internal/git/models";

  let selectedCommitHash = $state<string | null>(null); // null => "ALL commits" (branch header selected)
  let selectedFilePath = $state<string | null>(null);
  let targetBranch = $state("");
  let editingTarget = $state(false);
  let targetInputEl: HTMLInputElement | undefined = $state();

  let pushTagsEnabled = $state(false);
  let pushTagsMode = $state<"all" | "current">("all");
  let forceMenuOpen = $state(false);

  let viewMode = $state<"tree" | "flat">("tree");
  let expandSignal = $state<{ mode: "expand" | "collapse"; seq: number } | null>(null);

  // Per-commit file list cache so clicking between commits is instantaneous.
  let commitFilesCache = $state<Record<string, CommitFileChange[]>>({});
  let loadingCommitHash = $state<string | null>(null);

  // Resizable split between left (commits) and right (files)
  let splitPct = $state(47);
  let bodyEl: HTMLDivElement | undefined = $state();

  let projectName = $derived(ide.workspace?.name ?? ide.pushDialog?.branch ?? "Repository");

  $effect(() => {
    if (ide.pushDialog) {
      selectedCommitHash = null;
      selectedFilePath = null;
      targetBranch = ide.pushDialog.targetBranch || ide.pushDialog.branch;
      editingTarget = false;
      pushTagsEnabled = false;
      pushTagsMode = "all";
      forceMenuOpen = false;
      commitFilesCache = {};
      loadingCommitHash = null;
    }
  });

  let activeFiles = $derived.by<CommitFileChange[]>(() => {
    const p = ide.pushDialog;
    if (!p) return [];
    if (!selectedCommitHash) {
      return p.files ?? [];
    }
    return commitFilesCache[selectedCommitHash] ?? [];
  });

  function buildCommitFileTree(files: CommitFileChange[], rootLabel: string): FileTreeGroup {
    const root: FileTreeGroup = {
      key: "__root__",
      name: rootLabel,
      dirs: [],
      files: [],
      totalFiles: 0,
    };

    for (const f of files) {
      const parts = f.path.split("/");
      let curr = root;
      for (let i = 0; i < parts.length - 1; i++) {
        const seg = parts[i];
        const key = parts.slice(0, i + 1).join("/");
        let next = curr.dirs.find((d) => d.key === key);
        if (!next) {
          next = { key, name: seg, dirs: [], files: [], totalFiles: 0 };
          curr.dirs.push(next);
        }
        curr = next;
      }
      curr.files.push(f);
    }

    function finalize(node: FileTreeGroup): number {
      node.dirs.sort((a, b) => a.name.localeCompare(b.name));
      node.files.sort((a, b) => a.path.localeCompare(b.path));
      let count = node.files.length;
      for (const d of node.dirs) {
        count += finalize(d);
      }
      node.totalFiles = count;
      return count;
    }
    finalize(root);
    return root;
  }

  let fileTree = $derived(buildCommitFileTree(activeFiles, projectName));

  async function selectCommit(hash: string) {
    selectedCommitHash = hash;
    selectedFilePath = null;
    if (commitFilesCache[hash]) return;
    const root = ide.workspace?.root;
    if (!root) return;
    loadingCommitHash = hash;
    try {
      const detail = await GitService.GetCommitDetail(root, hash);
      commitFilesCache = {
        ...commitFilesCache,
        [hash]: detail?.files ?? [],
      };
    } catch {
      commitFilesCache = {
        ...commitFilesCache,
        [hash]: [],
      };
    } finally {
      if (loadingCommitHash === hash) loadingCommitHash = null;
    }
  }

  async function openDiffForFile(relPath: string) {
    const p = ide.pushDialog;
    if (!p) return;
    ide.closePushDialog();
    if (selectedCommitHash) {
      await ide.openCommitDiff(selectedCommitHash, relPath);
    } else if (p.baseRef) {
      await ide.openRangeFileDiff(p.baseRef, p.branch, relPath);
    }
  }

  function startEditTarget(e: MouseEvent) {
    e.stopPropagation();
    editingTarget = true;
    tick().then(() => {
      targetInputEl?.focus();
      targetInputEl?.select();
    });
  }

  function finishEditTarget() {
    editingTarget = false;
    if (!targetBranch.trim() && ide.pushDialog) {
      targetBranch = ide.pushDialog.targetBranch || ide.pushDialog.branch;
    }
  }

  function startSplitDrag(e: MouseEvent) {
    e.preventDefault();
    const container = bodyEl;
    if (!container) return;
    const rect = container.getBoundingClientRect();
    const onMove = (ev: MouseEvent) => {
      const pct = ((ev.clientX - rect.left) / rect.width) * 100;
      splitPct = Math.max(25, Math.min(72, pct));
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  function triggerPush(forceWithLease: boolean) {
    const p = ide.pushDialog;
    if (!p || ide.gitBusy) return;
    forceMenuOpen = false;
    const tags = pushTagsEnabled ? pushTagsMode : "";
    void ide.executePush(p.branch, p.remote, targetBranch.trim() || p.branch, forceWithLease, tags);
  }

  function triggerExpand(mode: "expand" | "collapse") {
    expandSignal = { mode, seq: (expandSignal?.seq ?? 0) + 1 };
  }

  function fileStatusColor(st: string): string {
    switch (st) {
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
</script>

{#if ide.pushDialog}
  {@const p = ide.pushDialog}
  <div
    class="backdrop"
    role="presentation"
    onclick={() => {
      if (forceMenuOpen) {
        forceMenuOpen = false;
      } else {
        ide.closePushDialog();
      }
    }}
  >
    <div
      use:draggable
      class="modal"
      role="dialog"
      aria-label={`Push Commits to ${projectName}`}
      tabindex="-1"
      onclick={(e) => {
        e.stopPropagation();
        if (forceMenuOpen) forceMenuOpen = false;
      }}
      onkeydown={(e) => {
        if (e.key === "Escape") {
          if (forceMenuOpen) {
            forceMenuOpen = false;
          } else if (editingTarget) {
            finishEditTarget();
          } else {
            ide.closePushDialog();
          }
        } else if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
          e.preventDefault();
          triggerPush(false);
        }
      }}
    >
      <!-- Centered dialog titlebar -->
      <div class="header">
        <div class="header-spacer"></div>
        <h3>Push Commits to {projectName}</h3>
        <button
          type="button"
          class="close"
          onclick={() => ide.closePushDialog()}
          title="Close (Esc)"
        >
          ×
        </button>
      </div>

      <!-- 2-Pane Split Body -->
      <div class="body" bind:this={bodyEl}>
        <!-- LEFT PANE: Branch mapping + Outgoing commits -->
        <div class="left-pane" style:width={`${splitPct}%`}>
          <div
            class="branch-hdr"
            class:selected={selectedCommitHash === null}
            role="button"
            tabindex="0"
            onclick={() => {
              selectedCommitHash = null;
              selectedFilePath = null;
            }}
            onkeydown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                selectedCommitHash = null;
                selectedFilePath = null;
              }
            }}
          >
            <span class="b-local">{p.branch}</span>
            <span class="b-arrow">→</span>
            <span class="b-remote">{p.remote}</span>
            <span class="b-colon">:</span>
            {#if editingTarget}
              <input
                bind:this={targetInputEl}
                bind:value={targetBranch}
                class="b-target-input"
                onclick={(e) => e.stopPropagation()}
                onblur={finishEditTarget}
                onkeydown={(e) => {
                  e.stopPropagation();
                  if (e.key === "Enter" || e.key === "Escape") finishEditTarget();
                }}
              />
            {:else}
              <button
                type="button"
                class="b-target-link"
                onclick={startEditTarget}
                title="Click to edit target remote branch"
              >
                {targetBranch}
              </button>
            {/if}
            {#if !p.hasUpstream}
              <span class="b-new">new</span>
            {/if}
          </div>

          <div class="commit-list">
            {#if (p.commits ?? []).length === 0}
              <div class="empty-left">
                No outgoing commits on <code>{p.branch}</code>.
              </div>
            {:else}
              {#each p.commits ?? [] as c (c.hash)}
                <button
                  type="button"
                  class="crow"
                  class:selected={selectedCommitHash === c.hash}
                  title={`${c.shortHash} — ${c.subject}\n${c.author} · ${c.relDate}`}
                  onclick={() => void selectCommit(c.hash)}
                >
                  <span class="csub">{c.subject}</span>
                </button>
              {/each}
            {/if}
          </div>
        </div>

        <!-- Draggable Divider -->
        <button
          type="button"
          class="splitter"
          aria-label="Resize push panes"
          onmousedown={startSplitDrag}
        ></button>

        <!-- RIGHT PANE: Toolbar + Changed files tree -->
        <div class="right-pane">
          <div class="files-toolbar">
            <div class="tb-group">
              <button
                type="button"
                class="tb-btn"
                disabled={!selectedFilePath}
                title="Show Diff (Double-click file)"
                onclick={() => {
                  if (selectedFilePath) void openDiffForFile(selectedFilePath);
                }}
              >
                <svg
                  viewBox="0 0 16 16"
                  width="13"
                  height="13"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.35"
                >
                  <path
                    d="M5.5 3.5 3 6l2.5 2.5M3 6h6.5M10.5 7.5 13 10l-2.5 2.5M13 10H6.5"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
              <button
                type="button"
                class="tb-btn"
                class:active={viewMode === "tree"}
                title={viewMode === "tree" ? "Switch to Flat List" : "Group by Directory"}
                onclick={() => (viewMode = viewMode === "tree" ? "flat" : "tree")}
              >
                <svg
                  viewBox="0 0 16 16"
                  width="13"
                  height="13"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.35"
                >
                  <path
                    d="M2 4.5A1 1 0 0 1 3 3.5h2.7l1.2 1.3H13a1 1 0 0 1 1 1v5.7a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1v-7Z"
                  />
                </svg>
              </button>
            </div>

            <div class="tb-group">
              <button
                type="button"
                class="tb-btn"
                disabled={viewMode !== "tree"}
                title="Expand All"
                onclick={() => triggerExpand("expand")}
              >
                <svg
                  viewBox="0 0 16 16"
                  width="12"
                  height="12"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.4"
                >
                  <path
                    d="M4.5 6.5 8 3l3.5 3.5M4.5 9.5 8 13l3.5-3.5"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
              <button
                type="button"
                class="tb-btn"
                disabled={viewMode !== "tree"}
                title="Collapse All"
                onclick={() => triggerExpand("collapse")}
              >
                <svg
                  viewBox="0 0 16 16"
                  width="12"
                  height="12"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.4"
                >
                  <path
                    d="M4.5 3.5 8 7l3.5-3.5M4.5 12.5 8 9l3.5 3.5"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
            </div>
          </div>

          <div class="files-scroll">
            {#if loadingCommitHash && selectedCommitHash === loadingCommitHash}
              <div class="empty-right">Loading changed files...</div>
            {:else if activeFiles.length === 0}
              <div class="empty-right">No file changes</div>
            {:else if viewMode === "tree"}
              <CommitFileTree
                node={fileTree}
                activePath={selectedFilePath}
                {expandSignal}
                onSelectFile={(path) => (selectedFilePath = path)}
                onDoubleClickFile={(path) => void openDiffForFile(path)}
              />
            {:else}
              {#each activeFiles as f (f.path)}
                <button
                  type="button"
                  class="flat-file-row"
                  class:active={selectedFilePath === f.path}
                  title={f.path}
                  onclick={() => (selectedFilePath = f.path)}
                  ondblclick={() => void openDiffForFile(f.path)}
                >
                  <span class="fst" style:color={fileStatusColor(f.status)}>{f.status}</span>
                  <span class="fpath" style:color={fileStatusColor(f.status)}>{f.path}</span>
                  {#if f.additions > 0 || f.deletions > 0}
                    <span class="fstat">
                      {#if f.additions > 0}<span class="add">+{f.additions}</span>{/if}
                      {#if f.deletions > 0}<span class="del">-{f.deletions}</span>{/if}
                    </span>
                  {/if}
                </button>
              {/each}
            {/if}
          </div>
        </div>
      </div>

      <!-- Footer: Push tags on left, Cancel + Split Push button on right -->
      <div class="footer">
        <div class="tags-opt">
          <label class="tags-check">
            <input type="checkbox" bind:checked={pushTagsEnabled} />
            <span>Push tags:</span>
          </label>
          <select
            class="tags-select"
            bind:value={pushTagsMode}
            disabled={!pushTagsEnabled}
            aria-label="Push tags mode"
          >
            <option value="all">All</option>
            <option value="current">Current Branch</option>
          </select>
        </div>

        <div class="btns">
          <button type="button" class="btn cancel" onclick={() => ide.closePushDialog()}>
            Cancel
          </button>

          <div class="split-push-wrap">
            <div class="split-push" class:disabled={ide.gitBusy}>
              <button
                type="button"
                class="sp-main"
                disabled={ide.gitBusy}
                onclick={() => triggerPush(false)}
              >
                {ide.gitBusy ? "Pushing..." : "Push"}
              </button>
              <button
                type="button"
                class="sp-caret"
                disabled={ide.gitBusy}
                aria-label="More push options"
                aria-expanded={forceMenuOpen}
                onclick={(e) => {
                  e.stopPropagation();
                  forceMenuOpen = !forceMenuOpen;
                }}
              >
                <svg
                  viewBox="0 0 12 12"
                  width="10"
                  height="10"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.6"
                >
                  <path d="M3 4.5 6 7.5l3-3" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
            </div>

            {#if forceMenuOpen}
              <div class="force-menu" role="menu">
                <button
                  type="button"
                  class="fm-item"
                  role="menuitem"
                  onclick={() => triggerPush(true)}
                >
                  Force Push
                </button>
              </div>
            {/if}
          </div>
        </div>
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: var(--backdrop);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 150;
  }

  .modal {
    width: min(860px, 90vw);
    height: min(560px, 78vh);
    display: flex;
    flex-direction: column;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 26px 70px var(--shadow-color);
    overflow: visible;
  }

  .header {
    height: 32px;
    padding: 0 10px;
    display: grid;
    grid-template-columns: 24px 1fr 24px;
    align-items: center;
    background: var(--bg-hover);
    border-bottom: 1px solid var(--border-strong);
    border-radius: 8px 8px 0 0;
    flex-shrink: 0;
  }

  .header h3 {
    margin: 0;
    text-align: center;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .close {
    width: 22px;
    height: 22px;
    border-radius: 4px;
    font-size: 15px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .close:hover {
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-primary);
  }

  .body {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
    background: var(--bg-elevated);
  }

  /* Left Pane: Commits */
  .left-pane {
    min-width: 210px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    flex-shrink: 0;
  }

  .branch-hdr {
    height: 26px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 12px;
    color: var(--text-primary);
    cursor: pointer;
    flex-shrink: 0;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 4%, transparent);
    -webkit-user-select: none;
    user-select: none;
  }

  .branch-hdr:hover {
    background: color-mix(in srgb, var(--text-primary) 4%, transparent);
  }

  .branch-hdr.selected {
    background: color-mix(in srgb, var(--accent) 34%, var(--bg-editor));
  }

  .b-local {
    font-weight: 600;
    color: var(--text-primary);
  }

  .b-arrow {
    color: var(--text-muted);
    font-size: 11px;
  }

  .b-remote {
    color: var(--accent-text);
    font-weight: 500;
  }

  .b-colon {
    color: var(--text-muted);
  }

  .b-target-link {
    color: var(--accent-text);
    font-size: 12px;
    font-weight: 500;
    padding: 0 2px;
    border-radius: 2px;
  }

  .b-target-link:hover {
    text-decoration: underline;
    background: color-mix(in srgb, var(--accent) 14%, transparent);
  }

  .b-target-input {
    height: 20px;
    width: 130px;
    padding: 0 5px;
    background: var(--bg-bar);
    border: 1px solid var(--accent);
    border-radius: 3px;
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 11.5px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .b-new {
    margin-left: 4px;
    font-size: 9.5px;
    padding: 0 4px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--green) 18%, transparent);
    color: var(--green);
  }

  .commit-list {
    flex: 1;
    overflow-y: auto;
    padding: 2px 0;
  }

  .crow {
    width: 100%;
    height: 23px;
    padding: 0 10px 0 20px;
    display: flex;
    align-items: center;
    text-align: left;
  }

  .crow:hover {
    background: color-mix(in srgb, var(--text-primary) 4.5%, transparent);
  }

  .crow.selected {
    background: color-mix(in srgb, var(--accent) 34%, var(--bg-editor));
  }

  .csub {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-primary);
  }

  .empty-left {
    padding: 24px 14px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .empty-left code {
    font-family: var(--font-mono);
    color: var(--text-primary);
  }

  /* Splitter */
  .splitter {
    width: 4px;
    flex-shrink: 0;
    background: var(--bg-active);
    border-left: 1px solid var(--border-subtle);
    border-right: 1px solid var(--border-subtle);
    cursor: col-resize;
  }

  .splitter:hover {
    background: var(--accent-fill);
  }

  /* Right Pane: Changed Files Tree */
  .right-pane {
    flex: 1;
    min-width: 220px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-elevated);
  }

  .files-toolbar {
    height: 28px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-strong);
    background: var(--bg-elevated);
    flex-shrink: 0;
  }

  .tb-group {
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  .tb-btn {
    width: 22px;
    height: 22px;
    border-radius: 4px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
  }

  .tb-btn:hover:not(:disabled) {
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-primary);
  }

  .tb-btn.active {
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
    color: var(--text-primary);
  }

  .tb-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .files-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 4px 0;
  }

  .empty-right {
    padding: 24px 14px;
    text-align: center;
    font-size: 12px;
    color: var(--text-muted);
  }

  .flat-file-row {
    width: 100%;
    height: 22px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 6px;
    text-align: left;
  }

  .flat-file-row:hover {
    background: var(--bg-hover);
  }

  .flat-file-row.active {
    background: var(--bg-active);
  }

  .fst {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
    width: 11px;
    flex-shrink: 0;
  }

  .fpath {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .fstat {
    display: inline-flex;
    gap: 4px;
    font-family: var(--font-mono);
    font-size: 10px;
    flex-shrink: 0;
  }

  .fstat .add {
    color: var(--green);
  }

  .fstat .del {
    color: var(--red);
  }

  /* Footer */
  .footer {
    height: 44px;
    padding: 0 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    background: var(--bg-hover);
    border-top: 1px solid var(--border-strong);
    border-radius: 0 0 8px 8px;
    flex-shrink: 0;
  }

  .tags-opt {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }

  .tags-check {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-secondary);
    cursor: pointer;
    -webkit-user-select: none;
    user-select: none;
  }

  .tags-check input {
    margin: 0;
    accent-color: var(--accent);
  }

  .tags-select {
    height: 25px;
    min-width: 120px;
    padding: 0 20px 0 8px;
    border-radius: 4px;
    background-color: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }

  .tags-select:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .btns {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .btn.cancel {
    height: 27px;
    padding: 0 14px;
    border-radius: 4px;
    font-size: 12px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .btn.cancel:hover {
    background: var(--border-strong);
  }

  /* Split Push Button */
  .split-push-wrap {
    position: relative;
  }

  .split-push {
    display: inline-flex;
    height: 27px;
    border-radius: 4px;
    overflow: hidden;
    background: var(--accent-fill);
    box-shadow: 0 1px 2px var(--shadow-color);
  }

  .split-push.disabled {
    opacity: 0.6;
  }

  .sp-main {
    height: 100%;
    padding: 0 16px;
    font-size: 12px;
    font-weight: 500;
    color: var(--on-accent);
  }

  .sp-main:hover:not(:disabled) {
    background: var(--accent-hover);
  }

  .sp-caret {
    width: 24px;
    height: 100%;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-left: 1px solid color-mix(in srgb, var(--on-accent) 25%, transparent);
    color: var(--on-accent);
  }

  .sp-caret:hover:not(:disabled) {
    background: var(--accent-hover);
  }

  .force-menu {
    position: absolute;
    right: 0;
    top: calc(100% + 5px);
    min-width: 118px;
    padding: 4px;
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 12px 28px var(--shadow-color);
    z-index: 165;
  }

  .fm-item {
    width: 100%;
    height: 25px;
    padding: 0 10px;
    border-radius: 4px;
    text-align: left;
    font-size: 12px;
    color: var(--text-primary);
    white-space: nowrap;
  }

  .fm-item:hover {
    background: color-mix(in srgb, var(--accent) 41%, var(--bg-editor));
    color: var(--text-bright);
  }
</style>
