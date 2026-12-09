import * as WorkspaceService from "../../../bindings/scarp/internal/workspace/service";
import type {
  FileChangeEvent,
  FileEntry,
  QuickOpenEntry,
  WorkspaceInfo,
} from "../../../bindings/scarp/internal/workspace/models";

export interface OpenTab {
  id: string; // absolute file path
  name: string;
  relPath: string;
  content: string;
  savedContent: string;
  language: string;
  isBinary: boolean;
  dirty: boolean;
  version: number; // bumped on disk reload to reset CodeMirror state
  externalChange: boolean;
  size: number;
}

export interface ActivityItem {
  id: number;
  time: string;
  kind: "info" | "save" | "fs" | "error";
  message: string;
}

export type SidebarTool = "files" | "git";
export type BottomTab = "git" | "activity";

function parentDirOf(filePath: string): string {
  const normalized = filePath.replace(/\/+$/, "");
  const idx = normalized.lastIndexOf("/");
  if (idx <= 0) return "/";
  return normalized.slice(0, idx);
}

function nowStamp(): string {
  const d = new Date();
  return d.toTimeString().slice(0, 8);
}

class IDEStore {
  workspace = $state<WorkspaceInfo | null>(null);
  defaultFolder = $state<string>("");

  // File tree state
  treeMap = $state<Record<string, FileEntry[]>>({});
  expandedDirs = $state<Record<string, boolean>>({});
  selectedTreePath = $state<string | null>(null);
  showHidden = $state<boolean>(true);

  // Inline creation trigger from menu/toolbar
  inlineCreate = $state<{ parentDir: string; kind: "file" | "dir" } | null>(null);

  // Tabs & Editor
  tabs = $state<OpenTab[]>([]);
  activeTabId = $state<string | null>(null);

  // Layout panels
  sidebarVisible = $state<boolean>(true);
  sidebarWidth = $state<number>(260);
  sidebarTool = $state<SidebarTool>("files");
  bottomVisible = $state<boolean>(false);
  bottomHeight = $state<number>(220);
  bottomTab = $state<BottomTab>("git");

  // Quick Open
  quickOpenVisible = $state<boolean>(false);
  quickOpenFiles = $state<QuickOpenEntry[]>([]);
  quickOpenLoading = $state<boolean>(false);

  // Status & logs
  toast = $state<string | null>(null);
  activity = $state<ActivityItem[]>([]);
  private nextActivityId = 1;
  private toastTimer: ReturnType<typeof setTimeout> | null = null;

  activeTab = $derived<OpenTab | null>(
    this.tabs.find((t) => t.id === this.activeTabId) ?? null
  );

  openTabIdSet = $derived<Set<string>>(new Set(this.tabs.map((t) => t.id)));

  log(kind: ActivityItem["kind"], message: string) {
    this.activity = [
      { id: this.nextActivityId++, time: nowStamp(), kind, message },
      ...this.activity.slice(0, 149),
    ];
  }

  notify(message: string) {
    this.toast = message;
    if (this.toastTimer) clearTimeout(this.toastTimer);
    this.toastTimer = setTimeout(() => {
      this.toast = null;
    }, 3000);
  }

  async init() {
    try {
      const [ws, defDir] = await Promise.all([
        WorkspaceService.GetWorkspace(),
        WorkspaceService.GetDefaultFolder(),
      ]);
      this.defaultFolder = defDir || "";
      if (ws) {
        await this.applyWorkspace(ws);
      }
    } catch (err) {
      this.log("error", `Init error: ${String(err)}`);
    }
  }

  async openFolderDialog() {
    try {
      const ws = await WorkspaceService.OpenFolderDialog();
      if (ws && ws.root !== this.workspace?.root) {
        await this.applyWorkspace(ws);
      }
    } catch (err) {
      this.notify(`Could not open folder: ${String(err)}`);
      this.log("error", `OpenFolderDialog: ${String(err)}`);
    }
  }

  async openFolder(path: string) {
    try {
      const ws = await WorkspaceService.OpenFolder(path);
      if (ws) {
        await this.applyWorkspace(ws);
      }
    } catch (err) {
      this.notify(`Could not open folder: ${String(err)}`);
      this.log("error", `OpenFolder: ${String(err)}`);
    }
  }

  private async applyWorkspace(ws: WorkspaceInfo) {
    this.workspace = ws;
    this.treeMap = {};
    this.expandedDirs = { [ws.root]: true };
    this.tabs = [];
    this.activeTabId = null;
    this.selectedTreePath = ws.root;
    this.inlineCreate = null;
    await this.loadDir(ws.root);
    this.log("info", `Opened workspace: ${ws.root}${ws.isGitRepo ? " (Git repo)" : ""}`);
    this.notify(`Opened ${ws.name}`);
  }

