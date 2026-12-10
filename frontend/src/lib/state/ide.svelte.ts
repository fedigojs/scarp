import * as WorkspaceService from "../../../bindings/scarp/internal/workspace/service";
import * as GitService from "../../../bindings/scarp/internal/git/service";
import * as HistoryService from "../../../bindings/scarp/internal/history/service";
import * as LSPService from "../../../bindings/scarp/internal/lsp/service";
import type {
  AppSettings,
  FileChangeEvent,
  FileEntry,
  QuickOpenEntry,
  SearchResponse,
  WorkspaceInfo,
  WorkspacesSnapshot,
} from "../../../bindings/scarp/internal/workspace/models";
import type {
  BlameLine,
  BranchInfo,
  CommitDetail,
  CommitEntry,
  CommitFileChange,
  ConflictContext,
  ConflictFile,
  ConsoleEntry,
  FileChange,
  FileDiff,
  GutterHunk,
  PushPreview,
  RebaseTodoItem,
  RepoStatus,
  StashEntry,
  TagInfo,
} from "../../../bindings/scarp/internal/git/models";
import type { SnapshotEntry } from "../../../bindings/scarp/internal/history/models";
import type {
  CompletionItem,
  Diagnostic,
  DiagnosticsEvent,
  DocumentSymbolEntry,
  ReferenceLocation,
  ServerStatus,
} from "../../../bindings/scarp/internal/lsp/models";

export interface OpenTab {
  id: string; // absolute file path
  name: string;
  relPath: string;
  content: string;
  savedContent: string;
  language: string;
  isBinary: boolean;
  dirty: boolean;
  version: number;
  docRev: number;
  externalChange: boolean;
  size: number;
}

export interface ActiveDiffTab {
  kind: "working" | "commit" | "local";
  repoRoot: string;
  relPath: string;
  staged: boolean;
  commitHash?: string;
  snapshotId?: string;
  diff: FileDiff;
}

export interface ActiveConflictTab {
  repoRoot: string;
  relPath: string;
  conflict: ConflictFile;
}

export interface RebaseDialogState {
  repoRoot: string;
  ontoHash: string;
  ontoLabel: string;
  items: RebaseTodoItem[];
}

export interface EditorJump {
  filePath: string;
  line: number;
  col: number;
  seq: number;
}

export interface ProjectSession {
  info: WorkspaceInfo;
  treeMap: Record<string, FileEntry[]>;
  expandedDirs: Record<string, boolean>;
  selectedTreePath: string | null;
  inlineCreate: { parentDir: string; kind: "file" | "dir" } | null;
  tabs: OpenTab[];
  activeTabId: string | null;
  splitTabId: string | null;
  loaded: boolean;

  // Per-project Git state
  gitStatus: RepoStatus | null;
  gitBranches: BranchInfo[];
  gitTags: TagInfo[];
  gitLog: CommitEntry[];
  gitStashes: StashEntry[];
  gitAuthors: string[];
  gitLogBranchFilter: string;
  gitLogSearch: string;
  gitLogRegex: boolean;
  gitLogCase: boolean;
  gitLogAuthor: string;
  gitLogSince: string;
  gitLogPath: string;
  recentFiles: QuickOpenEntry[];
  selectedCommitHash: string | null;
  selectedCommitDetail: CommitDetail | null;
  compareView: { kind?: "compare" | "stash"; ref: string; label: string; files: CommitFileChange[] } | null;
  commitMessage: string;
  commitAmend: boolean;
  activeDiff: ActiveDiffTab | null;
  activeConflict: ActiveConflictTab | null;

  // Blame, Git Gutter, Git File History & Local History
  blameEnabled: boolean;
  blameByRelPath: Record<string, BlameLine[]>;
  gutterByRelPath: Record<string, GutterHunk[]>;
  fileHistoryPath: string | null;
  fileHistoryEntries: CommitEntry[];
  localHistorySnapshots: SnapshotEntry[];

  // Project-wide search state
  searchQuery: string;
  searchReplace: string;
  searchRegex: boolean;
  searchCase: boolean;
  searchGlob: string;
  searchResults: SearchResponse | null;

  // LSP state
  lspStatuses: Record<string, ServerStatus>;
  diagnosticsByFile: Record<string, Diagnostic[]>;
}

export interface ActivityItem {
  id: number;
  time: string;
  kind: "info" | "save" | "fs" | "git" | "lsp" | "error";
  message: string;
}

export type NavOverlayState =
  | { kind: "goto-line" }
  | { kind: "outline"; fileName: string; filePath: string; symbols: DocumentSymbolEntry[] }
  | { kind: "references"; refs: ReferenceLocation[] }
  | { kind: "rename"; filePath: string; language: string; line0: number; char0: number; initialName: string };

export interface NavLocation {
  filePath: string;
  line: number;
  col: number;
}

export type SidebarTool = "files" | "search" | "git";
export type BottomTab = "git" | "console" | "problems" | "history" | "terminal" | "activity";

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
    splitTabId: null,
    loaded: false,

    gitStatus: null,
    gitBranches: [],
    gitTags: [],
    gitLog: [],
    gitStashes: [],
    gitAuthors: [],
    gitLogBranchFilter: "ALL",
    gitLogSearch: "",
    gitLogRegex: false,
    gitLogCase: false,
    gitLogAuthor: "",
    gitLogSince: "",
    gitLogPath: "",
    recentFiles: [],
    selectedCommitHash: null,
    selectedCommitDetail: null,
    compareView: null,
    commitMessage: "",
    commitAmend: false,
    activeDiff: null,
    activeConflict: null,

    blameEnabled: false,
    blameByRelPath: {},
    gutterByRelPath: {},
    fileHistoryPath: null,
    fileHistoryEntries: [],
    localHistorySnapshots: [],

    searchQuery: "",
    searchReplace: "",
    searchRegex: false,
    searchCase: false,
    searchGlob: "",
    searchResults: null,

    lspStatuses: {},
    diagnosticsByFile: {},
  };
}

class IDEStore {
  projects = $state<ProjectSession[]>([]);
  activeProjectRoot = $state<string | null>(null);
  recentProjects = $state<WorkspaceInfo[]>([]);
  defaultFolder = $state<string>("");

  // Shared UI preferences
  showHidden = $state<boolean>(true);
  sidebarVisible = $state<boolean>(true);
  sidebarWidth = $state<number>(270);
  sidebarTool = $state<SidebarTool>("files");
  bottomVisible = $state<boolean>(false);
  bottomHeight = $state<number>(290);
  bottomTab = $state<BottomTab>("git");

  // Overlays
  quickOpenVisible = $state<boolean>(false);
  quickOpenMode = $state<"all" | "files" | "actions" | "recent">("files");
  quickOpenFiles = $state<QuickOpenEntry[]>([]);
  quickOpenLoading = $state<boolean>(false);
  rebaseDialog = $state<RebaseDialogState | null>(null);
  pushDialog = $state<PushPreview | null>(null);
  conflictsDialogOpen = $state<boolean>(false);
  conflictContext = $state<ConflictContext | null>(null);
  gitConsole = $state<ConsoleEntry[]>([]);
  navOverlay = $state<NavOverlayState | null>(null);
  private navHistory: NavLocation[] = [];
  private navIdx = -1;
  private navSuppressRecord = false;
  historyMode = $state<"local" | "git">("local");
  settingsOpen = $state<boolean>(false);
  settings = $state<AppSettings>({
    editorFontSize: 13,
    editorFontFamily: "JetBrains Mono, SF Mono, Menlo, monospace",
    tabSize: 2,
    insertSpaces: true,
    wordWrap: false,
    showLineNumbers: true,
    trimTrailingWhitespace: false,
    autoSaveOnFocusChange: true,
    autoSaveOnIdle: true,
    autoSaveIdleSeconds: 2,
    gitUpdateStrategy: "rebase",
    gitAutoStash: true,
    gitAutoFetchMinutes: 0,
    gitLogLimit: 200,
    gitBlameByDefault: false,
    showHiddenFiles: true,
    terminalFontSize: 12,
  });
  private autoFetchTimer: ReturnType<typeof setInterval> | null = null;
  private autoSaveTimer: ReturnType<typeof setTimeout> | null = null;

  // Navigation jump trigger for CodeEditor
  pendingJump = $state<EditorJump | null>(null);
  private jumpSeq = 1;

