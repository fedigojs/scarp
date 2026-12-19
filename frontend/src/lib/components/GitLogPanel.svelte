<script lang="ts">
  import { keys } from "../ui/keys";
  import { UPDATE_STRATEGIES, strategyLabel, updateStrategy } from "../git/updateStrategy";
  import Icon from "../icons/Icon.svelte";
  import Dialog from "../ui/Dialog.svelte";
  import PathInput from "../ui/PathInput.svelte";
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import RepoSwitcher from "./RepoSwitcher.svelte";
  import { reorderable } from "../actions/reorderable.svelte";
  import { theme } from "../theme/theme.svelte";
  import CommitFileTree, { type FileTreeGroup } from "./CommitFileTree.svelte";
  import BranchTreeList, { type BranchTreeNode } from "./BranchTreeList.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import { LatestCall } from "../state/busy";
  import { pinnedBranchList } from "../git/branchPins";
  import { logDate, refLabels } from "../git/commitRefs";
  import { visibleRowHashes } from "../git/visibleRows";
  import { ci } from "../ci/ci.svelte";
  import type {
    BranchInfo,
    CommitEntry,
    CommitRef,
    CommitFileChange,
    TagInfo,
    WorktreeInfo,
  } from "../../../bindings/scarp/internal/git/models";
  import {
    worktreeBadges,
    worktreeColor,
    worktreeTooltip,
    worktreesByHead,
  } from "../git/worktreeView";

  const LANE_COLORS = $derived.by(() => {
    const isLight = theme.current.kind === "light";
    // High-contrast branch graph palette:
    // 0: Teal (local unpushed HEAD)  1: Indigo (pushed origin/main base)
    // 2: Lime green (side branch 1)  3: Amber/orange (side branch 2)
    // 4: Sky blue (incoming remote)  5: Coral pink  6: Gold  7: Violet
    return isLight
      ? ["#178f7a", "#5a4fd4", "#4d9a26", "#c96f16", "#2b72d6", "#c74467", "#b58b12", "#8c4ec4"]
      : ["#3eb8a0", "#7468e8", "#7ec850", "#e59445", "#569cf8", "#e36c8a", "#e0be5a", "#b57ee6"];
  });

  const ROW_H = 25;
  const LANE_W = 14;
  const PAD_X = 10;

  let branchSearch = $state("");
  let branchTreeMode = $state(true);
  let branchesVisible = $state(true);
  let pinnedOpen = $state(true);
  let localOpen = $state(true);
  let remoteOpen = $state(true);
  let worktreesOpen = $state(true);
  let tagsOpen = $state(true);
  let stashesOpen = $state(true);
  let selectedBranch = $state<BranchInfo | null>(null);
  let lastClickIdx = $state<number>(-1);

  function buildBranchTree(branches: BranchInfo[]): BranchTreeNode {
    interface RawBNode {
      name: string;
      key: string;
      dirs: Map<string, RawBNode>;
      branches: BranchInfo[];
    }
    const root: RawBNode = { name: "", key: "", dirs: new Map(), branches: [] };
    for (const b of branches) {
      const parts = b.name.split("/");
      if (parts.length === 1) {
        root.branches.push(b);
        continue;
      }
      let cur = root;
      let prefix = "";
      for (let i = 0; i < parts.length - 1; i++) {
        const seg = parts[i];
        prefix = prefix ? `${prefix}/${seg}` : seg;
        let child = cur.dirs.get(seg);
        if (!child) {
          child = { name: seg, key: prefix, dirs: new Map(), branches: [] };
          cur.dirs.set(seg, child);
        }
        cur = child;
      }
      cur.branches.push(b);
    }
    function finalize(node: RawBNode): BranchTreeNode {
      const dirs = Array.from(node.dirs.values())
        .map(finalize)
        .sort((a, b) => a.name.localeCompare(b.name));
      const sortedBranches = [...node.branches].sort((a, b) => {
        if (a.isCurrent !== b.isCurrent) return a.isCurrent ? -1 : 1;
        return a.name.localeCompare(b.name);
      });
      return summarize({ key: node.key, name: node.name, dirs, branches: sortedBranches });
    }
    return finalize(root);
  }

  /** Flat list: newest branches first (the backend order), current branch on top. */
  function buildBranchList(branches: BranchInfo[]): BranchTreeNode {
    const sorted = [...branches].sort((a, b) => Number(b.isCurrent) - Number(a.isCurrent));
    return summarize({ key: "", name: "", dirs: [], branches: sorted });
  }

  /** Fills in the totals a folder row shows while it is collapsed. */
  function summarize(
    n: Pick<BranchTreeNode, "key" | "name" | "dirs" | "branches">,
  ): BranchTreeNode {
    let total = n.branches.length;
    let hasCurrent = n.branches.some((b) => b.isCurrent);
    let outgoing = 0;
    let incoming = 0;
    let newest = 0;
    for (const b of n.branches) {
      if (!b.isRemote) {
        outgoing += b.ahead;
        incoming += b.behind;
      }
      newest = Math.max(newest, b.commitTime || 0);
    }
    for (const d of n.dirs) {
      total += d.total;
      hasCurrent ||= d.hasCurrent;
      outgoing += d.outgoing;
      incoming += d.incoming;
      newest = Math.max(newest, d.newest);
    }
    return { ...n, total, hasCurrent, outgoing, incoming, newest };
  }

  let localBranches = $derived(
    ide.gitBranches.filter(
      (b) =>
        !b.isRemote &&
        (!branchSearch.trim() || b.name.toLowerCase().includes(branchSearch.trim().toLowerCase())),
    ),
  );
  let remoteBranches = $derived(
    ide.gitBranches.filter(
      (b) =>
        b.isRemote &&
        (!branchSearch.trim() || b.name.toLowerCase().includes(branchSearch.trim().toLowerCase())),
    ),
  );
  /** Pinned branches (local and remote), in the order they were pinned. */
  let pinnedSet = $derived(new Set(ide.pinnedBranchRefs));
  let pinnedBranches = $derived(
    pinnedBranchList([...localBranches, ...remoteBranches], ide.pinnedBranchRefs),
  );
  let pinnedLocalNode = $derived(buildBranchList(pinnedBranches.filter((b) => !b.isRemote)));
  let pinnedRemoteNode = $derived(buildBranchList(pinnedBranches.filter((b) => b.isRemote)));
  let localBranchTree = $derived(
    branchTreeMode ? buildBranchTree(localBranches) : buildBranchList(localBranches),
  );
  let remoteBranchTree = $derived(
    branchTreeMode ? buildBranchTree(remoteBranches) : buildBranchList(remoteBranches),
  );
  /** Remote branch name -> the local branch that tracks it. */
  let trackedBy = $derived(
    new Map(
      ide.gitBranches
        .filter((b) => !b.isRemote && b.upstream && !b.gone)
        .map((b) => [b.upstream, b] as const),
    ),
  );
  /** Local branch name -> the other worktree it is checked out in (git won't check it out here). */
  let worktreeOf = $derived(
    new Map(
      ide.gitWorktrees
        .filter((w) => !w.isCurrent && !w.bare && !w.prunable && w.branch)
        .map((w) => [w.branch, w] as const),
    ),
  );
  /** Commit hash -> worktrees sitting on it, for the ▣ labels in the log. */
  let worktreesAt = $derived(worktreesByHead(ide.gitWorktrees));
  /** The section only appears once there is more than the one worktree opened here. */
  let showWorktrees = $derived(ide.gitWorktrees.length > 1);
  let currentBranchInfo = $derived(ide.gitBranches.find((b) => b.isCurrent && !b.isRemote));
  // Branch ages are shown relative to this clock; a minute is fine-grained enough.
  let nowSec = $state(Math.floor(Date.now() / 1000));
  $effect(() => {
    const t = setInterval(() => (nowSec = Math.floor(Date.now() / 1000)), 60_000);
    return () => clearInterval(t);
  });
  let currentBranch = $derived(ide.gitStatus?.branch || "HEAD");
  let headHash = $derived(ide.gitStatus?.headHash || "");
  let activeFilter = $derived(ide.activeProject?.gitLogBranchFilter ?? "ALL");
  let detail = $derived(ide.activeProject?.selectedCommitDetail ?? null);
  let selectedHash = $derived(ide.activeProject?.selectedCommitHash ?? null);
  let selectedHashes = $derived(ide.activeProject?.selectedCommitHashes ?? []);
  // ---- Branches that contain the selected commit (details pane) ----
  const COMMIT_BRANCHES_SHOWN = 8;
  const commitBranchesCall = new LatestCall();
  let commitBranches = $state<{ hash: string; refs: CommitRef[] } | null>(null);
  let commitBranchesFailed = $state(false);
  let showAllCommitBranches = $state(false);
  $effect(() => {
    const hash = detail?.hash;
    const root = ide.activeGitDir;
    // Re-read after fetch / checkout / new branch: the answer depends on the refs.
    void ide.gitBranches;
    if (!hash || !root) {
      commitBranches = null;
      return;
    }
    commitBranchesFailed = false;
    commitBranchesCall
      .run(() => GitService.GetCommitBranches(root, hash))
      .then((r) => {
        if (!r.stale) commitBranches = { hash, refs: r.value ?? [] };
      })
      .catch(() => {
        commitBranchesFailed = true;
        commitBranches = { hash, refs: [] };
      });
  });
  $effect(() => {
    void detail?.hash;
    showAllCommitBranches = false;
  });
  /** Branches of the commit shown in the details pane; null while they load. */
  let detailBranches = $derived(
    detail && commitBranches?.hash === detail.hash ? commitBranches.refs : null,
  );

  function showBranchFromDetails(ref: CommitRef) {
    const b = ide.gitBranches.find(
      (x) => x.name === ref.name && x.isRemote === (ref.kind === "remote"),
    );
    if (!b) return;
    cancelJump();
    selectedBranch = b;
    void ide.setGitLogFilter(b.name);
  }

  /** Author column fits the longest name in the loaded log, within limits. */
  let authorWidth = $derived(
    Math.min(170, Math.max(60, Math.max(0, ...ide.gitLog.map((c) => c.author.length)) * 6.6 + 6)),
  );

  let selectedHashSet = $derived(
    new Set(selectedHashes.length > 0 ? selectedHashes : selectedHash ? [selectedHash] : []),
  );

  function handleCommitClick(e: MouseEvent, commit: CommitEntry, idx: number) {
    if (e.metaKey || e.ctrlKey) {
      const next = new Set(selectedHashSet);
      if (next.has(commit.hash) && next.size > 1) {
        next.delete(commit.hash);
      } else {
        next.add(commit.hash);
      }
      lastClickIdx = idx;
      void ide.selectCommits(Array.from(next));
      return;
    }
    if (e.shiftKey && lastClickIdx >= 0 && lastClickIdx < ide.gitLog.length) {
      const lo = Math.min(lastClickIdx, idx);
      const hi = Math.max(lastClickIdx, idx);
      const range = ide.gitLog.slice(lo, hi + 1).map((c) => c.hash);
      void ide.selectCommits(range);
      return;
    }
    lastClickIdx = idx;
    void ide.selectCommit(commit.hash);
  }

  // A double-click also fires two clicks. The jump waits a moment so a
  // double-click can cancel it and only the filter runs.
  let jumpTimer: ReturnType<typeof setTimeout> | null = null;

  function cancelJump() {
    if (jumpTimer) clearTimeout(jumpTimer);
    jumpTimer = null;
  }

  /** Click: select the branch and show its last commit in the log, keeping the filter. */
  function selectBranchRow(b: BranchInfo) {
    selectedBranch = b;
    cancelJump();
    jumpTimer = setTimeout(() => {
      jumpTimer = null;
      void jumpToBranch(b);
    }, 250);
  }

  /** Double-click / Enter: show only this branch in the log; again to show all. */
  function filterBranchRow(b: BranchInfo) {
    cancelJump();
    selectedBranch = b;
    void ide.setGitLogFilter(activeFilter === b.name ? "ALL" : b.name);
  }

  function findTip(b: BranchInfo): CommitEntry | undefined {
    if (!b.hash) return undefined;
    return ide.gitLog.find((c) => c.hash.startsWith(b.hash));
  }

  async function jumpToBranch(b: BranchInfo) {
    let tip = findTip(b);
    if (!tip && activeFilter !== "ALL" && activeFilter !== b.name) {
      // The log is narrowed to another branch: widen it so the tip can be shown.
      await ide.setGitLogFilter("ALL");
      tip = findTip(b);
    }
    if (!tip) {
      ide.notify(
        `The last commit of '${b.name}' is not in the loaded log. Double-click the branch to show only it.`,
      );
      return;
    }
    await ide.selectCommit(tip.hash);
    await revealCommit(tip.hash);
  }

  let logScrollEl = $state<HTMLDivElement | null>(null);

  // A Woodpecker pipeline of a connected server opens in the CI tool window; anything else
  // (GitHub Actions, a server Scarp has no token for) opens in the browser.
  async function openCIBadge(url: string) {
    // In the Git window the CI tool is not here: the browser shows it.
    if (!ide.isToolWindow && (await ci.showLink(url))) return;
    void ide.openExternalURL(url);
  }

  // CI badges for the rows on screen (Settings → Git → CI Statuses From Outside CI): asked for
  // once scrolling or resizing has stopped for a moment, and again when the log or the branch
  // CI changes.
  $effect(() => {
    const el = logScrollEl;
    const commits = ide.gitLog;
    void ide.ciStatus?.fetchedAt;
    if (!el || !ide.settings.gitCIOutsideStatuses || !commits.length) return;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const ask = () => {
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        const hashes = visibleRowHashes(
          commits.map((c) => c.hash),
          el.scrollTop,
          el.clientHeight,
          ROW_H,
          20,
        );
        void ide.loadVisibleCommitCI(hashes);
      }, 300);
    };
    ask();
    el.addEventListener("scroll", ask, { passive: true });
    const ro = new ResizeObserver(ask);
    ro.observe(el);
    return () => {
      if (timer) clearTimeout(timer);
      el.removeEventListener("scroll", ask);
      ro.disconnect();
    };
  });

  // ---- Resizable branches / details columns (widths remembered) ----
  const PANE_DEFAULTS = { branches: 205, detail: 300 } as const;
  const PANE_LIMITS = { branches: [150, 640], detail: [220, 720] } as const;
  const GRAPH_MIN = 320;
  type PaneId = keyof typeof PANE_DEFAULTS;

  function loadPaneWidth(id: PaneId): number {
    const v = Number(localStorage.getItem(`scarp.gitLog.${id}Width`));
    const [lo, hi] = PANE_LIMITS[id];
    return Number.isFinite(v) && v >= lo && v <= hi ? v : PANE_DEFAULTS[id];
  }

  let branchesWidth = $state(loadPaneWidth("branches"));
  let detailWidth = $state(loadPaneWidth("detail"));
  let gridWidth = $state(0);

  function setPaneWidth(id: PaneId, w: number) {
    const [lo, hi] = PANE_LIMITS[id];
    // Never squeeze the commit list below GRAPH_MIN.
    const other = id === "branches" ? detailWidth : branchesVisible ? branchesWidth : 0;
    const room = gridWidth > 0 ? gridWidth - 28 - other - GRAPH_MIN : hi;
    const next = Math.round(Math.max(lo, Math.min(hi, room, w)));
    if (id === "branches") branchesWidth = next;
    else detailWidth = next;
  }

  function savePaneWidth(id: PaneId) {
    localStorage.setItem(
      `scarp.gitLog.${id}Width`,
      String(id === "branches" ? branchesWidth : detailWidth),
    );
  }

  function startPaneResize(e: PointerEvent, id: PaneId) {
    if (e.button !== 0) return;
    e.preventDefault();
    const handle = e.currentTarget as HTMLElement;
    handle.setPointerCapture(e.pointerId);
    const startX = e.clientX;
    const startW = id === "branches" ? branchesWidth : detailWidth;
    // The details column sits on the right, so dragging left makes it wider.
    const sign = id === "branches" ? 1 : -1;
    document.body.classList.add("col-resizing");
    const move = (ev: PointerEvent) => setPaneWidth(id, startW + sign * (ev.clientX - startX));
    const up = () => {
      handle.removeEventListener("pointermove", move);
      handle.removeEventListener("pointerup", up);
      handle.removeEventListener("pointercancel", up);
      document.body.classList.remove("col-resizing");
      savePaneWidth(id);
    };
    handle.addEventListener("pointermove", move);
    handle.addEventListener("pointerup", up);
    handle.addEventListener("pointercancel", up);
  }

  function resetPaneWidth(id: PaneId) {
    setPaneWidth(id, PANE_DEFAULTS[id]);
    savePaneWidth(id);
  }

  async function revealCommit(hash: string) {
    await tick();
    const row = logScrollEl?.querySelector<HTMLElement>(`[data-hash="${hash}"]`);
    row?.scrollIntoView({ block: "center" });
  }

  async function navigateToHead() {
    if (!headHash) return;
    const inView = ide.gitLog.some((c) => c.hash === headHash || c.isHead);
    if (!inView && activeFilter !== "ALL") {
      await ide.setGitLogFilter("ALL");
    }
    const headEntry = ide.gitLog.find((c) => c.isHead || c.hash === headHash);
    if (headEntry) {
      await ide.selectCommit(headEntry.hash);
      await revealCommit(headEntry.hash);
    }
  }

  function expandAllSections() {
    localOpen = true;
    remoteOpen = true;
    worktreesOpen = true;
    tagsOpen = true;
    stashesOpen = true;
  }

  function collapseAllSections() {
    localOpen = false;
    remoteOpen = false;
    worktreesOpen = false;
    tagsOpen = false;
    stashesOpen = false;
  }

  let searchInput = $state("");
  let searchRegex = $state(false);
  let searchCase = $state(false);
  let authorFilter = $state("");
  let sinceFilter = $state("");
  let pathFilter = $state("");
  let fileTreeMode = $state<"tree" | "flat">("tree");
  let searchTimer: ReturnType<typeof setTimeout> | null = null;

  let hasExtraFilters = $derived(
    !!searchInput.trim() || !!authorFilter || !!sinceFilter || !!pathFilter.trim(),
  );

  function applyFilters() {
    void ide.setGitLogFilter(
      activeFilter,
      searchInput,
      searchRegex,
      searchCase,
      authorFilter,
      sinceFilter,
      pathFilter,
    );
  }

  function clearFilters() {
    searchInput = "";
    searchRegex = false;
    searchCase = false;
    authorFilter = "";
    sinceFilter = "";
    pathFilter = "";
    applyFilters();
  }

  // Context menu state
  let ctxMenu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  /** Rarely used repository tools, kept out of the toolbar. */
  async function openMoreMenu(e: MouseEvent) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const rerere = await ide.getRerereState();
    ctxMenu = {
      x: r.right + 4,
      y: r.top,
      items: [
        { label: "Undo Last Operation...", action: () => void ide.undoLastOperation() },
        { label: "Reflog (Recover Lost Commits)...", action: () => void ide.openReflogModal() },
        { label: "Clean Up Branches...", action: () => void ide.openBranchCleanup() },
        {
          label: `${rerere === "on" ? "✓ " : ""}Remember Conflict Resolutions`,
          action: () => void ide.setRerere(rerere === "on" ? "off" : "on"),
        },
        { divider: true },
        { label: "New Worktree...", action: () => ide.startNewWorktree("") },
        { label: "Manage Remotes...", action: () => void ide.openRemotesModal() },
        { label: "Stash Changes...", action: () => ide.openStashModal([]) },
        { label: "Show Stashes", action: () => ide.showStashes() },
        { label: "Apply Patch...", action: () => ide.openPatchModal() },
      ],
    };
  }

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
      applyFilters();
    }, 200);
  }

  function toggleRegex() {
    searchRegex = !searchRegex;
    applyFilters();
  }

  function toggleCase() {
    searchCase = !searchCase;
    applyFilters();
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

  // Build compressed directory tree for changed files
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

    // Compress single-child folder chains (e.g. `backend/src` -> `common/i18n/catalog`)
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
      const totalFiles = sortedFiles.length + dirs.reduce((acc, d) => acc + d.totalFiles, 0);

      return { key, name, dirs, files: sortedFiles, totalFiles };
    }

    return finalize(root);
  }

  let rightPaneFiles = $derived<CommitFileChange[]>(
    ide.compareView
      ? ide.compareView.files
      : selectedHashes.length > 1
        ? (ide.activeProject?.multiCommitFiles ?? [])
        : (detail?.files ?? []),
  );
  let rightPaneTree = $derived<FileTreeGroup>(buildFileTree(rightPaneFiles));

  function openRightFileDiff(relPath: string) {
    if (ide.compareView) {
      if (ide.compareView.kind === "stash") {
        void ide.openStashFileDiff(ide.compareView.ref, relPath);
      } else {
        void ide.openRefWorkingDiff(ide.compareView.ref, relPath);
      }
    } else if (selectedHashes.length > 1) {
      void ide.openMultiCommitDiff(relPath);
    } else if (detail) {
      void ide.openCommitDiff(detail.hash, relPath);
    }
  }

  function openRightFileMenu(e: MouseEvent, relPath: string) {
    e.preventDefault();
    e.stopPropagation();
    const items: ContextMenuItem[] = [
      {
        label: "Open Diff",
        action: () => openRightFileDiff(relPath),
      },
      {
        label: "Open Current File in Editor",
        action: () => void ide.openGitFile(relPath),
      },
      {
        label: "Copy File Path",
        action: () => {
          void navigator.clipboard?.writeText(relPath);
          ide.notify(`Copied ${relPath}`);
        },
      },
    ];
    if (detail && !ide.compareView && selectedHashes.length <= 1) {
      items.push({ divider: true });
      items.push({
        label: `Checkout File from ${detail.shortHash}`,
        action: () => void ide.checkoutFileFromCommit(detail.hash, relPath, false),
      });
      items.push({
        label: `Revert File to Parent (${detail.shortHash}^)`,
        danger: true,
        action: () => void ide.checkoutFileFromCommit(detail.hash, relPath, true),
      });
    }
    ctxMenu = { x: e.clientX, y: e.clientY, items };
  }

  function openTagMenu(e: MouseEvent, tag: TagInfo) {
    e.preventDefault();
    e.stopPropagation();
    const items: ContextMenuItem[] = [
      {
        label: `Checkout Tag '${tag.name}'`,
        action: () => void ide.checkoutTag(tag.name),
      },
      {
        label: `New Branch from '${tag.name}'...`,
        action: () =>
          openPrompt({
            title: `New Branch from Tag '${tag.name}'`,
            placeholder: "fix/from-tag",
            submitLabel: "Create & Checkout",
            onSubmit: (name) => void ide.createBranch(name, true, tag.name),
          }),
      },
      {
        label: "Show Diff with Working Tree",
        action: () => void ide.compareRefWithLocal(tag.name, tag.name),
      },
      { divider: true },
      {
        label: `Push Tag '${tag.name}' to Remote`,
        action: () => void ide.pushTag(tag.name),
      },
      {
        label: "Copy Tag Name",
        action: () => {
          void navigator.clipboard?.writeText(tag.name);
          ide.notify(`Copied ${tag.name}`);
        },
      },
      { divider: true },
      {
        label: `Delete Local Tag '${tag.name}'`,
        danger: true,
        action: () => void ide.deleteLocalTag(tag.name),
      },
      {
        label: `Delete Remote Tag '${tag.name}'`,
        danger: true,
        action: () => void ide.deleteRemoteTag(tag.name),
      },
      {
        label: `Delete Local & Remote Tag '${tag.name}'`,
        danger: true,
        action: () => void ide.deleteTagBoth(tag.name),
      },
    ];
    ctxMenu = { x: e.clientX, y: e.clientY, items };
  }

  // ---- Right-Click Context Menus ----

  function openBranchMenu(e: MouseEvent, b: BranchInfo) {
    e.preventDefault();
    e.stopPropagation();

    const items: ContextMenuItem[] = [];
    const elsewhere = b.isRemote ? undefined : worktreeOf.get(b.name);
    if (elsewhere) {
      items.push({
        label: `Open Worktree '${ide.worktreeLabel(elsewhere)}'`,
        action: () => void ide.openWorktree(elsewhere),
      });
    } else if (!b.isCurrent) {
      items.push({
        label: `Checkout '${b.name}'`,
        action: () => void ide.checkoutBranch(b.name),
      });
    }
    items.push({
      label: activeFilter === b.name ? "Show All Branches in Log" : "Show Only This Branch in Log",
      action: () => filterBranchRow(b),
    });
    items.push({
      label: pinnedSet.has(b.fullName) ? "Unpin Branch" : "Pin Branch",
      action: () => ide.togglePinBranch(b.fullName),
    });
    items.push({ divider: true });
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
    items.push({
      label: `New Worktree from '${b.name}'...`,
      action: () => ide.startNewWorktree(b.name),
    });
    if (!b.isCurrent) {
      items.push({
        label: `Rebase '${currentBranch}' onto '${b.name}'`,
        action: () => void ide.rebaseOnto(b.name),
      });
      if (!b.isRemote) {
        if (!elsewhere) {
          items.push({
            label: `Checkout and Rebase onto '${currentBranch}'`,
            action: () => void ide.checkoutAndRebase(b.name, currentBranch),
          });
        }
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
      label: `Compare '${b.name}' with '${currentBranch}'`,
      disabled: b.isCurrent,
      action: () => void ide.openBranchCompare(b.name),
    });
    items.push({
      label: "Show Diff with Working Tree",
      action: () => void ide.compareRefWithLocal(b.name, b.name),
    });
    items.push({
      label: "Copy Branch Name",
      action: () => {
        void navigator.clipboard?.writeText(b.name);
        ide.notify(`Copied ${b.name}`);
      },
    });

    items.push({ divider: true });

    if (b.isCurrent) {
      const current = updateStrategy(ide.settings.gitUpdateStrategy);
      items.push({
        label: `Update (${strategyLabel(current)})`,
        shortcut: "⌘T",
        action: () => void ide.updateBranch(b.name),
      });
      for (const s of UPDATE_STRATEGIES.filter((x) => x.id !== current)) {
        items.push({
          label: `Update (${s.label})`,
          action: () => void ide.updateBranch(b.name, s.id),
        });
      }
    } else if (!b.isRemote && !elsewhere) {
      items.push({
        label: `Update '${b.name}'`,
        action: () => void ide.updateBranch(b.name),
      });
    }
    if (!b.isRemote) {
      items.push({
        label: "Push...",
        shortcut: "⇧⌘K",
        action: () => void ide.openPushDialog(b.name),
      });
      items.push({
        label: "Create Pull Request on Web...",
        action: () => void ide.createPROnWeb(b.name),
      });
      items.push({
        label: b.upstream ? `Change Upstream (${b.upstream})...` : "Set Upstream Branch...",
        action: () =>
          openPrompt({
            title: `Set Upstream for '${b.name}'`,
            placeholder: `origin/${b.name}`,
            initialValue: b.upstream || `origin/${b.name}`,
            submitLabel: "Set Upstream",
            onSubmit: (up) => void ide.setBranchUpstream(b.name, up),
          }),
      });
      if (b.upstream) {
        items.push({
          label: "Unset Upstream",
          action: () => void ide.setBranchUpstream(b.name, ""),
        });
        if (b.isCurrent) {
          items.push({
            label: `Reset Hard to '${b.upstream}'`,
            danger: true,
            action: () => void ide.resetBranch(b.upstream, "hard"),
          });
        }
      }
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
      if (elsewhere) {
        items.push({
          label: `Delete Branch (checked out in '${ide.worktreeLabel(elsewhere)}')`,
          disabled: true,
          action: () => {},
        });
      } else if (!b.isCurrent) {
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
    } else {
      items.push({
        label: `Reset '${currentBranch}' Hard to '${b.name}'`,
        danger: true,
        action: () => void ide.resetBranch(b.name, "hard"),
      });
      items.push({
        label: `Delete Remote Branch '${b.name}'`,
        danger: true,
        action: () => void ide.deleteRemoteBranch(b.name),
      });
    }

    ctxMenu = { x: e.clientX, y: e.clientY, items };
  }

  function openWorktreeMenu(e: MouseEvent, wt: WorktreeInfo) {
    e.preventDefault();
    e.stopPropagation();
    const items: ContextMenuItem[] = [];
    const missing = wt.prunable;
    if (!wt.isCurrent && !wt.bare) {
      items.push({
        label: "Open as Project",
        disabled: missing,
        action: () => void ide.openWorktree(wt),
      });
    }
    if (!wt.isCurrent && !wt.bare) {
      items.push({
        label:
          wt.newCommits > 0
            ? `Bring into This Tree (${wt.newCommits} new)...`
            : "Bring into This Tree...",
        disabled: missing,
        action: () => void ide.openBringIn(wt),
      });
      items.push({
        label: "Compare with This Tree",
        disabled: missing,
        action: () => void ide.compareWithWorktree(wt),
      });
      items.push({ divider: true });
    }
    items.push({
      label: "Reveal in Finder",
      disabled: missing,
      action: () => void ide.revealWorktree(wt),
    });
    items.push({
      label: "Show in Log",
      disabled: !wt.head,
      action: () => void jumpToWorktree(wt),
    });
    items.push({
      label: "Copy Path",
      action: () => {
        void navigator.clipboard?.writeText(wt.path);
        ide.notify(`Copied ${wt.path}`);
      },
    });
    if (!wt.isMain && !wt.isCurrent) {
      items.push({ divider: true });
      if (missing) {
        items.push({
          label: "Prune Missing Worktrees...",
          danger: true,
          action: () => void ide.pruneWorktrees(),
        });
      } else {
        items.push({
          label: wt.locked ? "Remove Worktree (locked)" : "Remove Worktree...",
          danger: true,
          disabled: wt.locked,
          action: () => void ide.removeWorktree(wt),
        });
      }
    }
    ctxMenu = { x: e.clientX, y: e.clientY, items };
  }

  function openWorktreeSectionMenu(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    const missing = ide.gitWorktrees.some((w) => w.prunable && !w.locked);
    ctxMenu = {
      x: e.clientX,
      y: e.clientY,
      items: [
        { label: "New Worktree...", action: () => ide.startNewWorktree("") },
        { divider: true },
        {
          label: "Prune Missing Worktrees...",
          danger: true,
          disabled: !missing,
          action: () => void ide.pruneWorktrees(),
        },
      ],
    };
  }

  /** Selects the commit a worktree is on and scrolls the log to it. */
  async function jumpToWorktree(wt: WorktreeInfo) {
    if (!wt.head) return;
    selectedBranch = null;
    let entry = ide.gitLog.find((c) => c.hash === wt.head);
    if (!entry && activeFilter !== "ALL") {
      await ide.setGitLogFilter("ALL");
      entry = ide.gitLog.find((c) => c.hash === wt.head);
    }
    if (!entry) {
      ide.notify(`Commit ${wt.head.slice(0, 7)} is not loaded in the log`);
      return;
    }
    await ide.selectCommit(entry.hash);
    await revealCommit(entry.hash);
  }

  function openCommitMenu(e: MouseEvent, commit: CommitEntry) {
    e.preventDefault();
    e.stopPropagation();
    const isInMulti = selectedHashes.length > 1 && selectedHashSet.has(commit.hash);
    if (!isInMulti) {
      void ide.selectCommit(commit.hash);
    }

    const isHead =
      !!headHash && (headHash === commit.hash || headHash.startsWith(commit.shortHash));
    // Drop / Edit Message / Squash / Interactive Rebase rewrite the current branch only: a
    // commit from another branch (log in "All" mode) can't be rewritten from here.
    const onBranch = commit.onHead;
    const selectionOnBranch = selectedHashes.every(
      (h) => ide.gitLog.find((c) => c.hash === h)?.onHead ?? false,
    );
    const items: ContextMenuItem[] = [];

    if (isInMulti) {
      const n = selectedHashes.length;
      items.push({
        label: `Cherry-Pick ${n} Selected Commits`,
        action: () => void ide.cherryPickCommits([...selectedHashes]),
      });
      items.push({
        label: `Squash ${n} Selected Commits...`,
        disabled: !selectionOnBranch,
        action: () =>
          openPrompt({
            title: `Squash ${n} Commits`,
            placeholder: "Combined commit message",
            initialValue: commit.subject,
            submitLabel: "Squash",
            onSubmit: (msg) => void ide.squashCommits([...selectedHashes], msg),
          }),
      });
      items.push({
        label: `Drop ${n} Selected Commits`,
        disabled: !selectionOnBranch,
        danger: true,
        action: () => void ide.dropCommits([...selectedHashes]),
      });
      items.push({ divider: true });
    }

    items.push(
      {
        label: "Copy Revision Number",
        shortcut: "⌥⌘C",
        action: () => copyHash(commit.hash),
      },
      {
        label: "Copy Commit Message",
        action: () => {
          void navigator.clipboard?.writeText(commit.subject);
          ide.notify("Copied commit message");
        },
      },
      {
        label: "Open Commit on Web",
        action: () => void ide.openCommitOnWeb(commit.hash),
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
        disabled: !onBranch,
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
        disabled: !onBranch,
        action: () => void ide.dropCommit(commit.hash),
      },
      {
        label: `Rebase '${currentBranch}' onto ${commit.shortHash}`,
        disabled: isHead,
        action: () => void ide.rebaseOnto(commit.hash),
      },
      {
        label: "Interactively Rebase from Here...",
        disabled: !onBranch,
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
    );

    const commitTags = (commit.refs ?? []).filter((r) => r.kind === "tag");
    if (commitTags.length > 0) {
      items.push({ divider: true });
      for (const t of commitTags) {
        items.push({
          label: `Delete Tag '${t.name}' (Local & Remote)`,
          danger: true,
          action: () => void ide.deleteTagBoth(t.name),
        });
      }
    }

    ctxMenu = { x: e.clientX, y: e.clientY, items };
  }
</script>

{#if !ide.gitStatus?.isRepo}
  <div class="no-repo">Open a Git repository to inspect branches, commit graph, and history.</div>
{:else}
  <div
    class="git-log-3pane"
    bind:clientWidth={gridWidth}
    style:grid-template-columns={branchesVisible
      ? `28px ${branchesWidth}px minmax(0, 1fr) ${detailWidth}px`
      : `28px minmax(0, 1fr) ${detailWidth}px`}
  >
    <!-- Vertical Git Branches Left Toolbar -->
    <div class="git-left-rail" use:reorderable={{ bar: "gitLogRail", title: "Git Log Toolbar" }}>
      <button
        data-rid="toggleTree"
        data-label="Branches Tree"
        type="button"
        class="glr-btn"
        title={branchesVisible ? "Hide Branches Tree" : "Show Branches Tree"}
        onclick={() => (branchesVisible = !branchesVisible)}
      >
        <svg
          viewBox="0 0 16 16"
          width="12"
          height="12"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
        >
          {#if branchesVisible}
            <path d="M10 3.5 5.5 8 10 12.5" stroke-linecap="round" stroke-linejoin="round" />
          {:else}
            <path d="M6 3.5 10.5 8 6 12.5" stroke-linecap="round" stroke-linejoin="round" />
          {/if}
        </svg>
      </button>

      <div data-rid="sep1" class="glr-sep" aria-hidden="true"></div>

      <button
        data-rid="fetch"
        type="button"
        class="glr-btn"
        disabled={ide.gitBusy}
        title="Fetch All Remotes (download remote changes without modifying local branch)"
        onclick={() => void ide.fetchRepo()}
      >
        <Icon name="fetch" size={13} />
      </button>

      <button
        data-rid="newBranch"
        type="button"
        class="glr-btn"
        title="New Branch..."
        onclick={() =>
          openPrompt({
            title: `New Branch from '${selectedBranch?.name || currentBranch}'`,
            placeholder: "feat/my-branch",
            submitLabel: "Create & Checkout",
            onSubmit: (name) => void ide.createBranch(name, true, selectedBranch?.name || ""),
          })}
      >
        <svg
          viewBox="0 0 16 16"
          width="13"
          height="13"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
        >
          <path d="M8 3.25v9.5M3.25 8h9.5" stroke-linecap="round" />
        </svg>
      </button>

      <button
        data-rid="checkout"
        data-label="Checkout Branch"
        type="button"
        class="glr-btn"
        disabled={ide.gitBusy || !selectedBranch || selectedBranch.isCurrent}
        title={selectedBranch && !selectedBranch.isCurrent
          ? `Checkout '${selectedBranch.name}'`
          : "Select a branch to check out"}
        onclick={() => {
          if (selectedBranch && !selectedBranch.isCurrent)
            void ide.checkoutBranch(selectedBranch.name);
        }}
      >
        <svg
          viewBox="0 0 16 16"
          width="13"
          height="13"
          fill="none"
          stroke="currentColor"
          stroke-width="1.45"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <circle cx="5" cy="3.75" r="1.5" />
          <circle cx="5" cy="12.25" r="1.5" />
          <path d="M5 5.25v5.5M8.5 8h5M11.25 5.75 13.5 8l-2.25 2.25" />
        </svg>
      </button>

      <button
        data-rid="update"
        data-label="Update Branch"
        type="button"
        class="glr-btn"
        disabled={ide.gitBusy || (selectedBranch ? selectedBranch.isRemote : false)}
        title={selectedBranch && !selectedBranch.isRemote
          ? `Update '${selectedBranch.name}' from remote`
          : `Update '${currentBranch}' (${keys("⌘T")})`}
        onclick={() =>
          void ide.updateBranch(
            selectedBranch && !selectedBranch.isRemote ? selectedBranch.name : "",
          )}
      >
        <svg
          viewBox="0 0 16 16"
          width="13"
          height="13"
          fill="none"
          stroke="currentColor"
          stroke-width="1.45"
        >
          <path d="M12 4 4.5 11.5M4.5 6.5v5h5" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>

      <button
        data-rid="delete"
        data-label="Delete Branch"
        type="button"
        class="glr-btn"
        disabled={ide.gitBusy || !selectedBranch || selectedBranch.isCurrent}
        title={selectedBranch && !selectedBranch.isCurrent
          ? selectedBranch.isRemote
            ? `Delete Remote Branch '${selectedBranch.name}'`
            : `Delete '${selectedBranch.name}'`
          : "Select a non-current local or remote branch to delete"}
        onclick={() => {
          if (!selectedBranch || selectedBranch.isCurrent) return;
          if (selectedBranch.isRemote) {
            const name = selectedBranch.name;
            void ide.deleteRemoteBranch(name);
          } else {
            void ide.deleteBranch(selectedBranch.name, false);
          }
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
            d="M3 4.5h10M6 4.5V3h4v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>

      <button
        data-rid="compare"
        data-label="Compare with Current"
        type="button"
        class="glr-btn"
        disabled={!selectedBranch}
        title={selectedBranch
          ? `Compare '${selectedBranch.name}' with '${currentBranch}'`
          : "Compare selected branch with current branch"}
        onclick={() => {
          if (selectedBranch) void ide.openBranchCompare(selectedBranch.name);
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
            d="M5.5 4 3 6.5 5.5 9M3 6.5h6.5M10.5 7 13 9.5 10.5 12M13 9.5H6.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>

      <button
        data-rid="more"
        type="button"
        class="glr-btn"
        title="More Git Actions (Reflog, Remotes, Stash)"
        onclick={openMoreMenu}
      >
        <svg viewBox="0 0 16 16" width="13" height="13" fill="currentColor">
          <circle cx="3.5" cy="8" r="1.2" />
          <circle cx="8" cy="8" r="1.2" />
          <circle cx="12.5" cy="8" r="1.2" />
        </svg>
      </button>

      <div data-rid="sep2" class="glr-sep" aria-hidden="true"></div>

      <button
        data-rid="goHead"
        type="button"
        class="glr-btn"
        title="Navigate to HEAD"
        onclick={() => void navigateToHead()}
      >
        <svg
          viewBox="0 0 16 16"
          width="13"
          height="13"
          fill="none"
          stroke="currentColor"
          stroke-width="1.35"
        >
          <circle cx="8" cy="8" r="4.5" />
          <circle cx="8" cy="8" r="1.4" fill="currentColor" stroke="none" />
          <path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2" stroke-linecap="round" />
        </svg>
      </button>

      <button
        data-rid="expandAll"
        type="button"
        class="glr-btn"
        title="Expand All Sections"
        onclick={expandAllSections}
      >
        <Icon name="expand-all" size={13} />
      </button>

      <button
        data-rid="collapseAll"
        type="button"
        class="glr-btn"
        title="Collapse All Sections"
        onclick={collapseAllSections}
      >
        <Icon name="collapse-all" size={13} />
      </button>
    </div>

    <!-- Pane 1: Branches, Tags & Stashes -->
    {#if branchesVisible}
      <div class="branches-pane">
        <div
          class="pane-resizer right"
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize branches column"
          title="Drag to resize · double-click to reset"
          onpointerdown={(e) => startPaneResize(e, "branches")}
          ondblclick={() => resetPaneWidth("branches")}
        ></div>
        <RepoSwitcher />
        <div class="branch-search-hdr">
          <svg
            viewBox="0 0 16 16"
            width="12"
            height="12"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
          >
            <circle cx="7" cy="7" r="4.5" />
            <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
          </svg>
          <input
            bind:value={branchSearch}
            placeholder="Filter branches..."
            class="branch-search-input"
            autocomplete="off"
            spellcheck="false"
          />
          {#if branchSearch}
            <button type="button" class="bs-clear" onclick={() => (branchSearch = "")}>×</button>
          {/if}
          <button
            type="button"
            class="branch-mode-btn"
            class:on={branchTreeMode}
            title={branchTreeMode
              ? "Grouped by '/' prefix (click for Flat list)"
              : "Flat branch list (click for Folder Tree)"}
            onclick={() => (branchTreeMode = !branchTreeMode)}
          >
            {branchTreeMode ? "Tree" : "Flat"}
          </button>
        </div>

        <div class="pane-scroll">
          <button
            type="button"
            class="b-row"
            class:active={activeFilter === "HEAD"}
            onclick={() => {
              selectedBranch = null;
              void ide.setGitLogFilter("HEAD");
            }}
          >
            <span class="b-icon current">◆</span>
            <span class="b-name">
              HEAD
              <span class="head-branch">{currentBranch}</span>
            </span>
            {#if currentBranchInfo}
              <span class="head-badges">
                {#if currentBranchInfo.ahead > 0}
                  <span class="head-pill out" title="Commits to push">
                    ↗{currentBranchInfo.ahead}
                  </span>
                {/if}
                {#if currentBranchInfo.behind > 0}
                  <span class="head-pill in" title="Commits to pull">
                    ↙{currentBranchInfo.behind}
                  </span>
                {/if}
              </span>
            {/if}
          </button>

          <button
            type="button"
            class="b-row"
            class:active={activeFilter === "ALL"}
            onclick={() => {
              selectedBranch = null;
              void ide.setGitLogFilter("ALL");
            }}
          >
            <span class="b-name">All Branches</span>
          </button>

          {#if pinnedBranches.length > 0}
            <button type="button" class="sec-toggle" onclick={() => (pinnedOpen = !pinnedOpen)}>
              <span class="sec-chev" class:open={pinnedOpen}>▸</span>
              <span>Pinned</span>
              <span class="sec-cnt">{pinnedBranches.length}</span>
            </button>
            {#if pinnedOpen}
              {#each [pinnedLocalNode, pinnedRemoteNode] as node, i (i)}
                {#if node.branches.length > 0}
                  <BranchTreeList
                    {node}
                    {activeFilter}
                    selectedFullName={selectedBranch?.fullName ?? null}
                    {currentBranch}
                    isRemoteSection={i === 1}
                    now={nowSec}
                    {trackedBy}
                    {worktreeOf}
                    pinned={pinnedSet}
                    showAge={ide.settings.gitBranchShowAge}
                    showCounts={ide.settings.gitBranchShowCounts}
                    onSelect={selectBranchRow}
                    onFilter={filterBranchRow}
                    onContextMenu={(e, b) => {
                      selectedBranch = b;
                      openBranchMenu(e, b);
                    }}
                  />
                {/if}
              {/each}
            {/if}
          {/if}

          <button type="button" class="sec-toggle" onclick={() => (localOpen = !localOpen)}>
            <span class="sec-chev" class:open={localOpen}>▸</span>
            <span>Local</span>
            {#if !localOpen && localBranchTree.outgoing > 0}
              <span class="sec-sum out" title="Commits to push">↗{localBranchTree.outgoing}</span>
            {/if}
            {#if !localOpen && localBranchTree.incoming > 0}
              <span class="sec-sum in" title="Commits to pull">↙{localBranchTree.incoming}</span>
            {/if}
            <span class="sec-cnt">{localBranches.length}</span>
          </button>
          {#if localOpen}
            <BranchTreeList
              node={localBranchTree}
              {activeFilter}
              selectedFullName={selectedBranch?.fullName ?? null}
              {currentBranch}
              isRemoteSection={false}
              now={nowSec}
              {worktreeOf}
              pinned={pinnedSet}
              showAge={ide.settings.gitBranchShowAge}
              showCounts={ide.settings.gitBranchShowCounts}
              onSelect={selectBranchRow}
              onFilter={filterBranchRow}
              onContextMenu={(e, b) => {
                selectedBranch = b;
                openBranchMenu(e, b);
              }}
            />
          {/if}

          {#if showWorktrees}
            <button
              type="button"
              class="sec-toggle"
              onclick={() => (worktreesOpen = !worktreesOpen)}
              oncontextmenu={openWorktreeSectionMenu}
            >
              <span class="sec-chev" class:open={worktreesOpen}>▸</span>
              <span>Worktrees</span>
              <span class="sec-cnt">{ide.gitWorktrees.length}</span>
            </button>
            {#if worktreesOpen}
              {#each ide.gitWorktrees as wt (wt.path)}
                <div
                  class="b-row wt-row"
                  class:current={wt.isCurrent}
                  class:missing={wt.prunable}
                  role="button"
                  tabindex="0"
                  title={worktreeTooltip(wt)}
                  onclick={() => void jumpToWorktree(wt)}
                  ondblclick={() => {
                    if (!wt.isCurrent && !wt.prunable && !wt.bare) void ide.openWorktree(wt);
                  }}
                  oncontextmenu={(e) => openWorktreeMenu(e, wt)}
                  onkeydown={(e) => {
                    if (e.key === "Enter") void jumpToWorktree(wt);
                  }}
                >
                  <svg
                    class="wt-ico"
                    style:color={worktreeColor(ide.gitWorktrees, wt)}
                    viewBox="0 0 16 16"
                    width="12"
                    height="12"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.3"
                    aria-hidden="true"
                  >
                    <path d="M1.5 4.5v8h13v-7H8L6.5 4h-5z" />
                  </svg>
                  <span class="b-name">{ide.worktreeLabel(wt)}</span>
                  <span class="wt-ref">
                    {wt.bare ? "bare" : wt.branch || `@${wt.head.slice(0, 7)}`}
                  </span>
                  {#each worktreeBadges(wt) as badge (badge.kind)}
                    <span class="wt-pill {badge.kind}" title={badge.title}>{badge.text}</span>
                  {/each}
                </div>
              {/each}
            {/if}
          {/if}

          {#if remoteBranches.length > 0}
            <button type="button" class="sec-toggle" onclick={() => (remoteOpen = !remoteOpen)}>
              <span class="sec-chev" class:open={remoteOpen}>▸</span>
              <span>Remote</span>
              <span class="sec-cnt">{remoteBranches.length}</span>
            </button>
            {#if remoteOpen}
              <BranchTreeList
                node={remoteBranchTree}
                {activeFilter}
                selectedFullName={selectedBranch?.fullName ?? null}
                {currentBranch}
                isRemoteSection={true}
                now={nowSec}
                {trackedBy}
                pinned={pinnedSet}
                collapseRemoteFolders={ide.settings.gitCollapseRemoteFolders}
                showAge={ide.settings.gitBranchShowAge}
                showCounts={ide.settings.gitBranchShowCounts}
                onSelect={selectBranchRow}
                onFilter={filterBranchRow}
                onContextMenu={(e, b) => {
                  selectedBranch = b;
                  openBranchMenu(e, b);
                }}
              />
            {/if}
          {/if}

          {#if ide.gitTags.length > 0}
            <button type="button" class="sec-toggle" onclick={() => (tagsOpen = !tagsOpen)}>
              <span class="sec-chev" class:open={tagsOpen}>▸</span>
              <span>Tags</span>
              <span class="sec-cnt">{ide.gitTags.length}</span>
            </button>
            {#if tagsOpen}
              {#each ide.gitTags as tag (tag.name)}
                <button
                  type="button"
                  class="b-row"
                  class:active={activeFilter === tag.name}
                  title={`${tag.name} (${tag.hash}) · ${tag.relDate} — right-click for Checkout / Push / Delete`}
                  onclick={() => {
                    selectedBranch = null;
                    void ide.setGitLogFilter(tag.name);
                  }}
                  oncontextmenu={(e) => openTagMenu(e, tag)}
                >
                  <span class="b-icon tag">⛊</span>
                  <span class="b-name">{tag.name}</span>
                </button>
              {/each}
            {/if}
          {/if}

          {#if ide.gitStashes.length > 0}
            <button type="button" class="sec-toggle" onclick={() => (stashesOpen = !stashesOpen)}>
              <span class="sec-chev" class:open={stashesOpen}>▸</span>
              <span>Stashes</span>
              <span class="sec-cnt">{ide.gitStashes.length}</span>
            </button>
            {#if stashesOpen}
              {#each ide.gitStashes as st (st.ref)}
                <div
                  class="b-row stash-row"
                  class:active={ide.compareView?.kind === "stash" && ide.compareView.ref === st.ref}
                  role="button"
                  tabindex="0"
                  title={`${st.ref}: ${st.message} (${st.relDate}) — click to preview files`}
                  onclick={() => void ide.inspectStash(st.ref, st.message)}
                  onkeydown={(e) => {
                    if (e.key === "Enter") void ide.inspectStash(st.ref, st.message);
                  }}
                >
                  <span class="b-name">{st.message}</span>
                  <div class="b-acts">
                    <button
                      type="button"
                      class="bact"
                      title="Apply stash (keep in stash list)"
                      onclick={(e) => {
                        e.stopPropagation();
                        void ide.stashApply(st.ref);
                      }}
                    >
                      Apply
                    </button>
                    <button
                      type="button"
                      class="bact"
                      title="Pop stash"
                      onclick={(e) => {
                        e.stopPropagation();
                        void ide.stashPop(st.ref);
                      }}
                    >
                      Pop
                    </button>
                    <button
                      type="button"
                      class="bact"
                      title="Drop stash"
                      onclick={(e) => {
                        e.stopPropagation();
                        void ide.stashDrop(st.ref);
                      }}
                    >
                      ×
                    </button>
                  </div>
                </div>
              {/each}
            {/if}
          {/if}
        </div>
      </div>
    {/if}

    <!-- Pane 2: Commit Graph & List (with Unpushed Tint & Context Menu) -->
    <div class="graph-pane">
      <div class="graph-toolbar">
        <div class="log-search-box">
          <svg
            viewBox="0 0 16 16"
            width="12"
            height="12"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
          >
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
        <select
          class="flt-select"
          class:active={!!authorFilter}
          title="Filter by User (Author)"
          bind:value={authorFilter}
          onchange={applyFilters}
        >
          <option value="">User</option>
          {#each ide.gitAuthors as author}
            <option value={author}>{author}</option>
          {/each}
        </select>

        <select
          class="flt-select"
          class:active={!!sinceFilter}
          title="Filter by Date"
          bind:value={sinceFilter}
          onchange={applyFilters}
        >
          <option value="">Date</option>
          <option value="24 hours ago">Last 24h</option>
          <option value="7 days ago">Last 7 days</option>
          <option value="30 days ago">Last 30 days</option>
          <option value="1 year ago">Last year</option>
        </select>

        <PathInput
          class={pathFilter.trim() ? "flt-path active" : "flt-path"}
          bind:value={pathFilter}
          kind="any"
          title="Choose File or Folder to Filter By"
          root={ide.activeGitDir}
          rootAsEmpty
          pickable={!!ide.activeProject && !ide.activeProject.remoteHost}
          oninput={onSearchInput}
          onpick={applyFilters}
          placeholder="Paths..."
          tooltip="Filter commits touching a file or folder path"
        />

        {#if hasExtraFilters}
          <button type="button" class="mini-btn" title="Clear Filters" onclick={clearFilters}>
            ✕
          </button>
        {/if}

        <span class="filter-pill">{activeFilter === "ALL" ? "All" : activeFilter}</span>
        <button
          type="button"
          class="mini-btn"
          title="Refresh Log"
          onclick={() => void ide.refreshGit()}
        >
          ↻
        </button>
      </div>

      {#if selectedHashes.length > 1}
        <div class="multi-bar">
          <span class="mb-cnt">{selectedHashes.length} commits selected</span>
          <div class="mb-acts">
            <button
              type="button"
              class="mb-btn"
              onclick={() => void ide.cherryPickCommits([...selectedHashes])}
            >
              Cherry-Pick
            </button>
            <button
              type="button"
              class="mb-btn"
              onclick={() =>
                openPrompt({
                  title: `Squash ${selectedHashes.length} Commits`,
                  placeholder: "Combined commit message",
                  initialValue: detail?.subject || "",
                  submitLabel: "Squash",
                  onSubmit: (msg) => void ide.squashCommits([...selectedHashes], msg),
                })}
            >
              Squash...
            </button>
            <button
              type="button"
              class="mb-btn danger"
              onclick={() => void ide.dropCommits([...selectedHashes])}
            >
              Drop
            </button>
            <button
              type="button"
              class="mb-btn"
              onclick={() => {
                if (selectedHash) void ide.selectCommit(selectedHash);
              }}
            >
              Clear
            </button>
          </div>
        </div>
      {/if}

      <div class="pane-scroll" bind:this={logScrollEl}>
        {#if ide.gitLog.length === 0}
          <div class="empty-pane">No commits found.</div>
        {:else}
          {#each ide.gitLog as commit, idx (commit.hash)}
            {@const graphW = Math.max(28, commit.maxLanes * LANE_W + PAD_X + 6)}
            {@const labels = refLabels(commit.refs ?? [])}
            <div
              class="commit-row"
              class:on-head={commit.onHead}
              class:unpushed={commit.unpushed}
              class:incoming={commit.incoming && !commit.unpushed}
              class:selected={selectedHashSet.has(commit.hash)}
              data-hash={commit.hash}
              style:height={`${ROW_H}px`}
              role="button"
              tabindex="0"
              onclick={(e) => handleCommitClick(e, commit, idx)}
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
                      {x1}
                      y1={edge.fromLane === commit.lane ? yMid : 0}
                      {x2}
                      y2={ROW_H}
                      stroke={laneColor(edge.colorIdx)}
                      stroke-width="1.8"
                    />
                  {:else if edge.kind === "merge-in"}
                    <path
                      d={`M ${x1} 0 C ${x1} ${yMid * 0.85}, ${x2} ${yMid * 0.15}, ${x2} ${yMid}`}
                      fill="none"
                      stroke={laneColor(edge.colorIdx)}
                      stroke-width="1.8"
                    />
                  {:else}
                    <path
                      d={`M ${x1} ${yMid} C ${x1} ${ROW_H}, ${x2} ${yMid}, ${x2} ${ROW_H}`}
                      fill="none"
                      stroke={laneColor(edge.colorIdx)}
                      stroke-width="1.8"
                    />
                  {/if}
                {/each}
                {#if commit.hasIncoming}
                  <line
                    x1={laneX(commit.lane)}
                    y1={0}
                    x2={laneX(commit.lane)}
                    y2={ROW_H / 2}
                    stroke={laneColor(commit.incomingColorIdx)}
                    stroke-width="1.8"
                  />
                {/if}
                {#if commit.isHead}
                  <!-- Bullseye double-ring node for HEAD commit -->
                  <circle
                    cx={laneX(commit.lane)}
                    cy={ROW_H / 2}
                    r="5.2"
                    style="fill: var(--bg-surface)"
                    stroke={laneColor(commit.colorIdx)}
                    stroke-width="1.7"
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
                    r="3.5"
                    fill={laneColor(commit.colorIdx)}
                    style="stroke: var(--bg-editor)"
                    stroke-width="1.1"
                  />
                {/if}
              </svg>

              <span class="c-subject">{commit.subject}</span>

              {#if labels.length > 0 || worktreesAt.has(commit.hash)}
                <div class="c-refs">
                  {#each worktreesAt.get(commit.hash) ?? [] as wt (wt.path)}
                    <button
                      type="button"
                      class="ref-tag wt-tag"
                      style:--wtc={worktreeColor(ide.gitWorktrees, wt)}
                      title={`Working tree ${wt.path}${wt.isCurrent ? " (this project)" : " — click to open it"}${
                        wt.changes > 0 ? `\n${wt.changes} uncommitted change(s)` : ""
                      }`}
                      onclick={(e) => {
                        e.stopPropagation();
                        if (!wt.isCurrent) void ide.openWorktree(wt);
                      }}
                    >
                      <span class="wt-sq" aria-hidden="true"></span>{ide.worktreeLabel(
                        wt,
                      )}{#if wt.changes > 0}<span class="wt-dirty">
                          ●{wt.changes}
                        </span>{/if}{#if wt.locked}&nbsp;🔒{/if}
                    </button>
                  {/each}
                  {#if labels.length > 0}
                    {@const first = labels[0]}
                    <span
                      class="ref-label {first.kind}"
                      title={labels.map((l) => l.refs.join("\n")).join("\n")}
                    >
                      <svg
                        class="ref-ico"
                        viewBox="0 0 16 16"
                        width="11"
                        height="11"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="1.4"
                        aria-hidden="true"
                      >
                        <path d="M2 2.5h6.2l5.8 5.8-5.7 5.7-6.3-6.2z" />
                        <circle cx="5.3" cy="5.8" r="1" />
                      </svg>
                      <span class="ref-text">{first.text}</span>
                      {#if labels.length > 1}<span class="ref-more">+{labels.length - 1}</span>{/if}
                    </span>
                  {/if}
                </div>
              {/if}

              <span class="c-author" style:width={`${authorWidth}px`} title={commit.email}>
                {commit.author}
              </span>
              <span class="c-date" title={commit.relDate}>{logDate(commit.dateISO)}</span>
              <span class="c-ci-col">
                {#if ide.getCommitCI(commit.hash)}
                  {@const cci = ide.getCommitCI(commit.hash)!}
                  <button
                    type="button"
                    class="ci-dot"
                    class:ok={cci.status === "success"}
                    class:fail={cci.status === "failure"}
                    class:pend={cci.status === "pending"}
                    class:wait={cci.status === "approval"}
                    title={`CI: ${cci.summary} — click to open the run`}
                    onclick={(e) => {
                      e.stopPropagation();
                      void openCIBadge(cci.url);
                    }}
                  >
                    {cci.status === "success"
                      ? "✓"
                      : cci.status === "failure"
                        ? "!"
                        : cci.status === "approval"
                          ? "⏸"
                          : "●"}
                  </button>
                {/if}
              </span>
            </div>
          {/each}
        {/if}
      </div>
    </div>

    <!-- Pane 3: Changed Files Tree on TOP, Full Commit Message on BOTTOM -->
    <div class="detail-pane">
      <div
        class="pane-resizer left"
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize details column"
        title="Drag to resize · double-click to reset"
        onpointerdown={(e) => startPaneResize(e, "detail")}
        ondblclick={() => resetPaneWidth("detail")}
      ></div>
      <div class="sub-hdr">
        {#if ide.compareView}
          <span class="cmp-title">
            {ide.compareView.kind === "stash"
              ? `Stash: ${ide.compareView.ref} (${rightPaneFiles.length})`
              : `Diff: ${ide.compareView.label} ↔ Local (${rightPaneFiles.length})`}
          </span>
        {:else if selectedHashes.length > 1}
          <span>Changed Files ({rightPaneFiles.length} · {selectedHashes.length} commits)</span>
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
            {ide.compareView
              ? "No differences with working tree."
              : "Select a commit to inspect files."}
          </div>
        {:else if fileTreeMode === "tree"}
          <CommitFileTree
            node={rightPaneTree}
            activePath={ide.activeDiff?.relPath ?? null}
            onSelectFile={openRightFileDiff}
            onContextMenuFile={openRightFileMenu}
          />
        {:else}
          {#each rightPaneFiles as f (f.path)}
            <button
              type="button"
              class="df-row"
              class:active={ide.activeDiff?.relPath === f.path}
              onclick={() => openRightFileDiff(f.path)}
              oncontextmenu={(e) => openRightFileMenu(e, f.path)}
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
          <div class="d-meta">
            <div class="d-line">
              <button
                type="button"
                class="hash-btn"
                title="Copy full commit hash"
                onclick={() => copyHash(detail.hash)}
              >
                {detail.shortHash}
              </button>
              <span class="d-author" title={detail.email}>{detail.author}</span>
              <span class="d-date" title={detail.relDate}>{logDate(detail.dateISO)}</span>
            </div>
            <div class="d-branches">
              {#if detailBranches === null}
                <span class="d-muted">Finding branches…</span>
              {:else if commitBranchesFailed}
                <span class="d-muted">Could not read the branches of this commit</span>
              {:else if detailBranches.length === 0}
                <span class="d-muted">Not on any branch</span>
              {:else}
                <span class="d-muted">
                  In {detailBranches.length}
                  {detailBranches.length === 1 ? "branch" : "branches"}:
                </span>
                {#each showAllCommitBranches ? detailBranches : detailBranches.slice(0, COMMIT_BRANCHES_SHOWN) as ref (ref.kind + ref.name)}
                  <button
                    type="button"
                    class="d-branch {ref.kind}"
                    title={`Show only '${ref.name}' in the log`}
                    onclick={() => showBranchFromDetails(ref)}
                  >
                    {ref.name}
                  </button>
                {/each}
                {#if !showAllCommitBranches && detailBranches.length > COMMIT_BRANCHES_SHOWN}
                  <button
                    type="button"
                    class="d-branch more"
                    onclick={() => (showAllCommitBranches = true)}
                  >
                    +{detailBranches.length - COMMIT_BRANCHES_SHOWN} more
                  </button>
                {/if}
              {/if}
            </div>
          </div>
          {#if detail.body}
            <div class="d-body">{detail.body}</div>
          {/if}
        </div>
      {/if}
    </div>
  </div>
{/if}

{#if ctxMenu}
  <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={ctxMenu.items} onClose={() => (ctxMenu = null)} />
{/if}

{#if promptModal}
  <Dialog
    title={promptModal.title}
    width={420}
    onclose={() => (promptModal = null)}
    onsubmit={submitPrompt}
  >
    <input
      bind:this={promptInputEl}
      bind:value={promptValue}
      class="dlg-input mono"
      placeholder={promptModal.placeholder}
      onkeydown={(e) => {
        if (e.key === "Enter") submitPrompt();
      }}
    />
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => (promptModal = null)}>Cancel</button>
      <button type="button" class="dlg-btn primary" onclick={submitPrompt}>
        {promptModal?.submitLabel}
      </button>
    {/snippet}
  </Dialog>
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
    overflow: hidden;
  }

  .branches-pane,
  .detail-pane {
    position: relative;
  }

  .pane-resizer {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 5px;
    z-index: 5;
    cursor: col-resize;
    touch-action: none;
  }
  .pane-resizer.right {
    right: 0;
  }
  .pane-resizer.left {
    left: 0;
  }
  .pane-resizer:hover,
  .pane-resizer:active {
    background: color-mix(in srgb, var(--accent) 55%, transparent);
  }
  :global(body.col-resizing) {
    cursor: col-resize;
    user-select: none;
  }

  .git-left-rail {
    height: 100%;
    padding: 4px 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2px;
    background: var(--bg-bar);
    border-right: 1px solid var(--border-subtle);
    /* The rail is only 28px wide. When the panel is too short for all the
       buttons, a vertical scrollbar took part of that width, the 22px buttons
       no longer fit and a horizontal scrollbar appeared too. The rail now
       scrolls with the wheel only, without drawing a scrollbar. */
    overflow-x: hidden;
    overflow-y: auto;
    scrollbar-width: none;
  }

  .git-left-rail::-webkit-scrollbar {
    display: none;
  }

  .glr-btn {
    width: 22px;
    height: 22px;
    border-radius: 4px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .glr-btn:hover:not(:disabled) {
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-primary);
  }

  .glr-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .glr-sep {
    width: 14px;
    height: 1px;
    margin: 2px 0;
    background: var(--border-subtle);
    flex-shrink: 0;
  }

  .branch-search-hdr {
    height: 28px;
    padding: 0 7px;
    display: flex;
    align-items: center;
    gap: 6px;
    border-bottom: 1px solid var(--border-subtle);
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .branch-search-input {
    flex: 1;
    min-width: 0;
    background: transparent;
    border: none;
    outline: none;
    font-size: 11.5px;
    color: var(--text-primary);
    -webkit-user-select: text;
    user-select: text;
  }

  .bs-clear {
    width: 16px;
    height: 16px;
    border-radius: 3px;
    color: var(--text-muted);
    font-size: 12px;
  }

  .bs-clear:hover {
    color: var(--text-primary);
    background: var(--bg-hover);
  }

  .sec-toggle {
    width: 100%;
    height: 22px;
    padding: 0 7px;
    margin-top: 4px;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    font-weight: 500;
    color: var(--text-muted);
    text-align: left;
  }

  .sec-toggle:hover {
    color: var(--text-secondary);
  }

  .sec-chev {
    font-size: 9px;
    display: inline-block;
    transition: transform 0.1s;
  }

  .sec-chev.open {
    transform: rotate(90deg);
  }

  .sec-cnt {
    margin-left: auto;
    font-size: 10px;
    opacity: 0.7;
  }
  /* Counts are there when you look for them (hover), not on every header. */
  .sec-toggle:not(:hover) .sec-cnt {
    visibility: hidden;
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
    color: var(--accent-text);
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

  .head-branch {
    margin-left: 4px;
    font-weight: 700;
    color: var(--text-primary);
  }
  .head-badges {
    display: inline-flex;
    gap: 4px;
    flex-shrink: 0;
  }
  .head-pill,
  .sec-sum {
    font-size: 10.5px;
    line-height: 14px;
  }
  .head-pill.out,
  .sec-sum.out {
    color: var(--green);
  }
  .head-pill.in,
  .sec-sum.in {
    color: var(--blue);
  }
  .b-row {
    width: 100%;
    height: 22px;
    padding: 0 7px 0 8px;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 12px;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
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

  .wt-row.current {
    color: var(--text-primary);
  }
  .wt-row.missing .b-name,
  .wt-row.missing .wt-ref {
    color: var(--text-muted);
    text-decoration: line-through;
  }
  .wt-ico {
    flex-shrink: 0;
    color: var(--text-muted);
  }
  .wt-row .b-name {
    flex: 0 1 auto;
    min-width: 56px;
  }
  .wt-ref {
    flex: 1 1 0;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--purple);
  }
  .wt-pill {
    flex-shrink: 0;
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
    line-height: 14px;
    padding: 0 4px;
    border-radius: 7px;
    white-space: nowrap;
  }
  .wt-pill.new {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 16%, transparent);
  }
  .wt-pill.changes {
    color: var(--orange);
    background: color-mix(in srgb, var(--orange) 16%, transparent);
  }
  .wt-pill.state {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 16%, transparent);
  }
  .wt-pill.locked,
  .wt-pill.missing,
  .wt-pill.here {
    color: var(--text-muted);
    background: var(--bg-elevated);
    font-weight: 400;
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
    font-size: 12px;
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
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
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
    -webkit-user-select: text;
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
    color: var(--accent-text);
  }

  .flt-select {
    height: 21px;
    max-width: 110px;
    padding: 0 20px 0 5px;
    border-radius: 4px;
    background-color: transparent;
    border: 1px solid transparent;
    color: var(--text-muted);
    font-size: 11px;
    outline: none;
    cursor: var(--cursor-action);
    flex-shrink: 0;
  }

  .flt-select:hover {
    background-color: color-mix(in srgb, var(--text-primary) 5%, transparent);
    color: var(--text-primary);
  }

  .flt-select.active {
    background-color: color-mix(in srgb, var(--accent) 22%, transparent);
    border-color: color-mix(in srgb, var(--accent) 45%, transparent);
    color: var(--accent-text);
  }

  :global(.flt-path) {
    height: 21px;
    width: 96px;
    padding: 0 6px;
    border-radius: 4px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 10.5px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
    flex-shrink: 0;
  }

  :global(.flt-path:focus),
  :global(.flt-path.active) {
    border-color: var(--accent);
    width: 135px;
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
    cursor: var(--cursor-action);
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 2%, transparent);
    border-left: 2px solid transparent;
  }

  /* Commits belonging to the current branch (HEAD ancestry) -> subtle steel-blue tint */
  .commit-row.on-head {
    background: color-mix(in srgb, var(--accent) 8%, transparent);
  }

  /* Outgoing (local commits not pushed to origin) -> subtle teal/green highlight */
  .commit-row.unpushed {
    background: rgba(62, 184, 160, 0.11);
    border-left-color: #4ec97d;
  }

  /* Incoming (remote commits on tracked upstream not yet pulled) -> subtle blue highlight */
  .commit-row.incoming {
    background: rgba(91, 155, 248, 0.12);
    border-left-color: #5b9bf8;
  }

  .commit-row:hover {
    background: var(--bg-hover);
  }

  .commit-row.unpushed:hover {
    background: rgba(62, 184, 160, 0.17);
  }

  .commit-row.incoming:hover {
    background: rgba(91, 155, 248, 0.18);
  }

  .commit-row.selected {
    background: color-mix(in srgb, var(--accent) 30%, var(--bg-editor));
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
    background: color-mix(in srgb, var(--accent) 16%, transparent);
    color: var(--accent-text);
    border: 1px solid color-mix(in srgb, var(--accent) 34%, transparent);
  }

  .ref-tag.wt-tag {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    background: transparent;
    color: var(--wtc);
    border-color: transparent;
    font-family: inherit;
    font-size: 11px;
    padding: 0 2px;
    cursor: var(--cursor-action);
  }
  .ref-tag.wt-tag:hover {
    background: var(--bg-hover);
  }

  /* Branch / tag label in a log row: quiet text with a small tag icon, no box. */
  .ref-label {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    max-width: 220px;
    font-size: 11px;
    color: var(--text-muted);
    white-space: nowrap;
  }
  .ref-label .ref-ico {
    flex-shrink: 0;
  }
  .ref-label .ref-text {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .ref-label.head {
    color: var(--yellow);
  }
  .ref-label.head .ref-text {
    font-weight: 600;
  }
  .ref-label.local .ref-ico {
    color: var(--accent-text);
  }
  .ref-label.remote .ref-ico {
    color: var(--purple);
  }
  .ref-label.tag .ref-ico {
    color: var(--cyan);
  }
  .ref-more {
    flex-shrink: 0;
    font-size: 10px;
    color: var(--text-muted);
    opacity: 0.85;
  }
  .wt-tag .wt-sq {
    width: 7px;
    height: 7px;
    border-radius: 1.5px;
    background: var(--wtc);
  }
  .wt-tag .wt-dirty {
    margin-left: 3px;
    color: var(--orange);
    font-weight: 600;
  }

  .c-author {
    font-size: 11.5px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .c-date {
    font-size: 11.5px;
    color: var(--text-muted);
    width: 112px;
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
    font-size: 13px;
    font-weight: 600;
    color: var(--text-primary);
    line-height: 1.35;
    -webkit-user-select: text;
    user-select: text;
  }

  .d-body {
    margin: 8px 0 0;
    font-size: 12px;
    line-height: 1.45;
    color: var(--text-secondary);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    -webkit-user-select: text;
    user-select: text;
  }

  .d-meta {
    margin-top: 7px;
    padding-bottom: 7px;
    border-bottom: 1px solid var(--border-subtle);
    display: flex;
    flex-direction: column;
    gap: 5px;
    font-size: 11.5px;
    color: var(--text-secondary);
  }
  .d-line {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .d-author {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .d-date {
    margin-left: auto;
    color: var(--text-muted);
    white-space: nowrap;
  }
  .d-muted {
    color: var(--text-muted);
  }
  .d-branches {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 3px 8px;
  }
  .d-branch {
    padding: 0;
    font-size: 11.5px;
    color: var(--text-primary);
    cursor: var(--cursor-action);
  }
  .d-branch:hover {
    text-decoration: underline;
  }
  .d-branch.head {
    color: var(--yellow);
    font-weight: 600;
  }
  .d-branch.remote {
    color: var(--text-secondary);
  }
  .d-branch.more {
    color: var(--accent-text);
  }

  .hash-btn {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent-text);
    padding: 0 4px;
    margin-left: -4px;
    border-radius: 2px;
    flex-shrink: 0;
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
  .ci-dot {
    width: 15px;
    height: 15px;
    border-radius: 50%;
    font-size: 9px;
    font-weight: 700;
    line-height: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    cursor: var(--cursor-action);
    color: var(--text-muted);
    background: rgba(255, 255, 255, 0.06);
  }

  .ci-dot.ok {
    color: #0b1911;
    background: #4ec97d;
  }

  .ci-dot.fail {
    color: #fff;
    background: #e0535c;
  }

  /* Running: a turning ring, as in the CI tool window (a dot in a pulsing disc read as broken). */
  .ci-dot.pend {
    box-sizing: border-box;
    font-size: 0;
    background: transparent;
    border: 2px solid color-mix(in srgb, #e5c07b 30%, transparent);
    border-top-color: #e5c07b;
    animation: ci-spin 0.9s linear infinite;
  }

  @keyframes ci-spin {
    to {
      transform: rotate(360deg);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .ci-dot.pend {
      animation: none;
      border-color: #e5c07b;
    }
  }

  /* Waiting for someone to approve: it has not started, so it does not pulse like a run. */
  .ci-dot.wait {
    color: var(--text-primary);
    box-shadow: inset 0 0 0 1px var(--text-muted);
  }

  .ci-dot:hover {
    filter: brightness(1.15);
  }

  .ci-dot:not(.pend):hover {
    transform: scale(1.08);
  }

  .c-ci-col {
    width: 22px;
    flex-shrink: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    margin-left: 4px;
  }

  .branch-mode-btn {
    height: 18px;
    padding: 0 5px;
    border-radius: 3px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text-secondary);
    font-size: 10px;
    cursor: var(--cursor-action);
    flex-shrink: 0;
  }
  .branch-mode-btn.on {
    color: var(--accent-text);
    border-color: color-mix(in srgb, var(--accent) 45%, transparent);
  }

  .multi-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 4px 10px;
    background: color-mix(in srgb, var(--accent) 16%, var(--bg-surface));
    border-bottom: 1px solid var(--border);
    flex-shrink: 0;
  }
  .mb-cnt {
    font-size: 11px;
    font-weight: 600;
    color: var(--text-primary);
  }
  .mb-acts {
    display: flex;
    align-items: center;
    gap: 5px;
  }
  .mb-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 3px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 11px;
    cursor: var(--cursor-action);
  }
  .mb-btn:hover {
    background: var(--bg-elevated);
  }
  .mb-btn.danger {
    color: #eb5c66;
    border-color: rgba(235, 92, 102, 0.4);
  }
</style>
