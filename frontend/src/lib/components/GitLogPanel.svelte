<script lang="ts">
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import CommitFileTree, { type FileTreeGroup } from "./CommitFileTree.svelte";
  import type {
    BranchInfo,
    CommitEntry,
    CommitFileChange,
  } from "../../../bindings/scarp/internal/git/models";

  const LANE_COLORS = [
    "#4e8ef7",
    "#4fb878",
    "#d89a4a",
    "#a77ef2",
    "#5cb9c9",
    "#de5d68",
    "#c9b065",
    "#8da0c4",
  ];

  const ROW_H = 25;
  const LANE_W = 14;
  const PAD_X = 10;

  let localBranches = $derived(ide.gitBranches.filter((b) => !b.isRemote));
  let remoteBranches = $derived(ide.gitBranches.filter((b) => b.isRemote));
  let currentBranch = $derived(ide.gitStatus?.branch || "HEAD");
  let headHash = $derived(ide.gitStatus?.headHash || "");
  let activeFilter = $derived(ide.activeProject?.gitLogBranchFilter ?? "ALL");
  let detail = $derived(ide.activeProject?.selectedCommitDetail ?? null);
  let selectedHash = $derived(ide.activeProject?.selectedCommitHash ?? null);

  let searchInput = $state("");
  let searchRegex = $state(false);
  let searchCase = $state(false);
  let fileTreeMode = $state<"tree" | "flat">("tree");
  let searchTimer: ReturnType<typeof setTimeout> | null = null;

  // Context menu state
  let ctxMenu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  // Clean inline prompt modal state (replaces window.prompt)
  let promptModal = $state<{
    title: string;
    placeholder: string;
    initialValue: string;
    submitLabel: string;
    onSubmit: (value: string) => void;
  } | null>(null);
  let promptValue = $state("");
  let promptInputEl: HTMLInputElement | undefined = $state();

  function openPrompt(opts: {
    title: string;
    placeholder: string;
    initialValue?: string;
    submitLabel?: string;
    onSubmit: (val: string) => void;
  }) {
    promptValue = opts.initialValue ?? "";
    promptModal = {
      title: opts.title,
      placeholder: opts.placeholder,
      initialValue: opts.initialValue ?? "",
      submitLabel: opts.submitLabel ?? "Confirm",
      onSubmit: opts.onSubmit,
    };
    tick().then(() => {
      promptInputEl?.focus();
      promptInputEl?.select();
    });
  }

  function submitPrompt() {
    if (!promptModal) return;
    const val = promptValue.trim();
    const cb = promptModal.onSubmit;
    promptModal = null;
    if (val) cb(val);
  }

  function onSearchInput() {
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      void ide.setGitLogFilter(activeFilter, searchInput, searchRegex, searchCase);
    }, 200);
  }

  function toggleRegex() {
    searchRegex = !searchRegex;
    void ide.setGitLogFilter(activeFilter, searchInput, searchRegex, searchCase);
  }

  function toggleCase() {
    searchCase = !searchCase;
    void ide.setGitLogFilter(activeFilter, searchInput, searchRegex, searchCase);
  }

  function laneX(lane: number): number {
    return PAD_X + lane * LANE_W;
  }

  function laneColor(idx: number): string {
    return LANE_COLORS[Math.abs(idx) % LANE_COLORS.length];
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

  function copyHash(hash: string) {
    void navigator.clipboard?.writeText(hash);
    ide.notify(`Copied ${hash.slice(0, 8)}`);
  }

  // Build PyCharm-style compressed directory tree for changed files
  function buildFileTree(files: CommitFileChange[]): FileTreeGroup {
    interface RawNode {
      name: string;
      key: string;
      dirs: Map<string, RawNode>;
      files: CommitFileChange[];
    }
    const root: RawNode = { name: "", key: "", dirs: new Map(), files: [] };

    for (const f of files) {
      const parts = f.path.split("/");
      let cur = root;
      let prefix = "";
      for (let i = 0; i < parts.length - 1; i++) {
        const seg = parts[i];
        prefix = prefix ? `${prefix}/${seg}` : seg;
        let child = cur.dirs.get(seg);
        if (!child) {
          child = { name: seg, key: prefix, dirs: new Map(), files: [] };
          cur.dirs.set(seg, child);
        }
        cur = child;
      }
      cur.files.push(f);
    }

    // Compress single-child folder chains (like PyCharm's `fem.backend/src` -> `common/i18n/catalog`)
    function finalize(node: RawNode): FileTreeGroup {
      let name = node.name;
      let key = node.key;
      let cur = node;

      while (name !== "" && cur.files.length === 0 && cur.dirs.size === 1) {
        const only = Array.from(cur.dirs.values())[0];
        name = `${name}/${only.name}`;
        key = only.key;
        cur = only;
      }

      const dirs = Array.from(cur.dirs.values())
        .map(finalize)
        .sort((a, b) => a.name.localeCompare(b.name));
      const sortedFiles = [...cur.files].sort((a, b) => a.path.localeCompare(b.path));
      const totalFiles =
        sortedFiles.length + dirs.reduce((acc, d) => acc + d.totalFiles, 0);

      return { key, name, dirs, files: sortedFiles, totalFiles };
    }

    return finalize(root);
  }

  let rightPaneFiles = $derived<CommitFileChange[]>(
    ide.compareView ? ide.compareView.files : (detail?.files ?? [])
  );
  let rightPaneTree = $derived<FileTreeGroup>(buildFileTree(rightPaneFiles));

  function openRightFileDiff(relPath: string) {
    if (ide.compareView) {
      void ide.openRefWorkingDiff(ide.compareView.ref, relPath);
    } else if (detail) {
      void ide.openCommitDiff(detail.hash, relPath);
    }
  }

  // ---- PyCharm-style Right-Click Context Menus ----

  function openBranchMenu(e: MouseEvent, b: BranchInfo) {
    e.preventDefault();
    e.stopPropagation();

    const items: ContextMenuItem[] = [];
    if (!b.isCurrent) {
      items.push({
        label: `Checkout '${b.name}'`,
        action: () => void ide.checkoutBranch(b.name),
      });
    }
    items.push({
      label: `New Branch from '${b.name}'...`,
      action: () =>
        openPrompt({
          title: `New Branch from '${b.name}'`,
          placeholder: "feat/my-branch",
          submitLabel: "Create & Checkout",
          onSubmit: (name) => void ide.createBranch(name, true, b.name),
        }),
    });
    if (!b.isCurrent) {
      items.push({
        label: `Rebase '${currentBranch}' onto '${b.name}'`,
        action: () => void ide.rebaseOnto(b.name),
      });
      if (!b.isRemote) {
        items.push({
          label: `Checkout and Rebase onto '${currentBranch}'`,
          action: () => void ide.checkoutAndRebase(b.name, currentBranch),
        });
      } else {
        items.push({
          label: `Pull into '${currentBranch}' using Rebase`,
          action: () => void ide.pullRebase(b.name),
        });
      }
      items.push({
        label: `Merge '${b.name}' into '${currentBranch}'`,
        action: () => void ide.mergeBranch(b.name),
      });
    }
    items.push({
      label: "Show Diff with Working Tree",
      action: () => void ide.compareRefWithLocal(b.name, b.name),
    });

    items.push({ divider: true });

    if (b.isCurrent) {
      items.push({
        label: "Update (Pull --rebase)",
        shortcut: "⌘T",
        action: () => void ide.pullRebase(),
      });
      items.push({
        label: "Update (Pull --merge)",
        action: () => void ide.pullRepo(),
      });
    }
    if (!b.isRemote) {
      items.push({
        label: "Push...",
        shortcut: "⇧⌘K",
        action: () => void ide.openPushDialog(b.name),
      });
      items.push({ divider: true });
      items.push({
        label: "Rename...",
        shortcut: "F2",
        action: () =>
          openPrompt({
            title: `Rename Branch '${b.name}'`,
            placeholder: "New branch name",
            initialValue: b.name,
            submitLabel: "Rename",
            onSubmit: (newName) => void ide.renameBranch(b.name, newName),
          }),
      });
      if (!b.isCurrent) {
        items.push({
          label: "Delete Branch",
          danger: true,
          action: () => void ide.deleteBranch(b.name, false),
        });
        items.push({
          label: "Force Delete (-D)",
          danger: true,
          action: () => void ide.deleteBranch(b.name, true),
        });
      }
    }

    ctxMenu = { x: e.clientX, y: e.clientY, items };
  }

  function openCommitMenu(e: MouseEvent, commit: CommitEntry) {
    e.preventDefault();
    e.stopPropagation();
    void ide.selectCommit(commit.hash);

    const isHead = !!headHash && (headHash === commit.hash || headHash.startsWith(commit.shortHash));

    const items: ContextMenuItem[] = [
      {
        label: "Copy Revision Number",
        shortcut: "⌥⌘C",
        action: () => copyHash(commit.hash),
      },
      {
        label: "Cherry-Pick",
        action: () => void ide.cherryPickCommit(commit.hash),
      },
      { divider: true },
      {
        label: "Checkout Revision",
        action: () => void ide.checkoutRevision(commit.hash),
      },
      {
        label: "Compare with Local",
        action: () => void ide.compareRefWithLocal(commit.hash, commit.shortHash),
      },
      { divider: true },
      {
        label: "Reset Current Branch (Soft)",
        action: () => void ide.resetBranch(commit.hash, "soft"),
      },
      {
        label: "Reset Current Branch (Mixed)",
        action: () => void ide.resetBranch(commit.hash, "mixed"),
      },
      {
        label: "Reset Current Branch (Hard)",
        danger: true,
        action: () => void ide.resetBranch(commit.hash, "hard"),
      },
      {
        label: "Revert Commit",
        action: () => void ide.revertCommit(commit.hash),
      },
      {
        label: "Undo Commit...",
        disabled: !isHead,
        action: () => void ide.undoLastCommit(),
      },
      { divider: true },
      {
        label: "Edit Commit Message...",
        shortcut: "F2",
        action: () =>
          openPrompt({
            title: `Edit Commit Message (${commit.shortHash})`,
            placeholder: "New commit message",
            initialValue: commit.subject,
            submitLabel: "Save Message",
            onSubmit: (msg) => void ide.rewordCommit(commit.hash, msg),
          }),
      },
      {
        label: "Drop Commit",
        danger: true,
        action: () => void ide.dropCommit(commit.hash),
      },
      {
        label: `Rebase '${currentBranch}' onto ${commit.shortHash}`,
        disabled: isHead,
        action: () => void ide.rebaseOnto(commit.hash),
      },
      {
        label: "Interactively Rebase from Here...",
        action: () => void ide.openInteractiveRebase(commit.hash, commit.shortHash),
      },
      {
        label: "Push All up to Here...",
        disabled: !commit.unpushed,
        action: () => void ide.pushUpToCommit(commit.hash),
      },
      { divider: true },
      {
        label: "New Branch...",
        action: () =>
          openPrompt({
            title: `New Branch from ${commit.shortHash}`,
            placeholder: "feat/new-branch",
            submitLabel: "Create & Checkout",
            onSubmit: (name) => void ide.createBranch(name, true, commit.hash),
          }),
      },
      {
        label: "New Tag...",
        action: () =>
          openPrompt({
            title: `New Tag on ${commit.shortHash}`,
            placeholder: "v0.1.0",
            submitLabel: "Create Tag",
            onSubmit: (tag) => void ide.createTag(tag, commit.hash),
          }),
      },
    ];

    ctxMenu = { x: e.clientX, y: e.clientY, items };
  }
</script>

{#if !ide.gitStatus?.isRepo}
  <div class="no-repo">Open a Git repository to inspect branches, commit graph, and history.</div>
{:else}
  <div class="git-log-3pane">
    <!-- Pane 1: Branches, Tags & Stashes -->
    <div class="branches-pane">
      <div class="sub-hdr">
        <span>Branches</span>
        <div class="hdr-btns">
          <button
            type="button"
            class="mini-btn"
            title="New Branch"
            onclick={() =>
              openPrompt({
                title: `New Branch from '${currentBranch}'`,
                placeholder: "feat/my-branch",
                submitLabel: "Create & Checkout",
                onSubmit: (name) => void ide.createBranch(name, true),
              })}
          >
            +
          </button>
          <button
            type="button"
            class="mini-btn"
            title="Push Commits (Cmd+Shift+K)"
            onclick={() => void ide.openPushDialog()}
          >
            ↑
          </button>
        </div>
      </div>

      <div class="pane-scroll">
        <button
          type="button"
          class="b-row"
          class:active={activeFilter === "HEAD"}
          onclick={() => void ide.setGitLogFilter("HEAD")}
        >
          <span class="b-name">HEAD (Current Branch)</span>
        </button>

        <button
          type="button"
          class="b-row"
          class:active={activeFilter === "ALL"}
          onclick={() => void ide.setGitLogFilter("ALL")}
        >
          <span class="b-name">All Branches</span>
        </button>

        <div class="sec-label">Local ({localBranches.length})</div>
        {#each localBranches as b (b.fullName)}
          <div
            class="b-row"
            class:active={activeFilter === b.name}
            role="button"
            tabindex="0"
            title={b.isCurrent
              ? `${b.name} (current)${b.upstream ? ` -> ${b.upstream}` : ""}`
              : b.mergedIntoHead
                ? `${b.name} · merged into ${currentBranch} (right-click for actions)`
                : `${b.name} · ${b.aheadOfHead} unmerged commit(s) not in ${currentBranch} (right-click for actions)`}
            onclick={() => void ide.setGitLogFilter(b.name)}
            ondblclick={() => {
              if (!b.isCurrent) void ide.checkoutBranch(b.name);
            }}
            oncontextmenu={(e) => openBranchMenu(e, b)}
            onkeydown={(e) => {
              if (e.key === "Enter") void ide.setGitLogFilter(b.name);
            }}
          >
            <span class="b-icon" class:current={b.isCurrent}>
              {b.isCurrent ? "◆" : "⑂"}
            </span>
            <span class="b-name" class:current={b.isCurrent}>{b.name}</span>

            <span class="b-badges">
              {#if b.ahead > 0}
                <span class="trk out" title={`${b.ahead} unpushed commit(s) to ${b.upstream}`}>↗{b.ahead}</span>
              {/if}
              {#if b.behind > 0}
                <span class="trk in" title={`${b.behind} incoming commit(s) from ${b.upstream}`}>↙{b.behind}</span>
              {/if}
              {#if !b.isCurrent}
                {#if b.mergedIntoHead}
                  <span class="m-badge merged" title={`Merged into ${currentBranch}`}>✓</span>
                {:else if b.aheadOfHead > 0}
                  <span class="m-badge unmerged" title={`${b.aheadOfHead} commit(s) not merged into ${currentBranch}`}>
                    +{b.aheadOfHead}
                  </span>
                {/if}
              {/if}
            </span>
          </div>
        {/each}

        {#if remoteBranches.length > 0}
          <div class="sec-label">Remote ({remoteBranches.length})</div>
          {#each remoteBranches as b (b.fullName)}
            <div
              class="b-row"
              class:active={activeFilter === b.name}
              role="button"
              tabindex="0"
              onclick={() => void ide.setGitLogFilter(b.name)}
              oncontextmenu={(e) => openBranchMenu(e, b)}
              onkeydown={(e) => {
                if (e.key === "Enter") void ide.setGitLogFilter(b.name);
              }}
            >
              <span class="b-icon remote">⑂</span>
              <span class="b-name remote">{b.name}</span>
            </div>
          {/each}
        {/if}

        {#if ide.gitTags.length > 0}
          <div class="sec-label">Tags ({ide.gitTags.length})</div>
          {#each ide.gitTags as tag (tag.name)}
            <button
              type="button"
              class="b-row"
              class:active={activeFilter === tag.name}
              title={`${tag.name} (${tag.hash}) · ${tag.relDate}`}
              onclick={() => void ide.setGitLogFilter(tag.name)}
            >
              <span class="b-icon tag">⛊</span>
              <span class="b-name">{tag.name}</span>
            </button>
          {/each}
        {/if}

        {#if ide.gitStashes.length > 0}
          <div class="sec-label">Stashes ({ide.gitStashes.length})</div>
          {#each ide.gitStashes as st (st.ref)}
            <div class="b-row stash-row" title={st.message}>
              <span class="b-name">{st.message}</span>
              <div class="b-acts">
                <button type="button" class="bact" title="Pop stash" onclick={() => void ide.stashPop(st.ref)}>
                  Pop
                </button>
                <button type="button" class="bact" title="Drop stash" onclick={() => void ide.stashDrop(st.ref)}>
                  ×
                </button>
              </div>
            </div>
          {/each}
        {/if}
      </div>
    </div>

    <!-- Pane 2: Commit Graph & List (with PyCharm Unpushed Tint & ПКМ) -->
    <div class="graph-pane">
      <div class="graph-toolbar">
        <div class="log-search-box">
          <svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.5">
            <circle cx="7" cy="7" r="4.5" />
            <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
          </svg>
          <input
            bind:value={searchInput}
            oninput={onSearchInput}
            placeholder="Text or hash"
            class="log-search"
          />
          <button
            type="button"
            class="sflag"
            class:active={searchRegex}
            title="Regex"
            onclick={toggleRegex}
          >
            .*
          </button>
          <button
            type="button"
            class="sflag"
            class:active={searchCase}
            title="Match Case"
            onclick={toggleCase}
          >
            Cc
          </button>
        </div>
        <span class="filter-pill">{activeFilter === "ALL" ? "All" : activeFilter}</span>
        <button
          type="button"
          class="mini-btn"
          title="Push Commits... (Cmd+Shift+K)"
          onclick={() => void ide.openPushDialog()}
        >
          ↑
        </button>
        <button type="button" class="mini-btn" title="Refresh Log" onclick={() => void ide.refreshGit()}>
          ↻
        </button>
      </div>

      <div class="pane-scroll">
        {#if ide.gitLog.length === 0}
          <div class="empty-pane">No commits found.</div>
        {:else}
          {#each ide.gitLog as commit (commit.hash)}
            {@const graphW = Math.max(28, (commit.maxLanes + 1) * LANE_W + PAD_X)}
            <div
              class="commit-row"
              class:unpushed={commit.unpushed}
              class:selected={selectedHash === commit.hash}
              style:height={`${ROW_H}px`}
              role="button"
              tabindex="0"
              onclick={() => void ide.selectCommit(commit.hash)}
              oncontextmenu={(e) => openCommitMenu(e, commit)}
              onkeydown={(e) => {
                if (e.key === "Enter") void ide.selectCommit(commit.hash);
              }}
            >
              <svg class="graph-svg" width={graphW} height={ROW_H} aria-hidden="true">
                {#each commit.edges as edge}
                  {@const x1 = laneX(edge.fromLane)}
                  {@const x2 = laneX(edge.toLane)}
                  {@const yMid = ROW_H / 2}
                  {#if edge.fromLane === edge.toLane}
                    <line
                      x1={x1}
                      y1={edge.fromLane === commit.lane ? yMid : 0}
                      x2={x2}
                      y2={ROW_H}
                      stroke={laneColor(edge.colorIdx)}
                      stroke-width="1.7"
                    />
                  {:else}
                    <path
                      d={`M ${x1} ${yMid} C ${x1} ${ROW_H}, ${x2} ${yMid}, ${x2} ${ROW_H}`}
                      fill="none"
                      stroke={laneColor(edge.colorIdx)}
                      stroke-width="1.7"
                    />
                  {/if}
                {/each}
                {#if commit.hasIncoming}
                  <line
                    x1={laneX(commit.lane)}
                    y1={0}
                    x2={laneX(commit.lane)}
                    y2={ROW_H / 2}
                    stroke={laneColor(commit.colorIdx)}
                    stroke-width="1.7"
                  />
                {/if}
                {#if commit.isHead}
                  <!-- PyCharm bullseye double-ring node for HEAD commit -->
                  <circle
                    cx={laneX(commit.lane)}
                    cy={ROW_H / 2}
                    r="5.2"
                    fill="#14161a"
                    stroke={laneColor(commit.colorIdx)}
                    stroke-width="1.6"
                  />
                  <circle
                    cx={laneX(commit.lane)}
                    cy={ROW_H / 2}
                    r="2.4"
                    fill={laneColor(commit.colorIdx)}
                  />
                {:else}
                  <circle
                    cx={laneX(commit.lane)}
                    cy={ROW_H / 2}
                    r="3.4"
                    fill={laneColor(commit.colorIdx)}
                    stroke="#0e1013"
                    stroke-width="1.1"
                  />
                {/if}
              </svg>

              <span class="c-subject">{commit.subject}</span>

              {#if (commit.refs ?? []).length > 0}
                <div class="c-refs">
                  {#each commit.refs ?? [] as ref}
                    <span
                      class="ref-tag"
                      class:head={ref.kind === "head"}
                      class:remote={ref.kind === "remote"}
                      class:tag={ref.kind === "tag"}
                    >
                      {ref.name}
                    </span>
                  {/each}
                </div>
              {/if}

              <span class="c-author">{commit.author}</span>
              <span class="c-date">{commit.relDate}</span>
            </div>
          {/each}
        {/if}
      </div>
    </div>

    <!-- Pane 3: PyCharm layout — Changed Files Tree on TOP, Full Commit Message on BOTTOM -->
    <div class="detail-pane">
      <div class="sub-hdr">
        {#if ide.compareView}
          <span class="cmp-title">Diff: {ide.compareView.label} ↔ Local ({rightPaneFiles.length})</span>
        {:else}
          <span>Changed Files ({rightPaneFiles.length})</span>
        {/if}
        <div class="hdr-btns">
          <button
            type="button"
            class="view-toggle"
            title={fileTreeMode === "tree" ? "Switch to Flat List" : "Switch to Directory Tree"}
            onclick={() => (fileTreeMode = fileTreeMode === "tree" ? "flat" : "tree")}
          >
            {fileTreeMode === "tree" ? "Tree" : "Flat"}
          </button>
        </div>
      </div>

      <div class="files-scroll">
        {#if rightPaneFiles.length === 0}
          <div class="empty-pane">
            {ide.compareView ? "No differences with working tree." : "Select a commit to inspect files."}
          </div>
        {:else if fileTreeMode === "tree"}
          <CommitFileTree
            node={rightPaneTree}
            activePath={ide.activeDiff?.relPath ?? null}
            onSelectFile={openRightFileDiff}
          />
        {:else}
          {#each rightPaneFiles as f (f.path)}
            <button
              type="button"
              class="df-row"
              class:active={ide.activeDiff?.relPath === f.path}
              onclick={() => openRightFileDiff(f.path)}
              title={f.path}
            >
              <span class="df-st" style:color={fileStatusColor(f.status)}>{f.status}</span>
              <span class="df-path">{f.path}</span>
              {#if f.additions > 0 || f.deletions > 0}
                <span class="df-stat">
                  {#if f.additions > 0}<span class="add">+{f.additions}</span>{/if}
                  {#if f.deletions > 0}<span class="del">-{f.deletions}</span>{/if}
                </span>
              {/if}
            </button>
          {/each}
        {/if}
      </div>

      {#if detail && !ide.compareView}
        <div class="commit-footer">
          <div class="d-subject">{detail.subject}</div>
          {#if detail.body}
            <pre class="d-body">{detail.body}</pre>
          {/if}
          <div class="d-info">
            <span>{detail.author}</span>
            <span>·</span>
            <span>{detail.relDate}</span>
            <button
              type="button"
              class="hash-btn"
              title="Copy full commit hash"
              onclick={() => copyHash(detail.hash)}
            >
              {detail.shortHash}
            </button>
          </div>
        </div>
      {/if}
    </div>
  </div>
{/if}

{#if ctxMenu}
  <ContextMenu
    x={ctxMenu.x}
    y={ctxMenu.y}
    items={ctxMenu.items}
    onClose={() => (ctxMenu = null)}
  />
{/if}

{#if promptModal}
  <div class="pm-backdrop" role="presentation" onclick={() => (promptModal = null)}>
    <div
      class="pm-modal"
      role="dialog"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") promptModal = null;
      }}
    >
      <div class="pm-title">{promptModal.title}</div>
      <input
        bind:this={promptInputEl}
        bind:value={promptValue}
        placeholder={promptModal.placeholder}
        onkeydown={(e) => {
          if (e.key === "Enter") submitPrompt();
          if (e.key === "Escape") promptModal = null;
        }}
      />
      <div class="pm-btns">
        <button type="button" class="pm-btn" onclick={() => (promptModal = null)}>Cancel</button>
        <button type="button" class="pm-btn primary" onclick={submitPrompt}>{promptModal.submitLabel}</button>
      </div>
    </div>
  </div>
{/if}

<style>
  .no-repo {
    padding: 16px;
    color: var(--text-muted);
    font-size: 12px;
  }

  .git-log-3pane {
    height: 100%;
    display: grid;
    grid-template-columns: 215px 1fr 300px;
    overflow: hidden;
  }

  .branches-pane,
  .graph-pane,
  .detail-pane {
    min-width: 0;
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .branches-pane {
    border-right: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .graph-pane {
    border-right: 1px solid var(--border-subtle);
    background: var(--bg-editor);
  }

  .detail-pane {
    background: var(--bg-surface);
  }

  .sub-hdr,
  .graph-toolbar {
    height: 27px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    font-size: 10.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .cmp-title {
    color: var(--accent);
    text-transform: none;
    letter-spacing: normal;
    font-family: var(--font-mono);
    font-size: 10.5px;
  }

  .hdr-btns {
    display: inline-flex;
    align-items: center;
    gap: 3px;
  }

  .mini-btn {
    width: 20px;
    height: 20px;
    border-radius: 2px;
    font-size: 13px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .mini-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .view-toggle {
    height: 18px;
    padding: 0 6px;
    border-radius: 2px;
    font-size: 10px;
    text-transform: none;
    letter-spacing: normal;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .view-toggle:hover {
    color: var(--text-primary);
    border-color: var(--border-strong);
  }

  .pane-scroll,
  .files-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }

  .sec-label {
    padding: 7px 8px 3px;
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-muted);
  }

  .b-row {
    width: 100%;
    height: 23px;
    padding: 0 7px 0 8px;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11.5px;
    color: var(--text-secondary);
    cursor: pointer;
    text-align: left;
  }

  .b-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .b-row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .b-icon {
    width: 11px;
    font-size: 9px;
    color: var(--text-muted);
    flex-shrink: 0;
    text-align: center;
  }

  .b-icon.current {
    color: var(--yellow);
  }

  .b-icon.tag {
    color: var(--yellow);
  }

  .b-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .b-name.current {
    color: var(--text-primary);
    font-weight: 600;
  }

  .b-name.remote {
    color: var(--text-muted);
  }

  .b-badges {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
    font-family: var(--font-mono);
    font-size: 10px;
  }

  .trk.out {
    color: var(--green);
    font-weight: 600;
  }

  .trk.in {
    color: var(--blue);
    font-weight: 600;
  }

  .m-badge.merged {
    color: var(--text-muted);
    opacity: 0.7;
  }

  .m-badge.unmerged {
    color: var(--dirty);
    background: rgba(216, 154, 74, 0.14);
    padding: 0 4px;
    border-radius: 2px;
    line-height: 1.4;
  }

  .b-acts {
    display: none;
    gap: 2px;
    flex-shrink: 0;
  }

  .b-row:hover .b-acts {
    display: inline-flex;
  }

  .bact {
    padding: 0 4px;
    height: 17px;
    border-radius: 2px;
    font-size: 10px;
    color: var(--text-muted);
  }

  .bact:hover {
    background: rgba(255, 255, 255, 0.1);
    color: var(--text-primary);
  }

  .log-search-box {
    flex: 1;
    height: 21px;
    padding: 0 4px 0 6px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    border-radius: 3px;
    display: flex;
    align-items: center;
    gap: 5px;
    color: var(--text-muted);
  }

  .log-search-box:focus-within {
    border-color: var(--accent);
  }

  .log-search {
    flex: 1;
    min-width: 0;
    height: 100%;
    padding: 0;
    background: transparent;
    border: none;
    font-size: 11.5px;
    text-transform: none;
    letter-spacing: normal;
    font-weight: 400;
    color: var(--text-primary);
    outline: none;
    user-select: text;
  }

  .sflag {
    height: 16px;
    padding: 0 4px;
    border-radius: 2px;
    font-family: var(--font-mono);
    font-size: 10px;
    text-transform: none;
    letter-spacing: normal;
    color: var(--text-muted);
  }

  .sflag:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .sflag.active {
    background: var(--accent-soft);
    color: var(--accent);
  }

  .filter-pill {
    font-family: var(--font-mono);
    font-size: 10px;
    text-transform: none;
    letter-spacing: normal;
    padding: 1px 5px;
    border-radius: 2px;
    background: var(--bg-elevated);
    color: var(--text-secondary);
  }

  .commit-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding-right: 10px;
    cursor: pointer;
    border-bottom: 1px solid rgba(255, 255, 255, 0.02);
    border-left: 2px solid transparent;
  }

  /* PyCharm-style dark steel-blue highlight for unpushed commits */
  .commit-row.unpushed {
    background: #1c2433;
  }

  .commit-row:hover {
    background: var(--bg-hover);
  }

  .commit-row.unpushed:hover {
    background: #232d40;
  }

  .commit-row.selected {
    background: #293954;
  }

  .graph-svg {
    flex-shrink: 0;
    display: block;
  }

  .c-subject {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-primary);
  }

  .c-refs {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }

  .ref-tag {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 0 5px;
    height: 16px;
    line-height: 16px;
    border-radius: 2px;
    background: rgba(78, 142, 247, 0.16);
    color: #8ab4f8;
    border: 1px solid rgba(78, 142, 247, 0.34);
  }

  .ref-tag.head {
    background: rgba(216, 173, 94, 0.2);
    color: var(--yellow);
    border-color: rgba(216, 173, 94, 0.45);
    font-weight: 600;
  }

  .ref-tag.remote {
    background: rgba(167, 126, 242, 0.14);
    color: #be9cf2;
    border-color: rgba(167, 126, 242, 0.32);
  }

  .ref-tag.tag {
    background: rgba(92, 185, 201, 0.14);
    color: #76c4d1;
    border-color: rgba(92, 185, 201, 0.32);
  }

  .c-author {
    font-size: 11px;
    color: var(--text-muted);
    max-width: 104px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .c-date {
    font-size: 10.5px;
    color: var(--text-muted);
    width: 84px;
    text-align: right;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    flex-shrink: 0;
  }

  .commit-footer {
    border-top: 1px solid var(--border-subtle);
    background: var(--bg-bar);
    padding: 8px 10px;
    max-height: 42%;
    overflow-y: auto;
    flex-shrink: 0;
  }

  .d-subject {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-primary);
    line-height: 1.4;
    user-select: text;
  }

  .d-body {
    margin: 5px 0 0;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    white-space: pre-wrap;
    user-select: text;
  }

  .d-info {
    margin-top: 6px;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .hash-btn {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent);
    padding: 0 4px;
    border-radius: 2px;
  }

  .hash-btn:hover {
    background: var(--accent-soft);
  }

  .df-row {
    width: 100%;
    height: 22px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    gap: 7px;
    text-align: left;
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .df-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .df-row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .df-st {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
    width: 11px;
    flex-shrink: 0;
  }

  .df-path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .df-stat {
    display: inline-flex;
    gap: 4px;
    font-family: var(--font-mono);
    font-size: 10px;
    flex-shrink: 0;
  }

  .df-stat .add {
    color: var(--green);
  }

  .df-stat .del {
    color: var(--red);
  }

  .empty-pane {
    padding: 14px 10px;
    color: var(--text-muted);
    font-size: 11.5px;
  }

  /* Clean inline prompt modal */
  .pm-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 6, 10, 0.58);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 220;
  }

  .pm-modal {
    width: min(420px, 90vw);
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    box-shadow: 0 18px 46px rgba(0, 0, 0, 0.65);
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .pm-title {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .pm-modal input {
    height: 28px;
    padding: 0 8px;
    background: var(--bg-editor);
    border: 1px solid var(--border-strong);
    border-radius: 3px;
    font-size: 12px;
    color: var(--text-primary);
    outline: none;
    user-select: text;
  }

  .pm-modal input:focus {
    border-color: var(--accent);
  }

  .pm-btns {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
  }

  .pm-btn {
    height: 25px;
    padding: 0 11px;
    border-radius: 3px;
    font-size: 11.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .pm-btn.primary {
    background: var(--accent);
    border-color: transparent;
    color: #0b0e14;
    font-weight: 600;
  }
</style>