  gitBusy = $state<boolean>(false);
  searchBusy = $state<boolean>(false);

  // Status & logs
  toast = $state<string | null>(null);
  activity = $state<ActivityItem[]>([]);
  private nextActivityId = 1;
  private toastTimer: ReturnType<typeof setTimeout> | null = null;
  private gitRefreshTimers = new Map<string, ReturnType<typeof setTimeout>>();
  private lspChangeTimers = new Map<string, ReturnType<typeof setTimeout>>();

  // Derived views for active project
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

  splitTab = $derived<OpenTab | null>(
    this.activeProject && this.activeProject.splitTabId
      ? (this.activeProject.tabs.find((t) => t.id === this.activeProject?.splitTabId) ?? null)
      : null
  );

  gitStatus = $derived<RepoStatus | null>(this.activeProject?.gitStatus ?? null);
  gitBranches = $derived<BranchInfo[]>(this.activeProject?.gitBranches ?? []);
  gitTags = $derived<TagInfo[]>(this.activeProject?.gitTags ?? []);
  gitLog = $derived<CommitEntry[]>(this.activeProject?.gitLog ?? []);
  gitStashes = $derived<StashEntry[]>(this.activeProject?.gitStashes ?? []);
  gitAuthors = $derived<string[]>(this.activeProject?.gitAuthors ?? []);
  recentFiles = $derived<QuickOpenEntry[]>(this.activeProject?.recentFiles ?? []);
  compareView = $derived(this.activeProject?.compareView ?? null);
  activeDiff = $derived<ActiveDiffTab | null>(this.activeProject?.activeDiff ?? null);
  activeConflict = $derived<ActiveConflictTab | null>(this.activeProject?.activeConflict ?? null);

  blameEnabled = $derived<boolean>(this.activeProject?.blameEnabled ?? false);
  activeTabBlame = $derived<BlameLine[]>(
    this.activeProject && this.activeProject.blameEnabled && this.activeTab
      ? (this.activeProject.blameByRelPath[this.activeTab.relPath] ?? [])
      : []
  );

  activeTabGutter = $derived<GutterHunk[]>(
    this.activeProject && this.activeTab && !this.activeTab.isBinary
      ? (this.activeProject.gutterByRelPath[this.activeTab.relPath] ?? [])
      : []
  );

  fileHistoryPath = $derived<string | null>(this.activeProject?.fileHistoryPath ?? null);
  fileHistoryEntries = $derived<CommitEntry[]>(this.activeProject?.fileHistoryEntries ?? []);
  localHistorySnapshots = $derived<SnapshotEntry[]>(this.activeProject?.localHistorySnapshots ?? []);

  activeTabDiagnostics = $derived<Diagnostic[]>(
    this.activeProject && this.activeTab
      ? (this.activeProject.diagnosticsByFile[this.activeTab.id] ?? [])
      : []
  );

  activeTabLSPStatus = $derived<ServerStatus | null>(
    this.activeProject && this.activeTab
      ? (this.activeProject.lspStatuses[this.activeTab.language] ?? null)
      : null
  );

  projectLSPStatuses = $derived<ServerStatus[]>(
    this.activeProject ? Object.values(this.activeProject.lspStatuses) : []
  );

  projectProblems = $derived.by(() => {
    const p = this.activeProject;
    if (!p) return [] as { filePath: string; relPath: string; fileName: string; items: Diagnostic[] }[];
    const rootPrefix = p.info.root.endsWith("/") ? p.info.root : `${p.info.root}/`;
    const groups: { filePath: string; relPath: string; fileName: string; items: Diagnostic[] }[] = [];
    for (const [filePath, list] of Object.entries(p.diagnosticsByFile)) {
      if (!list || list.length === 0) continue;
      const relPath = filePath.startsWith(rootPrefix) ? filePath.slice(rootPrefix.length) : filePath;
      const idx = relPath.lastIndexOf("/");
      const fileName = idx === -1 ? relPath : relPath.slice(idx + 1);
      const sorted = [...list].sort((a, b) => {
        const rank = (s: string) => (s === "error" ? 0 : s === "warning" ? 1 : 2);
        return rank(a.severity) - rank(b.severity) || a.line - b.line || a.col - b.col;
      });
      groups.push({ filePath, relPath, fileName, items: sorted });
    }
    return groups.sort((a, b) => a.relPath.localeCompare(b.relPath));
  });

  totalProblemErrors = $derived.by(() => {
    let n = 0;
    for (const g of this.projectProblems) {
      for (const d of g.items) if (d.severity === "error") n++;
    }
    return n;
  });

  totalProblemWarnings = $derived.by(() => {
    let n = 0;
    for (const g of this.projectProblems) {
      for (const d of g.items) if (d.severity === "warning") n++;
    }
    return n;
  });

