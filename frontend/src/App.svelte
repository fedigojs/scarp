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
  import CodeEditor, { type CursorInfo } from "./lib/editor/CodeEditor.svelte";
  import type { FileChangeEvent } from "../bindings/scarp/internal/workspace/models";

  let editorRef: ReturnType<typeof CodeEditor> | undefined = $state();
  let cursor = $state<CursorInfo>({ line: 1, col: 1, selectedChars: 0, lineCount: 1 });

  let unsubs: Array<() => void> = [];

  // Prune CodeMirror state cache whenever tabs close.
  $effect(() => {
    editorRef?.pruneCache(ide.openTabIdSet);
  });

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
      case "quick-open":
        void ide.openQuickOpen();
        break;
      case "toggle-sidebar":
        ide.sidebarVisible = !ide.sidebarVisible;
        break;
      case "toggle-bottom":
        ide.bottomVisible = !ide.bottomVisible;
        break;
    }
  }

  function handleGlobalKeydown(e: KeyboardEvent) {
    const mod = e.metaKey || e.ctrlKey;
    if (!mod) return;
    const key = e.key.toLowerCase();

    if (key === "p") {
      e.preventDefault();
      void ide.openQuickOpen();
    } else if (key === "o") {
      e.preventDefault();
      void ide.openFolderDialog();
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
    } else if (key === "b") {
      e.preventDefault();
      ide.sidebarVisible = !ide.sidebarVisible;
    } else if (key === "j") {
      e.preventDefault();
      ide.bottomVisible = !ide.bottomVisible;
    } else if (key === "n") {
      e.preventDefault();
      ide.startInlineCreate("file");
    }
  }

  // Drag resizing for sidebar and bottom panel
  let dragging = $state<"sidebar" | "bottom" | null>(null);

  function startSidebarResize(e: MouseEvent) {
    e.preventDefault();
    dragging = "sidebar";
    const startX = e.clientX;
    const startW = ide.sidebarWidth;

    const onMove = (ev: MouseEvent) => {
      ide.sidebarWidth = Math.max(180, Math.min(520, startW + (ev.clientX - startX)));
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
      ide.bottomHeight = Math.max(120, Math.min(520, startH - (ev.clientY - startY)));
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
    <!-- JetBrains-style left tool rail -->
    <nav class="rail" aria-label="Tool Windows">
      <button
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
        <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4">
          <path d="M1.75 4.25A1.25 1.25 0 0 1 3 3h2.6l1.3 1.5H13a1.25 1.25 0 0 1 1.25 1.25v6A1.25 1.25 0 0 1 13 13H3a1.25 1.25 0 0 1-1.25-1.25v-7.5Z" />
        </svg>
      </button>

      <button
        class="rail-btn"
        class:active={ide.sidebarVisible && ide.sidebarTool === "git"}
        title="Git Commit (Stage 2)"
        onclick={() => {
          if (ide.sidebarVisible && ide.sidebarTool === "git") {
            ide.sidebarVisible = false;
          } else {
            ide.sidebarTool = "git";
            ide.sidebarVisible = true;
          }
        }}
      >
        <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.4">
          <circle cx="4.5" cy="3.5" r="1.75" />
          <circle cx="4.5" cy="12.5" r="1.75" />
          <circle cx="11.5" cy="6.5" r="1.75" />
          <path d="M4.5 5.25v5.5M4.5 5.5c0 2 7 0 7 2.5" />
        </svg>
      </button>

      <div class="rail-spacer"></div>

      <button
        class="rail-btn"
        class:active={ide.bottomVisible && ide.bottomTab === "activity"}
        title="Activity Log (Cmd+J)"
        onclick={() => {
          ide.bottomTab = "activity";
          ide.bottomVisible = !ide.bottomVisible;
        }}
      >
        <svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.4">
          <polyline points="2 9 5 9 7 4 9.5 12 11.5 8 14 8" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
    </nav>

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

    <div class="main-column">
      <div class="editor-area">
        <TabBar />

        {#if ide.activeTab}
          {#if ide.activeTab.isBinary}
            <div class="binary-notice">
              <h3>Binary file</h3>
              <p><code>{ide.activeTab.relPath}</code> ({(ide.activeTab.size / 1024).toFixed(1)} KB) cannot be displayed as text.</p>
            </div>
          {:else}
            <div class="editor-container">
              <CodeEditor
                bind:this={editorRef}
                tabId={ide.activeTab.id}
                content={ide.activeTab.content}
                language={ide.activeTab.language}
                version={ide.activeTab.version}
                onChange={(id, next) => ide.updateTabContent(id, next)}
                onCursorChange={(info) => (cursor = info)}
                onSave={() => void ide.saveActiveTab()}
              />
            </div>
          {/if}
        {:else}
          <WelcomeView hasWorkspace={!!ide.workspace} />
        {/if}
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
    background: var(--bg-surface);
    border-right: 1px solid var(--border-subtle);
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: 8px 0;
    gap: 6px;
    flex-shrink: 0;
  }

  .rail-btn {
    width: 28px;
    height: 28px;
    border-radius: 6px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    transition: background 0.12s, color 0.12s;
  }

  .rail-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .rail-btn.active {
    background: var(--accent-soft);
    color: var(--accent);
  }

  .rail-spacer {
    flex: 1;
  }

  .sidebar-slot {
    flex-shrink: 0;
    min-width: 180px;
    height: 100%;
    overflow: hidden;
  }

  .v-resizer {
    width: 3px;
    cursor: col-resize;
    background: var(--border-subtle);
    flex-shrink: 0;
    transition: background 0.12s;
  }

  .v-resizer:hover {
    background: var(--accent);
  }

  .main-column {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .editor-area {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .editor-container {
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }

  .h-resizer {
    height: 3px;
    cursor: row-resize;
    background: var(--border-subtle);
    flex-shrink: 0;
    transition: background 0.12s;
  }

  .h-resizer:hover {
    background: var(--accent);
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
    font-size: 15px;
  }

  .binary-notice p {
    margin: 0;
    font-size: 12.5px;
  }

  .binary-notice code {
    font-family: var(--font-mono);
    color: var(--accent);
  }
</style>
