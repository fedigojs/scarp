<script lang="ts">
  import { onDestroy, onMount, untrack } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { ide } from "./lib/state/ide.svelte";
  import { isMac, isRunShortcut } from "./lib/ui/keys";
  import { installDiagnostics, work } from "./lib/diag/diagnostics";
  import * as LifecycleService from "../bindings/scarp/internal/lifecycle/service";
  import {
    BOTTOM_TOOL_TABS,
    SIDE_PANE_TOOL,
    isBottomTool,
    type BottomTool,
    type ToolWindowId,
  } from "./lib/state/toolWindows";
  import type { DockArea } from "./lib/state/ide.svelte";
  import { portal } from "./lib/actions/portal";
  import { toolDrag } from "./lib/state/toolDrag.svelte";
  import ToolStripe from "./lib/components/ToolStripe.svelte";
  import ToolWindowIcon from "./lib/components/ToolWindowIcon.svelte";
  import HoverTip from "./lib/components/HoverTip.svelte";
  import TitleBar from "./lib/components/TitleBar.svelte";
  import ProjectTabs from "./lib/components/ProjectTabs.svelte";
  import FileTree from "./lib/components/FileTree.svelte";
  import TabBar from "./lib/components/TabBar.svelte";
  import BottomPanel from "./lib/components/BottomPanel.svelte";
  import StatusBar from "./lib/components/StatusBar.svelte";
  import WelcomeView from "./lib/components/WelcomeView.svelte";
  import QuickOpen from "./lib/components/QuickOpen.svelte";
  import InteractiveRebaseModal from "./lib/components/InteractiveRebaseModal.svelte";
  import PushModal from "./lib/components/PushModal.svelte";
  import MultiPushDialog from "./lib/components/MultiPushDialog.svelte";
  import NameClashDialog from "./lib/components/NameClashDialog.svelte";
  import ConflictsModal from "./lib/components/ConflictsModal.svelte";
  import GitReflogModal from "./lib/components/GitReflogModal.svelte";
  import BranchCleanupModal from "./lib/components/BranchCleanupModal.svelte";
  import GitRemotesModal from "./lib/components/GitRemotesModal.svelte";
  import GitInitDialog from "./lib/components/GitInitDialog.svelte";
  import CreateRepoDialog from "./lib/components/CreateRepoDialog.svelte";
  import GitBranchCompareModal from "./lib/components/GitBranchCompareModal.svelte";
  import BringInDialog from "./lib/components/BringInDialog.svelte";
  import NewWorktreeDialog from "./lib/components/NewWorktreeDialog.svelte";
  import NewScratchDialog from "./lib/components/NewScratchDialog.svelte";
  import ScratchBindDialog from "./lib/components/ScratchBindDialog.svelte";
  import GitStashPatchModal from "./lib/components/GitStashPatchModal.svelte";
  import SettingsModal from "./lib/components/SettingsModal.svelte";
  import TrustPromptModal from "./lib/components/TrustPromptModal.svelte";
  import GitAccountPromptModal from "./lib/components/GitAccountPromptModal.svelte";
  import StopProcessesModal from "./lib/components/StopProcessesModal.svelte";
  import ConfirmDialog from "./lib/components/ConfirmDialog.svelte";
  import SSHAuthPromptDialog from "./lib/components/SSHAuthPromptDialog.svelte";
  import { sshAuthPrompts } from "./lib/state/sshAuth.svelte";
  import ToolbarCustomizeHost from "./lib/components/ToolbarCustomizeHost.svelte";
  import RunConfigsModal from "./lib/components/RunConfigsModal.svelte";
  import RemoteFolderPickerModal from "./lib/components/RemoteFolderPickerModal.svelte";
  import NavOverlay from "./lib/components/NavOverlay.svelte";
  import NotificationCenter from "./lib/components/NotificationCenter.svelte";
  import CodeEditor, { type CursorInfo } from "./lib/editor/CodeEditor.svelte";
  import DiffView from "./lib/editor/DiffView.svelte";
  import MergeView3Way from "./lib/editor/MergeView3Way.svelte";
  import DiagramPreview from "./lib/editor/DiagramPreview.svelte";
  import MarkdownPreview from "./lib/editor/MarkdownPreview.svelte";
  import HttpClientPanel from "./lib/editor/HttpClientPanel.svelte";
  import CsvTable from "./lib/editor/CsvTable.svelte";
  import { isDelimitedText } from "./lib/editor/tableData";
  import MediaViewer from "./lib/editor/MediaViewer.svelte";
  import type { FileChangeEvent } from "../bindings/scarp/internal/workspace/models";
  import type {
    ConfigChangedEvent,
    DiagnosticsEvent,
    IndexProgressEvent,
    ServerStatusEvent,
  } from "../bindings/scarp/internal/lsp/models";
  import type {
    DockerLogEvent,
    HelperStatus,
    AuthPrompt,
    RemoteFSChangeEvent,
  } from "../bindings/scarp/internal/remote/models";
  import { ci } from "./lib/ci/ci.svelte";
  import * as ToolWindowService from "../bindings/scarp/internal/toolwindow/service";
  import * as OpenWithService from "../bindings/scarp/internal/openwith/service";
  import type { ToolProgressEvent } from "../bindings/scarp/internal/tools/models";
  import type { ProgressEvent as GitProgressEvent } from "../bindings/scarp/internal/git/models";
  import type { UpdateProgressEvent } from "../bindings/scarp/internal/updater/models";
  import type { TestEvent } from "../bindings/scarp/internal/testrunner/models";
  import type { DebugEvent } from "../bindings/scarp/internal/debug/models";
  import type { TermActivity } from "./lib/state/projectActivity";

  let editorRef: ReturnType<typeof CodeEditor> | undefined = $state();
  let cursor = $state<CursorInfo>({ line: 1, col: 1, selectedChars: 0, lineCount: 1 });
  let gitChangesCount = $derived(ide.gitStatus?.changes?.length ?? 0);

  type PreviewMode = "code" | "split" | "preview";
  let previewModeByTab = $state<Record<string, PreviewMode>>({});
  let previewSplitRatio = $state(46); // % width for code pane in Split preview mode

  function previewKindForLang(
    lang: string,
  ): "plantuml" | "mermaid" | "svg" | "markdown" | "http" | null {
    if (
      lang === "plantuml" ||
      lang === "mermaid" ||
      lang === "svg" ||
      lang === "markdown" ||
      lang === "http"
    ) {
      return lang;
    }
    return null;
  }

  let activePreviewKind = $derived.by((): ReturnType<typeof previewKindForLang> | "table" => {
    const tab = ide.activeTab;
    if (!tab || tab.isBinary) return null;
    if (isDelimitedText(tab.id)) return "table";
    return previewKindForLang(tab.language);
  });

  let activePreviewMode = $derived.by<PreviewMode>(() => {
    if (!ide.activeTab || !activePreviewKind) return "code";
    const saved = previewModeByTab[ide.activeTab.id];
    if (saved) return saved;
    if (activePreviewKind === "svg" || activePreviewKind === "table") return "preview";
    return "split";
  });

  // The quit guard (Cmd+Q, closing the window) holds the quit while tabs have unsaved changes.
  $effect(() => {
    const n = ide.unsavedTabs.length;
    void LifecycleService.SetUnsavedFiles(n).catch(() => undefined);
  });

  // Sending from an .http file (gutter ▶ / ⌘↵) needs the HTTP Client pane to be visible.
  let handledHttpSend = 0;
  $effect(() => {
    const req = ide.httpSendRequest;
    if (!req || req.nonce === handledHttpSend) return;
    handledHttpSend = req.nonce;
    untrack(() => {
      if (ide.activeTab?.id === req.tabId && activePreviewMode === "code")
        setActivePreviewMode("split");
    });
  });

  // A jump to a line of a CSV file (from Search, for example) needs the text, not the table.
  let handledTableJump = 0;
  $effect(() => {
    const jump = ide.pendingJump;
    if (!jump || jump.seq === handledTableJump || jump.filePath !== ide.activeTab?.id) return;
    handledTableJump = jump.seq;
    untrack(() => {
      if (jump.line > 1 && activePreviewKind === "table" && activePreviewMode === "preview")
        setActivePreviewMode("code");
    });
  });

  function setActivePreviewMode(mode: PreviewMode) {
    if (!ide.activeTab) return;
    previewModeByTab = { ...previewModeByTab, [ide.activeTab.id]: mode };
  }

  function startPreviewSplitResize(e: MouseEvent) {
    e.preventDefault();
    const wrap = (e.currentTarget as HTMLElement)?.parentElement;
    if (!wrap) return;
    const rect = wrap.getBoundingClientRect();
    const onMove = (ev: MouseEvent) => {
      const pct = ((ev.clientX - rect.left) / Math.max(rect.width, 1)) * 100;
      previewSplitRatio = Math.max(20, Math.min(80, Math.round(pct)));
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  let unsubs: Array<() => void> = [];

  // Workspace Trust & Run Configurations follow the active project.
  $effect(() => {
    const root = ide.activeProject?.info.root;
    if (!root) return;
    void ide.refreshTrust(root);
    void ide.loadRunConfigs(root);
  });

  // The title bar lists the run configurations of every open project.
  $effect(() => {
    void ide.projects.length;
    untrack(() => ide.loadMissingRunConfigs());
  });

  $effect(() => {
    editorRef?.pruneCache(ide.openTabIdSet);
  });

  function openCommitPanel() {
    void ide.handleFocusLossAutoSave();
    ide.sidebarTool = "git";
    ide.sidebarVisible = true;
    void ide.refreshGit();
  }

  function toggleGitLog() {
    ide.toggleBottomTool("gitLog");
  }

  function toggleTerminal() {
    ide.toggleBottomTool("terminal");
  }

  function openSearchPanel() {
    ide.sidebarTool = "search";
    ide.sidebarVisible = true;
  }

  // ---- Bottom tool windows: docks, floating windows and tear-off ----
  let parkEl = $state<HTMLElement>();
  let bottomSlotEl = $state<HTMLElement>();
  let leftSlotEl = $state<HTMLElement>();
  let rightSlotEl = $state<HTMLElement>();
  let topSplitEl = $state<HTMLElement>();
  let floatEls = $state<Partial<Record<BottomTool, HTMLElement>>>({});
  /** Tools opened at least once; they stay mounted from then on. */
  let mountedTools = $state<BottomTool[]>([]);

  $effect(() => {
    const visible = (Object.keys(BOTTOM_TOOL_TABS) as BottomTool[]).filter((t) =>
      ide.isToolVisible(t),
    );
    untrack(() => {
      const add = visible.filter((t) => !mountedTools.includes(t));
      if (add.length) mountedTools = [...mountedTools, ...add];
    });
  });

  // Each project keeps its own tool panels; save the active one's when they change.
  $effect(() => {
    const root = ide.activeProjectRoot;
    if (!root || ide.isToolWindow) return;
    const json = ide.activePanelJSON();
    untrack(() => ide.queuePanelSave(root, json));
  });

  // Tool windows show the Terminal of the project active here.
  $effect(() => {
    const state = ide.toolWindowMainState(ide.activeProjectRoot || "__default__");
    void ToolWindowService.SetMainState(state).catch(() => undefined);
  });

  // Tools in their own window show this window's state of them (toolWindowMirror.ts).
  // Streaming output (tests, runs) changes the mirror many times a second: send the latest
  // state at most every MIRROR_INTERVAL ms per tool, and nothing when it did not change.
  const MIRROR_INTERVAL = 100;
  const mirrorSent: Record<string, string> = {};
  const mirrorTimers: Record<string, ReturnType<typeof setTimeout>> = {};
  const mirrorLatest: Record<string, string> = {};
  function sendMirror(tool: string) {
    delete mirrorTimers[tool];
    const state = mirrorLatest[tool];
    if (state === undefined || state === mirrorSent[tool]) return;
    mirrorSent[tool] = state;
    void ToolWindowService.SetMirror(tool, state).catch(() => undefined);
  }
  $effect(() => {
    for (const tool of ide.toolWindowOpen) {
      mirrorLatest[tool] = ide.toolWindowMirror(tool);
      if (!(tool in mirrorSent)) sendMirror(tool);
      else if (!mirrorTimers[tool])
        mirrorTimers[tool] = setTimeout(() => sendMirror(tool), MIRROR_INTERVAL);
    }
    for (const tool of Object.keys(mirrorSent)) {
      if (!ide.toolWindowOpen.includes(tool as BottomTool)) delete mirrorSent[tool];
    }
  });

  let floatTools = $derived(
    (Object.keys(BOTTOM_TOOL_TABS) as BottomTool[]).filter(
      (t) => ide.toolDocks[t].mode === "float" && ide.floatStack.includes(t),
    ),
  );

  let bottomShown = $derived(
    ide.areaOpen.bottom &&
      !!ide.areaTool.bottom &&
      ide.toolDocks[ide.areaTool.bottom].mode === "bottom",
  );

  function sideShown(area: "left" | "right"): boolean {
    const t = ide.areaTool[area];
    return ide.areaOpen[area] && !!t && ide.toolDocks[t].mode === area;
  }

  function sideWidth(area: "left" | "right"): string {
    const t = ide.areaTool[area];
    return `${t ? ide.toolDocks[t].size : 440}px`;
  }

  function targetFor(tool: BottomTool): HTMLElement | undefined {
    if (!ide.isToolVisible(tool)) return parkEl;
    const mode = ide.toolDocks[tool].mode;
    if (mode === "float") return floatEls[tool] ?? parkEl;
    if (mode === "window") return parkEl; // not mounted here: its own window shows it
    return { bottom: bottomSlotEl, left: leftSlotEl, right: rightSlotEl }[mode] ?? parkEl;
  }

  let dockDrag = $state<{ tool: BottomTool; zone: DockArea | null } | null>(null);
  let dockZones = $state<Record<DockArea, DOMRect> | null>(null);
  const ZONE = 56;

  function computeZones(): Record<DockArea, DOMRect> | null {
    const r = topSplitEl?.parentElement?.getBoundingClientRect();
    if (!r) return null;
    return {
      left: new DOMRect(r.left, r.top, ZONE, r.height),
      right: new DOMRect(r.right - ZONE, r.top, ZONE, r.height),
      bottom: new DOMRect(r.left + ZONE, r.bottom - ZONE, r.width - 2 * ZONE, ZONE),
    };
  }

  /** The area the dragged window would take if dropped now. */
  let dockPreview = $derived.by(() => {
    const zone = dockDrag?.zone;
    const r = topSplitEl?.parentElement?.getBoundingClientRect();
    if (!zone || !r || !dockDrag) return null;
    const size = Math.min(ide.toolDocks[dockDrag.tool].size, r.width * 0.6);
    if (zone === "left") return new DOMRect(r.left, r.top, size, r.height);
    if (zone === "right") return new DOMRect(r.right - size, r.top, size, r.height);
    const h = Math.min(ide.bottomHeight, r.height * 0.6);
    return new DOMRect(r.left, r.bottom - h, r.width, h);
  });

  function zoneAt(x: number, y: number): DockArea | null {
    if (!dockZones) return null;
    for (const [zone, r] of Object.entries(dockZones) as [DockArea, DOMRect][]) {
      if (x >= r.left && x <= r.right && y >= r.top && y <= r.bottom) return zone;
    }
    return null;
  }

  const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));

  /** Dragging a tool window's header moves a floating window, or tears a docked one off. */
  function startHeaderDrag(tool: BottomTool, e: PointerEvent) {
    if (e.button !== 0) return;
    const panel = (e.currentTarget as HTMLElement).closest(".bottom-panel") as HTMLElement | null;
    const startX = e.clientX;
    const startY = e.clientY;
    let started = false;
    let offX = 0;
    let offY = 0;

    const onMove = (ev: PointerEvent) => {
      if (!started) {
        if (Math.hypot(ev.clientX - startX, ev.clientY - startY) < 6) return;
        started = true;
        const dock = ide.toolDocks[tool];
        if (dock.mode !== "float") {
          const r = panel?.getBoundingClientRect();
          const w = clamp(r?.width ?? 720, 360, 900);
          const h = clamp(r?.height ?? 360, 220, 520);
          offX = clamp(startX - (r?.left ?? startX), 20, w - 60);
          offY = clamp(startY - (r?.top ?? startY), 4, 24);
          ide.moveToolTo(tool, "float", { x: ev.clientX - offX, y: ev.clientY - offY, w, h });
        } else {
          offX = startX - dock.x;
          offY = startY - dock.y;
        }
        dockZones = computeZones();
        dockDrag = { tool, zone: null };
        document.body.classList.add("tool-dragging");
      }
      const d = ide.toolDocks[tool];
      d.x = clamp(ev.clientX - offX, 80 - d.w, window.innerWidth - 80);
      d.y = clamp(ev.clientY - offY, 0, window.innerHeight - 40);
      if (dockDrag) dockDrag.zone = zoneAt(ev.clientX, ev.clientY);
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      if (!started) return;
      document.body.classList.remove("tool-dragging");
      const zone = dockDrag?.zone ?? null;
      dockDrag = null;
      dockZones = null;
      if (zone) ide.moveToolTo(tool, zone);
      else ide.saveToolDocks();
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  function startFloatResize(e: PointerEvent, tool: BottomTool, edge: "e" | "s" | "w" | "se") {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const d = ide.toolDocks[tool];
    const start = { x: e.clientX, y: e.clientY, left: d.x, w: d.w, h: d.h };
    const onMove = (ev: PointerEvent) => {
      const dx = ev.clientX - start.x;
      const dy = ev.clientY - start.y;
      if (edge === "e" || edge === "se") d.w = clamp(start.w + dx, 280, window.innerWidth);
      if (edge === "s" || edge === "se") d.h = clamp(start.h + dy, 160, window.innerHeight);
      if (edge === "w") {
        const w = clamp(start.w - dx, 280, window.innerWidth);
        d.x = start.left + (start.w - w);
        d.w = w;
      }
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      ide.saveToolDocks();
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  function startDockResize(e: MouseEvent, area: "left" | "right") {
    const tool = ide.areaTool[area];
    if (!tool) return;
    e.preventDefault();
    const d = ide.toolDocks[tool];
    const startX = e.clientX;
    const startW = d.size;
    const onMove = (ev: MouseEvent) => {
      const dx = ev.clientX - startX;
      d.size = clamp(area === "left" ? startW + dx : startW - dx, 260, window.innerWidth * 0.7);
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
      ide.saveToolDocks();
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  // Keep floating windows reachable when the app window shrinks.
  function keepFloatsOnScreen() {
    for (const t of ide.floatStack) {
      const d = ide.toolDocks[t];
      d.x = clamp(d.x, 80 - d.w, window.innerWidth - 80);
      d.y = clamp(d.y, 0, window.innerHeight - 40);
    }
  }

  function isToolActive(id: ToolWindowId): boolean {
    const pane = SIDE_PANE_TOOL[id];
    if (pane) return ide.isPaneToolOpen(pane);
    return isBottomTool(id) && ide.isToolVisible(id);
  }

  function toolBadge(id: ToolWindowId): number {
    if (id === "commit") return gitChangesCount;
    if (id === "problems") return ide.totalProblemErrors;
    if (id === "run") return ide.runningRunCount;
    if (id === "ci") return ci.unseenFailures;
    return 0;
  }

  /** Click on a stripe button: toggles its tool window. */
  function activateTool(id: ToolWindowId) {
    const pane = SIDE_PANE_TOOL[id];
    if (pane && ide.isPaneToolOpen(pane)) {
      ide.hidePane(ide.sideOfPaneTool(pane));
      return;
    }
    switch (id) {
      case "project":
        ide.sidebarTool = "files";
        ide.sidebarVisible = true;
        break;
      case "search":
        openSearchPanel();
        break;
      case "commit":
        openCommitPanel();
        break;
      case "remote":
        ide.sidebarTool = "remote";
        ide.sidebarVisible = true;
        void ide.refreshSSHHosts();
        break;
      default:
        if (isBottomTool(id)) ide.toggleBottomTool(id);
        break;
    }
  }

  function handleMenuCommand(cmd: string) {
    switch (cmd) {
      case "open-folder":
        void ide.openFolderDialog();
        break;
      case "new-file":
        ide.startInlineCreate("file");
        break;
      case "save":
        void ide.saveActiveTab();
        break;
      case "save-all":
        void ide.saveAllDirtyTabs(false);
        break;
      case "settings":
        ide.openSettings();
        break;
      case "check-updates":
        ide.openSettings("interface");
        void ide.checkForUpdates(false);
        break;
      case "close-tab":
        ide.closeActiveTab();
        break;
      case "close-project":
        ide.closeActiveProject();
        break;
      case "prev-project":
        ide.prevProject();
        break;
      case "next-project":
        ide.nextProject();
        break;
      case "search-everywhere":
        void ide.openQuickOpen("all");
        break;
      case "quick-open":
        void ide.openQuickOpen("files");
        break;
      case "goto-symbol":
        void ide.openQuickOpen("symbols");
        break;
      case "goto-line":
        ide.openGoToLine();
        break;
      case "format-file":
        void ide.formatActiveTab();
        break;
      case "file-structure":
        void ide.openFileStructure();
        break;
      case "nav-back":
        void ide.navigateBack();
        break;
      case "nav-forward":
        void ide.navigateForward();
        break;
      case "find-in-project":
        openSearchPanel();
        break;
      case "toggle-project":
        if (ide.sidebarVisible && ide.sidebarTool === "files") {
          ide.sidebarVisible = false;
        } else {
          ide.sidebarTool = "files";
          ide.sidebarVisible = true;
        }
        break;
      case "toggle-sidebar":
        ide.sidebarVisible = !ide.sidebarVisible;
        break;
      case "toggle-bottom":
        ide.toggleBottomArea();
        break;
      case "toggle-terminal":
        toggleTerminal();
        break;
      case "export-logs":
        void ide.exportLogs();
        break;
      case "show-logs":
        ide.showLogs();
        break;
      case "reveal-log":
        void ide.revealLogFile();
        break;
      case "activity-log":
        ide.toggleBottomTool("activity");
        break;
      case "git-commit":
        openCommitPanel();
        break;
      case "git-log":
        toggleGitLog();
        break;
      case "git-fetch":
        void ide.fetchRepo();
        break;
      case "git-pull":
        void ide.updateBranch("");
        break;
      case "git-push":
        void ide.openPushDialog();
        break;
    }
  }

  let lastShiftTapAt = 0;

  function handleGlobalKeydown(e: KeyboardEvent) {
    // Double Shift -> Search Everywhere
    if (e.key === "Shift" && !e.metaKey && !e.ctrlKey && !e.altKey && !e.repeat) {
      const now = Date.now();
      if (now - lastShiftTapAt < 340) {
        lastShiftTapAt = 0;
        e.preventDefault();
        void ide.openQuickOpen("all");
        return;
      }
      lastShiftTapAt = now;
      return;
    } else if (e.key !== "Shift") {
      lastShiftTapAt = 0;
    }

    // ⌃R (Shift+F10 off macOS) → Run selected Run Configuration. Not inside the terminal on
    // macOS, where ⌃R is shell history search.
    if (isRunShortcut(e)) {
      const inTerminal = (e.target as HTMLElement | null)?.closest?.(".xterm");
      if (!(isMac && inTerminal)) {
        e.preventDefault();
        void ide.runConfiguration();
        return;
      }
    }

    if (
      e.key === "Escape" &&
      !ide.quickOpenVisible &&
      !ide.rebaseDialog &&
      !ide.pushDialog &&
      !ide.conflictsDialogOpen &&
      !ide.activeConflict &&
      !ide.settingsOpen &&
      !ide.navOverlay
    ) {
      if (ide.notificationsDrawerOpen) {
        ide.notificationsDrawerOpen = false;
        return;
      }
      if (ide.activeDiff) {
        ide.closeDiff();
        return;
      }
    }

    // Debugger stepping shortcuts when paused (F8 Step Over, F7 Step Into, Shift+F8 Step Out, F9 Resume)
    if (ide.debugState === "paused" && !ide.activeConflict) {
      if (e.key === "F8" && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
        e.preventDefault();
        void ide.debugStepOver();
        return;
      }
      if (e.key === "F8" && e.shiftKey && !e.metaKey && !e.ctrlKey) {
        e.preventDefault();
        void ide.debugStepOut();
        return;
      }
      if (e.key === "F7" && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
        e.preventDefault();
        void ide.debugStepInto();
        return;
      }
      if (e.key === "F9" && !e.metaKey && !e.ctrlKey) {
        e.preventDefault();
        void ide.debugContinue();
        return;
      }
    }
    if (ide.debugState !== "idle" && (e.metaKey || e.ctrlKey) && e.key === "F2") {
      e.preventDefault();
      void ide.debugStop();
      return;
    }

    // Shift+F12 / Alt+F7 -> Find Usages; Shift+F6 -> Rename Symbol (without Cmd)
    if (e.shiftKey && e.key === "F12" && !e.metaKey && !e.ctrlKey) {
      if (ide.activeTab && !ide.activeTab.isBinary) {
        e.preventDefault();
        void ide.lspFindReferences(
          ide.activeTab.id,
          ide.activeTab.language,
          cursor.line - 1,
          cursor.col - 1,
        );
      }
      return;
    }
    if (e.altKey && e.key === "F7") {
      if (ide.activeTab && !ide.activeTab.isBinary) {
        e.preventDefault();
        void ide.lspFindReferences(
          ide.activeTab.id,
          ide.activeTab.language,
          cursor.line - 1,
          cursor.col - 1,
        );
      }
      return;
    }
    if (e.shiftKey && e.key === "F6" && !e.metaKey && !e.ctrlKey) {
      if (ide.activeTab && !ide.activeTab.isBinary) {
        e.preventDefault();
        ide.openRenameSymbol(
          ide.activeTab.id,
          ide.activeTab.language,
          cursor.line - 1,
          cursor.col - 1,
        );
      }
      return;
    }

    const mod = e.metaKey || e.ctrlKey;
    if (!mod) return;
    const key = e.key.toLowerCase();

    if (key === "p") {
      e.preventDefault();
      void ide.openQuickOpen("files");
    } else if (key === "a" && e.shiftKey) {
      e.preventDefault();
      void ide.openQuickOpen("actions");
    } else if (key === "e") {
      e.preventDefault();
      void ide.openQuickOpen("recent");
    } else if (key === "o" && e.altKey) {
      e.preventDefault();
      void ide.openQuickOpen("symbols");
    } else if (key === "o" && e.shiftKey) {
      e.preventDefault();
      void ide.openQuickOpen("files");
    } else if (key === "o") {
      e.preventDefault();
      void ide.openFolderDialog();
    } else if (key === "s" && e.altKey) {
      e.preventDefault();
      void ide.saveAllDirtyTabs(false);
    } else if (key === "s") {
      e.preventDefault();
      void ide.saveActiveTab();
    } else if (key === "w" && e.shiftKey) {
      e.preventDefault();
      ide.closeActiveProject();
    } else if (key === "w") {
      e.preventDefault();
      ide.closeActiveTab();
    } else if (e.shiftKey && (e.code === "BracketLeft" || key === "[")) {
      e.preventDefault();
      ide.prevProject();
    } else if (e.shiftKey && (e.code === "BracketRight" || key === "]")) {
      e.preventDefault();
      ide.nextProject();
    } else if (!e.shiftKey && (e.code === "BracketLeft" || key === "[")) {
      e.preventDefault();
      void ide.navigateBack();
    } else if (!e.shiftKey && (e.code === "BracketRight" || key === "]")) {
      e.preventDefault();
      void ide.navigateForward();
    } else if (key === "l" && e.altKey) {
      e.preventDefault();
      void ide.formatActiveTab();
    } else if (key === "l") {
      e.preventDefault();
      ide.openGoToLine();
    } else if (key === "\\") {
      e.preventDefault();
      ide.splitTabRight();
    } else if (e.key === "F12") {
      e.preventDefault();
      void ide.openFileStructure();
    } else if (key === "1") {
      e.preventDefault();
      if (ide.sidebarVisible && ide.sidebarTool === "files") {
        ide.sidebarVisible = false;
      } else {
        ide.sidebarTool = "files";
        ide.sidebarVisible = true;
      }
    } else if (key === "b") {
      const target = e.target as HTMLElement | null;
      if (target?.closest(".cm-editor")) {
        // Inside the editor, let Cmd+B perform Go to Declaration / Usages
        return;
      }
      e.preventDefault();
      ide.sidebarVisible = !ide.sidebarVisible;
    } else if (key === "=" || key === "+") {
      e.preventDefault();
      void ide.adjustUIScale(5);
    } else if (key === "-") {
      e.preventDefault();
      void ide.adjustUIScale(-5);
    } else if (key === "0") {
      e.preventDefault();
      void ide.resetUIScale();
    } else if (key === "j") {
      e.preventDefault();
      ide.toggleBottomArea();
    } else if (key === "n" && e.shiftKey && ide.settings.scratchesEnabled) {
      e.preventDefault();
      ide.scratches.newFile();
    } else if (key === "n") {
      e.preventDefault();
      ide.startInlineCreate("file");
    } else if (key === "f" && e.shiftKey) {
      e.preventDefault();
      openSearchPanel();
    } else if (key === "`" || e.code === "Backquote") {
      e.preventDefault();
      toggleTerminal();
    } else if (key === "k" && e.shiftKey) {
      e.preventDefault();
      void ide.openPushDialog();
    } else if (key === "k") {
      e.preventDefault();
      openCommitPanel();
    } else if (key === "9") {
      e.preventDefault();
      toggleGitLog();
    } else if (key === "4") {
      e.preventDefault();
      ide.toggleBottomTool("run");
    } else if (key === "5") {
      e.preventDefault();
      ide.toggleBottomTool("debug");
    } else if (key === "6") {
      e.preventDefault();
      ide.toggleBottomTool("problems");
    } else if (key === "7") {
      e.preventDefault();
      ide.toggleBottomTool("database");
    } else if (key === "8") {
      e.preventDefault();
      ide.toggleBottomTool("docker");
    } else if (key === "t") {
      e.preventDefault();
      void ide.updateBranch("");
    } else if (key === ",") {
      e.preventDefault();
      ide.openSettings();
    }
  }

  // Scratches follow the project in front and their settings (also when saved elsewhere).
  $effect(() => {
    void ide.activeProjectRoot;
    void ide.settings.scratchesFolder;
    void ide.showHidden;
    if (ide.settings.scratchesEnabled || untrack(() => ide.scratches.info)) {
      untrack(() => void ide.scratches.load());
    }
  });

  let dragging = $state<"sidebar" | "bottom" | null>(null);

  function startSidebarResize(e: MouseEvent) {
    e.preventDefault();
    dragging = "sidebar";
    const startX = e.clientX;
    const startW = ide.sidebarWidth;

    const onMove = (ev: MouseEvent) => {
      ide.sidebarWidth = Math.max(190, Math.min(540, startW + (ev.clientX - startX)));
    };
    const onUp = () => {
      dragging = null;
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  function startRightPaneResize(e: MouseEvent) {
    e.preventDefault();
    dragging = "sidebar";
    const startX = e.clientX;
    const startW = ide.rightPaneWidth;

    const onMove = (ev: MouseEvent) => {
      ide.rightPaneWidth = Math.max(190, Math.min(640, startW - (ev.clientX - startX)));
    };
    const onUp = () => {
      dragging = null;
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  function startBottomResize(e: MouseEvent) {
    e.preventDefault();
    dragging = "bottom";
    const startY = e.clientY;
    const startH = ide.bottomHeight;

    const onMove = (ev: MouseEvent) => {
      ide.bottomHeight = Math.max(150, Math.min(580, startH - (ev.clientY - startY)));
    };
    const onUp = () => {
      dragging = null;
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }

  onMount(() => {
    ci.startWatching();
    ci.startBranchStatus();
    unsubs.push(installDiagnostics());
    // Files opened from Finder: subscribe first, then take the ones that came before the UI
    // (a cold start by double click), so none falls between the two.
    unsubs.push(
      Events.On("app:open-files", (ev: { data?: string[] }) => {
        if (Array.isArray(ev?.data)) void ide.openExternalFiles(ev.data);
      }),
    );
    void ide
      .init()
      .then(() => ide.restoreToolWindows())
      .catch(() => {})
      .then(async () => {
        const pending = await OpenWithService.TakePending().catch(() => []);
        if (pending?.length) await ide.openExternalFiles(pending);
      });

    const onWindowBlur = () => {
      void ide.handleFocusLossAutoSave();
    };
    const onWindowFocus = () => {
      void ide.refreshGitOnFocus();
    };
    const onVisibilityChange = () => {
      if (document.hidden) {
        void ide.handleFocusLossAutoSave();
      } else {
        void ide.refreshGitOnFocus();
      }
    };
    window.addEventListener("blur", onWindowBlur);
    window.addEventListener("focus", onWindowFocus);
    window.addEventListener("pagehide", onWindowBlur);
    window.addEventListener("beforeunload", onWindowBlur);
    document.addEventListener("visibilitychange", onVisibilityChange);
    unsubs.push(
      () => window.removeEventListener("blur", onWindowBlur),
      () => window.removeEventListener("focus", onWindowFocus),
      () => window.removeEventListener("pagehide", onWindowBlur),
      () => window.removeEventListener("beforeunload", onWindowBlur),
      () => document.removeEventListener("visibilitychange", onVisibilityChange),
    );

    // Native macOS application/window focus-loss hook (guaranteed even when focus wasn't inside an input!)
    unsubs.push(
      Events.On("app:confirm-quit", () => {
        void ide.confirmQuitWithRunningProcesses();
      }),
      Events.On("app:focus-lost", () => {
        void ide.handleFocusLossAutoSave();
      }),
    );

    void ide.loadAppearance();
    unsubs.push(
      Events.On("appearance:changed", () => {
        void ide.loadAppearance();
      }),
    );

    unsubs.push(
      Events.On("workspace:fs-change", (ev: { data?: FileChangeEvent }) => {
        work.event("workspace:fs-change");
        if (ev?.data) {
          void ide.handleFSChange(ev.data);
        }
      }),
    );

    // Tool windows (a tool in its own native window) and settings saved in them.
    unsubs.push(
      Events.On(
        "settings:changed",
        (ev: { data?: Parameters<typeof ide.onSettingsChanged>[0] }) => {
          ide.onSettingsChanged(ev?.data);
        },
      ),
      Events.On("memory:pressure", (ev: { data?: Parameters<typeof ide.onMemoryPressure>[0] }) => {
        if (ev?.data) ide.onMemoryPressure(ev.data);
      }),
      Events.On("toolwindow:closed", (ev: { data?: { tool?: string; mode?: string } }) => {
        if (ev?.data?.tool) void ide.onToolWindowClosed(ev.data.tool, ev.data.mode ?? "");
      }),
      Events.On("toolwindow:show-in-main", (ev: { data?: string }) => {
        if (typeof ev?.data === "string") ide.handleShowInMain(ev.data);
      }),
    );

    unsubs.push(
      Events.On("menu:command", (ev: { data?: string }) => {
        if (typeof ev?.data === "string") {
          handleMenuCommand(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("lsp:diagnostics", (ev: { data?: DiagnosticsEvent }) => {
        work.event("lsp:diagnostics");
        if (ev?.data) {
          ide.handleLSPDiagnostics(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("lsp:status", (ev: { data?: ServerStatusEvent }) => {
        work.event("lsp:status");
        if (ev?.data) ide.handleLSPServerStatus(ev.data);
      }),
      Events.On("lsp:configChanged", (ev: { data?: ConfigChangedEvent }) => {
        if (ev?.data) void ide.handleLSPConfigChanged(ev.data);
      }),
    );

    unsubs.push(
      Events.On("lsp:index-progress", (ev: { data?: IndexProgressEvent }) => {
        work.event("lsp:index-progress");
        if (ev?.data) {
          ide.handleIndexProgress(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("remote:docker-log", (ev: { data?: DockerLogEvent }) => {
        work.event("remote:docker-log");
        if (ev?.data) {
          ide.handleDockerLogEvent(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("git:progress", (ev: { data?: GitProgressEvent }) => {
        work.event("git:progress");
        if (ev?.data) {
          ide.handleGitProgress(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("remote:auth-prompt", (ev: { data?: AuthPrompt }) => {
        if (ev?.data) sshAuthPrompts.add(ev.data);
      }),
      Events.On("remote:auth-prompt-done", (ev: { data?: string }) => {
        if (ev?.data) sshAuthPrompts.remove(ev.data);
      }),
    );

    unsubs.push(
      Events.On("remote:helper-status", (ev: { data?: HelperStatus }) => {
        if (ev?.data) {
          ide.handleHelperStatus(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("remote:fs-change", (ev: { data?: RemoteFSChangeEvent }) => {
        work.event("remote:fs-change");
        if (ev?.data) {
          void ide.handleRemoteFSChange(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("tools:progress", (ev: { data?: ToolProgressEvent }) => {
        work.event("tools:progress");
        if (ev?.data) {
          ide.handleToolProgress(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("updater:progress", (ev: { data?: UpdateProgressEvent }) => {
        if (ev?.data) {
          ide.handleUpdateProgress(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("terminal:activity", (ev: { data?: TermActivity }) => {
        if (ev?.data) ide.onTerminalActivity(ev.data);
      }),
      Events.On("terminal:exit", (ev: { data?: { sessionId?: string } }) => {
        if (ev?.data?.sessionId) ide.onTerminalSessionExit(ev.data.sessionId);
      }),
    );
    void ide.loadTerminalActivity();

    unsubs.push(
      Events.On("testrunner:event", (ev: { data?: TestEvent }) => {
        work.event("testrunner:event");
        if (ev?.data) {
          ide.handleTestEvent(ev.data);
        }
      }),
    );

    unsubs.push(
      Events.On("debug:event", (ev: { data?: DebugEvent }) => {
        work.event("debug:event");
        if (ev?.data) {
          void ide.handleDebugEvent(ev.data);
        }
      }),
    );

    window.addEventListener("keydown", handleGlobalKeydown);
  });

  onDestroy(() => {
    for (const off of unsubs) off();
    window.removeEventListener("keydown", handleGlobalKeydown);
  });
</script>

<svelte:window onresize={keepFloatsOnScreen} />

<div class="shell" class:dragging={dragging !== null}>
  <TitleBar />
  <ProjectTabs />

  <div class="workspace-body">
    {#if ide.toolLayout.leftTop.length + ide.toolLayout.leftBottom.length > 0 || toolDrag.active}
      <ToolStripe side="left" isActive={isToolActive} badge={toolBadge} onActivate={activateTool} />
    {/if}

    <div class="main-column">
      <div class="top-split" bind:this={topSplitEl}>
        {#if ide.leftPaneVisible}
          <div class="sidebar-slot" style:width={`${ide.sidebarWidth}px`}>
            <FileTree tool={ide.leftPaneTool} />
          </div>
          <button
            type="button"
            class="v-resizer"
            aria-label="Resize sidebar"
            onmousedown={startSidebarResize}
          ></button>
        {/if}

        <div class="dock-slot" class:hidden={!sideShown("left")} style:width={sideWidth("left")}>
          <div class="dock-inner" bind:this={leftSlotEl}></div>
        </div>
        {#if sideShown("left")}
          <button
            type="button"
            class="v-resizer"
            aria-label="Resize left dock"
            onmousedown={(e) => startDockResize(e, "left")}
          ></button>
        {/if}

        <div class="editor-area">
          <TabBar />

          {#if ide.activeDiff}
            <DiffView activeDiff={ide.activeDiff} />
          {:else if ide.activeTab}
            {#if ide.activeTab.isBinary}
              <MediaViewer
                workspaceRoot={ide.activeTabRoot}
                filePath={ide.activeTab.id}
                relPath={ide.activeTab.relPath}
                size={ide.activeTab.size}
                version={ide.activeTab.version}
              />
            {:else}
              {#if activePreviewKind}
                <div class="preview-mode-bar">
                  <span class="pm-label">
                    {activePreviewKind === "plantuml"
                      ? "PlantUML Diagram"
                      : activePreviewKind === "mermaid"
                        ? "Mermaid Diagram"
                        : activePreviewKind === "svg"
                          ? "SVG Vector"
                          : activePreviewKind === "http"
                            ? "HTTP Requests"
                            : activePreviewKind === "table"
                              ? "Table"
                              : "Markdown Document"}
                  </span>
                  <div class="pm-seg" role="tablist" aria-label="Editor and preview layout">
                    <button
                      type="button"
                      class="pm-btn"
                      class:active={activePreviewMode === "code"}
                      onclick={() => setActivePreviewMode("code")}
                    >
                      Code
                    </button>
                    <button
                      type="button"
                      class="pm-btn"
                      class:active={activePreviewMode === "split"}
                      onclick={() => setActivePreviewMode("split")}
                    >
                      Split
                    </button>
                    <button
                      type="button"
                      class="pm-btn"
                      class:active={activePreviewMode === "preview"}
                      onclick={() => setActivePreviewMode("preview")}
                    >
                      {activePreviewKind === "table" ? "Table" : "Preview"}
                    </button>
                  </div>
                </div>
              {/if}

              <div class="editor-split-wrap">
                {#if !activePreviewKind || activePreviewMode !== "preview"}
                  <div
                    class="editor-container"
                    style:flex={activePreviewKind && activePreviewMode === "split"
                      ? `0 0 ${previewSplitRatio}%`
                      : "1"}
                  >
                    <CodeEditor
                      bind:this={editorRef}
                      tabId={ide.activeTab.id}
                      content={ide.activeTab.content}
                      language={ide.activeTab.language}
                      version={ide.activeTab.version}
                      docRev={ide.activeTab.docRev}
                      blameLines={ide.activeTabBlame}
                      blameEnabled={ide.blameEnabled}
                      lineBlameLines={ide.activeTabLineBlame}
                      lineBlameEnabled={ide.settings.gitCurrentLineBlame}
                      lineBlameDirty={ide.activeTab?.dirty ?? false}
                      gutterHunks={ide.activeTabGutter}
                      diagnostics={ide.activeTabDiagnostics}
                      pendingJump={ide.pendingJump}
                      onBlameClick={(hash) => void ide.jumpToCommit(hash)}
                      onRevertGutterHunk={(patch) =>
                        void ide.revertGutterHunk(ide.activeTab!.relPath, patch)}
                      onOpenFileDiff={() => void ide.openWorkingDiff(ide.activeTab!.relPath, false)}
                      onFormat={() => void ide.formatActiveTab()}
                      onLSPComplete={(fp, lang, l, c) => ide.lspComplete(fp, lang, l, c)}
                      onLSPHover={(fp, lang, l, c) => ide.lspHover(fp, lang, l, c)}
                      onLSPDefinition={(fp, lang, l, c) =>
                        void ide.lspGotoDefinition(fp, lang, l, c)}
                      onChange={(id, next) => ide.updateTabContent(id, next)}
                      onCursorChange={(info) => (cursor = info)}
                      onSave={() => void ide.saveActiveTab()}
                    />
                  </div>
                {/if}

                {#if activePreviewKind && activePreviewMode === "split"}
                  <button
                    type="button"
                    class="v-resizer"
                    aria-label="Resize code and preview split"
                    onmousedown={startPreviewSplitResize}
                  ></button>
                {/if}

                {#if activePreviewKind && activePreviewMode !== "code"}
                  <div class="preview-pane">
                    {#if activePreviewKind === "table"}
                      {#key ide.activeTab.id}
                        <CsvTable filePath={ide.activeTab.id} source={ide.activeTab.content} />
                      {/key}
                    {:else if activePreviewKind === "http"}
                      <HttpClientPanel
                        workspaceRoot={ide.activeTabRoot}
                        filePath={ide.activeTab.id}
                        tabId={ide.activeTab.id}
                        source={ide.activeTab.content}
                      />
                    {:else if activePreviewKind === "markdown"}
                      <MarkdownPreview
                        workspaceRoot={ide.activeTabRoot}
                        filePath={ide.activeTab.id}
                        relPath={ide.activeTabRel}
                        source={ide.activeTab.content}
                      />
                    {:else}
                      <DiagramPreview
                        workspaceRoot={ide.activeTabRoot}
                        filePath={ide.activeTab.id}
                        language={activePreviewKind}
                        source={ide.activeTab.content}
                      />
                    {/if}
                  </div>
                {/if}

                {#if ide.splitTab && !ide.splitTab.isBinary}
                  {@const sp = ide.splitTab}
                  <div class="split-pane">
                    <div class="split-hdr">
                      <span class="split-name" title={sp.relPath}>{sp.relPath}</span>
                      <button
                        type="button"
                        class="split-close"
                        title="Close Split Pane"
                        onclick={() => ide.closeSplit()}
                      >
                        ×
                      </button>
                    </div>
                    <div class="editor-container">
                      <CodeEditor
                        tabId={sp.id}
                        content={sp.content}
                        language={sp.language}
                        version={sp.version}
                        docRev={sp.docRev}
                        gutterHunks={ide.activeProject?.gutterByRelPath[sp.relPath] ?? []}
                        diagnostics={ide.activeProject?.diagnosticsByFile[sp.id] ?? []}
                        onRevertGutterHunk={(patch) => void ide.revertGutterHunk(sp.relPath, patch)}
                        onOpenFileDiff={() => void ide.openWorkingDiff(sp.relPath, false)}
                        onFormat={() => void ide.formatActiveTab()}
                        onLSPComplete={(fp, lang, l, c) => ide.lspComplete(fp, lang, l, c)}
                        onLSPHover={(fp, lang, l, c) => ide.lspHover(fp, lang, l, c)}
                        onLSPDefinition={(fp, lang, l, c) =>
                          void ide.lspGotoDefinition(fp, lang, l, c)}
                        onChange={(id, next) => ide.updateTabContent(id, next)}
                        onCursorChange={() => {}}
                        onSave={() => void ide.saveAllDirtyTabs(false)}
                      />
                    </div>
                  </div>
                {/if}
              </div>
            {/if}
          {:else}
            <WelcomeView hasWorkspace={!!ide.workspace} />
          {/if}
        </div>

        {#if sideShown("right")}
          <button
            type="button"
            class="v-resizer"
            aria-label="Resize right dock"
            onmousedown={(e) => startDockResize(e, "right")}
          ></button>
        {/if}
        <div class="dock-slot" class:hidden={!sideShown("right")} style:width={sideWidth("right")}>
          <div class="dock-inner" bind:this={rightSlotEl}></div>
        </div>

        {#if ide.rightPaneVisible}
          <button
            type="button"
            class="v-resizer"
            aria-label="Resize right tool window"
            onmousedown={startRightPaneResize}
          ></button>
          <div class="sidebar-slot" style:width={`${ide.rightPaneWidth}px`}>
            <FileTree tool={ide.rightPaneTool} />
          </div>
        {/if}
      </div>

      {#if bottomShown}
        <button
          type="button"
          class="h-resizer"
          aria-label="Resize bottom panel"
          onmousedown={startBottomResize}
        ></button>
      {/if}
      <div
        class="bottom-slot"
        class:hidden={!bottomShown}
        style:height={`${ide.bottomHeight}px`}
        bind:this={bottomSlotEl}
      ></div>
    </div>

    {#if ide.toolLayout.rightTop.length + ide.toolLayout.rightBottom.length > 0 || toolDrag.active}
      <ToolStripe
        side="right"
        isActive={isToolActive}
        badge={toolBadge}
        onActivate={activateTool}
      />
    {/if}
  </div>

  {#if toolDrag.id}
    <div
      class="tool-drag-ghost"
      style:left={`${toolDrag.x + 10}px`}
      style:top={`${toolDrag.y + 10}px`}
    >
      <ToolWindowIcon id={toolDrag.id} />
    </div>
  {/if}

  <!-- Bottom tool windows are mounted once here and moved (not re-created) into
       whichever dock or floating window shows them, so terminals and running
       processes survive being moved, hidden or torn off. -->
  <div class="tool-park" bind:this={parkEl}>
    <!-- A tool in its own window is not mounted here: that window shows it. -->
    {#each mountedTools.filter((t) => ide.toolDocks[t].mode !== "window") as tool (tool)}
      <div class="tool-host" use:portal={targetFor(tool)}>
        <BottomPanel {tool} onHeaderPointerDown={(e) => startHeaderDrag(tool, e)} />
      </div>
    {/each}
  </div>

  <!-- Stable order (no DOM moves when a window is raised); stacking comes from z-index. -->
  {#each floatTools as tool (tool)}
    {@const d = ide.toolDocks[tool]}
    <div
      class="float-win"
      class:moving={dockDrag?.tool === tool}
      style:left={`${d.x}px`}
      style:top={`${d.y}px`}
      style:width={`${d.w}px`}
      style:height={`${d.h}px`}
      style:z-index={60 + ide.floatStack.indexOf(tool)}
      role="dialog"
      aria-label={`${tool} tool window`}
      tabindex="-1"
      onpointerdown={() => ide.raiseFloat(tool)}
    >
      <div class="float-body" bind:this={floatEls[tool]}></div>
      <div
        class="fr fr-e"
        role="presentation"
        onpointerdown={(e) => startFloatResize(e, tool, "e")}
      ></div>
      <div
        class="fr fr-s"
        role="presentation"
        onpointerdown={(e) => startFloatResize(e, tool, "s")}
      ></div>
      <div
        class="fr fr-w"
        role="presentation"
        onpointerdown={(e) => startFloatResize(e, tool, "w")}
      ></div>
      <div
        class="fr fr-se"
        role="presentation"
        onpointerdown={(e) => startFloatResize(e, tool, "se")}
      ></div>
    </div>
  {/each}

  <!-- Only once the pointer reaches an edge: a thin outline of where the window will dock. -->
  {#if dockDrag?.zone && dockPreview}
    <div
      class="dock-preview"
      style:left={`${dockPreview.left}px`}
      style:top={`${dockPreview.top}px`}
      style:width={`${dockPreview.width}px`}
      style:height={`${dockPreview.height}px`}
    ></div>
  {/if}

  <StatusBar {cursor} />
  <QuickOpen />
  <InteractiveRebaseModal />
  <PushModal />
  <MultiPushDialog />
  <ConflictsModal />
  <NameClashDialog />
  <GitReflogModal />
  <BranchCleanupModal />
  <GitRemotesModal />
  <GitInitDialog />
  <CreateRepoDialog />
  <GitBranchCompareModal />
  <BringInDialog />
  <NewWorktreeDialog />
  <NewScratchDialog />
  <ScratchBindDialog />
  <GitStashPatchModal />
  {#if ide.activeConflict}
    <MergeView3Way activeConflict={ide.activeConflict} />
  {/if}
  <SettingsModal />
  <RunConfigsModal />
  <TrustPromptModal />
  <GitAccountPromptModal />
  <StopProcessesModal />
  <RemoteFolderPickerModal />
  <NavOverlay />
  <NotificationCenter />
  <HoverTip />
  <ConfirmDialog />
  <SSHAuthPromptDialog />
  <ToolbarCustomizeHost />
</div>

<style>
  .shell {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
    overflow: hidden;
  }

  .shell.dragging {
    cursor: col-resize;
  }

  .workspace-body {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }

  .tool-drag-ghost {
    position: fixed;
    z-index: 1000;
    width: 28px;
    height: 28px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: var(--radius-sm);
    background: var(--bg-active);
    color: var(--accent-text);
    border: 1px solid var(--accent-fill);
    box-shadow: 0 4px 12px var(--shadow-color);
    pointer-events: none;
  }

  .sidebar-slot {
    flex-shrink: 0;
    min-width: 190px;
    height: 100%;
    overflow: hidden;
  }

  .v-resizer {
    width: 2px;
    cursor: col-resize;
    background: var(--border-subtle);
    flex-shrink: 0;
    transition: background 0.1s;
  }

  .v-resizer:hover {
    background: var(--accent-fill);
  }

  .main-column {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .top-split {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }

  .editor-area {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .editor-split-wrap {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }

  .editor-container {
    flex: 1;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }

  .split-pane {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border-left: 1px solid var(--border-strong);
    overflow: hidden;
  }

  .split-hdr {
    height: 24px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .split-name {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .split-close {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    font-size: 13px;
    color: var(--text-muted);
  }

  .split-close:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .h-resizer {
    height: 2px;
    cursor: row-resize;
    background: var(--border-subtle);
    flex-shrink: 0;
    transition: background 0.1s;
  }

  .h-resizer:hover {
    background: var(--accent-fill);
  }

  .bottom-slot {
    flex-shrink: 0;
    overflow: hidden;
  }

  .dock-slot {
    flex-shrink: 0;
    min-width: 0;
    overflow: hidden;
    border-left: 1px solid var(--border-subtle);
    border-right: 1px solid var(--border-subtle);
  }

  .dock-slot.hidden,
  .tool-park {
    display: none;
  }

  .dock-inner,
  .float-body {
    width: 100%;
    height: 100%;
  }

  .tool-host {
    width: 100%;
    height: 100%;
  }

  /* Side docks and floats: the panel header is a top border, not a separator. */
  .dock-inner :global(.bottom-panel),
  .float-body :global(.bottom-panel) {
    border-top: none;
  }

  .float-win {
    position: fixed;
    display: flex;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 12px 36px rgba(0, 0, 0, 0.45);
    overflow: hidden;
  }

  .float-win.moving {
    opacity: 0.85;
  }

  .fr {
    position: absolute;
    z-index: 2;
  }

  .fr-e {
    top: 0;
    right: 0;
    width: 6px;
    height: 100%;
    cursor: ew-resize;
  }

  .fr-w {
    top: 0;
    left: 0;
    width: 6px;
    height: 100%;
    cursor: ew-resize;
  }

  .fr-s {
    left: 0;
    bottom: 0;
    width: 100%;
    height: 6px;
    cursor: ns-resize;
  }

  .fr-se {
    right: 0;
    bottom: 0;
    width: 14px;
    height: 14px;
    cursor: nwse-resize;
  }

  .dock-preview {
    position: fixed;
    z-index: 120;
    pointer-events: none;
    border: 1.5px solid var(--accent-fill, var(--accent));
    border-radius: 4px;
    background: color-mix(in srgb, var(--accent-fill, var(--accent)) 7%, transparent);
  }

  :global(body.tool-dragging) {
    cursor: grabbing;
    user-select: none;
  }

  .bottom-slot.hidden {
    display: none;
  }

  .preview-mode-bar {
    height: 26px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .pm-label {
    font-size: 11px;
    font-weight: 500;
    color: var(--text-muted);
  }

  .pm-seg {
    display: inline-flex;
    align-items: center;
    background: var(--bg-editor);
    border: 1px solid var(--border-strong);
    border-radius: 4px;
    padding: 1px;
    gap: 1px;
  }

  .pm-btn {
    height: 18px;
    padding: 0 9px;
    border-radius: 3px;
    font-size: 10.5px;
    font-weight: 500;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
  }

  .pm-btn:hover {
    color: var(--text-primary);
  }

  .pm-btn.active {
    background: color-mix(in srgb, var(--accent) 22%, transparent);
    color: var(--accent-text);
  }

  .preview-pane {
    flex: 1;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }
</style>
