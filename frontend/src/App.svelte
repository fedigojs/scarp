<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { ide } from "./lib/state/ide.svelte";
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
  import ConflictsModal from "./lib/components/ConflictsModal.svelte";
  import SettingsModal from "./lib/components/SettingsModal.svelte";
  import RemoteFolderPickerModal from "./lib/components/RemoteFolderPickerModal.svelte";
  import NavOverlay from "./lib/components/NavOverlay.svelte";
  import NotificationCenter from "./lib/components/NotificationCenter.svelte";
  import CodeEditor, { type CursorInfo } from "./lib/editor/CodeEditor.svelte";
  import DiffView from "./lib/editor/DiffView.svelte";
  import MergeView3Way from "./lib/editor/MergeView3Way.svelte";
  import type { FileChangeEvent } from "../bindings/scarp/internal/workspace/models";
  import type { DiagnosticsEvent, IndexProgressEvent } from "../bindings/scarp/internal/lsp/models";
  import type { DockerLogEvent } from "../bindings/scarp/internal/remote/models";
  import type { ToolProgressEvent } from "../bindings/scarp/internal/tools/models";
  import type { UpdateProgressEvent } from "../bindings/scarp/internal/updater/models";
  import type { TestEvent } from "../bindings/scarp/internal/testrunner/models";
  import type { DebugEvent } from "../bindings/scarp/internal/debug/models";

  let editorRef: ReturnType<typeof CodeEditor> | undefined = $state();
  let cursor = $state<CursorInfo>({ line: 1, col: 1, selectedChars: 0, lineCount: 1 });
  let gitChangesCount = $derived(ide.gitStatus?.changes?.length ?? 0);

  let unsubs: Array<() => void> = [];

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
    if (ide.bottomVisible && ide.bottomTab === "git") {
      ide.bottomVisible = false;
    } else {
      void ide.handleFocusLossAutoSave();
      ide.bottomTab = "git";
      ide.bottomVisible = true;
      void ide.refreshGitLog();
    }
  }

  function toggleTerminal() {
    if (ide.bottomVisible && ide.bottomTab === "terminal") {
      ide.bottomVisible = false;
    } else {
      void ide.handleFocusLossAutoSave();
      ide.bottomTab = "terminal";
      ide.bottomVisible = true;
    }
  }

  function openSearchPanel() {
    ide.sidebarTool = "search";
    ide.sidebarVisible = true;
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
        ide.bottomVisible = !ide.bottomVisible;
        break;
      case "toggle-terminal":
        toggleTerminal();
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
    // PyCharm-style Double Shift -> Search Everywhere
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

    // Debugger stepping shortcuts when paused (PyCharm defaults: F8 Step Over, F7 Step Into, Shift+F8 Step Out, F9 Resume)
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
        void ide.lspFindReferences(ide.activeTab.id, ide.activeTab.language, cursor.line - 1, cursor.col - 1);
      }
      return;
    }
    if (e.altKey && e.key === "F7") {
      if (ide.activeTab && !ide.activeTab.isBinary) {
        e.preventDefault();
        void ide.lspFindReferences(ide.activeTab.id, ide.activeTab.language, cursor.line - 1, cursor.col - 1);
      }
      return;
    }
    if (e.shiftKey && e.key === "F6" && !e.metaKey && !e.ctrlKey) {
      if (ide.activeTab && !ide.activeTab.isBinary) {
        e.preventDefault();
        ide.openRenameSymbol(ide.activeTab.id, ide.activeTab.language, cursor.line - 1, cursor.col - 1);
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
        // Inside the editor, let Cmd+B perform PyCharm-style Go to Declaration / Usages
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
      ide.bottomVisible = !ide.bottomVisible;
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
    } else if (key === "t") {
      e.preventDefault();
      void ide.updateBranch("");
    } else if (key === ",") {
      e.preventDefault();
      ide.openSettings();
    }
  }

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
    void ide.init();

    const onWindowBlur = () => {
      void ide.handleFocusLossAutoSave();
    };
    const onVisibilityChange = () => {
      if (document.hidden) {
        void ide.handleFocusLossAutoSave();
      }
    };
    window.addEventListener("blur", onWindowBlur);
    window.addEventListener("pagehide", onWindowBlur);
    window.addEventListener("beforeunload", onWindowBlur);
    document.addEventListener("visibilitychange", onVisibilityChange);
    unsubs.push(
      () => window.removeEventListener("blur", onWindowBlur),
      () => window.removeEventListener("pagehide", onWindowBlur),
      () => window.removeEventListener("beforeunload", onWindowBlur),
      () => document.removeEventListener("visibilitychange", onVisibilityChange)
    );

    // Native macOS application/window focus-loss hook (guaranteed even when focus wasn't inside an input!)
    unsubs.push(
      Events.On("app:focus-lost", () => {
        void ide.handleFocusLossAutoSave();
      })
    );

    unsubs.push(
      Events.On("workspace:fs-change", (ev: { data?: FileChangeEvent }) => {
        if (ev?.data) {
          void ide.handleFSChange(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("menu:command", (ev: { data?: string }) => {
        if (typeof ev?.data === "string") {
          handleMenuCommand(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("lsp:diagnostics", (ev: { data?: DiagnosticsEvent }) => {
        if (ev?.data) {
          ide.handleLSPDiagnostics(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("lsp:index-progress", (ev: { data?: IndexProgressEvent }) => {
        if (ev?.data) {
          ide.handleIndexProgress(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("remote:docker-log", (ev: { data?: DockerLogEvent }) => {
        if (ev?.data) {
          ide.handleDockerLogEvent(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("tools:progress", (ev: { data?: ToolProgressEvent }) => {
        if (ev?.data) {
          ide.handleToolProgress(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("updater:progress", (ev: { data?: UpdateProgressEvent }) => {
        if (ev?.data) {
          ide.handleUpdateProgress(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("testrunner:event", (ev: { data?: TestEvent }) => {
        if (ev?.data) {
          ide.handleTestEvent(ev.data);
        }
      })
    );

    unsubs.push(
      Events.On("debug:event", (ev: { data?: DebugEvent }) => {
        if (ev?.data) {
          void ide.handleDebugEvent(ev.data);
        }
      })
    );

    window.addEventListener("keydown", handleGlobalKeydown);
  });

  onDestroy(() => {
    for (const off of unsubs) off();
    window.removeEventListener("keydown", handleGlobalKeydown);
  });
</script>

<div class="shell" class:dragging={dragging !== null}>
  <TitleBar />
  <ProjectTabs />

  <div class="workspace-body">
    <nav class="rail" aria-label="Tool Windows">
      <button
        type="button"
        class="rail-btn"
        class:active={ide.sidebarVisible && ide.sidebarTool === "files"}
        title="Project Files (Cmd+B)"
        onclick={() => {
          if (ide.sidebarVisible && ide.sidebarTool === "files") {
            ide.sidebarVisible = false;
          } else {
            ide.sidebarTool = "files";
            ide.sidebarVisible = true;
          }
        }}
      >
        <svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.4">
          <path d="M1.75 4.25A1 1 0 0 1 2.75 3.25h2.7l1.25 1.4h6.55a1 1 0 0 1 1 1v6.1a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1v-7.5Z" />
        </svg>
      </button>

      <button
        type="button"
        class="rail-btn"
        class:active={ide.sidebarVisible && ide.sidebarTool === "search"}
        title="Search in Project (Cmd+Shift+F)"
        onclick={() => {
          if (ide.sidebarVisible && ide.sidebarTool === "search") {
            ide.sidebarVisible = false;
          } else {
            openSearchPanel();
          }
        }}
      >
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.45">
          <circle cx="7" cy="7" r="4.5" />
          <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
        </svg>
      </button>

      <button
        type="button"
        class="rail-btn"
        class:active={ide.sidebarVisible && ide.sidebarTool === "git"}
        title="Commit / Git Changes (Cmd+K)"
        onclick={() => {
          if (ide.sidebarVisible && ide.sidebarTool === "git") {
            ide.sidebarVisible = false;
          } else {
            openCommitPanel();
          }
        }}
      >
        <svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.4">
          <circle cx="4.5" cy="3.5" r="1.6" />
          <circle cx="4.5" cy="12.5" r="1.6" />
          <circle cx="11.5" cy="6.5" r="1.6" />
          <path d="M4.5 5.1v5.8M4.5 5.5c0 2 7 0 7 2.5" />
        </svg>
        {#if gitChangesCount > 0}
          <span class="rail-badge">{gitChangesCount > 99 ? "99" : gitChangesCount}</span>
        {/if}
      </button>

      <button
        type="button"
        class="rail-btn"
        class:active={ide.sidebarVisible && ide.sidebarTool === "remote"}
        title="Remote SSH (~/.ssh/config & Remote Files)"
        onclick={() => {
          if (ide.sidebarVisible && ide.sidebarTool === "remote") {
            ide.sidebarVisible = false;
          } else {
            ide.sidebarTool = "remote";
            ide.sidebarVisible = true;
            void ide.refreshSSHHosts();
          }
        }}
      >
        <svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.35">
          <rect x="2" y="2.5" width="12" height="4.2" rx="1" />
          <rect x="2" y="9.3" width="12" height="4.2" rx="1" />
          <circle cx="4.4" cy="4.6" r="0.6" fill="currentColor" />
          <circle cx="4.4" cy="11.4" r="0.6" fill="currentColor" />
          <path d="M8.5 4.6h3.2M8.5 11.4h3.2" stroke-linecap="round" />
        </svg>
      </button>

      <div class="rail-spacer"></div>

      <button
        type="button"
        class="rail-btn"
        class:active={ide.bottomVisible && ide.bottomTab === "terminal"}
        title="Terminal (Cmd+`)"
        onclick={toggleTerminal}
      >
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.4">
          <path d="M2.5 4.5 6.25 8 2.5 11.5M7.5 11.5h6" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>

      <button
        type="button"
        class="rail-btn"
        class:active={ide.bottomVisible && ide.bottomTab === "docker"}
        title="Docker Services (Local & Remote SSH)"
        onclick={() => {
          if (ide.bottomVisible && ide.bottomTab === "docker") {
            ide.bottomVisible = false;
          } else {
            ide.openDockerPanel();
          }
        }}
      >
        <svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.3">
          <rect x="2.2" y="6.8" width="2.5" height="2.4" rx="0.3" />
          <rect x="5.4" y="6.8" width="2.5" height="2.4" rx="0.3" />
          <rect x="8.6" y="6.8" width="2.5" height="2.4" rx="0.3" />
          <rect x="5.4" y="3.8" width="2.5" height="2.4" rx="0.3" />
          <rect x="8.6" y="3.8" width="2.5" height="2.4" rx="0.3" />
          <path d="M1.6 10.2h11.6c.4 1.9-1.1 3.5-4.3 3.5H5.2c-2.2 0-3.6-1.3-3.6-3.5Z" />
          <path d="M13.2 9.4c.7-.3 1.2-.8 1.3-1.4-.5-.2-1.1-.1-1.6.2" stroke-linecap="round" />
        </svg>
      </button>

      <button
        type="button"
        class="rail-btn"
        class:active={ide.bottomVisible && ide.bottomTab === "git"}
        title="Git Log & Graph (Cmd+9)"
        onclick={toggleGitLog}
      >
        <svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.4">
          <circle cx="4.5" cy="4" r="1.5" />
          <circle cx="4.5" cy="12" r="1.5" />
          <circle cx="11.5" cy="8" r="1.5" />
          <path d="M4.5 5.5v5M5.8 4.8 10.2 7.2M10.2 8.8 5.8 11.2" />
        </svg>
      </button>

      <button
        type="button"
        class="rail-btn"
        class:active={ide.bottomVisible && ide.bottomTab === "activity"}
        title="Activity Log"
        onclick={() => {
          if (ide.bottomVisible && ide.bottomTab === "activity") {
            ide.bottomVisible = false;
          } else {
            ide.bottomTab = "activity";
            ide.bottomVisible = true;
          }
        }}
      >
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.4">
          <polyline points="2 9 5 9 7 4 9.5 12 11.5 8 14 8" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
    </nav>

    <div class="main-column">
      <div class="top-split">
        {#if ide.sidebarVisible}
          <div class="sidebar-slot" style:width={`${ide.sidebarWidth}px`}>
            <FileTree />
          </div>
          <button
            type="button"
            class="v-resizer"
            aria-label="Resize sidebar"
            onmousedown={startSidebarResize}
          ></button>
        {/if}

        <div class="editor-area">
          <TabBar />

          {#if ide.activeDiff}
            <DiffView activeDiff={ide.activeDiff} />
          {:else if ide.activeTab}
            {#if ide.activeTab.isBinary}
              <div class="binary-notice">
                <h3>Binary file</h3>
                <p><code>{ide.activeTab.relPath}</code> ({(ide.activeTab.size / 1024).toFixed(1)} KB) cannot be displayed as text.</p>
              </div>
            {:else}
              <div class="editor-split-wrap">
                <div class="editor-container">
                  <CodeEditor
                    bind:this={editorRef}
                    tabId={ide.activeTab.id}
                    content={ide.activeTab.content}
                    language={ide.activeTab.language}
                    version={ide.activeTab.version}
                    docRev={ide.activeTab.docRev}
                    blameLines={ide.activeTabBlame}
                    blameEnabled={ide.blameEnabled}
                    gutterHunks={ide.activeTabGutter}
                    diagnostics={ide.activeTabDiagnostics}
                    pendingJump={ide.pendingJump}
                    onBlameClick={(hash) => void ide.jumpToCommit(hash)}
                    onRevertGutterHunk={(patch) => void ide.revertGutterHunk(ide.activeTab!.relPath, patch)}
                    onOpenFileDiff={() => void ide.openWorkingDiff(ide.activeTab!.relPath, false)}
                    onFormat={() => void ide.formatActiveTab()}
                    onLSPComplete={(fp, lang, l, c) => ide.lspComplete(fp, lang, l, c)}
                    onLSPHover={(fp, lang, l, c) => ide.lspHover(fp, lang, l, c)}
                    onLSPDefinition={(fp, lang, l, c) => void ide.lspGotoDefinition(fp, lang, l, c)}
                    onChange={(id, next) => ide.updateTabContent(id, next)}
                    onCursorChange={(info) => (cursor = info)}
                    onSave={() => void ide.saveActiveTab()}
                  />
                </div>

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
                        onLSPDefinition={(fp, lang, l, c) => void ide.lspGotoDefinition(fp, lang, l, c)}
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
      </div>

      {#if ide.bottomVisible}
        <button
          type="button"
          class="h-resizer"
          aria-label="Resize bottom panel"
          onmousedown={startBottomResize}
        ></button>
        <div class="bottom-slot" style:height={`${ide.bottomHeight}px`}>
          <BottomPanel />
        </div>
      {/if}
    </div>
  </div>

  <StatusBar {cursor} />
  <QuickOpen />
  <InteractiveRebaseModal />
  <PushModal />
  <ConflictsModal />
  {#if ide.activeConflict}
    <MergeView3Way activeConflict={ide.activeConflict} />
  {/if}
  <SettingsModal />
  <RemoteFolderPickerModal />
  <NavOverlay />
  <NotificationCenter />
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

  .rail {
    width: var(--rail-w);
    background: var(--bg-bar);
    border-right: 1px solid var(--border-subtle);
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: 6px 0;
    gap: 4px;
    flex-shrink: 0;
  }

  .rail-btn {
    width: 26px;
    height: 26px;
    border-radius: var(--radius-sm);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    position: relative;
  }

  .rail-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .rail-btn.active {
    background: var(--bg-active);
    color: var(--accent-text);
  }

  .rail-badge {
    position: absolute;
    right: -1px;
    bottom: -1px;
    min-width: 13px;
    height: 13px;
    padding: 0 3px;
    border-radius: 2px;
    background: var(--accent-fill);
    color: var(--on-accent);
    font-family: var(--font-mono);
    font-size: 8.5px;
    font-weight: 700;
    line-height: 13px;
    text-align: center;
  }

  .rail-spacer {
    flex: 1;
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

  .binary-notice {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 6px;
    color: var(--text-secondary);
  }

  .binary-notice h3 {
    margin: 0;
    color: var(--text-primary);
    font-size: 14px;
  }

  .binary-notice p {
    margin: 0;
    font-size: 12px;
  }

  .binary-notice code {
    font-family: var(--font-mono);
    color: var(--accent-text);
  }
</style>
