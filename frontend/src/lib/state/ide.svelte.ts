import * as WorkspaceService from "../../../bindings/scarp/internal/workspace/service";
import type {
  FileChangeEvent,
  FileEntry,
  QuickOpenEntry,
  WorkspaceInfo,
  WorkspacesSnapshot,
} from "../../../bindings/scarp/internal/workspace/models";

export interface OpenTab {
  id: string; // absolute file path (unique across projects)
  name: string;
  relPath: string;
  content: string;
  savedContent: string;
  language: string;
  isBinary: boolean;
  dirty: boolean;
  version: number;
  externalChange: boolean;
  size: number;
}

export interface ProjectSession {
  info: WorkspaceInfo;
  treeMap: Record<string, FileEntry[]>;
  expandedDirs: Record<string, boolean>;
  selectedTreePath: string | null;
  inlineCreate: { parentDir: string; kind: "file" | "dir" } | null;
  tabs: OpenTab[];
  activeTabId: string | null;
  loaded: boolean;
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
  return new Date().toTimeString().slice(0, 8);
}

function createProjectSession(info: WorkspaceInfo): ProjectSession {
  return {
    info,
    treeMap: {},
    expandedDirs: { [info.root]: true },
    selectedTreePath: info.root,
    inlineCreate: null,
    tabs: [],
    activeTabId: null,
    loaded: false,
  };
}

class IDEStore {
  // Multi-project state
  projects = $state<ProjectSession[]>([]);
  activeProjectRoot = $state<string | null>(null);
  recentProjects = $state<WorkspaceInfo[]>([]);
  defaultFolder = $state<string>("");

  // Shared UI preferences
  showHidden = $state<boolean>(true);
  sidebarVisible = $state<boolean>(true);
  sidebarWidth = $state<number>(260);
  sidebarTool = $state<SidebarTool>("files");
  bottomVisible = $state<boolean>(false);
  bottomHeight = $state<number>(220);
  bottomTab = $state<BottomTab>("git");

  // Quick Open (scoped to active project)
  quickOpenVisible = $state<boolean>(false);
  quickOpenFiles = $state<QuickOpenEntry[]>([]);
  quickOpenLoading = $state<boolean>(false);

  // Status & logs
  toast = $state<string | null>(null);
  activity = $state<ActivityItem[]>([]);
  private nextActivityId = 1;
  private toastTimer: ReturnType<typeof setTimeout> | null = null;

  // Derived views for the active project
  activeProject = $derived<ProjectSession | null>(
    this.projects.find((p) => p.info.root === this.activeProjectRoot) ?? null
  );

  workspace = $derived<WorkspaceInfo | null>(this.activeProject?.info ?? null);
  treeMap = $derived<Record<string, FileEntry[]>>(this.activeProject?.treeMap ?? {});
  expandedDirs = $derived<Record<string, boolean>>(this.activeProject?.expandedDirs ?? {});
  tabs = $derived<OpenTab[]>(this.activeProject?.tabs ?? []);
  activeTab = $derived<OpenTab | null>(
    this.activeProject?.tabs.find((t) => t.id === this.activeProject?.activeTabId) ?? null
  );

  // Keep CodeMirror EditorState cached across ALL open projects (not just active one)
  // so switching project tabs preserves undo/redo history and scroll position!
  openTabIdSet = $derived.by<Set<string>>(() => {
    const ids = new Set<string>();
    for (const p of this.projects) {
      for (const t of p.tabs) {
        ids.add(t.id);
      }
    }
    return ids;
  });

  get activeTabId(): string | null {
    return this.activeProject?.activeTabId ?? null;
  }
  set activeTabId(val: string | null) {
    if (this.activeProject) {
      this.activeProject.activeTabId = val;
    }
  }

  get selectedTreePath(): string | null {
    return this.activeProject?.selectedTreePath ?? null;
  }
  set selectedTreePath(val: string | null) {
    if (this.activeProject) {
      this.activeProject.selectedTreePath = val;
    }
  }

  get inlineCreate(): { parentDir: string; kind: "file" | "dir" } | null {
    return this.activeProject?.inlineCreate ?? null;
  }
  set inlineCreate(val: { parentDir: string; kind: "file" | "dir" } | null) {
    if (this.activeProject) {
      this.activeProject.inlineCreate = val;
    }
  }

