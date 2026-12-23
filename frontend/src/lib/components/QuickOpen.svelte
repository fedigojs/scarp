<script lang="ts">
  import { keys } from "../ui/keys";
  import { strategyLabel } from "../git/updateStrategy";
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import FileIcon from "./FileIcon.svelte";
  import type { WorkspaceSymbolEntry } from "../../../bindings/scarp/internal/lsp/models";

  type TabMode = "all" | "symbols" | "files" | "text" | "recent" | "actions";

  interface PaletteItem {
    id: string;
    kind: "file" | "symbol" | "text" | "action" | "project";
    title: string;
    subtitle: string;
    symbolKind?: string;
    fileName?: string;
    shortcut?: string;
    run: () => void;
  }

  let query = $state("");
  let selectedIdx = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();
  let symbolResults = $state<WorkspaceSymbolEntry[]>([]);
  let textResults = $state<
    Array<{
      filePath: string;
      relPath: string;
      fileName: string;
      line: number;
      col: number;
      lineText: string;
    }>
  >([]);
  let remoteSearching = $state(false);
  let searchSeq = 0;

  const TABS: { id: TabMode; label: string; hint: string }[] = [
    { id: "all", label: "All", hint: "⇧⇧" },
    { id: "symbols", label: "Symbols", hint: "⌥⌘O" },
    { id: "files", label: "Files", hint: "⌘P" },
    { id: "text", label: "Text", hint: "" },
    { id: "recent", label: "Recent", hint: "⌘E" },
    { id: "actions", label: "Actions", hint: "⇧⌘A" },
  ];

  function symShort(kind?: string): string {
    switch (kind) {
      case "function":
        return "fn";
      case "method":
        return "m";
      case "class":
        return "C";
      case "type":
        return "T";
      default:
        return "s";
    }
  }

  function buildActions(): PaletteItem[] {
    const isGit = !!ide.gitStatus?.isRepo;
    const hasConflictOp = isGit && ide.gitStatus?.state && ide.gitStatus.state !== "normal";
    const items: PaletteItem[] = [
      {
        id: "act:settings",
        kind: "action",
        title: "Open Settings",
        subtitle: "Preferences, Autosave, Editor, Git, LSP",
        shortcut: "⌘,",
        run: () => ide.openSettings(),
      },
      {
        id: "act:usage",
        kind: "action",
        title: "Memory & Storage Usage",
        subtitle: "Inspect total app RAM, per-project footprint, LSP & disk cache",
        run: () => ide.openSettings("usage"),
      },
      {
        id: "act:open-project",
        kind: "action",
        title: "Open Project in New Tab...",
        subtitle: "Workspace",
        shortcut: "⌘O",
        run: () => void ide.openFolderDialog(),
      },
      {
        id: "act:search-project",
        kind: "action",
        title: "Search & Replace in Project",
        subtitle: "Find across workspace files",
        shortcut: "⇧⌘F",
        run: () => {
          ide.sidebarTool = "search";
          ide.sidebarVisible = true;
        },
      },
      {
        id: "act:terminal",
        kind: "action",
        title: "Toggle Built-in Terminal",
        subtitle: "PTY shell",
        shortcut: "⌘`",
        run: () => {
          void ide.handleFocusLossAutoSave();
          if (ide.bottomVisible && ide.bottomTab === "terminal") {
            ide.bottomVisible = false;
          } else {
            ide.bottomTab = "terminal";
            ide.bottomVisible = true;
          }
        },
      },
      {
        id: "act:remote-ssh",
        kind: "action",
        title: "Open Remote SSH Servers",
        subtitle: "Manage ~/.ssh/config, browse remote files & SSH terminal",
        run: () => {
          ide.sidebarTool = "remote";
          ide.sidebarVisible = true;
          void ide.refreshSSHHosts();
        },
      },
      {
        id: "act:edit-ssh-config",
        kind: "action",
        title: "Edit ~/.ssh/config",
        subtitle: "Open OpenSSH client configuration in editor",
        run: () => void ide.openSSHConfigFile(),
      },
      {
        id: "act:docker",
        kind: "action",
        title: "Open Docker Services (Local & Remote)",
        subtitle: "Compose stacks, live logs, exec shell, inspect, images & volumes",
        run: () => ide.openDockerPanel(),
      },
      {
        id: "act:ports",
        kind: "action",
        title: "Open Ports",
        subtitle: "Listening TCP ports: who holds a port, open it in the browser or stop it",
        run: () => ide.showPortsPanel(),
      },
      {
        id: "act:reindex",
        kind: "action",
        title: "Reindex Project Symbols",
        subtitle: "Refresh background index for instant Go-to-Definition & Double Shift",
        run: () => void ide.indexProjectSymbols(),
      },
      {
        id: "act:restart-lsp",
        kind: "action",
        title: "Restart Language Servers",
        subtitle: "Stop the project's language servers; open files start them again",
        run: () => void ide.restartLanguageServers(),
      },
      {
        id: "act:reindex-all",
        kind: "action",
        title: "Reindex Project",
        subtitle: "Restart language servers and rebuild the symbol index",
        run: () => void ide.reindexProject(),
      },
      {
        id: "act:lsp-settings",
        kind: "action",
        title: "Language Servers…",
        subtitle: "Add, change or turn off language servers",
        run: () => ide.openSettings("languageServers"),
      },
      {
        id: "act:notifications",
        kind: "action",
        title: "Toggle Notifications",
        subtitle: "View recent Git & background task events",
        run: () => ide.toggleNotificationsDrawer(),
      },
      {
        id: "act:problems",
        kind: "action",
        title: "Open Problems (LSP Diagnostics)",
        subtitle: "Errors & warnings across open files",
        run: () => {
          ide.bottomTab = "problems";
          ide.bottomVisible = true;
        },
      },
      {
        id: "act:project-tools",
        kind: "action",
        title: "Project Tools (What This Project Needs)",
        subtitle: "Language servers, formatters and debuggers for this project, installed or not",
        run: () => ide.openSettings("projectTools"),
      },
      {
        id: "act:language-tools",
        kind: "action",
        title: "Languages & Tools (Manage LSP & Formatters)",
        subtitle: "Install or remove Pyright, gopls, TypeScript, Svelte, Ruff, Prettier",
        run: () => ide.openSettings("tools"),
      },
      {
        id: "act:check-updates",
        kind: "action",
        title: "Check for Scarp Updates",
        subtitle: "Check GitHub Releases & install updates automatically",
        run: () => {
          ide.openSettings("interface");
          void ide.checkForUpdates(false);
        },
      },
      {
        id: "act:run-tests",
        kind: "action",
        title: "Run Tests in Active File",
        subtitle: "Execute pytest, go test, or vitest/jest in Test Runner",
        run: () => void ide.runTests(),
      },
      {
        id: "act:start-debug",
        kind: "action",
        title: "Debug Active File (Go / Python / TypeScript)",
        subtitle: "Start visual debugger with breakpoints, call stack & variables",
        run: () => void ide.startDebug(),
      },
      {
        id: "act:check-errors",
        kind: "action",
        title: "Check Project Errors (Go / Python / TypeScript)",
        subtitle: "Run go vet, ruff/pyright/ast, and tsc across the workspace",
        run: () => void ide.runProjectCheck("auto"),
      },
      {
        id: "act:profile-cpu",
        kind: "action",
        title: "Profile Active File — CPU Hotspots",
        subtitle: "Run pprof (Go), cProfile (Python), or V8 --cpu-prof (TS/JS)",
        run: () => void ide.runProfile("cpu"),
      },
      {
        id: "act:profile-mem",
        kind: "action",
        title: "Profile Active File — Memory Allocations",
        subtitle: "Run pprof heap (Go), tracemalloc (Python), or V8 --heap-prof (TS/JS)",
        run: () => void ide.runProfile("memory"),
      },
      {
        id: "act:git-console",
        kind: "action",
        title: "Open Git Console",
        subtitle: "Executed git commands stdout / stderr",
        run: () => {
          ide.bottomTab = "console";
          ide.bottomVisible = true;
          void ide.refreshGitConsole();
        },
      },
      {
        id: "act:format-file",
        kind: "action",
        title: "Format File",
        subtitle: "Format active file (gofmt / ruff / black / prettier / json)",
        shortcut: "⌥⌘L",
        run: () => void ide.formatActiveTab(),
      },
      {
        id: "act:toggle-wrap",
        kind: "action",
        title: "Toggle Word Wrap",
        subtitle: "Soft-wrap long lines in editor",
        run: () => void ide.saveSettings({ wordWrap: !ide.settings.wordWrap }),
      },
      {
        id: "act:split-right",
        kind: "action",
        title: "Split Editor Right",
        subtitle: "Open active file side-by-side",
        shortcut: "⌘\\",
        run: () => ide.splitTabRight(),
      },
      {
        id: "act:word-wrap",
        kind: "action",
        title: ide.settings.wordWrap ? "Disable Word Wrap" : "Enable Word Wrap",
        subtitle: "Editor",
        run: () => void ide.saveSettings({ wordWrap: !ide.settings.wordWrap }),
      },
      {
        id: "act:hidden-files",
        kind: "action",
        title: ide.settings.showHiddenFiles ? "Hide Dotfiles" : "Show Dotfiles",
        subtitle: "Project Tree",
        run: () => void ide.saveSettings({ showHiddenFiles: !ide.settings.showHiddenFiles }),
      },
    ];

    if (ide.settings.scratchesEnabled) {
      items.push({
        id: "act:new-scratch",
        kind: "action",
        title: "New Scratch File...",
        subtitle: "In this project's scratches or in Shared",
        shortcut: "⇧⌘N",
        run: () => ide.scratches.newFile(),
      });
    }

    if (ide.activeTab && !ide.activeTab.isBinary) {
      const rel = ide.activeTab.relPath;
      items.push(
        {
          id: "act:goto-line",
          kind: "action",
          title: "Go to Line / Column...",
          subtitle: rel,
          shortcut: "⌘L",
          run: () => ide.openGoToLine(),
        },
        {
          id: "act:outline",
          kind: "action",
          title: "File Structure (Outline)...",
          subtitle: rel,
          shortcut: "⌘F12",
          run: () => void ide.openFileStructure(),
        },
        {
          id: "act:nav-back",
          kind: "action",
          title: "Navigate Back",
          subtitle: "Previous cursor location",
          shortcut: "⌘[",
          run: () => void ide.navigateBack(),
        },
        {
          id: "act:nav-fwd",
          kind: "action",
          title: "Navigate Forward",
          subtitle: "Next cursor location",
          shortcut: "⌘]",
          run: () => void ide.navigateForward(),
        },
        {
          id: "act:local-history",
          kind: "action",
          title: "Local History: Show & Revert Current File",
          subtitle: rel,
          run: () => void ide.openFileHistory(rel, "local"),
        },
      );
    }

    if (isGit) {
      items.push(
        {
          id: "act:git-commit",
          kind: "action",
          title: "Git: Commit...",
          subtitle: "Open Commit panel",
          shortcut: "⌘K",
          run: () => {
            ide.sidebarTool = "git";
            ide.sidebarVisible = true;
            void ide.refreshGit();
          },
        },
        {
          id: "act:git-push",
          kind: "action",
          title: "Git: Push Commits...",
          subtitle: "Open 2-pane Push dialog",
          shortcut: "⇧⌘K",
          run: () => void ide.openPushDialog(),
        },
        {
          id: "act:git-update",
          kind: "action",
          title: `Git: Update Project (${strategyLabel(ide.settings.gitUpdateStrategy)})`,
          subtitle: "Pull latest changes",
          shortcut: "⌘T",
          run: () => void ide.updateBranch(""),
        },
        {
          id: "act:git-remotes",
          kind: "action",
          title: "Git: Manage Remotes...",
          subtitle: "Add, change, rename, remove or test remotes",
          run: () => void ide.openRemotesModal(),
        },
        {
          id: "act:git-create-repo",
          kind: "action",
          title: "Git: Create Repository on GitHub...",
          subtitle: "New repository on GitHub or Gitea, added as a remote",
          run: () => ide.openCreateRemoteRepo(),
        },
        {
          id: "act:git-fetch",
          kind: "action",
          title: "Git: Fetch All Remotes",
          subtitle: "git fetch --all --prune",
          run: () => void ide.fetchRepo(),
        },
        {
          id: "act:git-log",
          kind: "action",
          title: "Git: Toggle Log & Branch Graph",
          subtitle: "Commits, branches, tags, interactive rebase",
          shortcut: "⌘9",
          run: () => {
            ide.bottomTab = "git";
            ide.bottomVisible = true;
            void ide.refreshGitLog();
          },
        },
        {
          id: "act:git-blame",
          kind: "action",
          title: ide.blameEnabled
            ? "Git: Hide Inline Blame (Annotate)"
            : "Git: Show Inline Blame (Annotate)",
          subtitle: "Per-line author gutter",
          run: () => void ide.toggleBlame(),
        },
        {
          id: "act:git-stash",
          kind: "action",
          title: "Git: Stash Changes...",
          subtitle: "Put uncommitted changes aside to work on later",
          run: () => ide.openStashModal([]),
        },
        {
          id: "act:git-stashes",
          kind: "action",
          title: "Git: Show Stashes",
          subtitle: "Restore changes you put aside",
          run: () => ide.showStashes(),
        },
        {
          id: "act:git-apply-patch",
          kind: "action",
          title: "Git: Apply Patch...",
          subtitle: "Apply a .patch or .diff file to the working tree",
          run: () => ide.openPatchModal(),
        },
      );
    }

    if (hasConflictOp) {
      items.unshift(
        {
          id: "act:git-conflicts",
          kind: "action",
          title: "Git: Resolve Conflicts...",
          subtitle: `Active: ${ide.gitStatus?.state}`,
          run: () => ide.openConflictsDialog(),
        },
        {
          id: "act:git-abort",
          kind: "action",
          title: `Git: Abort ${ide.gitStatus?.state} & Revert All`,
          subtitle: "Cancel operation and restore original files",
          run: () => void ide.abortCurrentOperation(),
        },
      );
    }

    for (const r of ide.activeGitRepos.length > 1 ? ide.activeGitRepos : []) {
      if (r.root === ide.activeGitDir) continue;
      items.push({
        id: `act:git-repo:${r.root}`,
        kind: "action",
        title: `Git: Switch Repository to ${r.name}`,
        subtitle: r.root,
        run: () => void ide.setActiveGitRepo(r.root),
      });
    }

    if (ide.gitStatus && !isGit && ide.activeProject && !ide.activeProject.remoteHost) {
      items.push({
        id: "act:git-init",
        kind: "action",
        title: "Git: Initialize Repository...",
        subtitle: "git init with .gitignore, author, remote and first commit",
        run: () => void ide.openInitGit(),
      });
    }

    return items;
  }

  function fuzzyScore(text: string, pattern: string): number {
    if (!pattern) return 1;
    const t = text.toLowerCase();
    const p = pattern.toLowerCase();
    const exactIdx = t.indexOf(p);
    if (exactIdx !== -1) return 1000 - exactIdx;

    let ti = 0;
    let score = 0;
    let streak = 0;
    for (let pi = 0; pi < p.length; pi++) {
      const ch = p[pi];
      let found = false;
      while (ti < t.length) {
        if (t[ti] === ch) {
          streak++;
          score += 10 + streak * 5;
          ti++;
          found = true;
          break;
        }
        streak = 0;
        ti++;
      }
      if (!found) return -1;
    }
    return score;
  }

  let items = $derived.by<PaletteItem[]>(() => {
    const mode = ide.quickOpenMode;
    const q = query.trim();

    const fileItems = (): PaletteItem[] => {
      if (!q) {
        return ide.quickOpenFiles.slice(0, 50).map((f) => ({
          id: "file:" + f.path,
          kind: "file",
          title: f.name,
          subtitle: f.relPath,
          run: () => void ide.openFile(f.path),
        }));
      }
      const scored: { item: PaletteItem; score: number }[] = [];
      for (const f of ide.quickOpenFiles) {
        const ns = fuzzyScore(f.name, q);
        const ps = fuzzyScore(f.relPath, q);
        const best = Math.max(ns > 0 ? ns + 220 : -1, ps);
        if (best > 0) {
          scored.push({
            score: best,
            item: {
              id: "file:" + f.path,
              kind: "file",
              title: f.name,
              subtitle: f.relPath,
              run: () => void ide.openFile(f.path),
            },
          });
        }
      }
      scored.sort((a, b) => b.score - a.score);
      return scored.slice(0, 50).map((s) => s.item);
    };

    const actionItems = (): PaletteItem[] => {
      const all = buildActions();
      if (!q) return all;
      const scored: { item: PaletteItem; score: number }[] = [];
      for (const a of all) {
        const ts = fuzzyScore(a.title, q);
        const ss = fuzzyScore(a.subtitle, q);
        const best = Math.max(ts > 0 ? ts + 180 : -1, ss);
        if (best > 0) scored.push({ item: a, score: best });
      }
      scored.sort((a, b) => b.score - a.score);
      return scored.map((s) => s.item);
    };

    const recentItems = (): PaletteItem[] => {
      const list: PaletteItem[] = [];
      for (const f of ide.recentFiles) {
        list.push({
          id: "recent:" + f.path,
          kind: "file",
          title: f.name,
          subtitle: f.relPath,
          run: () => void ide.openFile(f.path),
        });
      }
      for (const p of ide.projects) {
        if (p.info.root !== ide.activeProjectRoot) {
          list.push({
            id: "proj:" + p.info.root,
            kind: "project",
            title: `Project: ${p.info.name}`,
            subtitle: p.info.root,
            run: () => void ide.switchProject(p.info.root),
          });
        }
      }
      if (!q) return list;
      return list.filter((it) => fuzzyScore(it.title, q) > 0 || fuzzyScore(it.subtitle, q) > 0);
    };

    const symbolItems = (): PaletteItem[] =>
      symbolResults.map((s, idx) => ({
        id: `sym:${s.filePath}:${s.line}:${s.name}:${idx}`,
        kind: "symbol",
        symbolKind: s.kind,
        title: s.name,
        subtitle: `${s.relPath}:${s.line}`,
        run: () => void ide.openFileAt(s.filePath, s.line, s.col),
      }));

    const textItems = (): PaletteItem[] =>
      textResults.map((t, idx) => ({
        id: `txt:${t.filePath}:${t.line}:${t.col}:${idx}`,
        kind: "text",
        fileName: t.fileName,
        title: t.lineText || t.fileName,
        subtitle: `${t.relPath}:${t.line}`,
        run: () => void ide.openFileAt(t.filePath, t.line, t.col),
      }));

    if (mode === "symbols") return symbolItems();
    if (mode === "files") return fileItems();
    if (mode === "text") return textItems();
    if (mode === "actions") return actionItems();
    if (mode === "recent") return recentItems();

    // "all" (Search Everywhere): blend symbols (functions/classes), files, text hits, and actions
    if (!q) {
      const rec = recentItems().slice(0, 8);
      const acts = actionItems().slice(0, 8);
      return [...rec, ...acts];
    }
    const syms = symbolItems().slice(0, 18);
    const files = fileItems().slice(0, 14);
    const texts = textItems().slice(0, 14);
    const acts = actionItems().slice(0, 6);
    return [...syms, ...files, ...texts, ...acts];
  });

  $effect(() => {
    if (ide.quickOpenVisible) {
      query = "";
      selectedIdx = 0;
      symbolResults = [];
      textResults = [];
      tick().then(() => inputEl?.focus());
    }
  });

  $effect(() => {
    if (!ide.quickOpenVisible) return;
    const mode = ide.quickOpenMode;
    const q = query.trim();
    if (q.length < 2 || (mode !== "all" && mode !== "symbols" && mode !== "text")) {
      symbolResults = [];
      textResults = [];
      remoteSearching = false;
      return;
    }
    const mySeq = ++searchSeq;
    remoteSearching = true;
    const timer = setTimeout(() => {
      const needSyms = mode === "all" || mode === "symbols";
      const needText = mode === "all" || mode === "text";
      void Promise.all([
        needSyms ? ide.searchWorkspaceSymbols(q) : Promise.resolve([]),
        needText ? ide.quickSearchText(q) : Promise.resolve([]),
      ]).then(([syms, texts]) => {
        if (mySeq !== searchSeq) return;
        symbolResults = syms;
        textResults = texts;
        remoteSearching = false;
      });
    }, 110);
    return () => clearTimeout(timer);
  });

  $effect(() => {
    if (selectedIdx >= items.length) {
      selectedIdx = Math.max(0, items.length - 1);
    }
  });

  function choose(item: PaletteItem | undefined) {
    if (!item) return;
    ide.closeQuickOpen();
    item.run();
  }

  function cycleTab(dir: 1 | -1) {
    const idx = TABS.findIndex((t) => t.id === ide.quickOpenMode);
    const next = TABS[(idx + dir + TABS.length) % TABS.length];
    ide.quickOpenMode = next.id;
    selectedIdx = 0;
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      ide.closeQuickOpen();
    } else if (e.key === "Tab") {
      e.preventDefault();
      cycleTab(e.shiftKey ? -1 : 1);
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      if (items.length > 0) selectedIdx = (selectedIdx + 1) % items.length;
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (items.length > 0) selectedIdx = (selectedIdx - 1 + items.length) % items.length;
    } else if (e.key === "Enter") {
      e.preventDefault();
      choose(items[selectedIdx]);
    }
  }