  async loadDir(dirPath: string) {
    if (!this.workspace) return;
    try {
      const entries = await WorkspaceService.ListDir(dirPath, this.showHidden);
      this.treeMap = {
        ...this.treeMap,
        [dirPath]: entries ?? [],
      };
    } catch (err) {
      this.log("error", `ListDir(${dirPath}): ${String(err)}`);
    }
  }

  async toggleDir(dirPath: string) {
    const currentlyOpen = !!this.expandedDirs[dirPath];
    if (currentlyOpen) {
      const next = { ...this.expandedDirs };
      delete next[dirPath];
      this.expandedDirs = next;
    } else {
      this.expandedDirs = { ...this.expandedDirs, [dirPath]: true };
      await this.loadDir(dirPath);
    }
  }

  collapseAll() {
    if (!this.workspace) return;
    this.expandedDirs = { [this.workspace.root]: true };
  }

  async refreshTree() {
    if (!this.workspace) return;
    const dirs = Object.keys(this.expandedDirs);
    if (!dirs.includes(this.workspace.root)) {
      dirs.unshift(this.workspace.root);
    }
    await Promise.all(dirs.map((d) => this.loadDir(d)));
  }

  async openFile(filePath: string) {
    const existing = this.tabs.find((t) => t.id === filePath);
    if (existing) {
      this.activeTabId = existing.id;
      this.selectedTreePath = filePath;
      return;
    }

    try {
      const fc = await WorkspaceService.ReadFile(filePath);
      if (!fc) return;

      const tab: OpenTab = {
        id: fc.path,
        name: fc.name,
        relPath: fc.relPath,
        content: fc.content,
        savedContent: fc.content,
        language: fc.language,
        isBinary: fc.isBinary,
        dirty: false,
        version: 1,
        externalChange: false,
        size: fc.size,
      };

      this.tabs = [...this.tabs, tab];
      this.activeTabId = tab.id;
      this.selectedTreePath = tab.id;
    } catch (err) {
      this.notify(`Cannot open file: ${String(err)}`);
      this.log("error", `ReadFile(${filePath}): ${String(err)}`);
    }
  }

  updateTabContent(tabId: string, nextContent: string) {
    const idx = this.tabs.findIndex((t) => t.id === tabId);
    if (idx === -1) return;
    const tab = this.tabs[idx];
    tab.content = nextContent;
    tab.dirty = nextContent !== tab.savedContent;
  }

  async saveActiveTab() {
    if (!this.activeTabId) return;
    await this.saveTab(this.activeTabId);
  }

  async saveTab(tabId: string) {
    const tab = this.tabs.find((t) => t.id === tabId);
    if (!tab || tab.isBinary) return;

    try {
      const saved = await WorkspaceService.WriteFile(tab.id, tab.content);
      if (!saved) return;
      tab.savedContent = saved.content;
      tab.dirty = false;
      tab.externalChange = false;
      tab.size = saved.size;
      this.log("save", `Saved ${tab.relPath}`);
      this.notify(`Saved ${tab.name}`);
    } catch (err) {
      this.notify(`Save failed: ${String(err)}`);
      this.log("error", `WriteFile(${tab.relPath}): ${String(err)}`);
    }
  }

  async reloadTab(tabId: string) {
    const tab = this.tabs.find((t) => t.id === tabId);
    if (!tab) return;
    try {
      const fc = await WorkspaceService.ReadFile(tab.id);
      if (!fc) return;
      tab.content = fc.content;
      tab.savedContent = fc.content;
      tab.dirty = false;
      tab.externalChange = false;
      tab.size = fc.size;
      tab.version += 1;
      this.log("fs", `Reloaded ${tab.relPath}`);
    } catch (err) {
      this.log("error", `Reload(${tab.relPath}): ${String(err)}`);
    }
  }

  closeTab(tabId: string) {
    const idx = this.tabs.findIndex((t) => t.id === tabId);
    if (idx === -1) return;
    const nextTabs = this.tabs.filter((t) => t.id !== tabId);
    this.tabs = nextTabs;

    if (this.activeTabId === tabId) {
      if (nextTabs.length === 0) {
        this.activeTabId = null;
      } else {
        const nextIdx = Math.min(idx, nextTabs.length - 1);
        this.activeTabId = nextTabs[nextIdx].id;
      }
    }
  }