  hasDirtyTabs(root: string): boolean {
    const p = this.projects.find((item) => item.info.root === root);
    return p ? p.tabs.some((t) => t.dirty) : false;
  }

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
      const [snap, defDir] = await Promise.all([
        WorkspaceService.GetWorkspaces(),
        WorkspaceService.GetDefaultFolder(),
      ]);
      this.defaultFolder = defDir || "";
      if (snap) {
        await this.syncSnapshot(snap);
      }
    } catch (err) {
      this.log("error", `Init error: ${String(err)}`);
    }
  }

  private async syncSnapshot(snap: WorkspacesSnapshot) {
    const existingByRoot = new Map(this.projects.map((p) => [p.info.root, p]));
    const nextProjects: ProjectSession[] = [];

    for (const wsInfo of snap.workspaces ?? []) {
      const prev = existingByRoot.get(wsInfo.root);
      if (prev) {
        prev.info = wsInfo;
        nextProjects.push(prev);
      } else {
        nextProjects.push(createProjectSession(wsInfo));
      }
    }

    this.projects = nextProjects;
    this.recentProjects = snap.recent ?? [];
    this.activeProjectRoot = snap.activeRoot || nextProjects[0]?.info.root || null;

    if (this.activeProject && !this.activeProject.loaded) {
      await this.ensureProjectLoaded(this.activeProject);
    }
  }

  private async ensureProjectLoaded(project: ProjectSession) {
    project.loaded = true;
    await this.loadDirFor(project, project.info.root);
  }

  async openFolderDialog() {
    try {
      const ws = await WorkspaceService.OpenFolderDialog();
      if (!ws) return;
      const snap = await WorkspaceService.GetWorkspaces();
      if (snap) {
        await this.syncSnapshot(snap);
      }
      this.log("info", `Opened project: ${ws.name} (${ws.root})`);
      this.notify(`Opened ${ws.name}`);
    } catch (err) {
      this.notify(`Could not open folder: ${String(err)}`);
      this.log("error", `OpenFolderDialog: ${String(err)}`);
    }
  }

  async openFolder(path: string) {
    try {
      const ws = await WorkspaceService.OpenFolder(path);
      if (!ws) return;
      const snap = await WorkspaceService.GetWorkspaces();
      if (snap) {
        await this.syncSnapshot(snap);
      }
      this.log("info", `Opened project: ${ws.name}`);
      this.notify(`Opened ${ws.name}`);
    } catch (err) {
      this.notify(`Could not open folder: ${String(err)}`);
      this.log("error", `OpenFolder: ${String(err)}`);
    }
  }

  async switchProject(root: string) {
    if (this.activeProjectRoot === root) return;
    const target = this.projects.find((p) => p.info.root === root);
    if (!target) {
      await this.openFolder(root);
      return;
    }

    this.activeProjectRoot = root;
    this.quickOpenVisible = false;
    try {
      await WorkspaceService.SwitchWorkspace(root);
    } catch (err) {
      this.log("error", `SwitchWorkspace: ${String(err)}`);
    }

    if (!target.loaded) {
      await this.ensureProjectLoaded(target);
    }
  }

  nextProject() {
    if (this.projects.length <= 1 || !this.activeProjectRoot) return;
    const idx = this.projects.findIndex((p) => p.info.root === this.activeProjectRoot);
    const next = this.projects[(idx + 1) % this.projects.length];
    if (next) void this.switchProject(next.info.root);
  }

  prevProject() {
    if (this.projects.length <= 1 || !this.activeProjectRoot) return;
    const idx = this.projects.findIndex((p) => p.info.root === this.activeProjectRoot);
    const prev = this.projects[(idx - 1 + this.projects.length) % this.projects.length];
    if (prev) void this.switchProject(prev.info.root);
  }

  async closeProject(root: string) {
    try {
      const snap = await WorkspaceService.CloseWorkspace(root);
      if (snap) {
        await this.syncSnapshot(snap);
      }
    } catch (err) {
      this.log("error", `CloseWorkspace: ${String(err)}`);
    }
  }

  closeActiveProject() {
    if (this.activeProjectRoot) {
      void this.closeProject(this.activeProjectRoot);
    }
  }

  async loadDir(dirPath: string) {
    if (!this.activeProject) return;
    await this.loadDirFor(this.activeProject, dirPath);
  }

  private async loadDirFor(project: ProjectSession, dirPath: string) {
    try {
      const entries = await WorkspaceService.ListDir(project.info.root, dirPath, this.showHidden);
      project.treeMap = {
        ...project.treeMap,
        [dirPath]: entries ?? [],
      };
    } catch (err) {
      this.log("error", `ListDir(${dirPath}): ${String(err)}`);
    }
  }

  async toggleDir(dirPath: string) {
    const project = this.activeProject;
    if (!project) return;
    const currentlyOpen = !!project.expandedDirs[dirPath];
    if (currentlyOpen) {
      const next = { ...project.expandedDirs };
      delete next[dirPath];
      project.expandedDirs = next;
    } else {
      project.expandedDirs = { ...project.expandedDirs, [dirPath]: true };
      await this.loadDirFor(project, dirPath);
    }
  }

  collapseAll() {
    const project = this.activeProject;
    if (!project) return;
    project.expandedDirs = { [project.info.root]: true };
  }

  async refreshTree() {
    const project = this.activeProject;
    if (!project) return;
    const dirs = Object.keys(project.expandedDirs);
    if (!dirs.includes(project.info.root)) {
      dirs.unshift(project.info.root);
    }
    await Promise.all(dirs.map((d) => this.loadDirFor(project, d)));
  }

  async openFile(filePath: string) {
    const project = this.activeProject;
    if (!project) return;

    const existing = project.tabs.find((t) => t.id === filePath);
    if (existing) {
      project.activeTabId = existing.id;
      project.selectedTreePath = filePath;
      return;
    }

    try {
      const fc = await WorkspaceService.ReadFile(project.info.root, filePath);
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

      project.tabs = [...project.tabs, tab];
      project.activeTabId = tab.id;
      project.selectedTreePath = tab.id;
    } catch (err) {
      this.notify(`Cannot open file: ${String(err)}`);
      this.log("error", `ReadFile(${filePath}): ${String(err)}`);
    }
  }

  updateTabContent(tabId: string, nextContent: string) {
    const project = this.activeProject;
    if (!project) return;
    const tab = project.tabs.find((t) => t.id === tabId);
    if (!tab) return;
    tab.content = nextContent;
    tab.dirty = nextContent !== tab.savedContent;
  }

  async saveActiveTab() {
    const project = this.activeProject;
    if (!project || !project.activeTabId) return;
    await this.saveTab(project, project.activeTabId);
  }

  private async saveTab(project: ProjectSession, tabId: string) {
    const tab = project.tabs.find((t) => t.id === tabId);
    if (!tab || tab.isBinary) return;

    try {
      const saved = await WorkspaceService.WriteFile(project.info.root, tab.id, tab.content);
      if (!saved) return;
      tab.savedContent = saved.content;
      tab.dirty = false;
      tab.externalChange = false;
      tab.size = saved.size;
      this.log("save", `[${project.info.name}] Saved ${tab.relPath}`);
      this.notify(`Saved ${tab.name}`);
    } catch (err) {
      this.notify(`Save failed: ${String(err)}`);
      this.log("error", `WriteFile(${tab.relPath}): ${String(err)}`);
    }
  }

  async reloadTab(tabId: string) {
    const project = this.activeProject;
    if (!project) return;
    await this.reloadTabFor(project, tabId);
  }

  private async reloadTabFor(project: ProjectSession, tabId: string) {
    const tab = project.tabs.find((t) => t.id === tabId);
    if (!tab) return;
    try {
      const fc = await WorkspaceService.ReadFile(project.info.root, tab.id);
      if (!fc) return;
      tab.content = fc.content;
      tab.savedContent = fc.content;
      tab.dirty = false;
      tab.externalChange = false;
      tab.size = fc.size;
      tab.version += 1;
      this.log("fs", `[${project.info.name}] Reloaded ${tab.relPath}`);
    } catch (err) {
      this.log("error", `Reload(${tab.relPath}): ${String(err)}`);
    }
  }

  closeTab(tabId: string) {
    const project = this.activeProject;
    if (!project) return;
    this.closeTabFor(project, tabId);
  }

  private closeTabFor(project: ProjectSession, tabId: string) {
    const idx = project.tabs.findIndex((t) => t.id === tabId);
    if (idx === -1) return;
    const nextTabs = project.tabs.filter((t) => t.id !== tabId);
    project.tabs = nextTabs;

    if (project.activeTabId === tabId) {
      if (nextTabs.length === 0) {
        project.activeTabId = null;
      } else {
        const nextIdx = Math.min(idx, nextTabs.length - 1);
        project.activeTabId = nextTabs[nextIdx].id;
      }
    }
  }

  closeActiveTab() {
    if (this.activeProject?.activeTabId) {
      this.closeTabFor(this.activeProject, this.activeProject.activeTabId);
    }
  }

  startInlineCreate(kind: "file" | "dir", parentDir?: string) {
    const project = this.activeProject;
    if (!project) return;
    let targetDir = parentDir || project.info.root;
    if (!parentDir && project.selectedTreePath) {
      if (project.treeMap[project.selectedTreePath] || project.selectedTreePath === project.info.root) {
        targetDir = project.selectedTreePath;
      } else {
        targetDir = parentDirOf(project.selectedTreePath);
      }
    }
    this.sidebarVisible = true;
    this.sidebarTool = "files";
    project.expandedDirs = { ...project.expandedDirs, [targetDir]: true };
    void this.loadDirFor(project, targetDir);
    project.inlineCreate = { parentDir: targetDir, kind };
  }

  async commitInlineCreate(name: string) {
    const project = this.activeProject;
    if (!project) return;
    const req = project.inlineCreate;
    project.inlineCreate = null;
    const trimmed = name.trim();
    if (!req || !trimmed) return;

    try {
      if (req.kind === "file") {
        const entry = await WorkspaceService.CreateFile(project.info.root, req.parentDir, trimmed);
        await this.loadDirFor(project, req.parentDir);
        if (entry) {
          this.log("fs", `[${project.info.name}] Created file ${entry.relPath}`);
          await this.openFile(entry.path);
        }
      } else {
        const entry = await WorkspaceService.CreateDir(project.info.root, req.parentDir, trimmed);
        await this.loadDirFor(project, req.parentDir);
        if (entry) {
          project.expandedDirs = { ...project.expandedDirs, [entry.path]: true };
          await this.loadDirFor(project, entry.path);
          this.log("fs", `[${project.info.name}] Created folder ${entry.relPath}`);
        }
      }
    } catch (err) {
      this.notify(`${String(err)}`);
      this.log("error", `Create ${req.kind}: ${String(err)}`);
    }
  }

  async renameEntry(oldPath: string, newName: string) {
    const project = this.activeProject;
    if (!project) return;
    const trimmed = newName.trim();
    if (!trimmed) return;
    try {
      const updated = await WorkspaceService.RenamePath(project.info.root, oldPath, trimmed);
      if (!updated) return;
      await this.loadDirFor(project, parentDirOf(oldPath));

      const tab = project.tabs.find((t) => t.id === oldPath);
      if (tab) {
        tab.id = updated.path;
        tab.name = updated.name;
        tab.relPath = updated.relPath;
        if (project.activeTabId === oldPath) {
          project.activeTabId = updated.path;
        }
      }
      this.log("fs", `[${project.info.name}] Renamed to ${updated.relPath}`);
    } catch (err) {
      this.notify(`Rename failed: ${String(err)}`);
    }
  }

  async deleteEntry(targetPath: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await WorkspaceService.DeletePath(project.info.root, targetPath);
      await this.loadDirFor(project, parentDirOf(targetPath));

      const prefix = targetPath + "/";
      const toClose = project.tabs.filter((t) => t.id === targetPath || t.id.startsWith(prefix));
      for (const t of toClose) {
        this.closeTabFor(project, t.id);
      }
      this.log("fs", `[${project.info.name}] Deleted ${targetPath.split("/").pop()}`);
    } catch (err) {
      this.notify(`Delete failed: ${String(err)}`);
    }
  }

  async openQuickOpen() {
    const project = this.activeProject;
    if (!project) return;
    this.quickOpenVisible = true;
    this.quickOpenLoading = true;
    try {
      const files = await WorkspaceService.ListAllFiles(project.info.root, 5000);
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
    const project = this.projects.find((p) => p.info.root === ev.workspaceRoot);
    if (!project) return;

    this.log("fs", `[${project.info.name}] External ${ev.op}: ${ev.relPath}`);

    const parent = parentDirOf(ev.path);
    if (project.expandedDirs[parent] || parent === project.info.root) {
      await this.loadDirFor(project, parent);
    }

    const tab = project.tabs.find((t) => t.id === ev.path);
    if (!tab) return;

    if (ev.op === "write") {
      if (!tab.dirty) {
        await this.reloadTabFor(project, tab.id);
      } else {
        tab.externalChange = true;
      }
    } else if (ev.op === "remove") {
      tab.externalChange = true;
    }
  }
}

export const ide = new IDEStore();