</script>

{#if ide.quickOpenVisible}
  <div class="backdrop" role="presentation" onclick={() => ide.closeQuickOpen()}>
    <div
      class="modal"
      role="dialog"
      aria-label="Search Everywhere"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={onKeydown}
    >
      <div class="tab-strip">
        {#each TABS as t (t.id)}
          <button
            type="button"
            class="se-tab"
            class:active={ide.quickOpenMode === t.id}
            onclick={() => {
              ide.quickOpenMode = t.id;
              selectedIdx = 0;
              inputEl?.focus();
            }}
          >
            <span>{t.label}</span>
            {#if t.hint}<kbd>{keys(t.hint)}</kbd>{/if}
          </button>
        {/each}
      </div>

      <div class="input-row">
        <svg
          viewBox="0 0 16 16"
          width="14"
          height="14"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
        >
          <circle cx="7" cy="7" r="4.5" />
          <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
        </svg>
        <input
          bind:this={inputEl}
          bind:value={query}
          type="text"
          placeholder={ide.quickOpenMode === "actions"
            ? "Run IDE or Git action..."
            : ide.quickOpenMode === "symbols"
              ? "Search functions, classes, methods, types across project..."
              : ide.quickOpenMode === "text"
                ? "Search any text across project code..."
                : ide.quickOpenMode === "recent"
                  ? "Filter recent files & projects..."
                  : ide.quickOpenMode === "all"
                    ? "Search functions, classes, files, code & actions..."
                    : "Jump to file by name or path..."}
          autocomplete="off"
          spellcheck="false"
        />
        <span class="count">{remoteSearching ? "…" : items.length}</span>
      </div>

      <div class="results">
        {#if (ide.quickOpenLoading && (ide.quickOpenMode === "files" || ide.quickOpenMode === "all")) || (remoteSearching && items.length === 0)}
          <div class="empty">Searching project...</div>
        {:else if items.length === 0}
          <div class="empty">
            {ide.quickOpenMode === "symbols" && query.trim().length < 2
              ? "Type at least 2 characters to find functions, classes, methods, and types across the project."
              : ide.quickOpenMode === "text" && query.trim().length < 2
                ? "Type at least 2 characters to search occurrences across project code."
                : ide.quickOpenMode === "recent"
                  ? "No recent files yet — open files to populate Recent Files."
                  : "No matches found."}
          </div>
        {:else}
          {#each items as item, idx (item.id)}
            <button
              type="button"
              class="item"
              class:selected={idx === selectedIdx}
              onmouseenter={() => (selectedIdx = idx)}
              onclick={() => choose(item)}
            >
              {#if item.kind === "file"}
                <FileIcon name={item.title} size={15} />
              {:else if item.kind === "symbol"}
                <span
                  class="sym-badge"
                  class:cls={item.symbolKind === "class"}
                  class:typ={item.symbolKind === "type"}
                >
                  {symShort(item.symbolKind)}
                </span>
              {:else if item.kind === "text"}
                <FileIcon name={item.fileName || "file.txt"} size={14} />
              {:else if item.kind === "project"}
                <span class="kind-badge proj">PROJ</span>
              {:else}
                <span class="kind-badge act">ACT</span>
              {/if}
              <span class="name" class:code-hit={item.kind === "text"}>{item.title}</span>
              <span class="path">{item.subtitle}</span>
              {#if item.shortcut}
                <kbd class="sc">{keys(item.shortcut)}</kbd>
              {/if}
            </button>
          {/each}
        {/if}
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
    justify-content: center;
    align-items: flex-start;
    padding-top: 58px;
    z-index: 155;
  }

  .modal {
    width: min(640px, 92vw);
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 24px 64px var(--shadow-color);
    overflow: hidden;
  }

  .tab-strip {
    height: 30px;
    padding: 0 8px;
    display: flex;
    align-items: stretch;
    gap: 2px;
    background: var(--bg-hover);
    border-bottom: 1px solid var(--border-strong);
  }

  .se-tab {
    padding: 0 10px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    color: var(--text-muted);
    position: relative;
  }

  .se-tab:hover {
    color: var(--text-primary);
  }

  .se-tab.active {
    color: var(--text-primary);
    font-weight: 500;
  }

  .se-tab.active::after {
    content: "";
    position: absolute;
    left: 6px;
    right: 6px;
    bottom: 0;
    height: 2px;
    background: var(--accent-fill);
  }

  .se-tab kbd {
    font-family: var(--font-mono);
    font-size: 9.5px;
    color: var(--text-muted);
  }

  .input-row {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px 14px;
    border-bottom: 1px solid var(--border-strong);
    color: var(--text-muted);
  }

  input {
    flex: 1;
    background: transparent;
    border: none;
    outline: none;
    font-size: 13px;
    color: var(--text-primary);
    -webkit-user-select: text;
    user-select: text;
  }

  .count {
    font-size: 11px;
    font-family: var(--font-mono);
    color: var(--text-muted);
  }

  .results {
    max-height: 380px;
    overflow-y: auto;
    padding: 5px;
  }

  .item {
    width: 100%;
    height: 29px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 10px;
    border-radius: 4px;
    text-align: left;
  }

  .item.selected {
    background: color-mix(in srgb, var(--accent) 41%, var(--bg-editor));
  }

  .kind-badge {
    font-family: var(--font-mono);
    font-size: 9px;
    font-weight: 700;
    padding: 1px 4px;
    border-radius: 2px;
    flex-shrink: 0;
  }

  .kind-badge.act {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent-text);
  }

  .kind-badge.proj {
    background: color-mix(in srgb, var(--green) 18%, transparent);
    color: var(--green);
  }

  .sym-badge {
    width: 20px;
    height: 16px;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 700;
    background: color-mix(in srgb, var(--accent) 20%, transparent);
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .sym-badge.cls {
    background: color-mix(in srgb, var(--yellow) 20%, transparent);
    color: var(--yellow);
  }

  .sym-badge.typ {
    background: color-mix(in srgb, var(--purple) 20%, transparent);
    color: var(--purple);
  }

  .name.code-hit {
    font-family: var(--font-mono);
    font-size: 11.5px;
    font-weight: 400;
    max-width: 58%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .name {
    color: var(--text-primary);
    font-size: 12.5px;
    font-weight: 500;
    flex-shrink: 0;
  }

  .item.selected .name {
    color: var(--text-bright);
  }

  .path {
    color: var(--text-muted);
    font-size: 11px;
    font-family: var(--font-mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    margin-left: auto;
  }

  .item.selected .path {
    color: color-mix(in srgb, var(--text-primary) 75%, transparent);
  }

  .sc {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 1px 5px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .empty {
    padding: 20px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12px;
  }
</style>