  closeActiveTab() {
    if (this.activeTabId) {
      this.closeTab(this.activeTabId);
    }
  }

  startInlineCreate(kind: "file" | "dir", parentDir?: string) {
    if (!this.workspace) return;
    let targetDir = parentDir || this.workspace.root;
    if (!parentDir && this.selectedTreePath) {
      // If selected node is an expanded/listed dir, create inside it; else its parent.
      if (this.treeMap[this.selectedTreePath] || this.selectedTreePath === this.workspace.root) {
        targetDir = this.selectedTreePath;
      } else {
        targetDir = parentDirOf(this.selectedTreePath);
      }
    }
    this.sidebarVisible = true;
    this.sidebarTool = "files";
    this.expandedDirs = { ...this.expandedDirs, [targetDir]: true };
    void this.loadDir(targetDir);
    this.inlineCreate = { parentDir: targetDir, kind };
  }

  async commitInlineCreate(name: string) {
    const req = this.inlineCreate;
    this.inlineCreate = null;
    const trimmed = name.trim();
    if (!req || !trimmed) return;

    try {
      if (req.kind === "file") {
        const entry = await WorkspaceService.CreateFile(req.parentDir, trimmed);
        await this.loadDir(req.parentDir);
        if (entry) {
          this.log("fs", `Created file ${entry.relPath}`);
          await this.openFile(entry.path);
        }
      } else {
        const entry = await WorkspaceService.CreateDir(req.parentDir, trimmed);
        await this.loadDir(req.parentDir);
        if (entry) {
          this.expandedDirs = { ...this.expandedDirs, [entry.path]: true };
          await this.loadDir(entry.path);
          this.log("fs", `Created folder ${entry.relPath}`);
        }
      }
    } catch (err) {
      this.notify(`${String(err)}`);
      this.log("error", `Create ${req.kind}: ${String(err)}`);
    }
  }

  async renameEntry(oldPath: string, newName: string) {
    const trimmed = newName.trim();
    if (!trimmed) return;
    try {
      const updated = await WorkspaceService.RenamePath(oldPath, trimmed);
      if (!updated) return;
      await this.loadDir(parentDirOf(oldPath));

      // Update any open tab matching oldPath.
      const tab = this.tabs.find((t) => t.id === oldPath);
      if (tab) {
        tab.id = updated.path;
        tab.name = updated.name;
        tab.relPath = updated.relPath;
        if (this.activeTabId === oldPath) {
          this.activeTabId = updated.path;
        }
      }
      this.log("fs", `Renamed to ${updated.relPath}`);
    } catch (err) {
      this.notify(`Rename failed: ${String(err)}`);
    }
  }

  async deleteEntry(targetPath: string) {
    try {
      await WorkspaceService.DeletePath(targetPath);
      await this.loadDir(parentDirOf(targetPath));

      // Close deleted tabs (exact match or inside deleted folder).
      const prefix = targetPath + "/";
      const toClose = this.tabs.filter((t) => t.id === targetPath || t.id.startsWith(prefix));
      for (const t of toClose) {
        this.closeTab(t.id);
      }
      this.log("fs", `Deleted ${targetPath.split("/").pop()}`);
    } catch (err) {
      this.notify(`Delete failed: ${String(err)}`);
    }
  }

  async openQuickOpen() {
    if (!this.workspace) return;
    this.quickOpenVisible = true;
    this.quickOpenLoading = true;
    try {
      const files = await WorkspaceService.ListAllFiles(5000);
      this.quickOpenFiles = files ?? [];
    } catch (err) {
      this.log("error", `ListAllFiles: ${String(err)}`);
      this.quickOpenFiles = [];
    } finally {
      this.quickOpenLoading = false;
    }
  }

  closeQuickOpen() {
    this.quickOpenVisible = false;
  }

  async handleFSChange(ev: FileChangeEvent) {
    if (!this.workspace) return;
    this.log("fs", `External ${ev.op}: ${ev.relPath}`);

    const parent = parentDirOf(ev.path);
    if (this.expandedDirs[parent] || parent === this.workspace.root) {
      await this.loadDir(parent);
    }

    const tab = this.tabs.find((t) => t.id === ev.path);
    if (!tab) return;

    if (ev.op === "write") {
      if (!tab.dirty) {
        await this.reloadTab(tab.id);
      } else {
        tab.externalChange = true;
      }
    } else if (ev.op === "remove") {
      tab.externalChange = true;
    }
  }
}

export const ide = new IDEStore();