  gitStatusByRelPath = $derived.by<Record<string, FileChange>>(() => {
    const map: Record<string, FileChange> = {};
    for (const ch of this.activeProject?.gitStatus?.changes ?? []) {
      map[ch.path] = ch;
    }
    return map;
  });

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
      if (val !== null) {
        this.activeProject.activeDiff = null;
        this.activeProject.activeConflict = null;
        const t = this.activeProject.tabs.find((tab) => tab.id === val);
        if (t && !t.isBinary) {
          if (this.activeProject.blameEnabled) {
            void this.loadBlameFor(this.activeProject, t.relPath);
          }
          void this.syncLSPForTab(this.activeProject, t);
        }
      }
    }
  }

  get selectedTreePath(): string | null {
    return this.activeProject?.selectedTreePath ?? null;
  }
  set selectedTreePath(val: string | null) {
    if (this.activeProject) this.activeProject.selectedTreePath = val;
  }

  get inlineCreate(): { parentDir: string; kind: "file" | "dir" } | null {
    return this.activeProject?.inlineCreate ?? null;
  }
  set inlineCreate(val: { parentDir: string; kind: "file" | "dir" } | null) {
    if (this.activeProject) this.activeProject.inlineCreate = val;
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
    }, 3200);
  }

  async init() {
    try {
      const [snap, defDir, loadedSettings] = await Promise.all([
        WorkspaceService.GetWorkspaces(),
        WorkspaceService.GetDefaultFolder(),
        WorkspaceService.GetSettings(),
      ]);
      this.defaultFolder = defDir || "";
      if (loadedSettings) {
        this.applySettingsLocally(loadedSettings);
      }
      if (snap) await this.syncSnapshot(snap);
    } catch (err) {
      this.log("error", `Init error: ${String(err)}`);
    }
  }

  private applySettingsLocally(cfg: AppSettings) {
    this.settings = { ...cfg };
    this.showHidden = cfg.showHiddenFiles;
    if (typeof document !== "undefined") {
      document.documentElement.style.setProperty("--editor-font-size", `${cfg.editorFontSize}px`);
      document.documentElement.style.setProperty("--editor-font-family", cfg.editorFontFamily);
      document.documentElement.style.setProperty("--terminal-font-size", `${cfg.terminalFontSize}px`);
    }
    this.configureAutoFetch(cfg.gitAutoFetchMinutes);
  }

  private configureAutoFetch(minutes: number) {
    if (this.autoFetchTimer) {
      clearInterval(this.autoFetchTimer);
      this.autoFetchTimer = null;
    }
    if (minutes > 0) {
      this.autoFetchTimer = setInterval(() => {
        const p = this.activeProject;
        if (p && p.gitStatus?.isRepo && !this.gitBusy) {
          void GitService.Fetch(p.info.root)
            .then(() => this.refreshGitFor(p))
            .catch(() => {});
        }
      }, minutes * 60 * 1000);
    }
  }

  openSettings() {
    this.settingsOpen = true;
  }

  closeSettings() {
    this.settingsOpen = false;
  }

  async saveSettings(patch: Partial<AppSettings>) {
    const prevShowHidden = this.settings.showHiddenFiles;
    const prevLogLimit = this.settings.gitLogLimit;
    const next: AppSettings = { ...this.settings, ...patch };
    try {
      const saved = await WorkspaceService.SaveSettings(next);
      if (saved) {
        this.applySettingsLocally(saved);
        if (saved.showHiddenFiles !== prevShowHidden) {
          await this.refreshTree();
        }
        if (saved.gitLogLimit !== prevLogLimit && this.activeProject?.gitStatus?.isRepo) {
          await this.refreshGitLogFor(this.activeProject);
        }
      }
    } catch (err) {
      this.notify(`Save settings failed: ${String(err)}`);
    }
  }

  async resetSettings() {
    try {
      const saved = await WorkspaceService.ResetSettings();
      if (saved) {
        this.applySettingsLocally(saved);
        this.notify("Settings reset to defaults");
      }
    } catch (err) {
      this.notify(`Reset settings failed: ${String(err)}`);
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

    for (const p of this.projects) {
      if (!p.gitStatus && p.info.isGitRepo) {
        void this.refreshGitStatusFor(p);
      }
    }

    if (this.activeProject && !this.activeProject.loaded) {
      await this.ensureProjectLoaded(this.activeProject);
    }
  }

  private persistTabsFor(project: ProjectSession) {
    const paths = project.tabs.map((t) => t.id);
    const active = project.activeTabId ?? "";
    void WorkspaceService.SaveProjectTabs(project.info.root, paths, active).catch(() => {});
  }

  private async restoreProjectTabs(project: ProjectSession) {
    try {
      const saved = await WorkspaceService.GetProjectTabs(project.info.root);
      const paths = saved?.openPaths ?? [];
      if (paths.length === 0) return;
      for (const fp of paths) {
        try {
          const fc = await WorkspaceService.ReadFile(project.info.root, fp);
          if (!fc) continue;
          if (!project.tabs.some((t) => t.id === fc.path)) {
            project.tabs = [
              ...project.tabs,
              {
                id: fc.path,
                name: fc.name,
                relPath: fc.relPath,
                content: fc.content,
                savedContent: fc.content,
                language: fc.language,
                isBinary: fc.isBinary,
                dirty: false,
                version: 1,
                docRev: 1,
                externalChange: false,
                size: fc.size,
              },
            ];
          }
        } catch {
          // skip missing or unreadable file
        }
      }
      if (project.tabs.length > 0) {
        const match = saved?.activePath
          ? project.tabs.find((t) => t.id === saved.activePath)
          : undefined;
        const active = match ?? project.tabs[0];
        project.activeTabId = active.id;
        project.selectedTreePath = active.id;
        if (!active.isBinary) {
          void this.syncLSPForTab(project, active);
          void this.loadGutterFor(project, active.relPath);
        }
      }
    } catch {
      // ignore tab restore errors
    }
  }

  private async ensureProjectLoaded(project: ProjectSession) {
    project.loaded = true;
    await Promise.all([
      this.loadDirFor(project, project.info.root),
      this.refreshGitFor(project),
      this.restoreProjectTabs(project),
    ]);
  }

  async openFolderDialog() {
    try {
      const ws = await WorkspaceService.OpenFolderDialog();
      if (!ws) return;
      const snap = await WorkspaceService.GetWorkspaces();
      if (snap) await this.syncSnapshot(snap);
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
      if (snap) await this.syncSnapshot(snap);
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
    } else {
      void this.refreshGitStatusFor(target);
      if (this.bottomVisible && this.bottomTab === "git") {
        void this.refreshGitLogFor(target);
      }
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
      if (snap) await this.syncSnapshot(snap);
    } catch (err) {
      this.log("error", `CloseWorkspace: ${String(err)}`);
    }
  }

  closeActiveProject() {
    if (this.activeProjectRoot) void this.closeProject(this.activeProjectRoot);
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
    if (!dirs.includes(project.info.root)) dirs.unshift(project.info.root);
    await Promise.all(dirs.map((d) => this.loadDirFor(project, d)));
    await this.refreshGitStatusFor(project);
  }

  private recordRecentFile(project: ProjectSession, entry: QuickOpenEntry) {
    project.recentFiles = [
      entry,
      ...project.recentFiles.filter((f) => f.path !== entry.path),
    ].slice(0, 40);
  }

  async openFile(filePath: string) {
    const project = this.activeProject;
    if (!project) return;

    project.activeDiff = null;
    project.activeConflict = null;

    const existing = project.tabs.find((t) => t.id === filePath);
    if (existing) {
      project.activeTabId = existing.id;
      project.selectedTreePath = filePath;
      this.recordRecentFile(project, {
        name: existing.name,
        path: existing.id,
        relPath: existing.relPath,
      });
      if (project.blameEnabled) void this.loadBlameFor(project, existing.relPath);
      if (!existing.isBinary) {
        void this.syncLSPForTab(project, existing);
        void this.loadGutterFor(project, existing.relPath);
      }
      this.persistTabsFor(project);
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
        docRev: 1,
        externalChange: false,
        size: fc.size,
      };

      project.tabs = [...project.tabs, tab];
      project.activeTabId = tab.id;
      project.selectedTreePath = tab.id;
      this.recordRecentFile(project, {
        name: tab.name,
        path: tab.id,
        relPath: tab.relPath,
      });
      this.persistTabsFor(project);
      if (!tab.isBinary) {
        if (project.blameEnabled) void this.loadBlameFor(project, tab.relPath);
        void this.syncLSPForTab(project, tab);
        void this.loadGutterFor(project, tab.relPath);
      }
    } catch (err) {
      this.notify(`Cannot open file: ${String(err)}`);
      this.log("error", `ReadFile(${filePath}): ${String(err)}`);
    }
  }

  recordNavLocation(filePath: string, line = 1, col = 1) {
    if (this.navSuppressRecord || !filePath) return;
    const cur = this.navHistory[this.navIdx];
    if (cur && cur.filePath === filePath && Math.abs(cur.line - line) <= 2) {
      cur.line = line;
      cur.col = col;
      return;
    }
    this.navHistory = this.navHistory.slice(0, this.navIdx + 1);
    this.navHistory.push({ filePath, line, col });
    if (this.navHistory.length > 80) {
      this.navHistory.shift();
    }
    this.navIdx = this.navHistory.length - 1;
  }

  async navigateBack() {
    if (this.navIdx <= 0) {
      this.notify("No earlier navigation location");
      return;
    }
    this.navIdx--;
    const loc = this.navHistory[this.navIdx];
    this.navSuppressRecord = true;
    try {
      await this.openFileAt(loc.filePath, loc.line, loc.col);
    } finally {
      this.navSuppressRecord = false;
    }
  }

  async navigateForward() {
    if (this.navIdx >= this.navHistory.length - 1) {
      this.notify("No forward navigation location");
      return;
    }
    this.navIdx++;
    const loc = this.navHistory[this.navIdx];
    this.navSuppressRecord = true;
    try {
      await this.openFileAt(loc.filePath, loc.line, loc.col);
    } finally {
      this.navSuppressRecord = false;
    }
  }

  async openFileAt(filePath: string, line: number, col = 1) {
    if (!this.navSuppressRecord && this.activeTab && this.activeTab.id !== filePath) {
      this.recordNavLocation(this.activeTab.id, 1, 1);
    }
    await this.openFile(filePath);
    this.recordNavLocation(filePath, Math.max(1, line), Math.max(1, col));
    this.pendingJump = {
      filePath,
      line: Math.max(1, line),
      col: Math.max(1, col),
      seq: this.jumpSeq++,
    };
  }

  closeNavOverlay() {
    this.navOverlay = null;
  }

  openGoToLine() {
    if (!this.activeTab || this.activeTab.isBinary) return;
    this.navOverlay = { kind: "goto-line" };
  }

  async openFileStructure() {
    const project = this.activeProject;
    const tab = this.activeTab;
    if (!project || !tab || tab.isBinary) return;
    try {
      const syms = await LSPService.DocumentSymbols(project.info.root, tab.language, tab.id);
      this.navOverlay = {
        kind: "outline",
        fileName: tab.name,
        filePath: tab.id,
        symbols: syms ?? [],
      };
    } catch (err) {
      this.notify(`File structure error: ${String(err)}`);
    }
  }

  async lspFindReferences(filePath: string, language: string, line0: number, char0: number) {
    const project = this.activeProject;
    if (!project) return;
    if (!project.lspStatuses[language]?.running) {
      this.notify(`Start LSP server for ${language} to use Find Usages (see Settings -> Terminal & LSP)`);
      return;
    }
    try {
      const refs = await LSPService.FindReferences(project.info.root, language, filePath, line0, char0);
      if (!refs || refs.length === 0) {
        this.notify("No usages found");
        return;
      }
      this.navOverlay = { kind: "references", refs };
    } catch (err) {
      this.notify(`Find Usages failed: ${String(err)}`);
    }
  }

  openRenameSymbol(filePath: string, language: string, line0: number, char0: number, initialName = "") {
    const project = this.activeProject;
    if (!project) return;
    if (!project.lspStatuses[language]?.running) {
      this.notify(`Start LSP server for ${language} to use Rename Symbol (see Settings -> Terminal & LSP)`);
      return;
    }
    this.navOverlay = { kind: "rename", filePath, language, line0, char0, initialName };
  }

  async executeRenameSymbol(newName: string) {
    const project = this.activeProject;
    const ov = this.navOverlay;
    if (!project || !ov || ov.kind !== "rename") return;
    this.navOverlay = null;
    try {
      const res = await LSPService.RenameSymbol(
        project.info.root,
        ov.language,
        ov.filePath,
        ov.line0,
        ov.char0,
        newName
      );
      if (res) {
        for (const fp of res.filesChanged ?? []) {
          const tab = project.tabs.find((t) => t.id === fp);
          if (tab) await this.reloadTabFor(project, tab.id);
        }
        this.scheduleGitRefresh(project);
        this.notify(`Renamed ${res.editsCount} occurrence(s) in ${(res.filesChanged ?? []).length} file(s)`);
      }
    } catch (err) {
      this.notify(`Rename failed: ${String(err)}`);
    }
  }

  async openRelFile(relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    await this.openFile(`${project.info.root}/${relPath}`);
  }

  updateTabContent(tabId: string, nextContent: string) {
    const project = this.activeProject;
    if (!project) return;
    const tab = project.tabs.find((t) => t.id === tabId);
    if (!tab) return;
    tab.content = nextContent;
    tab.dirty = nextContent !== tab.savedContent;
    tab.docRev += 1;
    this.scheduleLSPDidChange(project, tab);
    if (this.settings.autoSaveOnIdle && tab.dirty) {
      if (this.autoSaveTimer) clearTimeout(this.autoSaveTimer);
      const targetTabId = tab.id;
      const delayMs = Math.max(1, this.settings.autoSaveIdleSeconds || 2) * 1000;
      this.autoSaveTimer = setTimeout(() => {
        void this.saveTab(project, targetTabId, true);
      }, delayMs);
    }
  }

  async handleFocusLossAutoSave() {
    if (!this.settings.autoSaveOnFocusChange) return;
    await this.saveAllDirtyTabs(true);
  }

  async saveAllDirtyTabs(silent = true) {
    for (const p of this.projects) {
      for (const tab of p.tabs) {
        if (tab.dirty && !tab.isBinary) {
          await this.saveTab(p, tab.id, silent);
        }
      }
    }
  }

  async saveActiveTab() {
    const project = this.activeProject;
    if (!project || !project.activeTabId) return;
    await this.saveTab(project, project.activeTabId, false);
  }

  private async saveTab(project: ProjectSession, tabId: string, silent = false) {
    const tab = project.tabs.find((t) => t.id === tabId);
    if (!tab || tab.isBinary) return;

    let toWrite = tab.content;
    // Never mutate editor buffer mid-typing during silent auto-save (keeps cursor & focus 100% stable!)
    if (!silent && this.settings.trimTrailingWhitespace) {
      const trimmed = toWrite.replace(/[ \t]+$/gm, "");
      if (trimmed !== toWrite) {
        toWrite = trimmed;
        tab.content = trimmed;
        tab.version += 1;
      }
    }

    try {
      const saved = await WorkspaceService.WriteFile(project.info.root, tab.id, toWrite);
      if (!saved) return;
      tab.savedContent = saved.content;
      tab.dirty = tab.content !== tab.savedContent;
      tab.externalChange = false;
      tab.size = saved.size;
      if (!silent) {
        this.log("save", `[${project.info.name}] Saved ${tab.relPath}`);
        this.notify(`Saved ${tab.name}`);
      }
      this.scheduleGitRefresh(project);
      void this.loadGutterFor(project, tab.relPath);
      if (project.blameEnabled) void this.loadBlameFor(project, tab.relPath);
      if (project.fileHistoryPath === tab.relPath) {
        void this.loadLocalHistoryFor(project, tab.relPath);
      }
      void LSPService.DidSave(project.info.root, tab.language, tab.id);
    } catch (err) {
      if (!silent) {
        this.notify(`Save failed: ${String(err)}`);
      }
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
      tab.docRev += 1;
      this.log("fs", `[${project.info.name}] Reloaded ${tab.relPath}`);
    } catch (err) {
      this.log("error", `Reload(${tab.relPath}): ${String(err)}`);
    }
  }

  splitTabRight(tabId?: string) {
    const project = this.activeProject;
    if (!project) return;
    const id = tabId ?? project.activeTabId;
    if (!id) return;
    if (project.splitTabId === id && !tabId) {
      project.splitTabId = null;
      return;
    }
    project.splitTabId = id;
    const tab = project.tabs.find((t) => t.id === id);
    if (tab && !tab.isBinary) {
      void this.loadGutterFor(project, tab.relPath);
    }
  }

  closeSplit() {
    if (this.activeProject) this.activeProject.splitTabId = null;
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

    if (project.splitTabId === tabId) {
      project.splitTabId = null;
    }
    if (project.activeTabId === tabId) {
      if (nextTabs.length === 0) {
        project.activeTabId = null;
      } else {
        const nextIdx = Math.min(idx, nextTabs.length - 1);
        project.activeTabId = nextTabs[nextIdx].id;
      }
    }
    this.persistTabsFor(project);
  }

  closeActiveTab() {
    const project = this.activeProject;
    if (!project) return;
    if (project.activeConflict) {
      project.activeConflict = null;
      return;
    }
    if (project.activeDiff) {
      project.activeDiff = null;
      return;
    }
    if (project.activeTabId) {
      this.closeTabFor(project, project.activeTabId);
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
          this.scheduleGitRefresh(project);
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
        if (project.activeTabId === oldPath) project.activeTabId = updated.path;
      }
      this.log("fs", `[${project.info.name}] Renamed to ${updated.relPath}`);
      this.scheduleGitRefresh(project);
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
      for (const t of toClose) this.closeTabFor(project, t.id);
      this.log("fs", `[${project.info.name}] Deleted ${targetPath.split("/").pop()}`);
      this.scheduleGitRefresh(project);
    } catch (err) {
      this.notify(`Delete failed: ${String(err)}`);
    }
  }

  async openQuickOpen(mode: "all" | "files" | "actions" | "recent" = "files") {
    this.quickOpenMode = mode;
    this.quickOpenVisible = true;
    const project = this.activeProject;
    if (!project) {
      this.quickOpenFiles = [];
      this.quickOpenLoading = false;
      return;
    }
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

  // ===================== Global Project Search & Replace =====================

  async runProjectSearch() {
    const project = this.activeProject;
    if (!project) return;
    if (!project.searchQuery.trim()) {
      project.searchResults = null;
      return;
    }
    this.searchBusy = true;
    try {
      const resp = await WorkspaceService.SearchInWorkspace(
        project.info.root,
        project.searchQuery,
        project.searchRegex,
        project.searchCase,
        project.searchGlob,
        1500
      );
      project.searchResults = resp;
    } catch (err) {
      this.notify(`Search error: ${String(err)}`);
      project.searchResults = null;
    } finally {
      this.searchBusy = false;
    }
  }

  async replaceInProject(targetRelPaths?: string[]) {
    const project = this.activeProject;
    if (!project || !project.searchQuery.trim()) return;
    const files =
      targetRelPaths ?? (project.searchResults?.files ?? []).map((f) => f.relPath);
    if (files.length === 0) return;

    this.searchBusy = true;
    try {
      const res = await WorkspaceService.ReplaceInWorkspace(
        project.info.root,
        project.searchQuery,
        project.searchReplace,
        project.searchRegex,
        project.searchCase,
        files
      );
      if (res) {
        this.notify(`Replaced ${res.replacements} occurrence(s) in ${res.filesChanged} file(s)`);
        this.log("info", `[${project.info.name}] Replaced ${res.replacements} in ${res.filesChanged} files`);
      }
      // Reload any open affected tabs
      for (const rel of files) {
        const abs = `${project.info.root}/${rel}`;
        const tab = project.tabs.find((t) => t.id === abs);
        if (tab) await this.reloadTabFor(project, tab.id);
      }
      await this.runProjectSearch();
      this.scheduleGitRefresh(project);
    } catch (err) {
      this.notify(`Replace failed: ${String(err)}`);
    } finally {
      this.searchBusy = false;
    }
  }

  // ===================== LSP Integration =====================

  private async syncLSPForTab(project: ProjectSession, tab: OpenTab) {
    const lang = tab.language;
    if (!["go", "typescript", "tsx", "javascript", "jsx", "svelte", "python", "rust"].includes(lang)) {
      return;
    }
    try {
      let status: ServerStatus | null = project.lspStatuses[lang] ?? null;
      if (!status || (!status.running && status.installed)) {
        status = await LSPService.EnsureServer(project.info.root, lang);
        if (status) {
          project.lspStatuses = { ...project.lspStatuses, [lang]: status };
          if (status.running) {
            this.log("lsp", `[${project.info.name}] Started ${status.serverName} (${lang})`);
          }
        }
      }
      if (status?.running) {
        await LSPService.DidOpen(project.info.root, lang, tab.id, tab.content);
      }
    } catch (err) {
      this.log("error", `LSP(${lang}): ${String(err)}`);
    }
  }

  private scheduleLSPDidChange(project: ProjectSession, tab: OpenTab) {
    const status = project.lspStatuses[tab.language];
    if (!status?.running) return;
    const key = tab.id;
    const prev = this.lspChangeTimers.get(key);
    if (prev) clearTimeout(prev);
    const timer = setTimeout(() => {
      this.lspChangeTimers.delete(key);
      void LSPService.DidChange(project.info.root, tab.language, tab.id, tab.docRev, tab.content);
    }, 180);
    this.lspChangeTimers.set(key, timer);
  }

  handleLSPDiagnostics(ev: DiagnosticsEvent) {
    const project = this.projects.find((p) => p.info.root === ev.workspaceRoot);
    if (!project) return;
    project.diagnosticsByFile = {
      ...project.diagnosticsByFile,
      [ev.filePath]: ev.diagnostics ?? [],
    };
  }

  async lspComplete(filePath: string, language: string, line0: number, char0: number): Promise<CompletionItem[]> {
    const project = this.activeProject;
    if (!project || !project.lspStatuses[language]?.running) return [];
    try {
      return (await LSPService.Complete(project.info.root, language, filePath, line0, char0)) ?? [];
    } catch {
      return [];
    }
  }

  async lspHover(filePath: string, language: string, line0: number, char0: number): Promise<string> {
    const project = this.activeProject;
    if (!project || !project.lspStatuses[language]?.running) return "";
    try {
      const res = await LSPService.Hover(project.info.root, language, filePath, line0, char0);
      return res?.contents ?? "";
    } catch {
      return "";
    }
  }

  async lspGotoDefinition(filePath: string, language: string, line0: number, char0: number) {
    const project = this.activeProject;
    if (!project || !project.lspStatuses[language]?.running) return;
    try {
      const loc = await LSPService.Definition(project.info.root, language, filePath, line0, char0);
      if (loc && loc.filePath) {
        await this.openFileAt(loc.filePath, loc.line, loc.col);
      } else {
        this.notify("No definition found");
      }
    } catch (err) {
      this.log("error", `LSP Definition: ${String(err)}`);
    }
  }

  // ===================== Local History =====================

  private async loadLocalHistoryFor(project: ProjectSession, relPath: string) {
    try {
      const snaps = await HistoryService.ListSnapshots(project.info.root, relPath);
      project.localHistorySnapshots = snaps ?? [];
    } catch (err) {
      this.log("error", `LocalHistory(${relPath}): ${String(err)}`);
      project.localHistorySnapshots = [];
    }
  }

  async openLocalSnapshotDiff(relPath: string, snapshotId: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const sdiff = await HistoryService.GetSnapshotDiff(project.info.root, relPath, snapshotId);
      if (!sdiff) return;
      project.activeDiff = {
        kind: "local",
        repoRoot: project.info.root,
        relPath,
        staged: false,
        snapshotId,
        diff: {
          path: relPath,
          staged: false,
          language: sdiff.language,
          isBinary: false,
          oldContent: sdiff.snapshotContent,
          newContent: sdiff.currentContent,
          oldLabel: sdiff.snapshotLabel,
          newLabel: "Current on Disk",
          hunks: [],
        },
      };
    } catch (err) {
      this.notify(`Local snapshot diff failed: ${String(err)}`);
    }
  }

  async restoreLocalSnapshot(relPath: string, snapshotId: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await HistoryService.RestoreSnapshot(project.info.root, relPath, snapshotId);
      const abs = `${project.info.root}/${relPath}`;
      const tab = project.tabs.find((t) => t.id === abs);
      if (tab) await this.reloadTabFor(project, tab.id);
      if (project.activeDiff?.kind === "local") project.activeDiff = null;
      await this.loadLocalHistoryFor(project, relPath);
      this.scheduleGitRefresh(project);
      this.log("info", `[${project.info.name}] Restored Local History snapshot for ${relPath}`);
      this.notify(`Restored ${relPath}`);
    } catch (err) {
      this.notify(`Restore failed: ${String(err)}`);
    }
  }

  // ===================== External FS Watcher =====================

  async handleFSChange(ev: FileChangeEvent) {
    const project = this.projects.find((p) => p.info.root === ev.workspaceRoot);
    if (!project) return;

    this.log("fs", `[${project.info.name}] External ${ev.op}: ${ev.relPath}`);

    const parent = parentDirOf(ev.path);
    if (project.expandedDirs[parent] || parent === project.info.root) {
      await this.loadDirFor(project, parent);
    }

    this.scheduleGitRefresh(project);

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

  // ===================== Git Operations =====================

  private scheduleGitRefresh(project: ProjectSession) {
    const key = project.info.root;
    const prev = this.gitRefreshTimers.get(key);
    if (prev) clearTimeout(prev);
    const timer = setTimeout(() => {
      this.gitRefreshTimers.delete(key);
      void this.refreshGitStatusFor(project);
    }, 250);
    this.gitRefreshTimers.set(key, timer);
  }

  async refreshGit() {
    if (!this.activeProject) return;
    await this.refreshGitFor(this.activeProject);
  }

  private async refreshGitFor(project: ProjectSession) {
    await Promise.all([
      this.refreshGitStatusFor(project),
      this.refreshGitLogFor(project),
    ]);
  }

  private async refreshGitStatusFor(project: ProjectSession) {
    try {
      const status = await GitService.GetStatus(project.info.root);
      project.gitStatus = status;
      if (status?.isRepo) {
        const [branches, tags, stashes, authors, cctx, consoleEntries] = await Promise.all([
          GitService.GetBranches(project.info.root),
          GitService.GetTags(project.info.root),
          GitService.GetStashList(project.info.root),
          GitService.GetAuthors(project.info.root),
          status.state !== "normal" ? GitService.GetConflictContext(project.info.root) : Promise.resolve(null),
          GitService.GetConsoleLog(),
        ]);
        project.gitBranches = branches ?? [];
        project.gitTags = tags ?? [];
        project.gitStashes = stashes ?? [];
        project.gitAuthors = authors ?? [];
        this.gitConsole = consoleEntries ?? [];
        if (project.info.root === this.activeProjectRoot) {
          this.conflictContext = cctx ?? null;
        }
      } else {
        project.gitBranches = [];
        project.gitTags = [];
        project.gitStashes = [];
        project.gitAuthors = [];
        if (project.info.root === this.activeProjectRoot) {
          this.conflictContext = null;
        }
      }

      if (project.activeDiff?.kind === "working") {
        const cur = project.activeDiff;
        const fresh = await GitService.GetFileDiff(cur.repoRoot, cur.relPath, cur.staged);
        if (fresh) project.activeDiff = { ...cur, diff: fresh };
      }
      if (status?.isRepo && project.activeTabId) {
        const activeT = project.tabs.find((t) => t.id === project.activeTabId);
        if (activeT && !activeT.isBinary) {
          void this.loadGutterFor(project, activeT.relPath);
        }
      }
    } catch (err) {
      this.log("error", `Git status: ${String(err)}`);
    }
  }

  async refreshGitLog() {
    if (!this.activeProject) return;
    await this.refreshGitLogFor(this.activeProject);
  }

  private async refreshGitLogFor(project: ProjectSession) {
    if (!project.info.isGitRepo && !project.gitStatus?.isRepo) return;
    try {
      const entries = await GitService.GetLog(
        project.info.root,
        project.gitLogBranchFilter,
        project.gitLogSearch,
        project.gitLogRegex,
        project.gitLogCase,
        project.gitLogAuthor,
        project.gitLogSince,
        project.gitLogPath,
        this.settings.gitLogLimit || 200
      );
      project.gitLog = entries ?? [];
      if (
        project.selectedCommitHash &&
        !project.gitLog.some((c) => c.hash === project.selectedCommitHash)
      ) {
        project.selectedCommitHash = null;
        project.selectedCommitDetail = null;
      }
      if (!project.selectedCommitHash && project.gitLog.length > 0) {
        void this.selectCommitFor(project, project.gitLog[0].hash);
      }
    } catch (err) {
      this.log("error", `Git log: ${String(err)}`);
    }
  }

  async setGitLogFilter(
    branchFilter: string,
    searchQuery?: string,
    isRegex?: boolean,
    caseSensitive?: boolean,
    authorFilter?: string,
    sinceFilter?: string,
    pathFilter?: string
  ) {
    const project = this.activeProject;
    if (!project) return;
    project.gitLogBranchFilter = branchFilter;
    if (searchQuery !== undefined) project.gitLogSearch = searchQuery;
    if (isRegex !== undefined) project.gitLogRegex = isRegex;
    if (caseSensitive !== undefined) project.gitLogCase = caseSensitive;
    if (authorFilter !== undefined) project.gitLogAuthor = authorFilter;
    if (sinceFilter !== undefined) project.gitLogSince = sinceFilter;
    if (pathFilter !== undefined) project.gitLogPath = pathFilter;
    await this.refreshGitLogFor(project);
  }

  async selectCommit(hash: string) {
    if (!this.activeProject) return;
    await this.selectCommitFor(this.activeProject, hash);
  }

  private async selectCommitFor(project: ProjectSession, hash: string) {
    project.selectedCommitHash = hash;
    project.compareView = null;
    try {
      const detail = await GitService.GetCommitDetail(project.info.root, hash);
      if (project.selectedCommitHash === hash) {
        project.selectedCommitDetail = detail;
      }
    } catch (err) {
      this.log("error", `GetCommitDetail: ${String(err)}`);
    }
  }

  async jumpToCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    this.bottomTab = "git";
    this.bottomVisible = true;
    await this.selectCommitFor(project, hash);
  }

  async openWorkingDiff(relPath: string, staged: boolean) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetFileDiff(project.info.root, relPath, staged);
      if (!diff) return;
      project.activeDiff = { kind: "working", repoRoot: project.info.root, relPath, staged, diff };
    } catch (err) {
      this.notify(`Diff error: ${String(err)}`);
    }
  }

  async openCommitDiff(hash: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetCommitFileDiff(project.info.root, hash, relPath);
      if (!diff) return;
      project.activeDiff = { kind: "commit", repoRoot: project.info.root, relPath, staged: false, commitHash: hash, diff };
    } catch (err) {
      this.notify(`Commit diff error: ${String(err)}`);
    }
  }

  closeDiff() {
    if (this.activeProject) this.activeProject.activeDiff = null;
  }

  async openConflictMerge(relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeDiff = null;
    try {
      const conflict = await GitService.GetConflictFile(project.info.root, relPath);
      if (!conflict) return;
      project.activeConflict = { repoRoot: project.info.root, relPath, conflict };
    } catch (err) {
      this.notify(`Cannot open 3-way merge: ${String(err)}`);
    }
  }

  closeConflict(reopenDialog = true) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    const st = project.gitStatus?.state;
    if (
      reopenDialog &&
      (st === "rebasing" || st === "merging" || st === "cherry-picking" || st === "reverting")
    ) {
      this.conflictsDialogOpen = true;
    }
  }

  async resolveConflict(relPath: string, resolvedContent: string, stageAfter = true) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.ResolveConflict(project.info.root, relPath, resolvedContent, stageAfter);
      project.activeConflict = null;
      this.log("git", `[${project.info.name}] Resolved conflict in ${relPath}`);
      this.notify(`Resolved ${relPath}`);
      await this.refreshGitFor(project);
      const abs = `${project.info.root}/${relPath}`;
      const tab = project.tabs.find((t) => t.id === abs);
      if (tab) await this.reloadTabFor(project, tab.id);
      const st = project.gitStatus?.state;
      if (st === "rebasing" || st === "merging" || st === "cherry-picking" || st === "reverting") {
        this.conflictsDialogOpen = true;
      }
    } catch (err) {
      this.notify(`Resolve failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async acceptConflictSide(relPath: string, side: "ours" | "theirs") {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.AcceptConflictSide(project.info.root, relPath, side);
      if (project.activeConflict?.relPath === relPath) {
        project.activeConflict = null;
      }
      this.log("git", `[${project.info.name}] Accepted ${side} for ${relPath}`);
      this.notify(`Accepted ${side === "ours" ? "yours" : "theirs"} for ${relPath}`);
      await this.refreshGitFor(project);
      const abs = `${project.info.root}/${relPath}`;
      const tab = project.tabs.find((t) => t.id === abs);
      if (tab) await this.reloadTabFor(project, tab.id);
    } catch (err) {
      this.notify(`Accept ${side} failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  openConflictsDialog() {
    this.conflictsDialogOpen = true;
  }

  closeConflictsDialog() {
    this.conflictsDialogOpen = false;
  }

  async mergeBranch(targetBranch: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.MergeBranch(project.info.root, targetBranch);
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.notify("Merge conflicts — resolve in Conflicts window");
      } else {
        this.log("git", `[${project.info.name}] Merged ${targetBranch}`);
        this.notify(`Merged ${targetBranch}`);
        await this.refreshTree();
      }
    } catch (err) {
      this.notify(`Merge failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  private async reloadAllTabsFor(project: ProjectSession) {
    for (const tab of project.tabs) {
      await this.reloadTabFor(project, tab.id);
    }
  }

  async abortCurrentOperation() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const msg = await GitService.AbortOperation(project.info.root);
      project.activeConflict = null;
      if (project.activeDiff?.kind === "working") project.activeDiff = null;
      this.conflictsDialogOpen = false;
      this.conflictContext = null;
      this.log("git", `[${project.info.name}] ${msg}`);
      this.notify(msg);
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
    } catch (err) {
      this.notify(`Abort failed: ${String(err)}`);
      this.log("error", `Git abort: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async abortMerge() {
    await this.abortCurrentOperation();
  }

  async completeMerge() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.CompleteMerge(project.info.root);
      project.activeConflict = null;
      this.conflictsDialogOpen = false;
      this.log("git", `[${project.info.name}] Completed merge commit`);
      this.notify("Merge completed");
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
    } catch (err) {
      this.notify(`Complete merge failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async abortCherryPick() {
    await this.abortCurrentOperation();
  }

  async cherryPickCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.CherryPick(project.info.root, hash);
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.notify("Cherry-pick has conflicts — resolve in Conflicts window");
      } else {
        this.notify(`Cherry-picked ${hash.slice(0, 7)}`);
      }
    } catch (err) {
      this.notify(`Cherry-pick failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async revertCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.RevertCommit(project.info.root, hash);
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.notify("Revert has conflicts — resolve in Conflicts window");
      } else {
        this.notify(`Reverted ${hash.slice(0, 7)}`);
      }
    } catch (err) {
      this.notify(`Revert failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async resetBranch(hash: string, mode: "soft" | "mixed" | "hard") {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.ResetBranch(project.info.root, hash, mode);
      this.notify(`Reset (${mode}) to ${hash.slice(0, 7)}`);
      await this.refreshGitFor(project);
      if (mode === "hard") {
        for (const tab of project.tabs) await this.reloadTabFor(project, tab.id);
      }
    } catch (err) {
      this.notify(`Reset failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async openInteractiveRebase(commitHash: string, commitLabel: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const plan = await GitService.GetRebaseTodoFromCommit(project.info.root, commitHash);
      if (!plan || !plan.items || plan.items.length === 0) {
        this.notify("No commits from selected commit to HEAD");
        return;
      }
      this.rebaseDialog = {
        repoRoot: project.info.root,
        ontoHash: plan.ontoHash,
        ontoLabel: commitLabel,
        items: plan.items,
      };
    } catch (err) {
      this.notify(`Cannot prepare rebase: ${String(err)}`);
    }
  }

  closeInteractiveRebase() {
    this.rebaseDialog = null;
  }

  async executeInteractiveRebase(ontoHash: string, items: RebaseTodoItem[]) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.ExecuteInteractiveRebase(project.info.root, ontoHash, items);
      this.rebaseDialog = null;
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.notify("Rebase paused on conflicts — resolve in Conflicts window");
      } else {
        this.notify("Interactive rebase complete");
      }
    } catch (err) {
      this.notify(`Rebase failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async abortRebase() {
    await this.abortCurrentOperation();
  }

  async continueRebase() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.ContinueRebase(project.info.root);
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.conflictsDialogOpen = true;
        this.notify("Next commit has conflicts to resolve");
      } else {
        project.activeConflict = null;
        this.conflictsDialogOpen = false;
        this.notify("Rebase completed");
      }
    } catch (err) {
      this.notify(`Continue rebase failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async toggleBlame() {
    const project = this.activeProject;
    if (!project) return;
    project.blameEnabled = !project.blameEnabled;
    if (project.blameEnabled && this.activeTab && !this.activeTab.isBinary) {
      await this.loadBlameFor(project, this.activeTab.relPath);
    }
  }

  private async loadGutterFor(project: ProjectSession, relPath: string) {
    if (!project.gitStatus?.isRepo && !project.info.isGitRepo) return;
    try {
      const hunks = await GitService.GetFileGutter(project.info.root, relPath);
      project.gutterByRelPath = { ...project.gutterByRelPath, [relPath]: hunks ?? [] };
    } catch {
      // ignore
    }
  }

  async revertGutterHunk(relPath: string, patch: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.RevertGutterHunk(project.info.root, patch);
      const abs = `${project.info.root}/${relPath}`;
      const tab = project.tabs.find((t) => t.id === abs);
      if (tab) await this.reloadTabFor(project, tab.id);
      await this.loadGutterFor(project, relPath);
      this.scheduleGitRefresh(project);
      this.notify("Reverted hunk");
    } catch (err) {
      this.notify(`Revert hunk failed: ${String(err)}`);
    }
  }

  private async loadBlameFor(project: ProjectSession, relPath: string) {
    if (!project.gitStatus?.isRepo) return;
    try {
      const lines = await GitService.GetBlame(project.info.root, relPath);
      project.blameByRelPath = { ...project.blameByRelPath, [relPath]: lines ?? [] };
    } catch (err) {
      this.log("error", `Blame(${relPath}): ${String(err)}`);
    }
  }

  async openFileHistory(relPath: string, mode: "local" | "git" = "local") {
    const project = this.activeProject;
    if (!project) return;
    project.fileHistoryPath = relPath;
    this.historyMode = mode;
    this.bottomTab = "history";
    this.bottomVisible = true;
    await Promise.all([
      (async () => {
        if (!project.gitStatus?.isRepo) {
          project.fileHistoryEntries = [];
          return;
        }
        try {
          const entries = await GitService.GetFileHistory(project.info.root, relPath, 150);
          project.fileHistoryEntries = entries ?? [];
        } catch {
          project.fileHistoryEntries = [];
        }
      })(),
      this.loadLocalHistoryFor(project, relPath),
    ]);
  }

  async putLocalHistoryLabel(relPath: string, label: string) {
    const project = this.activeProject;
    if (!project) return;
    // Save any unsaved edits first so the checkpoint captures the latest code!
    const tab = project.tabs.find((t) => t.relPath === relPath);
    if (tab?.dirty) {
      await this.saveTab(project, tab.id, true);
    }
    try {
      await HistoryService.PutLabel(project.info.root, relPath, label);
      await this.loadLocalHistoryFor(project, relPath);
      this.notify(`Saved checkpoint "${label}"`);
    } catch (err) {
      this.notify(`Put Label failed: ${String(err)}`);
    }
  }

  async stageFiles(paths: string[]) {
    const project = this.activeProject;
    if (!project || paths.length === 0) return;
    try {
      await GitService.StageFiles(project.info.root, paths);
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Stage failed: ${String(err)}`);
    }
  }

  async unstageFiles(paths: string[]) {
    const project = this.activeProject;
    if (!project || paths.length === 0) return;
    try {
      await GitService.UnstageFiles(project.info.root, paths);
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Unstage failed: ${String(err)}`);
    }
  }

  async stageAll() {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.StageAll(project.info.root);
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Stage all failed: ${String(err)}`);
    }
  }

  async unstageAll() {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.UnstageAll(project.info.root);
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Unstage all failed: ${String(err)}`);
    }
  }

  async discardFiles(paths: string[]) {
    const project = this.activeProject;
    if (!project || paths.length === 0) return;
    try {
      await GitService.DiscardFiles(project.info.root, paths);
      await this.refreshGitStatusFor(project);
      for (const rel of paths) {
        const abs = `${project.info.root}/${rel}`;
        const tab = project.tabs.find((t) => t.id === abs);
        if (tab) await this.reloadTabFor(project, tab.id);
      }
      this.notify(`Discarded ${paths.length} file(s)`);
    } catch (err) {
      this.notify(`Discard failed: ${String(err)}`);
    }
  }

  async stageHunk(patch: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.StageHunk(project.info.root, patch);
      await this.refreshGitStatusFor(project);
      this.notify("Staged hunk");
    } catch (err) {
      this.notify(`Stage hunk failed: ${String(err)}`);
    }
  }

  async unstageHunk(patch: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.UnstageHunk(project.info.root, patch);
      await this.refreshGitStatusFor(project);
      this.notify("Unstaged hunk");
    } catch (err) {
      this.notify(`Unstage hunk failed: ${String(err)}`);
    }
  }

  async discardHunk(patch: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.DiscardHunk(project.info.root, patch);
      await this.refreshGitStatusFor(project);
      this.notify("Reverted hunk");
    } catch (err) {
      this.notify(`Revert hunk failed: ${String(err)}`);
    }
  }

  async commitChanges(andPush = false) {
    const project = this.activeProject;
    if (!project) return;
    const msg = project.commitMessage.trim();
    if (!msg && !project.commitAmend) {
      this.notify("Enter a commit message");
      return;
    }

    this.gitBusy = true;
    try {
      await GitService.Commit(project.info.root, msg, project.commitAmend);
      project.commitMessage = "";
      project.commitAmend = false;
      this.notify("Committed");
      if (project.activeDiff?.kind === "working") project.activeDiff = null;
      await this.refreshGitFor(project);
      if (andPush) {
        await this.openPushDialog();
      }
    } catch (err) {
      this.notify(`Commit failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async checkoutBranch(name: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.CheckoutBranch(project.info.root, name);
      this.notify(`Switched to ${name}`);
      await this.refreshGitFor(project);
      await this.refreshTree();
    } catch (err) {
      this.notify(`Checkout failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async createBranch(name: string, checkout = true, startPoint = "") {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.CreateBranch(project.info.root, name, startPoint, checkout);
      this.log("git", `[${project.info.name}] Created branch ${name}`);
      this.notify(`Created branch ${name}`);
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Create branch failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async renameBranch(oldName: string, newName: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.RenameBranch(project.info.root, oldName, newName);
      this.log("git", `[${project.info.name}] Renamed branch ${oldName} -> ${newName}`);
      this.notify(`Renamed to ${newName}`);
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Rename branch failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async checkoutRevision(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.CheckoutRevision(project.info.root, hash);
      this.notify(`Checked out ${hash.slice(0, 7)}`);
      await this.refreshGitFor(project);
      await this.refreshTree();
    } catch (err) {
      this.notify(`Checkout revision failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async undoLastCommit() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.UndoLastCommit(project.info.root);
      this.log("git", `[${project.info.name}] Undid last commit (changes kept staged)`);
      this.notify("Undid last commit");
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Undo commit failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async dropCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.DropCommit(project.info.root, hash);
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.notify("Drop paused on conflicts");
      } else {
        this.log("git", `[${project.info.name}] Dropped ${hash.slice(0, 7)}`);
        this.notify(`Dropped ${hash.slice(0, 7)}`);
      }
    } catch (err) {
      this.notify(`Drop commit failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async rewordCommit(hash: string, newMessage: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.RewordCommit(project.info.root, hash, newMessage);
      this.log("git", `[${project.info.name}] Reworded ${hash.slice(0, 7)}`);
      this.notify("Commit message updated");
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Edit commit message failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async createTag(tagName: string, hash: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.CreateTag(project.info.root, tagName, hash);
      this.log("git", `[${project.info.name}] Created tag ${tagName}`);
      this.notify(`Created tag ${tagName}`);
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Create tag failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async openPushDialog(branch = "") {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo) return;
    try {
      const preview = await GitService.GetPushPreview(project.info.root, branch);
      if (preview) {
        this.pushDialog = preview;
      }
    } catch (err) {
      this.notify(`Push preview failed: ${String(err)}`);
    }
  }

  closePushDialog() {
    this.pushDialog = null;
  }

  async executePush(
    branch: string,
    remote: string,
    targetBranch = "",
    forceWithLease = false,
    pushTags = ""
  ) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const msg = await GitService.PushBranch(
        project.info.root,
        branch,
        remote,
        targetBranch || branch,
        forceWithLease,
        pushTags
      );
      this.pushDialog = null;
      this.log("git", `[${project.info.name}] ${msg}`);
      this.notify(forceWithLease ? `Force-pushed ${branch}` : `Pushed ${branch}`);
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Push failed: ${String(err)}`);
      this.log("error", `Git push: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async openRangeFileDiff(baseRef: string, headRef: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetRangeFileDiff(project.info.root, baseRef, headRef, relPath);
      if (!diff) return;
      project.activeDiff = {
        kind: "commit",
        repoRoot: project.info.root,
        relPath,
        staged: false,
        commitHash: headRef,
        diff,
      };
    } catch (err) {
      this.notify(`Diff error: ${String(err)}`);
    }
  }

  async pushUpToCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    const branch = project.gitStatus?.branch || "";
    this.gitBusy = true;
    try {
      const msg = await GitService.PushUpToCommit(project.info.root, hash, branch, "origin");
      this.log("git", `[${project.info.name}] ${msg}`);
      this.notify(`Pushed up to ${hash.slice(0, 7)}`);
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Push up to commit failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async compareRefWithLocal(ref: string, label: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const files = await GitService.CompareRefWithLocal(project.info.root, ref);
      project.compareView = { ref, label, files: files ?? [] };
      this.bottomTab = "git";
      this.bottomVisible = true;
      if (!files || files.length === 0) {
        this.notify(`No differences between ${label} and working tree`);
      }
    } catch (err) {
      this.notify(`Compare failed: ${String(err)}`);
    }
  }

  async openRefWorkingDiff(ref: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetRefWorkingFileDiff(project.info.root, ref, relPath);
      if (!diff) return;
      project.activeDiff = { kind: "commit", repoRoot: project.info.root, relPath, staged: false, commitHash: ref, diff };
    } catch (err) {
      this.notify(`Diff error: ${String(err)}`);
    }
  }

  async deleteBranch(name: string, force = false) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.DeleteBranch(project.info.root, name, force);
      this.notify(`Deleted ${name}`);
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Delete branch failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async fetchRepo() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.Fetch(project.info.root);
      this.notify("Fetched all remotes");
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Fetch failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async updateBranch(branchName = "") {
    const project = this.activeProject;
    if (!project) return;
    const strategy = this.settings.gitUpdateStrategy || "rebase";
    const autoStash = this.settings.gitAutoStash;
    this.gitBusy = true;
    try {
      const res = await GitService.UpdateBranch(project.info.root, branchName, strategy, autoStash);
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.log("git", `[${project.info.name}] Update '${branchName || project.gitStatus?.branch || "HEAD"}' paused on conflicts`);
        this.notify("Update conflicts — resolve in Conflicts window");
      } else {
        this.log("git", `[${project.info.name}] ${res}`);
        this.notify(res);
      }
    } catch (err) {
      this.notify(`Update failed: ${String(err)}`);
      this.log("error", `Git update(${branchName}): ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async pullRepo() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.Pull(project.info.root);
      this.notify("Pulled latest changes");
      await this.refreshGitFor(project);
      await this.refreshTree();
    } catch (err) {
      this.notify(`Pull failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async pullRebase(remoteBranch = "") {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.PullRebase(project.info.root, remoteBranch);
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.log("git", `[${project.info.name}] Pull --rebase paused on conflicts`);
        this.notify("Rebase conflicts — resolve in Conflicts window");
      } else {
        this.log("git", `[${project.info.name}] Pull --rebase: ${res}`);
        this.notify(remoteBranch ? `Rebased onto ${remoteBranch}` : "Updated project (rebase)");
      }
    } catch (err) {
      this.notify(`Pull --rebase failed: ${String(err)}`);
      this.log("error", `Git pull --rebase: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async rebaseOnto(target: string) {
    const project = this.activeProject;
    if (!project) return;
    const cur = project.gitStatus?.branch || "HEAD";
    this.gitBusy = true;
    try {
      const res = await GitService.RebaseOnto(project.info.root, target);
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.log("git", `[${project.info.name}] Rebase '${cur}' onto '${target}' paused on conflicts`);
        this.notify("Rebase conflicts — resolve in Conflicts window");
      } else {
        this.log("git", `[${project.info.name}] Rebased '${cur}' onto '${target}'`);
        this.notify(`Rebased '${cur}' onto '${target}'`);
      }
    } catch (err) {
      this.notify(`Rebase failed: ${String(err)}`);
      this.log("error", `Git rebase: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async checkoutAndRebase(branch: string, onto: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.CheckoutAndRebase(project.info.root, branch, onto);
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.log("git", `[${project.info.name}] Checkout '${branch}' & rebase onto '${onto}' paused on conflicts`);
        this.notify("Rebase conflicts — resolve in Conflicts window");
      } else {
        this.log("git", `[${project.info.name}] Checked out '${branch}' and rebased onto '${onto}'`);
        this.notify(`Rebased '${branch}' onto '${onto}'`);
      }
    } catch (err) {
      this.notify(`Checkout & Rebase failed: ${String(err)}`);
      this.log("error", `Git checkout & rebase: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async skipRebase() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      const res = await GitService.SkipRebase(project.info.root);
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.conflictsDialogOpen = true;
        this.notify("Next commit also has conflicts");
      } else {
        this.conflictsDialogOpen = false;
        this.notify("Skipped commit — rebase completed");
      }
    } catch (err) {
      this.notify(`Skip rebase failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async pushRepo() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.Push(project.info.root);
      this.notify("Pushed to remote");
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Push failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async stashSave(message = "", includeUntracked = true) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.StashSave(project.info.root, message, includeUntracked);
      this.notify("Stashed changes");
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Stash failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async refreshGitConsole() {
    try {
      const entries = await GitService.GetConsoleLog();
      this.gitConsole = entries ?? [];
    } catch {
      // ignore
    }
  }

  async clearGitConsole() {
    try {
      await GitService.ClearConsoleLog();
      this.gitConsole = [];
    } catch {
      // ignore
    }
  }

  async inspectStash(ref: string, label: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const files = await GitService.GetStashFiles(project.info.root, ref);
      project.compareView = { kind: "stash", ref, label: `${ref}: ${label}`, files: files ?? [] };
      this.bottomTab = "git";
      this.bottomVisible = true;
    } catch (err) {
      this.notify(`Stash preview failed: ${String(err)}`);
    }
  }

  async openStashFileDiff(ref: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetStashFileDiff(project.info.root, ref, relPath);
      if (!diff) return;
      project.activeDiff = { kind: "commit", repoRoot: project.info.root, relPath, staged: false, commitHash: ref, diff };
    } catch (err) {
      this.notify(`Stash diff error: ${String(err)}`);
    }
  }

  async stashApply(ref: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.StashApply(project.info.root, ref);
      this.notify(`Applied ${ref} (stash kept)`);
      await this.refreshGitFor(project);
      await this.reloadAllTabsFor(project);
    } catch (err) {
      this.notify(`Stash apply failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async stashPop(ref: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.StashPop(project.info.root, ref);
      this.notify(`Popped ${ref}`);
      await this.refreshGitFor(project);
    } catch (err) {
      this.notify(`Stash pop failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }

  async stashDrop(ref: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusy = true;
    try {
      await GitService.StashDrop(project.info.root, ref);
      this.notify(`Dropped ${ref}`);
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Stash drop failed: ${String(err)}`);
    } finally {
      this.gitBusy = false;
    }
  }
}

export const ide = new IDEStore();
