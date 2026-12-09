<script lang="ts">
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import CommitFileTree, { type FileTreeGroup } from "./CommitFileTree.svelte";
  import type {
    CommitDetail,
    CommitFileChange,
    RebaseTodoItem,
  } from "../../../bindings/scarp/internal/git/models";

  let draftItems = $state<RebaseTodoItem[]>([]);
  let initialSnapshot = $state<RebaseTodoItem[]>([]);
  let selectedIndices = $state<number[]>([0]);
  let anchorIndex = $state<number>(0);

  let squashMenuOpen = $state(false);
  let dragFromIndex = $state<number | null>(null);
  let dragOverIndex = $state<number | null>(null);

  // Right pane: cached commit details + file tree controls
  let detailCache = $state<Record<string, CommitDetail>>({});
  let loadingHash = $state<string | null>(null);
  let selectedFilePath = $state<string | null>(null);
  let expandSignal = $state<{ mode: "expand" | "collapse"; seq: number } | null>(null);
  let msgTextareaEl: HTMLTextAreaElement | undefined = $state();

  // Resizable split between left (commits) and right (files + message)
  let splitPct = $state(52);
  let bodyEl: HTMLDivElement | undefined = $state();

  let projectName = $derived(ide.workspace?.name ?? "Repository");
  let primaryIndex = $derived(
    selectedIndices.length > 0 ? Math.min(selectedIndices[selectedIndices.length - 1], draftItems.length - 1) : 0
  );
  let primaryItem = $derived<RebaseTodoItem | null>(draftItems[primaryIndex] ?? null);

  $effect(() => {
    if (ide.rebaseDialog) {
      const cloned = ide.rebaseDialog.items.map((it) => ({ ...it }));
      draftItems = cloned;
      initialSnapshot = ide.rebaseDialog.items.map((it) => ({ ...it }));
      selectedIndices = cloned.length > 0 ? [0] : [];
      anchorIndex = 0;
      squashMenuOpen = false;
      detailCache = {};
      selectedFilePath = null;
      if (cloned.length > 0) {
        void loadDetail(cloned[0].hash);
      }
    }
  });

  $effect(() => {
    if (primaryItem) {
      selectedFilePath = null;
      void loadDetail(primaryItem.hash);
    }
  });

  async function loadDetail(hash: string) {
    if (!hash || detailCache[hash]) return;
    const root = ide.workspace?.root;
    if (!root) return;
    loadingHash = hash;
    try {
      const det = await GitService.GetCommitDetail(root, hash);
      if (det) {
        detailCache = { ...detailCache, [hash]: det };
      }
    } catch {
      // ignore
    } finally {
      if (loadingHash === hash) loadingHash = null;
    }
  }

  let activeDetail = $derived<CommitDetail | null>(
    primaryItem ? detailCache[primaryItem.hash] ?? null : null
  );
  let activeFiles = $derived<CommitFileChange[]>(activeDetail?.files ?? []);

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
      for (const d of node.dirs) count += finalize(d);
      node.totalFiles = count;
      return count;
    }
    finalize(root);
    return root;
  }

  let fileTree = $derived(buildCommitFileTree(activeFiles, projectName));

  function sortedSelection(): number[] {
    return [...new Set(selectedIndices)]
      .filter((i) => i >= 0 && i < draftItems.length)
      .sort((a, b) => a - b);
  }

  function isSelected(idx: number): boolean {
    return selectedIndices.includes(idx);
  }

  function handleRowClick(e: MouseEvent, idx: number) {
    squashMenuOpen = false;
    if (e.shiftKey && draftItems.length > 0) {
      const lo = Math.min(anchorIndex, idx);
      const hi = Math.max(anchorIndex, idx);
      const range: number[] = [];
      for (let i = lo; i <= hi; i++) range.push(i);
      selectedIndices = range;
    } else if (e.metaKey || e.ctrlKey) {
      if (selectedIndices.includes(idx)) {
        const next = selectedIndices.filter((i) => i !== idx);
        selectedIndices = next.length > 0 ? next : [idx];
      } else {
        selectedIndices = [...selectedIndices, idx];
      }
      anchorIndex = idx;
    } else {
      selectedIndices = [idx];
      anchorIndex = idx;
    }
  }

  let canMoveUp = $derived.by(() => {
    const sel = sortedSelection();
    return sel.length > 0 && sel[0] > 0;
  });

  let canMoveDown = $derived.by(() => {
    const sel = sortedSelection();
    return sel.length > 0 && sel[sel.length - 1] < draftItems.length - 1;
  });

  function moveSelected(delta: -1 | 1) {
    const sel = sortedSelection();
    if (sel.length === 0) return;
    if (delta === -1 && sel[0] <= 0) return;
    if (delta === 1 && sel[sel.length - 1] >= draftItems.length - 1) return;

    const copy = [...draftItems];
    if (delta === -1) {
      for (const idx of sel) {
        const tmp = copy[idx - 1];
        copy[idx - 1] = copy[idx];
        copy[idx] = tmp;
      }
    } else {
      for (let k = sel.length - 1; k >= 0; k--) {
        const idx = sel[k];
        const tmp = copy[idx + 1];
        copy[idx + 1] = copy[idx];
        copy[idx] = tmp;
      }
    }
    draftItems = copy;
    selectedIndices = sel.map((i) => i + delta);
    anchorIndex = Math.max(0, Math.min(draftItems.length - 1, anchorIndex + delta));
  }

  function handleDropReorder(fromIdx: number, toIdx: number) {
    if (fromIdx === toIdx || fromIdx < 0 || toIdx < 0 || fromIdx >= draftItems.length || toIdx >= draftItems.length) {
      return;
    }
    const copy = [...draftItems];
    const [moved] = copy.splice(fromIdx, 1);
    copy.splice(toIdx, 0, moved);
    draftItems = copy;
    selectedIndices = [toIdx];
    anchorIndex = toIdx;
  }

  function resetAll() {
    draftItems = initialSnapshot.map((it) => ({ ...it }));
    selectedIndices = draftItems.length > 0 ? [0] : [];
    anchorIndex = 0;
    squashMenuOpen = false;
  }

  function findPreviousNonDropped(index: number): number {
    for (let i = index - 1; i >= 0; i--) {
      if (draftItems[i].action !== "drop") return i;
    }
    return -1;
  }

  function toggleReword() {
    const sel = sortedSelection();
    if (sel.length === 0) return;
    const idx = sel[sel.length - 1];
    const copy = [...draftItems];
    const cur = copy[idx];
    if (cur.action === "reword") {
      copy[idx] = { ...cur, action: "pick" };
    } else {
      copy[idx] = {
        ...cur,
        action: "reword",
        newMessage: cur.newMessage || cur.body || cur.subject,
      };
    }
    draftItems = copy;
    if (copy[idx].action === "reword") {
      tick().then(() => {
        msgTextareaEl?.focus();
        msgTextareaEl?.select();
      });
    }
  }

  function applySquash(mode: "squash" | "fixup") {
    squashMenuOpen = false;
    const sel = sortedSelection();
    if (sel.length === 0) return;
    const copy = [...draftItems];

    if (sel.length >= 2) {
      // Multi-select squash: keep oldest selected commit as base, squash/fixup the rest into it!
      // Move any non-contiguous selected items right after the first selected commit so they form a clean group.
      const baseIdx = sel[0];
      const baseItem = { ...copy[baseIdx] };
      if (baseItem.action === "drop") baseItem.action = "pick";

      const squashedItems = sel.slice(1).map((i) => ({ ...copy[i] }));
      const rest: RebaseTodoItem[] = [];
      const selSet = new Set(sel);
      for (let i = 0; i < copy.length; i++) {
        if (i === baseIdx) {
          rest.push(baseItem);
          const combinedParts = [baseItem.newMessage || baseItem.body || baseItem.subject];
          for (const sq of squashedItems) {
            combinedParts.push(sq.body || sq.subject);
          }
          const combinedMsg = combinedParts.filter(Boolean).join("\n\n");
          for (let k = 0; k < squashedItems.length; k++) {
            const sq = squashedItems[k];
            sq.action = mode;
            if (mode === "squash" && k === squashedItems.length - 1) {
              sq.newMessage = combinedMsg;
            }
            rest.push(sq);
          }
        } else if (!selSet.has(i)) {
          rest.push(copy[i]);
        }
      }
      draftItems = rest;
      // Select the last squashed commit so its combined message is immediately editable on the right!
      const lastSqIndex = baseIdx + squashedItems.length;
      selectedIndices = [lastSqIndex];
      anchorIndex = lastSqIndex;
      if (mode === "squash") {
        tick().then(() => msgTextareaEl?.focus());
      }
      return;
    }

    // Single selection: toggle squash/fixup into the previous non-dropped commit
    const idx = sel[0];
    const prevIdx = findPreviousNonDropped(idx);
    if (prevIdx === -1) return;

    const cur = copy[idx];
    if (cur.action === mode) {
      copy[idx] = { ...cur, action: "pick", newMessage: cur.body || cur.subject };
    } else {
      const prev = copy[prevIdx];
      const combined = [prev.newMessage || prev.body || prev.subject, cur.body || cur.subject]
        .filter(Boolean)
        .join("\n\n");
      copy[idx] = {
        ...cur,
        action: mode,
        newMessage: mode === "squash" ? combined : cur.body || cur.subject,
      };
    }
    draftItems = copy;
    if (copy[idx].action === "squash") {
      tick().then(() => msgTextareaEl?.focus());
    }
  }

  function toggleDrop() {
    const sel = sortedSelection();
    if (sel.length === 0) return;
    const allDropped = sel.every((i) => draftItems[i].action === "drop");
    const copy = [...draftItems];
    for (const i of sel) {
      copy[i] = { ...copy[i], action: allDropped ? "pick" : "drop" };
    }
    draftItems = copy;
  }

  let canSquashSelected = $derived.by(() => {
    const sel = sortedSelection();
    if (sel.length >= 2) return true;
    if (sel.length === 1) return findPreviousNonDropped(sel[0]) !== -1;
    return false;
  });

  let validationError = $derived.by<string | null>(() => {
    for (let i = 0; i < draftItems.length; i++) {
      const a = draftItems[i].action;
      if ((a === "squash" || a === "fixup") && findPreviousNonDropped(i) === -1) {
        return `Commit ${draftItems[i].shortHash} cannot ${a} without an earlier non-dropped commit.`;
      }
    }
    const kept = draftItems.filter((it) => it.action !== "drop").length;
    if (draftItems.length > 0 && kept === 0) {
      return "At least one commit must be kept.";
    }
    return null;
  });

  let summaryText = $derived.by(() => {
    const total = draftItems.length;
    const reworded = draftItems.filter((i) => i.action === "reword").length;
    const squashed = draftItems.filter((i) => i.action === "squash" || i.action === "fixup").length;
    const dropped = draftItems.filter((i) => i.action === "drop").length;
    const parts: string[] = [`${total} commit${total === 1 ? "" : "s"}`];
    if (reworded) parts.push(`${reworded} reword`);
    if (squashed) parts.push(`${squashed} squash`);
    if (dropped) parts.push(`${dropped} drop`);
    return parts.join(" · ");
  });

  function isEditableMessage(item: RebaseTodoItem | null): boolean {
    return !!item && (item.action === "reword" || item.action === "squash");
  }

  function updatePrimaryMessage(val: string) {
    if (!primaryItem) return;
    const copy = [...draftItems];
    copy[primaryIndex] = { ...copy[primaryIndex], newMessage: val };
    draftItems = copy;
  }

  function startSplitDrag(e: MouseEvent) {
    e.preventDefault();
    const container = bodyEl;
    if (!container) return;
    const rect = container.getBoundingClientRect();
    const onMove = (ev: MouseEvent) => {
      const pct = ((ev.clientX - rect.left) / rect.width) * 100;
      splitPct = Math.max(30, Math.min(72, pct));
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  function triggerExpand(mode: "expand" | "collapse") {
    expandSignal = { mode, seq: (expandSignal?.seq ?? 0) + 1 };
  }

  async function openDiffForFile(relPath: string) {
    if (!primaryItem) return;
    await ide.openCommitDiff(primaryItem.hash, relPath);
  }

  function handleModalKeydown(e: KeyboardEvent) {
    if (e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLInputElement) {
      if (e.key === "Escape") {
        (e.target as HTMLElement).blur();
      }
      return;
    }
    if (e.key === "Escape") {
      if (squashMenuOpen) {
        squashMenuOpen = false;
      } else {
        ide.closeInteractiveRebase();
      }
    } else if (e.altKey && e.key === "ArrowUp") {
      e.preventDefault();
      moveSelected(-1);
    } else if (e.altKey && e.key === "ArrowDown") {
      e.preventDefault();
      moveSelected(1);
    } else if (e.key === "ArrowUp" && primaryIndex > 0) {
      e.preventDefault();
      selectedIndices = [primaryIndex - 1];
      anchorIndex = primaryIndex - 1;
    } else if (e.key === "ArrowDown" && primaryIndex < draftItems.length - 1) {
      e.preventDefault();
      selectedIndices = [primaryIndex + 1];
      anchorIndex = primaryIndex + 1;
    } else if (e.key === "F2") {
      e.preventDefault();
      toggleReword();
    } else if (e.key === "Backspace" || e.key === "Delete") {
      e.preventDefault();
      toggleDrop();
    } else if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
      e.preventDefault();
      void runRebase();
    }
  }

  async function runRebase() {
    if (!ide.rebaseDialog || validationError || ide.gitBusy) return;
    await ide.executeInteractiveRebase(ide.rebaseDialog.ontoHash, draftItems);
  }
</script>

{#if ide.rebaseDialog}
  <div
    class="backdrop"
    role="presentation"
    onclick={() => {
      if (squashMenuOpen) squashMenuOpen = false;
      else ide.closeInteractiveRebase();
    }}
  >
    <div
      class="modal"
      role="dialog"
      aria-label="Rebasing Commits"
      tabindex="-1"
      onclick={(e) => {
        e.stopPropagation();
        if (squashMenuOpen) squashMenuOpen = false;
      }}
      onkeydown={handleModalKeydown}
    >
      <!-- PyCharm Centered Header -->
      <div class="header">
        <div class="header-spacer"></div>
        <h3>Rebasing Commits</h3>
        <button
          type="button"
          class="close"
          title="Close (Esc)"
          onclick={() => ide.closeInteractiveRebase()}
        >
          ×
        </button>
      </div>

      <!-- 2-Pane Split Body -->
      <div class="body" bind:this={bodyEl}>
        <!-- LEFT PANE: Action Toolbar + Commit List with Graph Rail -->
        <div class="left-pane" style:width={`${splitPct}%`}>
          <div class="rebase-toolbar">
            <div class="rt-icons">
              <button
                type="button"
                class="rt-ico"
                disabled={!canMoveUp}
                title="Move Up (⌥↑)"
                onclick={() => moveSelected(-1)}
              >
                <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5">
                  <path d="M8 12.5v-9M4.5 7 8 3.5 11.5 7" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
              <button
                type="button"
                class="rt-ico"
                disabled={!canMoveDown}
                title="Move Down (⌥↓)"
                onclick={() => moveSelected(1)}
              >
                <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5">
                  <path d="M8 3.5v9M4.5 9 8 12.5 11.5 9" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
              <button
                type="button"
                class="rt-ico"
                title="Reset All Changes"
                onclick={resetAll}
              >
                <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.45">
                  <path d="M3.5 6.5A5 5 0 1 1 4.2 11M3.5 3.5v3h3" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
            </div>

            <div class="rt-actions">
              <button
                type="button"
                class="rt-btn"
                class:active={primaryItem?.action === "reword"}
                disabled={!primaryItem}
                title="Reword commit message (F2)"
                onclick={toggleReword}
              >
                Reword
              </button>

              <div class="squash-split">
                <button
                  type="button"
                  class="rt-btn sq-main"
                  class:active={primaryItem?.action === "squash" || primaryItem?.action === "fixup"}
                  disabled={!canSquashSelected}
                  title="Squash selected commit(s) into previous commit"
                  onclick={() => applySquash("squash")}
                >
                  Squash
                </button>
                <button
                  type="button"
                  class="rt-btn sq-caret"
                  disabled={!canSquashSelected}
                  aria-label="Squash or Fixup options"
                  onclick={(e) => {
                    e.stopPropagation();
                    squashMenuOpen = !squashMenuOpen;
                  }}
                >
                  <svg viewBox="0 0 12 12" width="9" height="9" fill="none" stroke="currentColor" stroke-width="1.6">
                    <path d="M3 4.5 6 7.5l3-3" stroke-linecap="round" stroke-linejoin="round" />
                  </svg>
                </button>

                {#if squashMenuOpen}
                  <div class="sq-menu" role="menu">
                    <button
                      type="button"
                      class="sq-item"
                      role="menuitem"
                      onclick={() => applySquash("squash")}
                    >
                      <span>Squash</span>
                      <span class="sq-hint">combine & edit message</span>
                    </button>
                    <button
                      type="button"
                      class="sq-item"
                      role="menuitem"
                      onclick={() => applySquash("fixup")}
                    >
                      <span>Fixup</span>
                      <span class="sq-hint">discard squashed message</span>
                    </button>
                  </div>
                {/if}
              </div>

              <button
                type="button"
                class="rt-btn"
                class:active={primaryItem?.action === "drop"}
                disabled={!primaryItem}
                title="Drop commit (⌫)"
                onclick={toggleDrop}
              >
                Drop
              </button>
            </div>
          </div>

          <!-- Commit list (oldest -> newest) -->
          <div class="commit-list">
            {#each draftItems as item, idx (item.hash)}
              {@const selected = isSelected(idx)}
              {@const isSquashed = item.action === "squash" || item.action === "fixup"}
              <button
                type="button"
                class="crow"
                class:selected
                class:dropped={item.action === "drop"}
                class:squashed={isSquashed}
                class:drag-over={dragOverIndex === idx && dragFromIndex !== idx}
                draggable="true"
                onclick={(e) => handleRowClick(e, idx)}
                ondblclick={() => {
                  selectedIndices = [idx];
                  anchorIndex = idx;
                  toggleReword();
                }}
                ondragstart={() => (dragFromIndex = idx)}
                ondragover={(e) => {
                  e.preventDefault();
                  dragOverIndex = idx;
                }}
                ondragleave={() => {
                  if (dragOverIndex === idx) dragOverIndex = null;
                }}
                ondrop={(e) => {
                  e.preventDefault();
                  if (dragFromIndex !== null) handleDropReorder(dragFromIndex, idx);
                  dragFromIndex = null;
                  dragOverIndex = null;
                }}
                ondragend={() => {
                  dragFromIndex = null;
                  dragOverIndex = null;
                }}
              >
                <!-- PyCharm vertical commit graph rail -->
                <span class="rail" aria-hidden="true">
                  <svg viewBox="0 0 18 24" width="18" height="24">
                    {#if idx > 0}
                      <line x1="9" y1="0" x2="9" y2="12" stroke="#5b6478" stroke-width="1.5" />
                    {/if}
                    {#if idx < draftItems.length - 1}
                      <line x1="9" y1="12" x2="9" y2="24" stroke="#5b6478" stroke-width="1.5" />
                    {/if}
                    {#if item.action === "reword"}
                      <circle cx="9" cy="12" r="3.4" fill="#d8ad5e" stroke="#1b1d22" stroke-width="1.2" />
                    {:else if isSquashed}
                      <circle cx="9" cy="12" r="3" fill="#a77ef2" stroke="#1b1d22" stroke-width="1.2" />
                    {:else if item.action === "drop"}
                      <circle cx="9" cy="12" r="2.8" fill="none" stroke="#de5d68" stroke-width="1.4" />
                    {:else}
                      <circle cx="9" cy="12" r="3" fill="#8f9bb3" stroke="#1b1d22" stroke-width="1.1" />
                    {/if}
                  </svg>
                </span>

                {#if isSquashed}
                  <span class="sq-indent">↳</span>
                {/if}

                <span class="csub">
                  {item.action === "reword"
                    ? (item.newMessage.split("\n")[0] || item.subject)
                    : item.subject}
                </span>

                {#if item.action !== "pick"}
                  <span class={`act-badge act-${item.action}`}>{item.action}</span>
                {/if}
              </button>
            {/each}
          </div>
        </div>

        <!-- Draggable Splitter -->
        <button
          type="button"
          class="splitter"
          aria-label="Resize rebase panes"
          onmousedown={startSplitDrag}
        ></button>

        <!-- RIGHT PANE: File Tree (top) + Full Commit Message / Reword Editor (bottom) -->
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
                <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.35">
                  <path d="M5.5 3.5 3 6l2.5 2.5M3 6h6.5M10.5 7.5 13 10l-2.5 2.5M13 10H6.5" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
            </div>
            <div class="tb-group">
              <button
                type="button"
                class="tb-btn"
                title="Expand All"
                onclick={() => triggerExpand("expand")}
              >
                <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.4">
                  <path d="M4.5 6.5 8 3l3.5 3.5M4.5 9.5 8 13l3.5-3.5" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
              <button
                type="button"
                class="tb-btn"
                title="Collapse All"
                onclick={() => triggerExpand("collapse")}
              >
                <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.4">
                  <path d="M4.5 3.5 8 7l3.5-3.5M4.5 12.5 8 9l3.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
              </button>
            </div>
          </div>

          <div class="files-scroll">
            {#if loadingHash && primaryItem?.hash === loadingHash}
              <div class="empty-right">Loading changed files...</div>
            {:else if activeFiles.length === 0}
              <div class="empty-right">No file changes in this commit</div>
            {:else}
              <CommitFileTree
                node={fileTree}
                activePath={selectedFilePath}
                {expandSignal}
                onSelectFile={(path) => (selectedFilePath = path)}
                onDoubleClickFile={(path) => void openDiffForFile(path)}
              />
            {/if}
          </div>

          <!-- Commit Message Preview / Inline Editor -->
          <div class="msg-pane">
            {#if primaryItem}
              <div class="msg-meta">
                <span class="m-hash">{primaryItem.shortHash}</span>
                <span>{primaryItem.author} · {primaryItem.relDate}</span>
                {#if isEditableMessage(primaryItem)}
                  <span class="m-edit-pill">
                    Editing {primaryItem.action === "squash" ? "squashed" : "reworded"} message
                  </span>
                {/if}
              </div>

              {#if isEditableMessage(primaryItem)}
                <textarea
                  bind:this={msgTextareaEl}
                  class="msg-editor"
                  value={primaryItem.newMessage}
                  oninput={(e) => updatePrimaryMessage((e.currentTarget as HTMLTextAreaElement).value)}
                  placeholder="Enter commit message..."
                ></textarea>
              {:else}
                <div class="msg-view">
                  {primaryItem.body || primaryItem.subject}
                </div>
              {/if}
            {/if}
          </div>
        </div>
      </div>

      <!-- Footer -->
      <div class="footer">
        <div class="foot-left">
          {#if validationError}
            <span class="err-text">{validationError}</span>
          {:else}
            <span class="hint">{summaryText} · Shift+Click to multi-select, drag or ⌥↑/↓ to reorder</span>
          {/if}
        </div>
        <div class="btns">
          <button type="button" class="btn cancel" onclick={() => ide.closeInteractiveRebase()}>
            Cancel
          </button>
          <button
            type="button"
            class="btn primary"
            disabled={!!validationError || ide.gitBusy}
            onclick={() => void runRebase()}
          >
            {ide.gitBusy ? "Rebasing..." : "Start Rebasing"}
          </button>
        </div>
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 6, 10, 0.58);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 155;
  }

  .modal {
    width: min(920px, 92vw);
    height: min(600px, 82vh);
    display: flex;
    flex-direction: column;
    background: #1e2025;
    border: 1px solid #353b48;
    border-radius: 8px;
    box-shadow: 0 26px 70px rgba(0, 0, 0, 0.78);
    overflow: hidden;
  }

  .header {
    height: 32px;
    padding: 0 10px;
    display: grid;
    grid-template-columns: 24px 1fr 24px;
    align-items: center;
    background: #24272e;
    border-bottom: 1px solid #303540;
    flex-shrink: 0;
  }

  .header h3 {
    margin: 0;
    text-align: center;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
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
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-primary);
  }

  .body {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
    background: #1b1d22;
  }

  /* Left Pane */
  .left-pane {
    min-width: 280px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    flex-shrink: 0;
  }

  .rebase-toolbar {
    height: 32px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    gap: 8px;
    background: #20232a;
    border-bottom: 1px solid #2c303b;
    flex-shrink: 0;
  }

  .rt-icons {
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }

  .rt-ico {
    width: 24px;
    height: 22px;
    border-radius: 4px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
  }

  .rt-ico:hover:not(:disabled) {
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-primary);
  }

  .rt-ico:disabled {
    opacity: 0.3;
    cursor: default;
  }

  .rt-actions {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .rt-btn {
    height: 22px;
    padding: 0 9px;
    border-radius: 4px;
    font-size: 11.5px;
    background: #292d36;
    border: 1px solid #3c4250;
    color: var(--text-primary);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .rt-btn:hover:not(:disabled) {
    background: #333844;
  }

  .rt-btn.active {
    background: #2e436e;
    border-color: #4b74c9;
    color: #ffffff;
  }

  .rt-btn:disabled {
    opacity: 0.35;
    cursor: default;
  }

  .squash-split {
    position: relative;
    display: inline-flex;
  }

  .sq-main {
    border-radius: 4px 0 0 4px;
    border-right: none;
  }

  .sq-caret {
    width: 20px;
    padding: 0;
    border-radius: 0 4px 4px 0;
  }

  .sq-menu {
    position: absolute;
    left: 0;
    top: calc(100% + 4px);
    min-width: 195px;
    padding: 4px;
    background: #23262e;
    border: 1px solid #3c4352;
    border-radius: 6px;
    box-shadow: 0 12px 28px rgba(0, 0, 0, 0.65);
    z-index: 170;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .sq-item {
    width: 100%;
    padding: 5px 8px;
    border-radius: 4px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    text-align: left;
    font-size: 12px;
    color: var(--text-primary);
  }

  .sq-item:hover {
    background: #2e436e;
    color: #ffffff;
  }

  .sq-hint {
    font-size: 10px;
    color: var(--text-muted);
  }

  .sq-item:hover .sq-hint {
    color: rgba(255, 255, 255, 0.72);
  }

  .commit-list {
    flex: 1;
    overflow-y: auto;
    padding: 3px 0;
  }

  .crow {
    width: 100%;
    height: 24px;
    padding: 0 8px 0 6px;
    display: flex;
    align-items: center;
    gap: 5px;
    text-align: left;
    border-top: 1px solid transparent;
  }

  .crow:hover {
    background: rgba(255, 255, 255, 0.04);
  }

  .crow.selected {
    background: #2e436e;
  }

  .crow.drag-over {
    border-top-color: #6b9eff;
  }

  .crow.dropped {
    opacity: 0.45;
  }

  .crow.dropped .csub {
    text-decoration: line-through;
  }

  .rail {
    width: 18px;
    height: 24px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .sq-indent {
    font-size: 11px;
    color: #a77ef2;
    margin-left: 2px;
    flex-shrink: 0;
  }

  .csub {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: #d8dde8;
  }

  .crow.selected .csub {
    color: #ffffff;
  }

  .act-badge {
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 600;
    padding: 0 5px;
    height: 16px;
    line-height: 16px;
    border-radius: 3px;
    text-transform: lowercase;
    flex-shrink: 0;
  }

  .act-reword {
    background: rgba(216, 173, 94, 0.2);
    color: #e6bf70;
  }

  .act-squash,
  .act-fixup {
    background: rgba(167, 126, 242, 0.22);
    color: #c7a8ff;
  }

  .act-drop {
    background: rgba(222, 93, 104, 0.22);
    color: #f08992;
  }

  /* Splitter */
  .splitter {
    width: 4px;
    flex-shrink: 0;
    background: #2b2f3a;
    border-left: 1px solid #1b1d22;
    border-right: 1px solid #1b1d22;
    cursor: col-resize;
  }

  .splitter:hover {
    background: var(--accent);
  }

  /* Right Pane */
  .right-pane {
    flex: 1;
    min-width: 240px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .files-toolbar {
    height: 32px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: #20232a;
    border-bottom: 1px solid #2c303b;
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
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-primary);
  }

  .tb-btn:disabled {
    opacity: 0.32;
    cursor: default;
  }

  .files-scroll {
    flex: 1;
    min-height: 120px;
    overflow-y: auto;
    padding: 4px 0;
  }

  .empty-right {
    padding: 20px 12px;
    text-align: center;
    font-size: 12px;
    color: var(--text-muted);
  }

  /* Bottom-right Commit Message Pane */
  .msg-pane {
    height: 175px;
    flex-shrink: 0;
    display: flex;
    flex-direction: column;
    border-top: 1px solid #2e333f;
    background: #17191e;
  }

  .msg-meta {
    height: 24px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 10.5px;
    color: var(--text-muted);
    border-bottom: 1px solid rgba(255, 255, 255, 0.04);
    flex-shrink: 0;
  }

  .m-hash {
    font-family: var(--font-mono);
    color: #6b9eff;
  }

  .m-edit-pill {
    margin-left: auto;
    font-size: 10px;
    padding: 0 5px;
    border-radius: 3px;
    background: rgba(216, 173, 94, 0.16);
    color: #e6bf70;
  }

  .msg-view {
    flex: 1;
    overflow-y: auto;
    padding: 8px 10px;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.5;
    color: #d4dae6;
    white-space: pre-wrap;
    word-break: break-word;
    user-select: text;
  }

  .msg-editor {
    flex: 1;
    width: 100%;
    padding: 8px 10px;
    background: #13151a;
    border: none;
    outline: none;
    resize: none;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.5;
    color: #ffffff;
    user-select: text;
  }

  /* Footer */
  .footer {
    height: 44px;
    padding: 0 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    background: #23262d;
    border-top: 1px solid #303540;
    flex-shrink: 0;
  }

  .foot-left {
    min-width: 0;
    overflow: hidden;
  }

  .hint {
    font-size: 11px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .err-text {
    font-size: 11.5px;
    color: #f07b85;
  }

  .btns {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-shrink: 0;
  }

  .btn {
    height: 27px;
    padding: 0 14px;
    border-radius: 4px;
    font-size: 12px;
  }

  .btn.cancel {
    background: #2b2f38;
    border: 1px solid #3e4554;
    color: var(--text-primary);
  }

  .btn.cancel:hover {
    background: #343945;
  }

  .btn.primary {
    background: #366bd6;
    color: #ffffff;
    font-weight: 500;
  }

  .btn.primary:hover:not(:disabled) {
    background: #4278e6;
  }

  .btn:disabled {
    opacity: 0.45;
    cursor: default;
  }
</style>
