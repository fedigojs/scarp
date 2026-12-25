import * as WorkspaceService from "../../../bindings/scarp/internal/workspace/service";
import { keys } from "../ui/keys";
import * as AppearanceService from "../../../bindings/scarp/internal/appearance/service";
import { themes, type ThemeFile } from "../theme/registry.svelte";
import { icons } from "../icons/icons.svelte";
import * as GitService from "../../../bindings/scarp/internal/git/service";
import * as TerminalService from "../../../bindings/scarp/internal/terminal/service";
import * as ToolWindowService from "../../../bindings/scarp/internal/toolwindow/service";
import { flushSync, untrack } from "svelte";
import { ProjectPanels, type PanelMode, type ProjectPanel } from "./projectPanels";
import {
  DEFAULT_TERMINAL_KEY,
  parseToolState,
  setPendingState,
  snapshotAll,
  withHandoff,
} from "../terminal/handoff";
import { dockAfterToolWindow, opensInWindow, windowMoveTarget } from "./toolWindows";
import { applyRunExit, applyRunStart } from "./runEvents";
import { resolvePick, runConfigGroups, type RunConfigGroup, type RunPick } from "./runConfigList";
import { foldersToReveal } from "./treeReveal";
import {
  projectBusy,
  runFinishMark,
  terminalFinishMark,
  type ProjectBusy,
  type ProjectMark,
  type TermActivity,
} from "./projectActivity";
import {
  applyMirror,
  buildMirror,
  encodeForwardedCall,
  focusMainAfter,
  forwardedActions,
  freshRequest,
  parseForwardedCall,
  RETURNS_ERROR_TEXT,
} from "./toolWindowMirror";
import * as LifecycleService from "../../../bindings/scarp/internal/lifecycle/service";
import * as HistoryService from "../../../bindings/scarp/internal/history/service";
import { appLog, logEntry, work } from "../diag/diagnostics";
import { SvelteMap } from "svelte/reactivity";
import { confirmDelete, confirmDeleteWithOption, plural } from "./confirm.svelte";
import { openProjectRootFor, samePath, worktreeName } from "../git/worktreeView";
import { branchPrCheckDue } from "../git/pullRequests";
import { branchPinKey, renamePin, togglePin } from "../git/branchPins";
import * as LSPService from "../../../bindings/scarp/internal/lsp/service";
import * as RemoteService from "../../../bindings/scarp/internal/remote/service";
import * as DiagService from "../../../bindings/scarp/internal/diag/service";
import * as ToolsService from "../../../bindings/scarp/internal/tools/service";
import * as UpdaterService from "../../../bindings/scarp/internal/updater/service";
import * as TestRunnerService from "../../../bindings/scarp/internal/testrunner/service";
import * as DebugService from "../../../bindings/scarp/internal/debug/service";
import * as ProfilerService from "../../../bindings/scarp/internal/profiler/service";
import * as TrustService from "../../../bindings/scarp/internal/trust/service";
import * as PathPickService from "../../../bindings/scarp/internal/pathpick/service";
import * as LogService from "../../../bindings/scarp/internal/applog/service";
import * as GitAccountsService from "../../../bindings/scarp/internal/gitaccounts/service";
import type {
  Account as GitAccount,
  CreateRepoInput,
} from "../../../bindings/scarp/internal/gitaccounts/models";
import * as RunConfigService from "../../../bindings/scarp/internal/runconfig/service";
import type { Hint, RunConfig } from "../../../bindings/scarp/internal/runconfig/models";
import * as PortsService from "../../../bindings/scarp/internal/ports/service";
import type { Listener as PortListener } from "../../../bindings/scarp/internal/ports/models";
import type { EditorConfig } from "../../../bindings/scarp/internal/workspace/models";
import type { ResourceUsage } from "../../../bindings/scarp/internal/diag/models";
import type {
  ProjectTool,
  ToolInfo,
  ToolProgressEvent,
} from "../../../bindings/scarp/internal/tools/models";
import type {
  UpdateInfo,
  UpdateProgressEvent,
} from "../../../bindings/scarp/internal/updater/models";
import type {
  TestCaseResult,
  TestCommand,
  TestEvent,
  TestItem,
  TestProject,
  RelatedTest,
  TestRunSummary,
} from "../../../bindings/scarp/internal/testrunner/models";
import { buildTree, pruneSelection, type RunTarget } from "../testrunner/testTree";
import {
  emptyHistory,
  parseHistory,
  pruneHistory,
  recordRun,
  type TestHistory,
} from "../testrunner/testHistory";
import type {
  AdapterStatus,
  DebugEvent,
  DebugSessionInfo,
  DebugVariable,
  StackFrame,
} from "../../../bindings/scarp/internal/debug/models";
import type { ProfileReport } from "../../../bindings/scarp/internal/profiler/models";
import type {
  ContainerInspect,
  DockerLogEvent,
  DockerResources,
  HelperStatus,
  HostConnectionInfo,
  RemoteFileEntry,
  RemoteFSChangeEvent,
  SSHHost,
  HostAuth,
} from "../../../bindings/scarp/internal/remote/models";
import type { ToolsDetectResult } from "../../../bindings/scarp/internal/remotehelper/protocol/models";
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
  CleanupBranch,
  BranchCompareResult,
  BranchInfo,
  CICheckInfo,
  CommitDetail,
  CommitEntry,
  CommitFileChange,
  ConflictContext,
  ConflictFile,
  ConsoleEntry,
  FileChange,
  FileDiff,
  GutterHunk,
  PullRequestActivityItem,
  PullRequestActivitySnapshot,
  PullRequestSummary,
  PushPreview,
  RebaseTodoItem,
  ReflogEntry,
  RemoteInfo,
  RepoCIStatus,
  RepoStatus,
  StashEntry,
  TagInfo,
  WorktreeInfo,
  BringInPreview,
  InitOptions,
  NameClash,
  InitPreview,
  RemoteTest,
  RepoLocation,
  RepoSummary,
} from "../../../bindings/scarp/internal/git/models";
import type { SnapshotEntry } from "../../../bindings/scarp/internal/history/models";
import type {
  CodeActionItem,
  CompletionItem,
  Diagnostic,
  DiagnosticsEvent,
  DocumentSymbolEntry,
  IndexProgressEvent,
  ReferenceLocation,
  ServerStatus,
  ServerStatusEvent,
  ConfigChangedEvent,
  WorkspaceSymbolEntry,
} from "../../../bindings/scarp/internal/lsp/models";
import { setCustomLanguages } from "../editor/languages";
import { isUncommittedHash } from "../editor/gutterMenu";
import { classifyConflictFile, type ConflictVerdict } from "../editor/autoResolve";
import { theme, type ThemeMode } from "../theme/theme.svelte";
import { diffPullRequestActivity } from "../git/prNotifications";
import { BusyCounts, LatestCall } from "./busy";
import { branchFilterGone } from "../git/logFilter";
import { cleanErr, fullErr, gitErrorSummary, hookOutputTail } from "./errorText";
import type { ProgressEvent as GitProgressEvent } from "../../../bindings/scarp/internal/git/models";
import {
  addToHistory,
  estimateFromHistory,
  hookProgress,
  phaseLabel,
  transferPercent,
  type GitNetOp,
} from "./gitProgress";
import { applyTabOrder, moveTab, projectsToClose, slotAfterGroup } from "./tabOrder";
import { LOOSE_FILES_ROOT, isLooseFilesRoot } from "./looseFiles";
import { canAutoSave, settleUnsavedTabs } from "./unsaved";
import { ScratchesState } from "./scratches.svelte";
import { SCRATCHES_ROOT, isScratchFile, isUnder, movedPath } from "./scratchPaths";
import {
  appendLogLines,
  createDiagnosticsBatcher,
  createLogLineBatcher,
  groupFsEvents,
  gitPollRefresh,
  keepIfSame,
  keepSameItems,
  mergeDiagnostics,
  shouldPollGitStatus,
  SingleFlight,
} from "./backgroundRefresh";
import { absFromGitPath, projectPathOfGit, toGitPath } from "../git/repoPaths";
import type { ChunkLines } from "../editor/chunkPatch";
import { chooseGitDir } from "../git/activeRepo";
import { outgoingRepos, pushDialogKind, pushEach } from "../git/multiRepo";
import {
  DIVERGED_FALLBACKS,
  strategyLabel,
  updateStrategy,
  type UpdateStrategy,
} from "../git/updateStrategy";
import { checkCommitMessage } from "../git/commitMessage";
import {
  effectiveGit,
  fetchDue,
  fetchUpdatedRefs,
  withProjectGit,
  type EffectiveGit,
  type ProjectGitKey,
} from "../git/projectGit";
import { BehindTracker, parseWatchedBranches, resolveWatchedRefs } from "../git/behindNotices";
import {
  DEFAULT_TOOL_LAYOUT,
  SIDE_PANE_TOOL,
  STRIPES,
  moveTool,
  normalizeToolLayout,
  sameLayout,
  stripeOf,
  stripeSide,
  toolForSidePane,
  toolOfBottomTab,
  BOTTOM_TOOL_TABS,
  type BottomTab,
  type BottomTool,
  type Side,
  type StripeId,
  type ToolLayout,
  type ToolWindowId,
} from "./toolWindows";

export interface OpenTab {
  id: string; // absolute file path (or ssh://<host><path> / ssh-config://local)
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
  remoteHost?: string; // SSH host alias, or "__ssh_config__" for ~/.ssh/config
  remotePath?: string; // absolute path on the remote host
  remoteContentSha?: string; // last loaded/saved SHA-256 on the remote host (conflict check)
  pinned?: boolean; // pinned tabs stay first and survive "Close Other Tabs"
  scratch?: boolean; // a scratch file: outside the project, so no Git, language server or tests
  diffTab?: ActiveDiffTab; // when set, renders as a dedicated Git/Local Diff tab in the TabBar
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

/** One repository in the Push dialog for several repositories. */
export interface MultiPushItem {
  root: string;
  name: string;
  /** What a push sends (null while loading or when it could not be read: see error). */
  preview: PushPreview | null;
  error: string;
  checked: boolean;
}

export interface MultiPushState {
  projectRoot: string;
  items: MultiPushItem[];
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

export type NotificationType = "info" | "success" | "warning" | "error";

export interface NotificationAction {
  label: string;
  run: () => void;
}

export interface NotificationItem {
  id: number;
  type: NotificationType;
  title: string;
  body: string;
  group: string;
  time: string;
  unread: boolean;
  balloonVisible: boolean;
  sticky: boolean;
  timeoutMs: number;
  actions: NotificationAction[];
}

/** A running push/pull/fetch whose balloon follows git's progress (see runGitNetworkTask). */
interface GitNetTrack {
  ops: GitNetOp[];
  root: string;
  hookStartedAt: number;
  hookEndedAt: number;
  hookEstimate: number | null;
  hookLine: string;
  timer: ReturnType<typeof setInterval> | null;
}

export interface BackgroundTask {
  id: number;
  key?: string;
  title: string;
  detail: string;
  progress: number | null; // 0..100 for determinate timeline, null for indeterminate
  startedAt: number;
}

export interface ProjectSession {
  info: WorkspaceInfo;
  remoteHost?: string; // SSH alias when opened as a Remote SSH Project tab
  remoteRoot?: string; // resolved POSIX path on remote host ("" while connecting / awaiting folder choice)
  remoteStatus?: "connecting" | "connected" | "error";
  remoteError?: string;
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
  ciStatus: RepoCIStatus | null;
  // CI badges of the Git Log rows on screen (outside statuses only), by full hash.
  ciCommits: Record<string, CICheckInfo>;
  gitBranches: BranchInfo[];
  gitTags: TagInfo[];
  /** Every working tree of the repository (`git worktree list`), main one first. */
  gitWorktrees: WorktreeInfo[];
  /**
   * Repositories of the project: its own (rel "") and those of sub-projects with their own
   * (monorepo). null until looked up.
   */
  gitRepos: RepoLocation[] | null;
  /** Branch, outgoing/incoming and changes of each repository, by root (several repos only). */
  gitRepoSummaries: Record<string, RepoSummary>;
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
  selectedCommitHashes: string[];
  multiCommitFiles: CommitFileChange[];
  selectedCommitDetail: CommitDetail | null;
  compareView: {
    kind?: "compare" | "stash";
    ref: string;
    label: string;
    files: CommitFileChange[];
  } | null;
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
  | { kind: "references"; title?: string; refs: ReferenceLocation[] }
  | {
      kind: "rename";
      filePath: string;
      language: string;
      line0: number;
      char0: number;
      initialName: string;
    }
  | { kind: "quickfix"; filePath: string; line1: number; actions: CodeActionItem[] }
  | {
      kind: "extract-fn";
      filePath: string;
      language: string;
      startLine: number;
      endLine: number;
      suggestedName: string;
    }
  | {
      kind: "extract-var";
      filePath: string;
      language: string;
      line1: number;
      startCol0: number;
      endCol0: number;
      suggestedName: string;
    }
  | {
      kind: "move-symbol";
      filePath: string;
      language: string;
      symbolName: string;
      startLine: number;
      suggestedTarget: string;
    };

export interface NavLocation {
  filePath: string;
  line: number;
  col: number;
}

export type SidebarTool = "files" | "search" | "git" | "remote";
export type { BottomTab };

export interface DockerLogStreamState {
  streamId: string;
  host: string;
  container: string;
  lines: string[];
  closed: boolean;
  paused: boolean;
}

/** "window": the tool is in its own native window (see internal/toolwindow). */
export type DockMode = "bottom" | "left" | "right" | "float" | "window";
export type DockArea = Exclude<DockMode, "float" | "window">;

export interface FloatRect {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** Placement of a bottom tool window; `size` is the width of a left/right dock. */
export interface ToolDock extends FloatRect {
  mode: DockMode;
  size: number;
  /** In "window" mode: a tab of the shared Tools Window rather than a window of its own. */
  shared?: boolean;
}

function defaultFloatRect(): FloatRect {
  const vw = typeof window === "undefined" ? 1400 : window.innerWidth;
  const vh = typeof window === "undefined" ? 900 : window.innerHeight;
  const w = Math.min(820, Math.round(vw * 0.6));
  const h = Math.min(460, Math.round(vh * 0.5));
  return { x: Math.round((vw - w) / 2), y: Math.round((vh - h) / 2), w, h };
}

function defaultToolDocks(): Record<BottomTool, ToolDock> {
  const tools = Object.keys(BOTTOM_TOOL_TABS) as BottomTool[];
  return Object.fromEntries(
    tools.map((t) => [t, { mode: "bottom", size: 440, ...defaultFloatRect() }]),
  ) as Record<BottomTool, ToolDock>;
}

/** One run configuration launched in the Run tool window. */
export interface RunSession {
  /** Project root + config id: launching the same config again reuses the tab. */
  key: string;
  configId: string;
  projectRoot: string;
  name: string;
  cwd: string;
  command: string;
  env: Record<string, string>;
  /** Bumped on every (re)start; the view restarts the process when it changes. */
  seq: number;
  running: boolean;
  exitCode: number | null;
  /** Plain-words explanation of the last failure, when Scarp recognized it. */
  hint: Hint | null;
  /** The terminal session running it (null before it starts and after it ends). */
  sessionId: string | null;
  /**
   * The terminal session that holds this run's output, kept after the process ends, so the
   * Run tool can show it again in another window instead of starting the process again.
   */
  outputSessionId?: string | null;
  /** Who holds the port of a "port-in-use" hint, when Scarp could find it. */
  portBlocker: PortListener | null;
}

export interface PendingTerminalCmd {
  seq: number;
  title: string;
  program?: "ssh" | "docker";
  args?: string[];
  /** Run Configuration: command run via the login shell in `cwd`. */
  run?: { command: string; env: Record<string, string> };
  cwd?: string;
}

export type SettingsSection =
  | "appearance"
  | "git"
  | "editor"
  | "interface"
  | "terminal"
  | "projectTools"
  | "tools"
  | "languageServers"
  | "privacy"
  | "usage";

function inferLanguageFromName(fileName: string): string {
  const lower = fileName.toLowerCase();
  if (lower === "dockerfile" || lower.startsWith("dockerfile.") || lower.endsWith(".dockerfile"))
    return "dockerfile";
  if (lower === "makefile" || lower === "gnumakefile") return "makefile";
  if (lower === "nginx.conf" || lower.endsWith(".conf")) return "nginx";
  if (
    lower === ".env" ||
    lower.startsWith(".env.") ||
    lower.endsWith(".env") ||
    lower.endsWith(".ini") ||
    lower.endsWith(".cfg") ||
    lower.endsWith(".properties") ||
    lower.endsWith(".service") ||
    lower === ".gitignore" ||
    lower === ".dockerignore"
  )
    return "properties";
  if (lower.endsWith(".go") || lower === "go.mod") return "go";
  if (lower.endsWith(".tsx")) return "tsx";
  if (lower.endsWith(".ts") || lower.endsWith(".mts") || lower.endsWith(".cts"))
    return "typescript";
  if (lower.endsWith(".jsx")) return "jsx";
  if (lower.endsWith(".js") || lower.endsWith(".mjs") || lower.endsWith(".cjs"))
    return "javascript";
  if (lower.endsWith(".svelte")) return "svelte";
  if (lower.endsWith(".html") || lower.endsWith(".htm")) return "html";
  if (lower.endsWith(".xml") || lower.endsWith(".svg") || lower.endsWith(".plist")) return "xml";
  if (lower.endsWith(".css") || lower.endsWith(".scss") || lower.endsWith(".less")) return "css";
  if (lower.endsWith(".json") || lower.endsWith(".jsonc")) return "json";
  if (lower.endsWith(".md") || lower.endsWith(".markdown")) return "markdown";
  if (lower.endsWith(".py") || lower.endsWith(".pyi")) return "python";
  if (lower.endsWith(".rs")) return "rust";
  if (lower.endsWith(".yml") || lower.endsWith(".yaml")) return "yaml";
  if (lower.endsWith(".sql")) return "sql";
  if (lower.endsWith(".toml")) return "toml";
  if (lower.endsWith(".sh") || lower.endsWith(".bash") || lower.endsWith(".zsh")) return "shell";
  if (lower.endsWith(".diff") || lower.endsWith(".patch")) return "diff";
  if (lower.endsWith(".http") || lower.endsWith(".rest")) return "http";
  return "plaintext";
}

function normalizeRecentMap(
  raw?: Record<string, string[] | null | undefined> | null,
): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  if (!raw) return out;
  for (const [k, v] of Object.entries(raw)) {
    if (Array.isArray(v)) out[k] = v;
  }
  return out;
}

/** Problems view order per published list; a list keeps its identity until the server republishes it. */
const sortedDiagnostics = new WeakMap<Diagnostic[], Diagnostic[]>();

function parentDirOf(filePath: string): string {
  const normalized = filePath.replace(/\/+$/, "");
  const idx = normalized.lastIndexOf("/");
  if (idx <= 0) return "/";
  return normalized.slice(0, idx);
}

function remotePathOf(project: ProjectSession, fullId: string): string {
  if (!project.remoteHost) return fullId;
  const prefix = `ssh://${project.remoteHost}`;
  if (fullId.startsWith(prefix)) {
    const sub = fullId.slice(prefix.length);
    return sub || "/";
  }
  return fullId;
}

function remoteRelPathOf(project: ProjectSession, absRemotePath: string): string {
  const base = (project.remoteRoot || "/").replace(/\/+$/, "");
  if (absRemotePath === base) return "";
  if (absRemotePath.startsWith(base + "/")) {
    return absRemotePath.slice(base.length + 1);
  }
  return absRemotePath;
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
    ciStatus: null,
    ciCommits: {},
    gitBranches: [],
    gitTags: [],
    gitWorktrees: [],
    gitRepos: null,
    gitRepoSummaries: {},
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
    selectedCommitHashes: [],
    multiCommitFiles: [],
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

/** gitAccountPrompt answer that means "open Settings and add an account". */
export const GIT_ACCOUNT_ADD = "__add__";

class IDEStore {
  projects = $state<ProjectSession[]>([]);
  private activeRoot = $state<string | null>(null);

  /** The project shown. Switching it shows that project's own tool panels (projectPanels.ts). */
  get activeProjectRoot(): string | null {
    return this.activeRoot;
  }

  set activeProjectRoot(root: string | null) {
    const prev = this.activeRoot;
    if (prev === root) return;
    if (!this.isToolWindow) {
      untrack(() => {
        const current = this.currentPanel();
        if (prev) {
          this.panels.remember(prev, current);
          this.savePanelNow(prev, current);
        }
        if (root) this.applyPanel(this.panels.panelFor(root, this.dockModes(), current));
      });
    }
    this.activeRoot = root;
  }
  recentProjects = $state<WorkspaceInfo[]>([]);
  defaultFolder = $state<string>("");

  // Shared UI preferences
  showHidden = $state<boolean>(true);
  // Side panes: one on each side of the editor, each showing one tool window.
  // Which side a tool opens on is decided by the stripe its button sits on.
  leftPaneVisible = $state<boolean>(true);
  leftPaneTool = $state<SidebarTool>("files");
  sidebarWidth = $state<number>(270);
  rightPaneVisible = $state<boolean>(false);
  rightPaneTool = $state<SidebarTool>("git");
  rightPaneWidth = $state<number>(320);
  /** The pane a tool was last opened in; `sidebarTool` and `sidebarVisible` act on it. */
  lastPaneSide = $state<Side>("left");
  toolLayout = $state<ToolLayout>(normalizeToolLayout(DEFAULT_TOOL_LAYOUT));

  /** Side a panel tool opens on, from the stripe its button sits on. */
  sideOfPaneTool(tool: SidebarTool): Side {
    return stripeSide(stripeOf(this.toolLayout, toolForSidePane(tool)));
  }

  /** The tool in the pane last used. Setting it opens the tool on its own side. */
  get sidebarTool(): SidebarTool {
    return this.lastPaneSide === "left" ? this.leftPaneTool : this.rightPaneTool;
  }

  set sidebarTool(tool: SidebarTool) {
    const side = this.sideOfPaneTool(tool);
    if (side === "left") this.leftPaneTool = tool;
    else this.rightPaneTool = tool;
    this.lastPaneSide = side;
  }

  /** Visibility of the pane last used. */
  get sidebarVisible(): boolean {
    return this.lastPaneSide === "left" ? this.leftPaneVisible : this.rightPaneVisible;
  }

  set sidebarVisible(visible: boolean) {
    if (this.lastPaneSide === "left") this.leftPaneVisible = visible;
    else this.rightPaneVisible = visible;
  }

  isPaneToolOpen(tool: SidebarTool): boolean {
    return this.sideOfPaneTool(tool) === "left"
      ? this.leftPaneVisible && this.leftPaneTool === tool
      : this.rightPaneVisible && this.rightPaneTool === tool;
  }

  hidePane(side: Side) {
    if (side === "left") this.leftPaneVisible = false;
    else this.rightPaneVisible = false;
  }

  /** Moves a tool window button to `index` of `stripe` and saves the layout. */
  moveToolWindow(id: ToolWindowId, stripe: StripeId, index: number) {
    const next = moveTool(this.toolLayout, id, stripe, index);
    if (sameLayout(next, this.toolLayout)) return;
    const paneTool = SIDE_PANE_TOOL[id];
    const wasOpen = paneTool ? this.isPaneToolOpen(paneTool) : false;
    if (paneTool && wasOpen) this.hidePane(this.sideOfPaneTool(paneTool));
    this.toolLayout = next;
    this.reconcilePanes();
    if (paneTool && wasOpen) {
      // An open tool window moves with its button along the stripe.
      this.sidebarTool = paneTool;
      this.sidebarVisible = true;
    }
    void this.saveSettings({ toolWindowLayout: next });
  }

  async resetToolWindowLayout() {
    if (
      !(await confirmDelete({
        title: "Reset Tool Window Layout",
        message: "Put every tool window and toolbar button back in its default place?",
        confirmLabel: "Reset",
      }))
    )
      return;
    this.toolLayout = normalizeToolLayout(DEFAULT_TOOL_LAYOUT);
    this.reconcilePanes();
    void this.saveSettings({ toolWindowLayout: this.toolLayout, toolbarOrders: {} });
  }

  /** Keeps each pane's tool on that pane's side after the layout changes. */
  private reconcilePanes() {
    for (const side of ["left", "right"] as Side[]) {
      const current = side === "left" ? this.leftPaneTool : this.rightPaneTool;
      if (this.sideOfPaneTool(current) === side) continue;
      const replacement = STRIPES.filter((s) => stripeSide(s) === side)
        .flatMap((s) => this.toolLayout[s])
        .map((id) => SIDE_PANE_TOOL[id])
        .find((t): t is SidebarTool => !!t);
      if (side === "left") {
        if (replacement) this.leftPaneTool = replacement;
        else this.leftPaneVisible = false;
      } else {
        if (replacement) this.rightPaneTool = replacement;
        else this.rightPaneVisible = false;
      }
    }
  }
  bottomHeight = $state<number>(290);

  // Bottom tool windows. Each tool is docked at the bottom, left or right, or
  // floats; each dock area shows one tool at a time, floating tools each get a
  // window. `bottomTab` is the tab opened last, and `bottomVisible` tells
  // whether its tool is on screen: setting it opens or hides that tool.
  private focusTab = $state<BottomTab>("git");
  /** The tab each tool shows. */
  toolTabs = $state<Record<BottomTool, BottomTab>>(
    Object.fromEntries(
      (Object.keys(BOTTOM_TOOL_TABS) as BottomTool[]).map((t) => [t, BOTTOM_TOOL_TABS[t][0]]),
    ) as Record<BottomTool, BottomTab>,
  );
  toolDocks = $state<Record<BottomTool, ToolDock>>(defaultToolDocks());
  areaTool = $state<Record<DockArea, BottomTool | null>>({
    bottom: "gitLog",
    left: null,
    right: null,
  });
  areaOpen = $state<Record<DockArea, boolean>>({ bottom: false, left: false, right: false });
  /** Open floating tools, bottom-most first. */
  floatStack = $state<BottomTool[]>([]);
  private toolDocksLoaded = false;
  private lastDocks: Partial<Record<BottomTool, DockArea>> = {};
  /** Tools whose own native window is open now. */
  toolWindowOpen = $state<BottomTool[]>([]);
  /** This webview is a tool window, not the main window. */
  isToolWindow = false;
  /** Tells this window's settings saves apart from other windows'. */
  readonly windowId = `w${Math.random().toString(36).slice(2, 10)}`;

  // ---- Each project's own tool panels (projectPanels.ts) ----
  private panels = new ProjectPanels();
  private panelSaveTimers = new Map<string, ReturnType<typeof setTimeout>>();
  private panelSaved = new Map<string, string>();

  private currentPanel(): ProjectPanel {
    return {
      focusTab: this.focusTab,
      toolTabs: this.toolTabs,
      areaTool: this.areaTool,
      areaOpen: this.areaOpen,
      floats: this.floatStack,
    };
  }

  private applyPanel(p: ProjectPanel) {
    this.focusTab = p.focusTab;
    this.toolTabs = p.toolTabs;
    this.areaTool = p.areaTool;
    this.areaOpen = p.areaOpen;
    this.floatStack = p.floats;
  }

  private dockModes(): Record<BottomTool, PanelMode> {
    return Object.fromEntries(
      (Object.keys(this.toolDocks) as BottomTool[]).map((t) => [t, this.toolDocks[t].mode]),
    ) as Record<BottomTool, PanelMode>;
  }

  /** The active project's panels as JSON; App saves it whenever it changes. */
  activePanelJSON(): string {
    return JSON.stringify(this.currentPanel());
  }

  /** Saves a project's panels a moment after the last change. */
  queuePanelSave(root: string, json: string) {
    if (this.isToolWindow || this.panelSaved.get(root) === json) return;
    clearTimeout(this.panelSaveTimers.get(root));
    this.panelSaveTimers.set(
      root,
      setTimeout(() => {
        this.panelSaveTimers.delete(root);
        this.writePanel(root, json);
      }, 600),
    );
  }

  private savePanelNow(root: string, panel: ProjectPanel) {
    clearTimeout(this.panelSaveTimers.get(root));
    this.panelSaveTimers.delete(root);
    this.writePanel(root, JSON.stringify(panel));
  }

  private writePanel(root: string, json: string) {
    if (this.panelSaved.get(root) === json) return;
    this.panelSaved.set(root, json);
    void WorkspaceService.SaveProjectPanel(root, json).catch((err) =>
      this.log("error", `SaveProjectPanel: ${this.cleanErr(err)}`),
    );
  }

  /** Where a floating tool goes back to when docked with one click. */
  lastDockOf(tool: BottomTool): DockArea {
    return this.lastDocks[tool] ?? "bottom";
  }

  get bottomTab(): BottomTab {
    return this.focusTab;
  }

  set bottomTab(tab: BottomTab) {
    this.focusTab = tab;
    const tool = toolOfBottomTab(tab);
    this.toolTabs[tool] = tab;
    if (!this.isToolWindow && this.toolDocks[tool].mode === "window") {
      this.tabRequests = { ...this.tabRequests, [tool]: { tab, seq: ++this.tabRequestSeq } };
    }
  }

  get bottomVisible(): boolean {
    return this.isToolVisible(toolOfBottomTab(this.focusTab));
  }

  set bottomVisible(v: boolean) {
    const tool = toolOfBottomTab(this.focusTab);
    if (v) this.openTool(tool);
    else this.closeTool(tool);
  }

  /** The tool of the tab opened last. */
  get bottomTool(): BottomTool {
    return toolOfBottomTab(this.focusTab);
  }

  isToolVisible(tool: BottomTool): boolean {
    const mode = this.toolDocks[tool].mode;
    if (mode === "window") return this.toolWindowOpen.includes(tool);
    if (mode === "float") return this.floatStack.includes(tool);
    return this.areaOpen[mode] && this.areaTool[mode] === tool;
  }

  /** The tab is on screen: its tool is visible and shows it. */
  isTabVisible(tab: BottomTab): boolean {
    const tool = toolOfBottomTab(tab);
    return this.toolTabs[tool] === tab && this.isToolVisible(tool);
  }

  openTool(tool: BottomTool) {
    const mode = this.toolDocks[tool].mode;
    if (mode === "window") {
      void this.openToolWindow(tool);
    } else if (mode === "float") {
      this.floatStack = [...this.floatStack.filter((t) => t !== tool), tool];
    } else {
      this.areaTool[mode] = tool;
      this.areaOpen[mode] = true;
    }
  }

  closeTool(tool: BottomTool) {
    const mode = this.toolDocks[tool].mode;
    if (mode === "window") {
      // Its own window stays open: it is closed (and the tool docked back) from that window.
    } else if (mode === "float") {
      this.floatStack = this.floatStack.filter((t) => t !== tool);
    } else if (this.areaTool[mode] === tool) {
      this.areaOpen[mode] = false;
    }
  }

  /** Raises a floating tool above the others. */
  raiseFloat(tool: BottomTool) {
    if (this.floatStack[this.floatStack.length - 1] === tool) return;
    if (this.floatStack.includes(tool)) {
      this.floatStack = [...this.floatStack.filter((t) => t !== tool), tool];
    }
  }

  /** Cmd+J: shows or hides the bottom dock area. */
  toggleBottomArea() {
    if (this.areaOpen.bottom && this.areaTool.bottom) {
      this.areaOpen.bottom = false;
      return;
    }
    const docked = (Object.keys(BOTTOM_TOOL_TABS) as BottomTool[]).filter(
      (t) => this.toolDocks[t].mode === "bottom",
    );
    const current = this.areaTool.bottom;
    const tool = current && docked.includes(current) ? current : docked[0];
    if (tool) this.showBottomTab(this.toolTabs[tool]);
  }

  /**
   * Docks `tool` at `mode` (or floats it). A visible tool stays visible in its
   * new place; a float rectangle can be given for a tool being torn off.
   */
  moveToolTo(tool: BottomTool, mode: DockMode, rect?: FloatRect) {
    const wasVisible = this.isToolVisible(tool);
    this.closeTool(tool);
    const dock = this.toolDocks[tool];
    if (dock.mode !== "float" && dock.mode !== "window") this.lastDocks[tool] = dock.mode;
    dock.mode = mode;
    if (rect) Object.assign(dock, rect);
    if (mode === "float" && (dock.w < 200 || dock.h < 120)) {
      Object.assign(dock, defaultFloatRect());
    }
    if (wasVisible || rect) this.openTool(tool);
    this.saveToolDocks();
  }

  saveToolDocks() {
    void this.saveSettings({ toolWindowDocks: { ...this.toolDocks } });
  }

  // ---- Tool windows: a tool in its own native window (another monitor) ----

  /**
   * Moves a tool into its own window, or into the shared Tools Window. Its panels are handed
   * over through Go and unmounted here without stopping their terminal sessions; the new window
   * attaches to them.
   */
  async detachTool(tool: BottomTool, shared = false) {
    if (!opensInWindow(tool) || this.isToolWindow || this.toolDocks[tool].mode === "window") return;
    try {
      // Only the Terminal hands panels over; other tools read their state from this window.
      await ToolWindowService.SetState(
        tool,
        tool === "terminal" ? JSON.stringify(snapshotAll()) : "",
      );
    } catch (err) {
      this.notify(`Open in new window failed: ${this.cleanErr(err)}`);
      return;
    }
    if (tool === "docker") this.requestDockerHost(this.dockerTargetHost);
    this.toolDocks[tool].shared = shared;
    withHandoff(() => {
      this.moveToolTo(tool, "window"); // opens the window (the tool is visible)
      flushSync(); // unmount the panels now, while the hand-over is on
    });
  }

  /**
   * Shows the tool's window. A new one opens over this window; restore (at startup) puts it back
   * where it was when Scarp quit.
   */
  private async openToolWindow(tool: BottomTool, restore = false) {
    if (this.isToolWindow) return; // already shown: this is its window
    try {
      if (restore) await ToolWindowService.Restore(tool, !!this.toolDocks[tool].shared);
      else if (this.toolDocks[tool].shared) await ToolWindowService.OpenShared(tool);
      else await ToolWindowService.Open(tool);
      if (!this.toolWindowOpen.includes(tool)) this.toolWindowOpen = [...this.toolWindowOpen, tool];
    } catch (err) {
      this.notify(`Open in new window failed: ${this.cleanErr(err)}`);
      this.dockToolBack(tool, await ToolWindowService.TakeState(tool).catch(() => ""), "");
    }
  }

  /** The tool's window closed: show the tool here again, with the panels it handed back. */
  async onToolWindowClosed(tool: string, mode: string) {
    if (this.isToolWindow || !(tool in this.toolDocks)) return;
    const t = tool as BottomTool;
    const state = await ToolWindowService.TakeState(t).catch(() => "");
    const target = windowMoveTarget(mode);
    if (target) {
      // Moved between its own window and the shared one: straight there, not mounted here.
      this.toolWindowOpen = this.toolWindowOpen.filter((x) => x !== t);
      await ToolWindowService.SetState(t, state).catch(() => undefined);
      if (t === "docker") this.requestDockerHost(this.dockerTargetHost);
      this.toolDocks[t].shared = target === "shared";
      this.saveToolDocks();
      await this.openToolWindow(t);
      return;
    }
    this.dockToolBack(t, state, mode);
  }

  private dockToolBack(tool: BottomTool, stateJSON: string, mode: string) {
    this.toolWindowOpen = this.toolWindowOpen.filter((x) => x !== tool);
    this.toolDocks[tool].shared = false;
    if (tool === "docker") this.dockerHostRequest = null; // a later window must not replay it
    const open = new Set(this.projects.map((p) => p.info.root));
    setPendingState(
      parseToolState(stateJSON, (key) => key === DEFAULT_TERMINAL_KEY || open.has(key)),
    );
    this.moveToolTo(tool, dockAfterToolWindow(mode, this.lastDockOf(tool)));
    this.openTool(tool);
    if (tool === "docker") void this.refreshDocker(); // the list here is from before the window
  }

  /** At startup: a tool that was in its own window when Scarp quit opens there again. */
  restoreToolWindows() {
    for (const tool of Object.keys(this.toolDocks) as BottomTool[]) {
      if (this.toolDocks[tool].mode !== "window") continue;
      if (opensInWindow(tool)) void this.openToolWindow(tool, true);
      else this.toolDocks[tool].mode = "bottom";
    }
  }

  /** What tool windows need to know about the main window's projects. */
  toolWindowMainState(activeKey: string): string {
    return JSON.stringify({
      activeKey,
      defaultFolder: this.defaultFolder,
      projects: this.projects.map((p) => ({
        key: p.info.root,
        root: p.info.root,
        name: p.info.name,
        remoteHost: p.remoteHost ?? "",
        remoteRoot: p.remoteRoot ?? "",
      })),
    });
  }

  /** A file path clicked in a terminal: tool windows open it in the main window. */
  openFileFromTerminal(abs: string, line: number, col: number) {
    if (this.isToolWindow) {
      void ToolWindowService.ShowInMain(JSON.stringify({ openFile: { path: abs, line, col } }));
      return;
    }
    void this.openFileAt(abs, line, col);
  }

  /** A request from a tool window: open a file, or run an action of a tool shown there. */
  handleShowInMain(payload: string) {
    if (this.isToolWindow) return;
    const fwd = parseForwardedCall(payload);
    if (fwd) {
      const fn = (this as unknown as Record<string, unknown>)[fwd.call];
      if (typeof fn === "function") {
        void Promise.resolve(fn.apply(this, fwd.args))
          .then((res: unknown) => {
            if (RETURNS_ERROR_TEXT.has(fwd.call) && typeof res === "string" && res) {
              this.notify(res);
            }
          })
          .catch((err: unknown) => this.notify(`${fwd.call}: ${this.cleanErr(err)}`));
        // Show this window when the result is here, or when the action opened a dialog here.
        setTimeout(() => {
          const dialog = !!document.querySelector("[role='dialog'], [aria-modal='true']");
          const inWindow = (t: string) =>
            t in this.toolDocks && this.toolDocks[t as BottomTool].mode === "window";
          if (focusMainAfter(fwd.call, dialog, inWindow)) {
            void ToolWindowService.FocusMain().catch(() => undefined);
          }
        }, 250);
      }
      return;
    }
    try {
      const req = JSON.parse(payload) as { openFile?: { path: string; line: number; col: number } };
      const f = req.openFile;
      if (f && typeof f.path === "string") void this.openFileAt(f.path, f.line || 1, f.col || 1);
    } catch {
      // not ours
    }
  }

  /** Terminal commands (SSH, docker exec) go to the Terminal wherever it is shown. */
  private queueTerminalCmd(cmd: PendingTerminalCmd) {
    if (!this.isToolWindow && this.toolDocks.terminal.mode === "window") {
      void ToolWindowService.Send("terminal", JSON.stringify(cmd)).catch((err) =>
        this.notify(`Terminal: ${this.cleanErr(err)}`),
      );
      return;
    }
    this.pendingTerminalCmd = cmd;
  }

  /** Settings saved in another window. */
  onSettingsChanged(ev: { origin?: string; settings?: AppSettings } | undefined) {
    if (!ev?.settings || ev.origin === this.windowId) return;
    this.applySettingsLocally(ev.settings);
  }

  /** The main window's state of a tool in its own window, as JSON (see toolWindowMirror.ts). */
  toolWindowMirror(tool: BottomTool): string {
    return buildMirror(tool, this, this.activeProject);
  }

  /** In a tool window: the main window's state of the tool arrived. */
  applyToolWindowMirror(tool: BottomTool, json: string) {
    applyMirror(tool, json, this, (root) => this.projects.find((p) => p.info.root === root));
    const tabReq = freshRequest(this.tabRequests[tool], this.appliedTabRequestSeq[tool] ?? 0);
    if (tabReq && toolOfBottomTab(tabReq.tab) === tool) {
      this.appliedTabRequestSeq[tool] = tabReq.seq;
      this.toolTabs[tool] = tabReq.tab;
    }
    if (tool === "gitLog") {
      // The PR panel clears the request once it has shown it; the mirror must not bring it back.
      const pr = this.pullRequestFocus;
      if (pr && typeof pr.seq === "number" && pr.seq > this.appliedPullRequestFocusSeq) {
        this.appliedPullRequestFocusSeq = pr.seq;
      } else {
        this.pullRequestFocus = null;
      }
    }
    if (tool === "docker") {
      const req = freshRequest(this.dockerHostRequest, this.appliedDockerRequestSeq);
      if (req) {
        this.appliedDockerRequestSeq = req.seq;
        this.dockerSyncedRoot = this.activeProjectRoot ?? "";
        void this.refreshDocker(req.host);
      }
    }
  }

  /**
   * In a tool window: the main window's projects. Each becomes an empty session here (nothing
   * is loaded); the tool's mirror fills in what it shows.
   */
  applyMainProjects(json: string) {
    let m: {
      activeKey?: string;
      defaultFolder?: string;
      projects?: Array<{ root: string; name: string; remoteHost?: string; remoteRoot?: string }>;
    };
    try {
      m = JSON.parse(json);
    } catch {
      return;
    }
    if (!m || !Array.isArray(m.projects)) return;
    const next = m.projects
      .filter((p) => p && typeof p.root === "string")
      .map((p) => {
        const old = this.projects.find((x) => x.info.root === p.root);
        if (old) {
          old.info.name = p.name;
          return old;
        }
        const sess = createProjectSession({ root: p.root, name: p.name, isGitRepo: false });
        sess.remoteHost = p.remoteHost || undefined;
        sess.remoteRoot = p.remoteRoot || undefined;
        return sess;
      });
    this.projects = next;
    const active =
      m.activeKey && next.some((p) => p.info.root === m.activeKey) ? m.activeKey : null;
    this.activeProjectRoot = active;
    if (m.defaultFolder) this.defaultFolder = m.defaultFolder;
  }

  /** Actions this tool window sends to the main window (see setForwardedTools). */
  private forwarded = new Set<string>();

  /**
   * In a tool window: the actions of the tools shown here that belong to the main window run
   * there. Called again when the shared window gains or loses a tool.
   */
  setForwardedTools(tools: readonly BottomTool[]) {
    const self = this as unknown as Record<string, unknown>;
    const next = forwardedActions(tools);
    for (const call of this.forwarded) {
      // The own-property forwarder hides the class method: removing it restores the method.
      if (!next.has(call)) delete self[call];
    }
    for (const call of next) {
      if (this.forwarded.has(call)) continue;
      self[call] = (...args: unknown[]) => {
        void ToolWindowService.CallInMain(encodeForwardedCall(call, args)).catch(() => undefined);
        return Promise.resolve(undefined);
      };
    }
    this.forwarded = next;
  }

  /** A tool window starts: only settings and appearance, none of the main window's work. */
  async initToolWindow(tools: readonly BottomTool[] = []) {
    this.isToolWindow = true;
    this.setForwardedTools(tools);
    try {
      const [defDir, cfg] = await Promise.all([
        WorkspaceService.GetDefaultFolder(),
        WorkspaceService.GetSettings(),
      ]);
      this.defaultFolder = defDir || "";
      if (cfg) this.applySettingsLocally(cfg);
    } catch (err) {
      this.log("error", `Tool window init: ${String(err)}`);
    }
    await this.loadAppearance();
  }

  /** Run sessions of the active project, in launch order. */
  get projectRunSessions(): RunSession[] {
    const root = this.activeProject?.info.root ?? "";
    return this.runSessions.filter((r) => r.projectRoot === root);
  }

  get runningRunCount(): number {
    return this.projectRunSessions.filter((r) => r.running).length;
  }

  rerunSession(key: string) {
    const r = this.runSessions.find((x) => x.key === key);
    // The run's own project: another project can have a configuration with the same id.
    if (r) void this.runConfiguration(r.configId, r.projectRoot);
  }

  closeRunSession(key: string) {
    const idx = this.runSessions.findIndex((r) => r.key === key);
    if (idx === -1) return;
    this.runSessions.splice(idx, 1);
    if (this.activeRunKey === key) {
      const rest = this.projectRunSessions;
      this.activeRunKey = rest[Math.min(idx, rest.length - 1)]?.key ?? null;
    }
  }

  /**
   * Looks up the pull request of the current branch for the status bar badge. Quiet: no account
   * prompt and no error notifications (a project without a Git account simply has no badge).
   * Re-checks at most every 2 minutes for the same branch unless forced.
   */
  async refreshBranchPullRequest(force = false) {
    const project = this.activeProject;
    const branch = this.gitStatus?.isRepo ? this.gitStatus.branch : "";
    if (!project || project.remoteHost || !branch || branch === "HEAD") {
      this.branchPullRequest = null;
      return;
    }
    const root = project.info.root;
    const now = Date.now();
    if (!branchPrCheckDue(this.branchPrChecked, root, branch, now, force)) return;
    const cur = this.branchPullRequest;
    if (cur?.root !== root || cur.branch !== branch) this.branchPullRequest = null;
    this.branchPrChecked = { root, branch, at: now };
    try {
      const pr = await GitService.GetBranchPullRequest(this.gitDirOf(project), branch);
      if (this.activeProject?.info.root === root && this.gitStatus?.branch === branch) {
        this.branchPullRequest = { root, branch, pr: pr ?? null };
      }
    } catch {
      // Not on GitHub, no account or offline: no badge.
    }
  }

  /**
   * Polls PRs waiting for the user's review and activity on the user's open PRs
   * (new comments, reviews, failed checks) quietly in the background.
   */
  async refreshPullRequestActivity(force = false) {
    const project = this.activeProject;
    if (!project || project.remoteHost || !this.gitStatus?.isRepo) {
      this.prReviewRequested = null;
      return;
    }
    const root = project.info.root;
    const same = this.prReviewRequested?.root === root;
    if (!force && same && Date.now() - this.prActivityCheckedAt < 3 * 60_000) return;
    this.prActivityCheckedAt = Date.now();
    try {
      const snap = await GitService.GetPullRequestActivity(this.gitDirOf(project));
      if (!snap || this.activeProject?.info.root !== root) return;
      const prev = this.prActivitySnapshots.get(root) ?? null;
      this.prActivitySnapshots.set(root, snap);
      this.prReviewRequested = { root, items: snap.reviewRequested ?? [] };

      for (const ev of diffPullRequestActivity(prev, snap)) {
        this.pushNotification({
          type: ev.severity,
          group: "Pull Requests",
          title: ev.title,
          body: ev.body,
          actions: [
            {
              label: `Open PR #${ev.prNumber}`,
              run: () => this.showPullRequest({ number: ev.prNumber }),
            },
          ],
        });
      }
    } catch {
      // Not on GitHub, no account or offline: stay quiet.
    }
  }

  /** Opens the Pull Requests tab on a PR, filter, or the "New pull request" form. */
  showPullRequest(req: {
    number?: number;
    create?: boolean;
    filter?: "open" | "mine" | "review" | "closed";
  }) {
    this.pullRequestFocus = { ...req, seq: ++this.pullRequestFocusSeq };
    this.showBottomTab("prs");
  }

  /** Shows a bottom panel tab and loads what the tab needs. */
  showBottomTab(tab: BottomTab) {
    switch (tab) {
      case "docker":
        this.openDockerPanel();
        return;
      case "git":
        void this.refreshGitLog();
        break;
      case "console":
        void this.refreshGitConsole();
        break;
      case "history":
        if (!this.fileHistoryPath && this.activeTab && !this.activeTab.isBinary) {
          void this.openFileHistory(this.activeTab.relPath, "local");
        }
        break;
      case "terminal":
        void this.handleFocusLossAutoSave();
        break;
    }
    this.bottomTab = tab;
    this.bottomVisible = true;
  }

  /** Hides `tool` if it is on screen, otherwise opens it on its last tab. */
  toggleBottomTool(tool: BottomTool) {
    if (this.isToolVisible(tool)) {
      this.closeTool(tool);
      return;
    }
    this.showBottomTab(this.toolTabs[tool]);
  }

  // Overlays
  quickOpenVisible = $state<boolean>(false);
  quickOpenMode = $state<"all" | "symbols" | "files" | "text" | "actions" | "recent">("files");
  quickOpenFiles = $state<QuickOpenEntry[]>([]);
  quickOpenLoading = $state<boolean>(false);
  rebaseDialog = $state<RebaseDialogState | null>(null);
  pushDialog = $state<PushPreview | null>(null);
  /** Push for several repositories of one project (sub-projects with their own). */
  multiPush = $state<MultiPushState | null>(null);
  conflictsDialogOpen = $state<boolean>(false);
  /** Files Git tracks under several names that are one file on this disk; blocks Continue. */
  nameClashDialog = $state<{ root: string; op: string; clashes: NameClash[] } | null>(null);
  /** The "unstaged changes" notice of a project; dropped once the operation moves on. */
  private continueNotices = new Map<string, number>();
  /** "Bring into This Tree" dialog: what would come from another worktree. */
  bringIn = $state<{
    wt: WorktreeInfo;
    preview: BringInPreview | null;
    error: string;
    busy: boolean;
  } | null>(null);
  /** "New Worktree" dialog; `from` preselects the branch to start from. */
  newWorktreeFrom = $state<string | null>(null);

  /** Opens the New Worktree dialog, starting from `from` ("" = the current branch). */
  startNewWorktree(from: string) {
    this.newWorktreeFrom = from;
  }
  conflictContext = $state<ConflictContext | null>(null);
  gitConsole = $state<ConsoleEntry[]>([]);

  // Remote SSH & Docker state
  sshHosts = $state<SSHHost[]>([]);
  sshConnectedInfo = $state<Record<string, HostConnectionInfo>>({});
  remoteRecentByHost = $state<Record<string, string[]>>({});
  helperStatuses = $state<Record<string, HelperStatus>>({});
  helperPolicyByHost = $state<Record<string, string>>({});
  private applyHelperPolicies(raw: Record<string, string | undefined> | null | undefined) {
    const out: Record<string, string> = {};
    if (raw) {
      for (const [k, v] of Object.entries(raw)) {
        if (v) out[k] = v;
      }
    }
    this.helperPolicyByHost = out;
  }
  helperPromptDismissed = $state<Record<string, boolean>>({});
  remoteToolsByRoot = $state<Record<string, ToolsDetectResult>>({});
  remoteFolderPicker = $state<{ alias: string; initialPath: string; replaceRoot?: string } | null>(
    null,
  );
  activeRemoteHost = $state<string | null>(null);
  remoteDirPath = $state<string>("~");
  remoteDirEntries = $state<RemoteFileEntry[]>([]);
  remoteBusy = $state<boolean>(false);
  dockerTargetHost = $state<string>(""); // "" = Local Docker, or SSH host alias
  dockerResources = $state<DockerResources | null>(null);
  dockerBusy = $state<boolean>(false);
  dockerInspect = $state<ContainerInspect | null>(null);
  dockerLogStream = $state<DockerLogStreamState | null>(null);
  /** The project the shown Docker host was last chosen for (see lib/state/dockerHost.ts). */
  dockerSyncedRoot = $state<string | null>(null);
  /** Main window -> Docker in its own window: show this host (see freshRequest). */
  dockerHostRequest = $state<{ host: string; seq: number } | null>(null);
  private appliedDockerRequestSeq = 0;
  pendingTerminalCmd = $state<PendingTerminalCmd | null>(null);
  runSessions = $state<RunSession[]>([]);
  activeRunKey = $state<string | null>(null);

  // ---- .editorconfig (resolved per open file path) ----
  editorConfigs = $state<Record<string, EditorConfig>>({});

  // ---- Workspace Trust ----
  trustedRoots = $state<string[]>([]);
  /** Roots known to be trusted (cache of TrustService.IsTrusted for open projects). */
  trustByRoot = $state<Record<string, boolean>>({});
  /** Open while the user picks which Git account a project pushes/pulls with. */
  gitAccountPrompt = $state<{
    projectName: string;
    remoteHost: string;
    candidates: GitAccount[];
    resolve: (binding: string | null) => void;
  } | null>(null);
  /** Bumped when accounts or bindings change, so Settings re-reads them. */
  gitAccountsVersion = $state(0);
  /** Bumped to open the "Add account" form in Settings. */
  gitAccountAddRequest = $state(0);
  /** The pull request of the current branch (status bar badge), for `root` + `branch`. */
  branchPullRequest = $state<{
    root: string;
    branch: string;
    pr: PullRequestSummary | null;
  } | null>(null);
  /** The last PR badge lookup, failed ones included (see branchPrCheckDue). */
  private branchPrChecked: { root: string; branch: string; at: number } | null = null;
  /** Open PRs waiting for the current user's review in `root`. */
  prReviewRequested = $state<{
    root: string;
    items: PullRequestActivityItem[];
  } | null>(null);
  private prActivityCheckedAt = 0;
  private prActivitySnapshots = new Map<string, PullRequestActivitySnapshot>();
  /** Asks the PR panel to show a PR, switch filter, or open the "New pull request" form. */
  pullRequestFocus = $state<{
    number?: number;
    create?: boolean;
    filter?: "open" | "mine" | "review" | "closed";
    /** Counts requests: a Git window takes each one once (see applyToolWindowMirror). */
    seq?: number;
  } | null>(null);
  private pullRequestFocusSeq = 0;
  private appliedPullRequestFocusSeq = 0;
  /**
   * Tabs the main window asked tools in a window to show ("Show File History" with Git in its
   * own window): each request runs once there (freshRequest).
   */
  tabRequests = $state<Partial<Record<BottomTool, { tab: BottomTab; seq: number }>>>({});
  private tabRequestSeq = 0;
  private appliedTabRequestSeq: Partial<Record<BottomTool, number>> = {};
  trustPrompt = $state<{ root: string; action: string; resolve: (ok: boolean) => void } | null>(
    null,
  );
  /** Terminal sessions by id, with the project (terminal panel key) they belong to. */
  private terminalSessions = new Map<string, { projectKey: string; label: string }>();

  /** What each shell session is doing (from Go, whichever window shows the terminal). */
  terminalActivity = $state<Record<string, TermActivity>>({});
  /** How the last long command or run of a background project ended (✓ / ✗ on its tab). */
  projectMarks = $state<Record<string, ProjectMark>>({});

  onTerminalActivity(a: TermActivity) {
    const projectKey = a.projectKey || this.terminalSessions.get(a.sessionId)?.projectKey || "";
    const next = { ...a, projectKey };
    const mark = terminalFinishMark(
      this.terminalActivity[a.sessionId],
      next,
      this.activeProjectRoot,
    );
    if (mark) this.projectMarks[projectKey] = mark;
    this.terminalActivity[a.sessionId] = next;
  }

  onTerminalSessionExit(sessionId: string) {
    if (sessionId in this.terminalActivity) delete this.terminalActivity[sessionId];
  }

  async loadTerminalActivity() {
    try {
      for (const a of (await TerminalService.GetActivity()) ?? []) {
        if (a) this.onTerminalActivity(a);
      }
    } catch {
      // Only a tab indicator: never in the way.
    }
  }

  /** Runs and terminal commands going on in a project, for its tab. */
  projectBusy(root: string): ProjectBusy {
    return projectBusy(root, this.runSessions, Object.values(this.terminalActivity));
  }
  /** "Stop running processes?" confirmation (closing a project or quitting). */
  stopPrompt = $state<{
    title: string;
    message: string;
    confirmLabel: string;
    groups: Array<{ project: string; items: Array<{ label: string; detail: string }> }>;
    resolve: (ok: boolean) => void;
  } | null>(null);

  // ---- Run Configurations ----
  /** Run configurations of each open local project, by project root (missing = not loaded). */
  runConfigsByRoot = $state<Record<string, RunConfig[]>>({});
  /** The configuration picked in the title bar, remembered per project tab. */
  runPicks = $state<Record<string, RunPick>>({});

  /** The active project's own configurations. */
  get runConfigs(): RunConfig[] {
    return this.runConfigsByRoot[this.activeProject?.info.root ?? ""] ?? [];
  }

  /** The title bar's pick in the active project (it may be another open project's). */
  get selectedRun(): RunPick | null {
    const root = this.activeProject?.info.root ?? "";
    return resolvePick(
      this.runPicks[root],
      this.runConfigsByRoot,
      this.projects.map((p) => p.info.root),
      root,
    );
  }

  /** The picked configuration's id when it is the active project's own ("" otherwise). */
  get selectedRunConfigId(): string {
    const pick = this.selectedRun;
    return pick && pick.root === (this.activeProject?.info.root ?? "") ? pick.id : "";
  }

  set selectedRunConfigId(id: string) {
    const root = this.activeProject?.info.root;
    if (root) this.runPicks[root] = { root, id };
  }

  selectRun(pick: RunPick) {
    const root = this.activeProject?.info.root;
    if (root) this.runPicks[root] = pick;
  }

  /** Title bar groups: the active project's configurations first, then the other projects'. */
  get runConfigGroups(): RunConfigGroup<RunConfig>[] {
    return runConfigGroups(
      this.projects
        .filter((p) => !p.remoteHost)
        .map((p) => ({ root: p.info.root, name: p.info.name })),
      this.runConfigsByRoot,
      this.activeProject?.info.root ?? "",
    );
  }
  runConfigModalOpen = $state<boolean>(false);
  /** An unsaved configuration the dialog shows on open (e.g. converted from a failed run). */
  runConfigDraft = $state<RunConfig | null>(null);
  private termCmdSeq = 1;
  navOverlay = $state<NavOverlayState | null>(null);
  private navHistory = $state<NavLocation[]>([]);
  private navIdx = $state<number>(-1);
  private navSuppressRecord = false;
  canNavigateBack = $derived<boolean>(this.navIdx > 0);
  canNavigateForward = $derived<boolean>(
    this.navIdx >= 0 && this.navIdx < this.navHistory.length - 1,
  );
  historyMode = $state<"local" | "git">("local");

  /** File History shows Scarp's local snapshots or the file's git commits. */
  setHistoryMode(mode: "local" | "git") {
    this.historyMode = mode;
  }
  settingsOpen = $state<boolean>(false);
  settingsSection = $state<SettingsSection>("git");
  resourceUsage = $state<ResourceUsage | null>(null);
  usageLoading = $state<boolean>(false);
  toolsList = $state<ToolInfo[]>([]);
  toolsLoading = $state<boolean>(false);
  toolProgressById = $state<Record<string, ToolProgressEvent>>({});
  appVersion = $state<string>("1.0.0");
  updateInfo = $state<UpdateInfo | null>(null);
  updateChecking = $state<boolean>(false);
  updateInstalling = $state<boolean>(false);
  updateProgress = $state<UpdateProgressEvent | null>(null);
  /** Bumped when language server definitions or states change (Settings → Language Servers reloads). */
  lspConfigVersion = $state(0);
  private lastNotifiedUpdateVer = "";
  /** Per project root: languages no language server handles (not asked again until config changes). */
  private lspNoServer = new Map<string, Set<string>>();
  private customLanguageIds = new Set<string>();
  private lspMissingNotified = new Set<string>();
  /** Per project root: the tools its languages use, with install status (Settings → Project Tools). */
  projectTools = $state<Record<string, ProjectTool[]>>({});
  /** Bumped when a project's "Not for This Project" choice changes, so views re-read it. */
  dismissedToolsRev = $state(0);
  private recommendationsNotified = new Set<string>();
  private updatePollTimer: ReturnType<typeof setInterval> | null = null;
  private gitSyncTimer: ReturnType<typeof setInterval> | null = null;
  private lastFocusGitRefreshAt = 0;
  /** When each project's repositories were last looked up / summarised, by project root. */
  private repoScanAt = new Map<string, number>();
  private repoSummaryAt = new Map<string, number>();
  private ciPollTimers = new Map<string, ReturnType<typeof setTimeout>>();
  private ciVisiblePoll: ReturnType<typeof setTimeout> | null = null;
  private ciVisibleCall = 0;

  // Git power modals (Reflog, Remotes, Branch Compare, Stash/Patch)
  reflogModalOpen = $state<boolean>(false);
  branchCleanupOpen = $state<boolean>(false);
  branchCleanupList = $state<CleanupBranch[]>([]);
  branchCleanupLoading = $state<boolean>(false);
  reflogEntries = $state<ReflogEntry[]>([]);
  reflogLoading = $state<boolean>(false);
  remotesModalOpen = $state<boolean>(false);
  gitRemotes = $state<RemoteInfo[]>([]);
  /** Why the Remotes dialog opened: "push" = Push found no remote (push once one is added). */
  remotesModalReason = $state<"" | "push">("");
  /** Test Connection results in the Remotes dialog, by remote name. */
  remoteTests = $state<Record<string, RemoteTest | "testing">>({});
  /** Initialize Git dialog: the project, the folder and what git init would do there. */
  gitInitDialog = $state<{ projectRoot: string; dir: string; preview: InitPreview } | null>(null);
  /** Projects already offered Initialize Git in this session. */
  private gitInitSuggested = new Set<string>();
  /** The Initialize Git notice of each project, taken away once the project has a repository. */
  private gitInitNotice = new Map<string, number>();
  /** Create Repository (on GitHub / Gitea) dialog for a local repository without one there. */
  createRepoDialog = $state<{ projectRoot: string; repoRoot: string; name: string } | null>(null);
  branchCompareModalOpen = $state<boolean>(false);
  branchCompareData = $state<BranchCompareResult | null>(null);
  branchCompareLoading = $state<boolean>(false);
  stashPatchModalOpen = $state<boolean>(false);
  stashPatchMode = $state<"stash" | "patch">("stash");
  stashPatchPaths = $state<string[]>([]);
  /** Which view the Commit tool window shows. */
  commitPanelTab = $state<"changes" | "stashes">("changes");

  // Built-in Test Runner state
  testsByFile = $state<Record<string, TestItem[]>>({});
  testRunning = $state<boolean>(false);
  testRunnerName = $state<string>("");
  testCommand = $state<string>("");
  testCases = $state<TestCaseResult[]>([]);
  testOutputLines = $state<string[]>([]);
  testSummary = $state<TestRunSummary | null>(null);
  /** Project-wide test tree of the active project (Tests tab). */
  testTree = $state<{
    root: string;
    projects: TestProject[];
    items: TestItem[];
    truncated: boolean;
  } | null>(null);
  testTreeLoading = $state<boolean>(false);
  testTreeError = $state<string>("");
  /** Checked test IDs in the tree. */
  testSelected = $state<string[]>([]);
  /** Latest result of every test run this session, by result ID (tree statuses). */
  testResults = new SvelteMap<string, TestCaseResult>();
  /** Run history of the tree's project (Settings → Tests tool window extras). */
  testHistory = $state<TestHistory>(emptyHistory());
  /**
   * Test files related to a change, shown as a group on top of the tree: the uncommitted
   * changes, the branch's changes since its base, or one file (the one open in the editor).
   */
  testRelated = $state<{
    root: string;
    scope: "uncommitted" | "branch" | "file";
    /** What the scope compared with or looked at: origin/main, models.py. */
    subject: string;
    files: RelatedTest[];
    changedCount: number;
    loading: boolean;
    error: string;
  } | null>(null);
  private testRelatedCall = new LatestCall();
  private testRunId = "";
  private testRunLeaves: string[] = [];
  private testTreeCall = new LatestCall();
  private lastTestRun:
    | {
        kind: "file";
        req: { filePath: string; language: string; testName?: string; suiteName?: string };
      }
    | { kind: "targets"; targets: RunTarget[]; leaves: string[] }
    | null = null;

  // Built-in DAP Visual Debugger state
  breakpointsByFile = $state<Record<string, number[]>>({});
  debugState = $state<"idle" | "running" | "paused">("idle");
  debugSession = $state<DebugSessionInfo | null>(null);
  debugPausedLoc = $state<{ file: string; line: number } | null>(null);
  debugFrames = $state<StackFrame[]>([]);
  debugSelectedFrameId = $state<number>(0);
  debugVariables = $state<DebugVariable[]>([]);
  debugChildVars = $state<Record<number, DebugVariable[]>>({});
  debugConsoleLines = $state<string[]>([]);
  debugAdapters = $state<Record<string, AdapterStatus>>({});

  // Project-wide Error Checker & CPU/Memory Profiler state
  projectCheckBusy = $state<boolean>(false);
  projectCheckSummary = $state<string>("");
  profileRunning = $state<boolean>(false);
  profileMode = $state<"cpu" | "memory">("cpu");
  profileReport = $state<ProfileReport | null>(null);
  settings = $state<AppSettings>({
    editorFontSize: 13,
    editorFontFamily: "SF Mono, Menlo, Monaco, Consolas, monospace",
    editorLineHeight: 1.5,
    tabSize: 2,
    insertSpaces: true,
    wordWrap: false,
    showLineNumbers: true,
    highlightActiveLine: true,
    autoCloseBrackets: true,
    trimTrailingWhitespace: false,
    ensureFinalNewline: true,
    autoSaveOnFocusChange: true,
    autoSaveOnIdle: true,
    autoSaveIdleSeconds: 2,
    autoSaveBeforeGit: true,
    gitUpdateStrategy: "ff-only",
    gitUpdateStrategyChosen: false,
    gitCollapseRemoteFolders: true,
    gitBranchShowAge: false,
    gitBranchShowCounts: false,
    gitPruneOnFetch: true,
    gitSignCommits: "",
    gitSkipHooks: false,
    gitLogFirstParent: false,
    gitCIOutsideStatuses: false,
    ciAllowActions: false,
    ciRunWorkflows: false,
    ciNotifyFailures: false,
    ciStatusBar: false,
    testTreeTools: false,
    gitAutoStash: true,
    gitAutoFetchMinutes: 0,
    gitBehindNotify: false,
    gitWatchedBranches: "",
    gitLogLimit: 200,
    gitBlameByDefault: false,
    gitWebLinks: true,
    gitCleanupBases: "main, master, develop, dev",
    gitCleanupStaleDays: 90,
    gitCleanupExclude: "",
    gitCommitCompletion: true,
    gitCommitConvention: "",
    gitCommitRequireIssue: false,
    gitCommitIssuePattern: "",
    gitCurrentLineBlame: false,
    gitMergeAutoApply: true,
    gitMergeAutoSimple: false,
    gitConflictWand: false,
    gitConflictAutoResolve: false,
    showHiddenFiles: true,
    multiRowTabs: true,
    terminalFontSize: 12,
    uiScale: 100,
    terminalFontFamily: "",
    terminalCursorStyle: "bar",
    terminalScrollback: 10000,
    terminalSmartHighlight: true,
    terminalCopyOnSelect: false,
    terminalCommandBlocks: true,
    terminalShell: "",
    editorKeymap: "default",
    allowOnlineDiagramRendering: false,
    mcpServer: false,
    diagnosticLogging: true,
    liveFrontendUpdates: false,
    hideMenuBarIcon: false,
    memoryLimitMB: 0,
    memoryPressureNotify: false,
    themeMode: "dark",
    lightTheme: "default-light",
    darkTheme: "default-dark",
    lightThemeColors: { background: "", foreground: "", accent: "" },
    darkThemeColors: { background: "", foreground: "", accent: "" },
    iconPack: "",
    toolWindowLayout: { ...DEFAULT_TOOL_LAYOUT },
    toolbarOrders: {},
    toolbarCustomize: false,
    toolbarHidden: {},
    titleGitPlacement: "left",
    toolWindowDocks: {},
    projectTabOrder: [],
    pinnedProjects: [],
    pinnedBranches: {},
    projectGit: {},
    gitInitDismissed: [],
    gitActiveRepo: {},
    scratchesEnabled: false,
    scratchesFolder: "",
    scratchBindings: {},
  });

  // ===================== Scratches =====================

  /** The Scratches section under the Project tree (off by default). */
  readonly scratches = new ScratchesState({
    projectRoot: () => this.activeProjectRoot ?? "",
    showHidden: () => this.showHidden,
    saveTabs: (path) => this.saveScratchTabs(path),
    settleTabs: () => this.settleUnsavedFor(this.scratchTabs(""), "Close"),
    retargetTabs: (from, to) => this.retargetScratchTabs(from, to),
    dropTabs: (path) => {
      for (const { project, tab } of this.scratchTabs(path)) this.dropTabFor(project, tab.id);
    },
    openFile: (path) => this.openFile(path),
    applySettings: (cfg) => this.applySettingsLocally(cfg),
    notify: (message) => this.notify(message),
    errorText: (err) => this.cleanErr(err),
  });

  /** Open scratches at or under path ("" = all). One scratch can be open in several projects. */
  private scratchTabs(path: string): Array<{ project: ProjectSession; tab: OpenTab }> {
    return this.projects.flatMap((project) =>
      project.tabs
        .filter((t) => t.scratch && (!path || t.id === path || isUnder(path, t.id)))
        .map((tab) => ({ project, tab })),
    );
  }

  private async saveScratchTabs(path: string): Promise<boolean> {
    for (const { project, tab } of this.scratchTabs(path)) {
      if (tab.dirty) await this.saveTab(project, tab.id, true);
    }
    return !this.scratchTabs(path).some(({ tab }) => tab.dirty);
  }

  private retargetScratchTabs(from: string, to: string) {
    for (const { project, tab } of this.scratchTabs(from)) {
      const old = tab.id;
      const next = movedPath(old, from, to);
      if (!next) continue;
      const name = next.split("/").pop() || next;
      if (name.split(".").pop() !== tab.name.split(".").pop()) {
        tab.language = inferLanguageFromName(name);
      }
      tab.id = next;
      tab.name = name;
      tab.relPath = `${this.scratches.info?.display ?? ""}${next.slice(this.scratches.root.length)}`;
      if (project.activeTabId === old) project.activeTabId = next;
      if (project.splitTabId === old) project.splitTabId = next;
      this.persistTabsFor(project);
    }
  }

  /** After a save: the same scratch open in other projects shows the new text too. */
  private shareSavedScratch(saved: OpenTab) {
    for (const { tab } of this.scratchTabs(saved.id)) {
      if (tab === saved || tab.id !== saved.id || tab.savedContent === saved.savedContent) continue;
      if (tab.dirty) {
        tab.externalChange = true;
        continue;
      }
      tab.content = saved.savedContent;
      tab.savedContent = saved.savedContent;
      tab.size = saved.size;
      tab.version += 1;
      tab.docRev += 1;
    }
  }

  private isScratchPath(project: ProjectSession, path: string): boolean {
    return isScratchFile(this.scratches.root, project.info.root, path);
  }

  /** The root the backend reads and saves a tab's file under. */
  private rootOfTab(project: ProjectSession, tab: OpenTab): string {
    return tab.scratch ? SCRATCHES_ROOT : project.info.root;
  }

  /** The folder previews, images and HTTP requests of the open file resolve paths in. */
  get activeTabRoot(): string {
    return this.activeTab?.scratch ? this.scratches.root : (this.workspace?.root ?? "");
  }

  /** The open file's path relative to activeTabRoot. */
  get activeTabRel(): string {
    const shown = this.activeTab?.relPath ?? "";
    return (this.activeTab?.scratch ? this.scratches.relOf(shown) : null) ?? shown;
  }

  private isActiveScratch(path: string): boolean {
    return !!this.activeProject?.tabs.some((t) => t.id === path && t.scratch);
  }

  /** Where Local History keeps a file: its project, or the scratch folder. */
  private historyKey(project: ProjectSession, relPath: string): [string, string] {
    const rel = this.scratches.relOf(relPath);
    return rel === null ? [project.info.root, relPath] : [this.scratches.root, rel];
  }
  private autoFetchTimer: ReturnType<typeof setInterval> | null = null;
  /** Background fetches by project root; the value is the running call once it started. */
  private autoFetchInFlight = new Map<string, { cancel?: () => unknown } | null>();
  private autoSaveTimer: ReturnType<typeof setTimeout> | null = null;

  // Navigation jump trigger for CodeEditor
  pendingJump = $state<EditorJump | null>(null);
  /** Set by the .http editor (gutter ▶ / ⌘↵); the HTTP Client panel sends the request at that line. */
  httpSendRequest = $state<{ tabId: string; line: number; nonce: number } | null>(null);
  private jumpSeq = 1;

  private projectSearchCall = new LatestCall();
  private quickSearchCall = new LatestCall();
  /** Running git operations per project root (see BusyCounts). */
  private gitBusyCounts = $state<Record<string, number>>({});
  private gitBusyTracker = new BusyCounts(this.gitBusyCounts);
  /** A git operation is running in the active project. */
  get gitBusy(): boolean {
    if (this.isToolWindow) return this.mirroredGitBusy;
    return this.gitBusyTracker.busy(this.activeProject?.info.root);
  }
  /** In a tool window only: the main window's gitBusy, from the Git mirror. */
  set gitBusy(v: boolean) {
    if (this.isToolWindow) this.mirroredGitBusy = !!v;
  }
  private mirroredGitBusy = $state(false);
  isGitBusy(p: { info: { root: string } } | null | undefined): boolean {
    return this.gitBusyTracker.busy(p?.info.root);
  }
  searchBusy = $state<boolean>(false);

  // Status, notifications & background tasks
  toast = $state<string | null>(null);
  activity = $state<ActivityItem[]>([]);
  notifications = $state<NotificationItem[]>([]);
  notificationsDrawerOpen = $state<boolean>(false);
  backgroundTasks = $state<BackgroundTask[]>([]);
  backgroundPopupOpen = $state<boolean>(false);
  private nextActivityId = 1;
  private nextNotificationId = 1;
  private nextTaskId = 1;
  private toastTimer: ReturnType<typeof setTimeout> | null = null;
  private balloonTimers = new Map<number, ReturnType<typeof setTimeout>>();
  private gitRefreshTimers = new Map<string, ReturnType<typeof setTimeout>>();
  /** Files the watcher saw change since the last fs-triggered git refresh, per project. */
  private gitRefreshTouched = new Map<string, string[]>();
  /** One git status refresh at a time per project (see SingleFlight). */
  private gitFlights = new SingleFlight();
  private lspChangeTimers = new Map<string, ReturnType<typeof setTimeout>>();

  visibleBalloons = $derived<NotificationItem[]>(
    this.notifications.filter((n) => n.balloonVisible).slice(0, 4),
  );
  unreadNotificationCount = $derived<number>(this.notifications.filter((n) => n.unread).length);
  hasUnreadError = $derived<boolean>(
    this.notifications.some((n) => n.unread && n.type === "error"),
  );

  // Derived views for active project
  activeProject = $derived<ProjectSession | null>(
    this.projects.find((p) => p.info.root === this.activeProjectRoot) ?? null,
  );

  workspace = $derived<WorkspaceInfo | null>(this.activeProject?.info ?? null);
  treeMap = $derived<Record<string, FileEntry[]>>(this.activeProject?.treeMap ?? {});
  expandedDirs = $derived<Record<string, boolean>>(this.activeProject?.expandedDirs ?? {});
  tabs = $derived<OpenTab[]>(this.activeProject?.tabs ?? []);
  activeTab = $derived<OpenTab | null>(
    this.activeProject?.tabs.find((t) => t.id === this.activeProject?.activeTabId) ?? null,
  );

  splitTab = $derived<OpenTab | null>(
    this.activeProject && this.activeProject.splitTabId
      ? (this.activeProject.tabs.find((t) => t.id === this.activeProject?.splitTabId) ?? null)
      : null,
  );

  gitStatus = $derived<RepoStatus | null>(this.activeProject?.gitStatus ?? null);
  ciStatus = $derived<RepoCIStatus | null>(this.activeProject?.ciStatus ?? null);
  gitBranches = $derived<BranchInfo[]>(this.activeProject?.gitBranches ?? []);
  gitTags = $derived<TagInfo[]>(this.activeProject?.gitTags ?? []);
  gitWorktrees = $derived<WorktreeInfo[]>(this.activeProject?.gitWorktrees ?? []);
  gitLog = $derived<CommitEntry[]>(this.activeProject?.gitLog ?? []);
  gitStashes = $derived<StashEntry[]>(this.activeProject?.gitStashes ?? []);
  gitAuthors = $derived<string[]>(this.activeProject?.gitAuthors ?? []);
  recentFiles = $derived<QuickOpenEntry[]>(this.activeProject?.recentFiles ?? []);
  compareView = $derived(this.activeProject?.compareView ?? null);
  activeDiff = $derived<ActiveDiffTab | null>(
    this.activeTab?.diffTab ?? this.activeProject?.activeDiff ?? null,
  );
  activeConflict = $derived<ActiveConflictTab | null>(this.activeProject?.activeConflict ?? null);

  blameEnabled = $derived<boolean>(this.activeProject?.blameEnabled ?? false);
  activeTabBlame = $derived<BlameLine[]>(
    this.activeProject && this.activeProject.blameEnabled && this.activeTab
      ? (this.activeProject.blameByRelPath[this.activeTab.relPath] ?? [])
      : [],
  );
  /** Blame for the caret-line annotation (Settings → Git → Current Line Blame). */
  activeTabLineBlame = $derived<BlameLine[]>(
    this.activeProject && this.settings.gitCurrentLineBlame && this.activeTab
      ? (this.activeProject.blameByRelPath[this.activeTab.relPath] ?? [])
      : [],
  );

  /** Whether blame of opened files is needed: the Annotate gutter or the caret-line blame. */
  private wantsBlame(project: ProjectSession): boolean {
    return project.blameEnabled || this.settings.gitCurrentLineBlame;
  }

  activeTabGutter = $derived<GutterHunk[]>(
    this.activeProject && this.activeTab && !this.activeTab.isBinary
      ? (this.activeProject.gutterByRelPath[this.activeTab.relPath] ?? [])
      : [],
  );

  fileHistoryPath = $derived<string | null>(this.activeProject?.fileHistoryPath ?? null);
  fileHistoryEntries = $derived<CommitEntry[]>(this.activeProject?.fileHistoryEntries ?? []);
  localHistorySnapshots = $derived<SnapshotEntry[]>(
    this.activeProject?.localHistorySnapshots ?? [],
  );

  activeTabDiagnostics = $derived<Diagnostic[]>(
    this.activeProject && this.activeTab
      ? (this.activeProject.diagnosticsByFile[this.activeTab.id] ?? [])
      : [],
  );

  activeTabLSPStatus = $derived<ServerStatus | null>(
    this.activeProject && this.activeTab
      ? (this.activeProject.lspStatuses[this.activeTab.language] ?? null)
      : null,
  );

  projectLSPStatuses = $derived<ServerStatus[]>(
    this.activeProject ? Object.values(this.activeProject.lspStatuses) : [],
  );

  projectProblems = $derived.by(() => {
    const p = this.activeProject;
    if (!p)
      return [] as { filePath: string; relPath: string; fileName: string; items: Diagnostic[] }[];
    const rootPrefix = p.info.root.endsWith("/") ? p.info.root : `${p.info.root}/`;
    const groups: { filePath: string; relPath: string; fileName: string; items: Diagnostic[] }[] =
      [];
    for (const [filePath, list] of Object.entries(p.diagnosticsByFile)) {
      if (!list || list.length === 0) continue;
      const relPath = filePath.startsWith(rootPrefix)
        ? filePath.slice(rootPrefix.length)
        : filePath;
      const idx = relPath.lastIndexOf("/");
      const fileName = idx === -1 ? relPath : relPath.slice(idx + 1);
      let sorted = sortedDiagnostics.get(list);
      if (!sorted) {
        sorted = [...list].sort((a, b) => {
          const rank = (s: string) => (s === "error" ? 0 : s === "warning" ? 1 : 2);
          return rank(a.severity) - rank(b.severity) || a.line - b.line || a.col - b.col;
        });
        sortedDiagnostics.set(list, sorted);
      }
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

  /** Git changes keyed by project-relative path (file tree marks). */
  gitStatusByRelPath = $derived.by<Record<string, FileChange>>(() => {
    const map: Record<string, FileChange> = {};
    const project = this.activeProject;
    if (!project) return map;
    const base = this.gitBaseOf(project);
    for (const ch of project.gitStatus?.changes ?? []) {
      const rel = projectPathOfGit(base, project.gitStatus?.root, ch.path);
      if (rel !== null) map[rel] = ch; // null: outside this sub-project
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
        if (t && !t.isBinary && !t.diffTab) {
          if (this.wantsBlame(this.activeProject)) {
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
    if (kind === "error") logEntry("error", "ui", message);
    this.activity = [
      { id: this.nextActivityId++, time: nowStamp(), kind, message },
      ...this.activity.slice(0, 149),
    ];
  }

  notify(message: string) {
    logEntry("info", "toast", message);
    this.toast = message;
    if (this.toastTimer) clearTimeout(this.toastTimer);
    this.toastTimer = setTimeout(() => {
      this.toast = null;
    }, 3200);
  }

  /** Sets Memory Limit to `mb` (from the short-of-memory notification or hint). */
  async raiseMemoryLimit(mb: number) {
    await this.saveSettings({ memoryLimitMB: mb });
    this.notify(`Memory limit set to ${mb >= 1024 ? `${mb / 1024} GB` : `${mb} MB`}`);
  }

  /**
   * The Go process has been short of room under its memory limit for a minute (sent only
   * with Warn When Short of Memory on). Adaptive has already raised the limit; otherwise
   * offer the next step.
   */
  onMemoryPressure(ev: {
    liveMB: number;
    limitMB: number;
    gcPercent: number;
    nextMB: number;
    raisedToMB: number;
  }) {
    const gc = Math.round(ev.gcPercent);
    const size = (mb: number) => (mb >= 1024 ? `${mb / 1024} GB` : `${mb} MB`);
    const settings = { label: "Settings", run: () => this.openSettings("usage") };
    if (ev.raisedToMB > 0) {
      this.pushNotification({
        type: "info",
        group: "Memory",
        title: `Memory limit raised to ${size(ev.raisedToMB)}`,
        body: `Scarp kept ${ev.liveMB} of ${ev.limitMB} MB and spent ${gc}% of its processor time freeing memory. Adaptive raised the limit until the next start.`,
        actions: [settings],
      });
      return;
    }
    const next = ev.nextMB;
    this.pushNotification({
      type: "warning",
      group: "Memory",
      title: "Scarp is short of memory",
      body:
        `It keeps ${ev.liveMB} of ${ev.limitMB} MB and spent ${gc}% of its processor time ` +
        (next > 0
          ? `freeing memory over the last minute. Raise the limit to ${size(next)}?`
          : "freeing memory over the last minute. The limit is at its highest step; No Limit removes it."),
      sticky: true,
      actions:
        next > 0
          ? [
              { label: `Raise to ${size(next)}`, run: () => void this.raiseMemoryLimit(next) },
              settings,
            ]
          : [settings],
    });
  }

  /** Saves every log file and a short system description into one zip the user can send. */
  async exportLogs() {
    try {
      const date = new Date().toISOString().slice(0, 10);
      const dest = await PathPickService.PickSave({
        title: "Export Logs",
        fileName: `scarp-logs-${date}.zip`,
        startDir: "~/Desktop",
      });
      if (!dest) return;
      appLog.flush();
      const path = await LogService.ExportLogs(dest);
      this.pushNotification({
        type: "success",
        group: "Diagnostics",
        title: "Logs Exported",
        body: `Saved to ${path}. Send this file to whoever is looking into the problem.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        group: "Diagnostics",
        title: "Export Logs Failed",
        body: this.cleanErr(err),
      });
    }
  }

  /** Deletes scarp.log, git.log and crash.log after a confirmation. True when cleared. */
  async clearLogs(): Promise<boolean> {
    if (
      !(await confirmDelete({
        title: "Clear Logs",
        message:
          "Delete scarp.log, git.log and crash.log with their older copies? Export them first if someone may still need them.",
        confirmLabel: "Clear Logs",
      }))
    )
      return false;
    try {
      appLog.flush();
      await LogService.ClearLogs();
      return true;
    } catch (err) {
      this.notify(`Cannot clear the logs: ${this.cleanErr(err)}`);
      return false;
    }
  }

  showLogs() {
    this.showBottomTab("logs");
  }

  async revealLogFile() {
    try {
      appLog.flush();
      await LogService.RevealLogFile();
    } catch (err) {
      this.notify(`Cannot show the log file: ${this.cleanErr(err)}`);
    }
  }

  pushNotification(opts: {
    type?: NotificationType;
    title: string;
    body?: string;
    group?: string;
    sticky?: boolean;
    timeoutMs?: number;
    actions?: NotificationAction[];
  }): number {
    const type: NotificationType = opts.type ?? "info";
    // A leftover .git/index.lock blocks every Git command: offer to remove it right there.
    if (
      type === "error" &&
      /index\.lock/.test(`${opts.title} ${opts.body ?? ""}`) &&
      /File exists/.test(opts.body ?? "")
    ) {
      opts = {
        ...opts,
        actions: [
          { label: "Remove Lock File...", run: () => void this.removeStaleIndexLock() },
          ...(opts.actions ?? []),
        ],
      };
    }
    // The same problem reported again (e.g. the button clicked once more) takes the place of
    // the earlier notice instead of piling up next to it.
    if (type === "error" || type === "warning") {
      const body = (opts.body ?? "").trim();
      const group = opts.group ?? "Git";
      const same = this.notifications.find(
        (n) => n.type === type && n.title === opts.title && n.body === body && n.group === group,
      );
      if (same) this.removeNotification(same.id);
    }
    const sticky = opts.sticky ?? type === "error";
    const timeoutMs = opts.timeoutMs ?? (type === "warning" ? 10000 : 7500);
    const id = this.nextNotificationId++;
    const item: NotificationItem = {
      id,
      type,
      title: opts.title,
      body: (opts.body ?? "").trim(),
      group: opts.group ?? "Git",
      time: nowStamp(),
      unread: !this.notificationsDrawerOpen,
      balloonVisible: true,
      sticky,
      timeoutMs,
      actions: opts.actions ?? [],
    };
    this.notifications = [item, ...this.notifications.slice(0, 79)];
    this.log(
      type === "error" ? "error" : opts.group === "LSP" ? "lsp" : "git",
      item.body ? `${item.title}: ${item.body}` : item.title,
    );
    if (!sticky) {
      this.scheduleBalloonDismiss(id, timeoutMs);
    }
    return id;
  }

  private scheduleBalloonDismiss(id: number, ms: number) {
    const prev = this.balloonTimers.get(id);
    if (prev) clearTimeout(prev);
    const t = setTimeout(() => {
      this.balloonTimers.delete(id);
      this.dismissBalloon(id);
    }, ms);
    this.balloonTimers.set(id, t);
  }

  pauseBalloonTimer(id: number) {
    const t = this.balloonTimers.get(id);
    if (t) {
      clearTimeout(t);
      this.balloonTimers.delete(id);
    }
  }

  resumeBalloonTimer(id: number) {
    const item = this.notifications.find((n) => n.id === id);
    if (!item || !item.balloonVisible || item.sticky) return;
    this.scheduleBalloonDismiss(id, 4000);
  }

  dismissBalloon(id: number) {
    const t = this.balloonTimers.get(id);
    if (t) {
      clearTimeout(t);
      this.balloonTimers.delete(id);
    }
    const item = this.notifications.find((n) => n.id === id);
    if (item) {
      item.balloonVisible = false;
    }
  }

  removeNotification(id: number) {
    this.dismissBalloon(id);
    this.notifications = this.notifications.filter((n) => n.id !== id);
  }

  markAllNotificationsRead() {
    for (const n of this.notifications) {
      n.unread = false;
    }
  }

  async clearNotifications() {
    if (this.notifications.length === 0) return;
    if (
      !(await confirmDelete({
        title: "Clear Notifications",
        message: `Remove all ${plural(this.notifications.length, "notification")}?`,
        confirmLabel: "Clear",
      }))
    )
      return;
    for (const t of this.balloonTimers.values()) clearTimeout(t);
    this.balloonTimers.clear();
    this.notifications = [];
  }

  toggleNotificationsDrawer() {
    this.notificationsDrawerOpen = !this.notificationsDrawerOpen;
    if (this.notificationsDrawerOpen) {
      this.markAllNotificationsRead();
    }
  }

  async runBackgroundTask<T>(
    title: string,
    fn: () => Promise<T>,
    detail = "",
    opts?: { key?: string; initialProgress?: number | null; lingerMs?: number },
  ): Promise<T> {
    const id = this.nextTaskId++;
    const task: BackgroundTask = {
      id,
      key: opts?.key,
      title,
      detail: detail || this.workspace?.name || "",
      progress: opts?.initialProgress ?? null,
      startedAt: Date.now(),
    };
    this.backgroundTasks = [...this.backgroundTasks, task];
    try {
      const res = await fn();
      if (opts?.lingerMs && opts.lingerMs > 0) {
        const cur = this.backgroundTasks.find((t) => t.id === id);
        if (cur && cur.progress !== null) {
          cur.progress = 100;
        }
        await new Promise((r) => setTimeout(r, opts.lingerMs));
      }
      return res;
    } finally {
      this.backgroundTasks = this.backgroundTasks.filter((t) => t.id !== id);
      if (this.backgroundTasks.length === 0) {
        this.backgroundPopupOpen = false;
      }
    }
  }

  /** Running push/pull/fetch tasks that show git's own progress, by background-task key. */
  private gitNetTracks = new Map<string, GitNetTrack>();

  private gitNetKey(root: string): string {
    return `git-net:${root.replace(/[\\/]+$/, "")}`;
  }

  /**
   * runBackgroundTask for push, pull and fetch: the balloon shows git's progress (git:progress
   * events) as a percentage, and the pre-push hook with an estimate from earlier pushes.
   */
  async runGitNetworkTask<T>(
    title: string,
    fn: () => Promise<T>,
    project: ProjectSession,
    ops: GitNetOp[],
    /** The repository git runs in, when it isn't the project's active one (progress, hooks). */
    repoRoot = "",
  ): Promise<T> {
    const root = repoRoot || this.gitDirOf(project);
    const key = this.gitNetKey(root);
    const track: GitNetTrack = {
      ops,
      root,
      hookStartedAt: 0,
      hookEndedAt: 0,
      hookEstimate: null,
      hookLine: "",
      timer: null,
    };
    this.gitNetTracks.set(key, track);
    try {
      return await this.runBackgroundTask(title, fn, project.info.name, { key });
    } finally {
      if (track.timer) clearInterval(track.timer);
      if (this.gitNetTracks.get(key) === track) this.gitNetTracks.delete(key);
    }
  }

  handleGitProgress(ev: GitProgressEvent) {
    let key = this.gitNetKey(ev.root);
    let track = this.gitNetTracks.get(key);
    if (!track) {
      // A project opened in a subfolder of its repository: git reports the repository root.
      const prefix = this.gitNetKey(ev.root) + "/";
      for (const [k, t] of this.gitNetTracks) {
        if (k.startsWith(prefix)) {
          key = k;
          track = t;
          break;
        }
      }
    }
    if (!track || !track.ops.includes(ev.op as GitNetOp)) return;
    const task = this.backgroundTasks.find((t) => t.key === key);
    if (!task) return;
    if (ev.phase === "hook") {
      if (track.hookEndedAt) return;
      if (!track.hookStartedAt) {
        track.hookStartedAt = Date.now();
        track.hookEstimate = estimateFromHistory(this.loadHookHistory(track.root));
        track.timer = setInterval(() => this.tickHookProgress(key), 500);
      }
      if (ev.detail) track.hookLine = ev.detail;
      this.tickHookProgress(key);
      return;
    }
    const withHook = track.hookStartedAt > 0;
    if (withHook && !track.hookEndedAt) {
      track.hookEndedAt = Date.now();
      if (track.timer) clearInterval(track.timer);
      track.timer = null;
      this.saveHookHistory(
        track.root,
        addToHistory(this.loadHookHistory(track.root), track.hookEndedAt - track.hookStartedAt),
      );
    }
    const pct = transferPercent(ev, withHook);
    if (pct === null) return;
    // The bar never moves back: each phase starts where the previous one ended.
    task.progress = Math.max(task.progress ?? 0, pct);
    task.detail = phaseLabel(ev);
  }

  private tickHookProgress(key: string) {
    const track = this.gitNetTracks.get(key);
    const task = this.backgroundTasks.find((t) => t.key === key);
    if (!track || !task || !track.hookStartedAt || track.hookEndedAt) return;
    const p = hookProgress(Date.now() - track.hookStartedAt, track.hookEstimate, track.hookLine);
    task.progress = p.percent;
    task.detail = p.detail;
  }

  private hookHistoryKey(root: string): string {
    return `scarp.prePushHookMs:${root}`;
  }

  private loadHookHistory(root: string): number[] {
    try {
      const v = JSON.parse(localStorage.getItem(this.hookHistoryKey(root)) ?? "[]");
      return Array.isArray(v) ? v.filter((n): n is number => typeof n === "number") : [];
    } catch {
      return [];
    }
  }

  private saveHookHistory(root: string, durations: number[]) {
    try {
      localStorage.setItem(this.hookHistoryKey(root), JSON.stringify(durations));
    } catch {
      // storage full or unavailable: the next push simply has no estimate
    }
  }

  handleIndexProgress(ev: IndexProgressEvent) {
    const key = `index:${ev.workspaceRoot}`;
    const task = this.backgroundTasks.find((t) => t.key === key);
    if (!task) return;
    if (ev.total > 0) {
      const pct = Math.min(100, Math.round((ev.done / ev.total) * 100));
      task.progress = ev.finished ? 100 : pct;
      task.detail = `${ev.done} / ${ev.total} files · ${ev.symbols} symbols`;
    } else if (ev.finished) {
      task.progress = 100;
      task.detail = "Index ready";
    } else {
      task.detail = "Scanning project files...";
    }
  }

  private actOpenGitLog(): NotificationAction {
    return {
      label: "Open Git Log",
      run: () => {
        this.bottomTab = "git";
        this.bottomVisible = true;
        void this.refreshGitLog();
      },
    };
  }

  private actOpenGitConsole(): NotificationAction {
    return {
      label: "View Console",
      run: () => {
        this.bottomTab = "console";
        this.bottomVisible = true;
        void this.refreshGitConsole();
      },
    };
  }

  private actResolveConflicts(): NotificationAction {
    return {
      label: "Resolve Conflicts...",
      run: () => {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.openConflictsDialog();
      },
    };
  }

  private actUndoLastOperation(): NotificationAction {
    return { label: "Undo", run: () => void this.undoLastOperation() };
  }

  private actAbortOperation(label = "Abort"): NotificationAction {
    return {
      label,
      run: () => {
        void this.abortCurrentOperation();
      },
    };
  }

  private actOpenPush(): NotificationAction {
    return {
      label: "Push...",
      run: () => {
        void this.openPushDialog();
      },
    };
  }

  cleanErr(err: unknown): string {
    return cleanErr(err);
  }

  async init() {
    try {
      const [snap, defDir, loadedSettings, remState, curVer, panels] = await Promise.all([
        WorkspaceService.GetWorkspaces(),
        WorkspaceService.GetDefaultFolder(),
        WorkspaceService.GetSettings(),
        RemoteService.GetRemoteState().catch(() => null),
        UpdaterService.GetCurrentVersion().catch(() => "1.0.0"),
        WorkspaceService.GetProjectPanels().catch(() => null),
      ]);
      this.panels.load(panels);
      for (const [root, json] of Object.entries(panels ?? {})) {
        if (json) this.panelSaved.set(root, json);
      }
      this.appVersion = curVer || "1.0.0";
      setTimeout(() => {
        void this.checkForUpdates(true);
      }, 4500);
      if (this.updatePollTimer) clearInterval(this.updatePollTimer);
      this.updatePollTimer = setInterval(
        () => {
          void this.checkForUpdates(true);
        },
        15 * 60 * 1000,
      );
      if (this.gitSyncTimer) clearInterval(this.gitSyncTimer);
      this.gitSyncTimer = setInterval(() => {
        const p = this.activeProject;
        if (
          !p ||
          typeof document === "undefined" ||
          !shouldPollGitStatus({
            hidden: document.hidden,
            focused: document.hasFocus(),
            busy: this.isGitBusy(p),
            remote: !!p.remoteHost,
            isRepo: !!(p.info.isGitRepo || p.gitStatus?.isRepo),
          })
        )
          return;
        void this.pollGitStatusFor(p, { log: this.isTabVisible("git") });
        // Other repositories of the project: an agent commits there while Scarp is in front.
        void this.refreshRepoSummaries(p);
      }, 8_000);
      this.defaultFolder = defDir || "";
      if (loadedSettings) {
        this.applySettingsLocally(loadedSettings);
      }
      if (remState) {
        this.remoteRecentByHost = normalizeRecentMap(remState.recentByHost);
        this.applyHelperPolicies(remState.helperPolicyByHost);
      }
      if (snap) await this.syncSnapshot(snap);
      if (remState?.openProjects?.length) {
        let added = false;
        const next = [...this.projects];
        for (const sp of remState.openProjects) {
          const rootId = `ssh://${sp.host}${sp.root}`;
          if (!next.some((p) => p.info.root === rootId)) {
            const sess = createProjectSession({
              root: rootId,
              name: sp.name || sp.root.split("/").pop() || sp.host,
              isGitRepo: false,
            });
            sess.remoteHost = sp.host;
            sess.remoteRoot = sp.root;
            sess.loaded = false; // loads lazily when user clicks the tab
            next.push(sess);
            added = true;
          }
        }
        if (added) {
          this.projects = next;
          if (!this.activeProjectRoot && this.projects.length > 0) {
            this.activeProjectRoot = this.projects[0].info.root;
            await this.ensureProjectLoaded(this.projects[0]);
          }
        }
      }
    } catch (err) {
      this.log("error", `Init error: ${String(err)}`);
    }
  }

  private applySettingsLocally(cfg: AppSettings) {
    this.settings = { ...cfg };
    appLog.setEnabled(cfg.diagnosticLogging);
    this.showHidden = cfg.showHiddenFiles;
    const layout = normalizeToolLayout(cfg.toolWindowLayout);
    if (!sameLayout(layout, this.toolLayout)) {
      this.toolLayout = layout;
      this.reconcilePanes();
    }
    if (!this.toolDocksLoaded) {
      // Placement is read once; afterwards this session's state is the truth.
      this.toolDocksLoaded = true;
      for (const [id, d] of Object.entries(cfg.toolWindowDocks ?? {})) {
        if (!d || !(id in this.toolDocks)) continue;
        const dock = this.toolDocks[id as BottomTool];
        dock.mode = d.mode as DockMode;
        dock.shared = !!d.shared;
        if (d.size > 0) dock.size = d.size;
        if (d.w > 0 && d.h > 0) Object.assign(dock, { x: d.x, y: d.y, w: d.w, h: d.h });
      }
    }
    if (typeof document !== "undefined") {
      const scale = Math.min(125, Math.max(90, cfg.uiScale || 100)) / 100;
      const root = document.documentElement.style;
      root.setProperty("--editor-font-size", `${cfg.editorFontSize}px`);
      root.setProperty("--editor-font-family", cfg.editorFontFamily);
      root.setProperty("--terminal-font-size", `${cfg.terminalFontSize}px`);
      root.setProperty("--ui-scale", `${scale}`);
      root.setProperty("--ui-font-size", `${(13 * scale).toFixed(1)}px`);
      root.setProperty("--titlebar-h", `${Math.round(36 * scale)}px`);
      root.setProperty("--statusbar-h", `${Math.round(25 * scale)}px`);
      root.setProperty("--rail-w", `${Math.round(38 * scale)}px`);
      icons.selected = cfg.iconPack ?? "";
      theme.setConfig({
        mode: (cfg.themeMode as ThemeMode) || "dark",
        lightTheme: cfg.lightTheme || "default-light",
        darkTheme: cfg.darkTheme || "default-dark",
        lightColors: cfg.lightThemeColors ?? undefined,
        darkColors: cfg.darkThemeColors ?? undefined,
      });
    }
    this.configureAutoFetch();
  }

  async adjustUIScale(delta: number) {
    const curScale = this.settings.uiScale || 100;
    const nextScale = Math.min(125, Math.max(90, curScale + delta));
    const nextEditorFont = Math.min(
      24,
      Math.max(11, (this.settings.editorFontSize || 13) + (delta > 0 ? 1 : -1)),
    );
    await this.saveSettings({ uiScale: nextScale, editorFontSize: nextEditorFont });
    this.notify(`Scale ${nextScale}% · Editor ${nextEditorFont}px`);
  }

  async resetUIScale() {
    await this.saveSettings({ uiScale: 100, editorFontSize: 13 });
    this.notify("Reset UI scale to 100%");
  }

  /** When each project last fetched in the background (or its clock started), by root. */
  private lastAutoFetch = new Map<string, number>();
  /** When each project last reloaded branches, stashes and worktrees (see gitPollRefresh). */
  private lastFullGitRefresh = new Map<string, number>();

  /**
   * Background fetch, with each project's own interval (Settings → Git, per project). One
   * ticker checks every minute which projects are due; it runs only while some project has
   * auto-fetch on.
   */
  private configureAutoFetch() {
    const anyOn =
      this.settings.gitAutoFetchMinutes > 0 ||
      Object.values(this.settings.projectGit ?? {}).some((p) => (p?.autoFetchMinutes ?? 0) > 0);
    if (!anyOn) {
      if (this.autoFetchTimer) clearInterval(this.autoFetchTimer);
      this.autoFetchTimer = null;
      return;
    }
    if (this.autoFetchTimer) return;
    this.autoFetchTimer = setInterval(() => this.autoFetchTick(), 60 * 1000);
  }

  private autoFetchTick() {
    const now = Date.now();
    for (const p of this.projects) {
      const root = p.info.root;
      const minutes = this.gitFor(p).autoFetchMinutes;
      if (minutes <= 0) {
        this.lastAutoFetch.delete(root);
        continue;
      }
      if (!this.lastAutoFetch.has(root)) {
        this.lastAutoFetch.set(root, now);
        continue;
      }
      if (!fetchDue(this.lastAutoFetch.get(root), minutes, now)) continue;
      // Never stack fetches: a slow or stuck remote must not spawn a new git process every tick.
      // A project busy with its own git operation is skipped; other projects still fetch.
      if (!p.gitStatus?.isRepo || this.isGitBusy(p) || this.autoFetchInFlight.has(root)) continue;
      this.lastAutoFetch.set(root, now);
      this.autoFetchInFlight.set(root, null);
      // Background fetch never asks: a project without a chosen Git account is skipped.
      const gitDir = this.gitDirOf(p);
      void GitAccountsService.GetProjectAccount(gitDir)
        .then((pa) => {
          if (!pa.binding || !this.autoFetchInFlight.has(root)) return Promise.reject();
          const call = GitService.Fetch(gitDir);
          // Closing the project cancels the call, which kills git (see cancelAutoFetch).
          this.autoFetchInFlight.set(root, call);
          return call;
        })
        .then((out) => {
          if (!fetchUpdatedRefs(out)) return;
          // The log is only reloaded where someone can see it; switching to a project
          // reloads it there (see switchProject).
          const tasks: Promise<unknown>[] = [this.refreshGitStatusFor(p)];
          if (p === this.activeProject && this.isTabVisible("git")) {
            tasks.push(this.refreshGitLogFor(p));
          }
          return Promise.all(tasks).then(() => this.notifyIfBehind(p));
        })
        .catch(() => {})
        .finally(() => this.autoFetchInFlight.delete(root));
    }
  }

  /** The Git settings in force for a project: its own values, else those for all projects. */
  gitFor(project: ProjectSession | null | undefined): EffectiveGit {
    return effectiveGit(this.settings, project?.info.root ?? "");
  }

  /** Gives the project its own value for a Git setting, or (null) makes it follow the global one. */
  async setProjectGit<K extends ProjectGitKey>(
    root: string,
    key: K,
    value: EffectiveGit[K] | null,
  ) {
    await this.saveSettings({
      projectGit: withProjectGit(this.settings.projectGit, root, key, value),
    });
  }

  private behindTracker = new BehindTracker();

  /**
   * After a background fetch: tell when the current branch's remote, or a watched branch such
   * as main or dev, got commits this branch does not have (Settings → Git). Each count is told
   * once; it comes back only when more commits arrive.
   */
  private async notifyIfBehind(p: ProjectSession) {
    const st = p.gitStatus;
    if (!st?.isRepo || st.detached || !st.branch || p.remoteHost) return;
    const key = `${p.info.root}\0${st.branch}\0`;
    const inProject = (run: () => unknown) => async () => {
      await this.switchProject(p.info.root);
      if (this.activeProject === p) await run();
    };
    const git = this.gitFor(p);
    if (git.behindNotify && st.upstream) {
      if (this.behindTracker.isNews(`${key}${st.upstream}`, st.behind)) {
        this.pushNotification({
          type: "info",
          group: "Git",
          title: "Branch Is Behind",
          body: `'${st.upstream}' has ${plural(st.behind, "new commit")} that '${st.branch}' does not have yet (${p.info.name}).`,
          actions: [
            { label: "Update", run: () => void inProject(() => this.updateBranch())() },
            this.actOpenGitLog(),
          ],
        });
      }
    }
    const names = parseWatchedBranches(git.watchedBranches ?? "");
    if (names.length === 0) return;
    const watched = resolveWatchedRefs(names, p.gitBranches, st);
    if (watched.length === 0) return;
    let counts: { ref: string; behind: number }[];
    try {
      counts =
        (await GitService.CountBehind(
          this.gitDirOf(p),
          watched.map((w) => w.ref),
        )) ?? [];
    } catch {
      return;
    }
    // The local copy (main for origin/main) is brought up to date too when that is a
    // fast-forward, so it does not stay behind; one with commits of its own is left alone.
    const syncLocal = async (ref: string) => {
      try {
        await GitService.FastForwardLocalBranch(this.gitDirOf(p), ref);
      } catch {
        // best effort: the rebase or merge uses the remote ref either way
      }
    };
    for (const c of counts) {
      if (!this.behindTracker.isNews(`${key}${c.ref}`, c.behind)) continue;
      this.pushNotification({
        type: "info",
        group: "Git",
        title: `New Commits in '${c.ref}'`,
        body: `'${c.ref}' has ${plural(c.behind, "commit")} that '${st.branch}' does not have yet (${p.info.name}).`,
        actions: [
          {
            label: "Rebase onto It",
            run: () =>
              void inProject(async () => {
                await syncLocal(c.ref);
                await this.rebaseOnto(c.ref);
              })(),
          },
          {
            label: "Merge It",
            run: () =>
              void inProject(async () => {
                await syncLocal(c.ref);
                await this.mergeBranch(c.ref);
              })(),
          },
          this.actOpenGitLog(),
        ],
      });
    }
  }

  /** Stops a background fetch of a closing project (kills git and a hung ssh). */
  private cancelAutoFetch(root: string) {
    const call = this.autoFetchInFlight.get(root);
    this.autoFetchInFlight.delete(root);
    try {
      call?.cancel?.();
    } catch {
      // already finished
    }
  }

  private appearanceProblems = new Set<string>();

  /** Loads custom themes and icon packs; called at startup and whenever
   *  their folders change. New problems are reported once each. */
  async loadAppearance() {
    let themeList: Awaited<ReturnType<typeof AppearanceService.Themes>>;
    let packList: Awaited<ReturnType<typeof AppearanceService.IconPacks>>;
    try {
      [themeList, packList] = await Promise.all([
        AppearanceService.Themes(),
        AppearanceService.IconPacks(),
      ]);
    } catch (err) {
      this.log("error", `Loading themes and icon packs failed: ${String(err)}`);
      return;
    }
    themes.setFiles({
      themes: (themeList.themes ?? []) as unknown as ThemeFile[],
      errors: themeList.errors ?? [],
      dir: themeList.dir,
    });
    icons.setUserPacks({
      packs: (packList.packs ?? []).map((p) => ({
        ...p,
        icons: (p.icons ?? {}) as Record<string, string>,
      })),
      errors: packList.errors ?? [],
      dir: packList.dir,
    });
    theme.apply();
    const problems = [...themes.errors, ...icons.errors].map((e) => `${e.file}: ${e.message}`);
    const fresh = problems.filter((p) => !this.appearanceProblems.has(p));
    this.appearanceProblems = new Set(problems);
    if (fresh.length > 0) {
      this.pushNotification({
        type: "warning",
        title: fresh.length === 1 ? "A theme file has a problem" : "Theme files have problems",
        body:
          fresh.slice(0, 3).join("\n") +
          (fresh.length > 3 ? `\n…and ${fresh.length - 3} more` : ""),
        group: "Appearance",
        actions: [{ label: "Show in Settings", run: () => this.openSettings("appearance") }],
      });
    }
  }

  openSettings(section?: SettingsSection) {
    if (section) {
      this.settingsSection = section;
    }
    this.settingsOpen = true;
    if (this.settingsSection === "usage") {
      void this.refreshResourceUsage();
    } else if (this.settingsSection === "tools" || this.settingsSection === "projectTools") {
      void this.refreshTools();
    }
  }

  closeSettings() {
    this.settingsOpen = false;
  }

  async saveSettings(patch: Partial<AppSettings>) {
    const prevShowHidden = this.settings.showHiddenFiles;
    const prevLogLimit = this.settings.gitLogLimit;
    const prevFirstParent = this.settings.gitLogFirstParent;
    const prevCIOutside = this.settings.gitCIOutsideStatuses;
    const prevTestTools = this.settings.testTreeTools;
    const prevLineBlame = this.settings.gitCurrentLineBlame;
    try {
      // Only the changed keys: another window may have saved other settings meanwhile.
      const saved = await WorkspaceService.PatchSettings(JSON.stringify(patch), this.windowId);
      if (saved) {
        this.applySettingsLocally(saved);
        if (saved.showHiddenFiles !== prevShowHidden) {
          await this.refreshTree();
        }
        if (
          (saved.gitLogLimit !== prevLogLimit || saved.gitLogFirstParent !== prevFirstParent) &&
          this.activeProject?.gitStatus?.isRepo
        ) {
          await this.refreshGitLogFor(this.activeProject);
        }
        if (saved.testTreeTools !== prevTestTools) {
          this.testRelated = null;
          if (!saved.testTreeTools) this.testHistory = emptyHistory();
          else if (this.testTree) void this.loadTestTree();
        }
        if (saved.gitCIOutsideStatuses !== prevCIOutside && this.activeProject) {
          for (const p of this.projects) p.ciCommits = {};
          void this.refreshCIStatusFor(this.activeProject, true);
        }
        const tab = this.activeTab;
        if (
          saved.gitCurrentLineBlame &&
          !prevLineBlame &&
          this.activeProject &&
          tab &&
          !tab.isBinary
        ) {
          void this.loadBlameFor(this.activeProject, tab.relPath);
        }
      }
    } catch (err) {
      this.notify(`Save settings failed: ${String(err)}`);
    }
  }

  /** Saves and closes open scratches before their folder goes out of use. False = canceled. */
  private async closeScratchTabs(): Promise<boolean> {
    const open = this.scratchTabs("");
    if (!(await this.settleUnsavedFor(open, "Close"))) return false;
    for (const { project, tab } of open) this.dropTabFor(project, tab.id);
    return true;
  }

  async setScratchesEnabled(on: boolean) {
    if (!on && !(await this.closeScratchTabs())) return;
    await this.saveSettings({ scratchesEnabled: on });
  }

  async resetSettings() {
    if (
      !(await confirmDelete({
        title: "Reset Settings",
        message: "Reset all settings to their defaults? Your current settings will be lost.",
        confirmLabel: "Reset",
      }))
    )
      return;
    if (!(await this.closeScratchTabs())) return;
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
    void this.loadCustomLanguages(
      snap.workspaces?.map((w) => w.root).filter((r) => !r.startsWith("ssh://")) ?? [],
    );
    const existingByRoot = new Map(this.projects.map((p) => [p.info.root, p]));
    const remoteProjects = this.projects.filter(
      (p) => !!p.remoteHost || isLooseFilesRoot(p.info.root),
    );
    const activeIsRemote =
      !!this.activeProject?.remoteHost || isLooseFilesRoot(this.activeProjectRoot);
    const prevActiveRoot = this.activeProjectRoot;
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
    for (const rp of remoteProjects) {
      nextProjects.push(rp);
    }

    this.projects = nextProjects;
    this.recentProjects = snap.recent ?? [];
    if (
      activeIsRemote &&
      prevActiveRoot &&
      nextProjects.some((p) => p.info.root === prevActiveRoot)
    ) {
      this.activeProjectRoot = prevActiveRoot;
    } else {
      this.activeProjectRoot = snap.activeRoot || nextProjects[0]?.info.root || null;
    }

    const active = this.activeProject;
    const background = this.projects.filter(
      (p) => p !== active && !p.gitStatus && !p.loaded && p.info.isGitRepo,
    );
    if (active && !active.loaded) {
      // Loading it runs its full git refresh; a second one here only queued another run.
      await this.ensureProjectLoaded(active);
    } else if (active && !active.gitStatus && active.info.isGitRepo) {
      void this.refreshGitStatusFor(active);
    }
    void this.loadBackgroundGit(background);
  }

  /**
   * Projects in background tabs, at start: only what their tab and notifications use (`git
   * status`, which working tree they are), one project at a time once the project in front
   * has loaded. Branches, tags, stashes and the log load when the user switches to one
   * (ensureProjectLoaded). A full refresh of every open project at start ran about a hundred
   * git processes at once while the user was waiting to click.
   */
  private async loadBackgroundGit(projects: ProjectSession[]) {
    for (const p of projects) {
      if (!this.projects.includes(p)) continue;
      await this.gitFlights.run(p.info.root, () =>
        work.run("git-background", async () => {
          // Switched to meanwhile: its own full refresh covers it.
          if (p.loaded || p.gitStatus) return;
          if (p.gitRepos === null) await this.loadGitRepos(p);
          const dir = this.gitDirOf(p);
          try {
            const status = await GitService.GetStatus(dir);
            if (p.loaded || p.gitStatus) return;
            p.gitStatus = status;
            if (!status?.isRepo) return;
            const trees = await GitService.ListWorktrees(dir).catch(() => null);
            if (!p.loaded && trees) p.gitWorktrees = keepIfSame(p.gitWorktrees, trees);
          } catch (err) {
            this.log("error", `Git status: ${String(err)}`);
          }
        }),
      );
    }
  }

  private persistTabsFor(project: ProjectSession) {
    if (project.remoteHost || project.info.root === "__remote__") return;
    if (isLooseFilesRoot(project.info.root)) return;
    const paths = project.tabs.filter((t) => !t.remoteHost).map((t) => t.id);
    const activeTab = project.tabs.find((t) => t.id === project.activeTabId);
    const active = activeTab && !activeTab.remoteHost ? activeTab.id : "";
    const pinned = project.tabs.filter((t) => t.pinned && !t.remoteHost).map((t) => t.id);
    void WorkspaceService.SaveProjectTabs(project.info.root, paths, active, pinned).catch(() => {});
  }

  private async restoreProjectTabs(project: ProjectSession) {
    try {
      const saved = await WorkspaceService.GetProjectTabs(project.info.root);
      const paths = saved?.openPaths ?? [];
      if (paths.length === 0) return;
      const pinned = new Set(saved?.pinnedPaths ?? []);
      for (const fp of paths) {
        try {
          const scratch = this.isScratchPath(project, fp);
          const fc = await WorkspaceService.ReadFile(
            scratch ? SCRATCHES_ROOT : project.info.root,
            fp,
          );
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
                pinned: pinned.has(fc.path),
                scratch: scratch || undefined,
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

  private ensureProjectLoaded(project: ProjectSession) {
    return work.run("load-project", () => this.runEnsureProjectLoaded(project));
  }

  private async runEnsureProjectLoaded(project: ProjectSession) {
    project.loaded = true;
    if (project.remoteHost && project.remoteRoot) {
      await Promise.all([this.loadDirFor(project, project.info.root), this.refreshGitFor(project)]);
      return;
    }
    if (this.settings.gitBlameByDefault) {
      project.blameEnabled = true;
    }
    // Restored tabs may be scratches: their folder must be known first.
    if (this.settings.scratchesEnabled && !this.scratches.info) await this.scratches.load();
    await Promise.all([
      this.loadDirFor(project, project.info.root),
      this.refreshGitFor(project),
      this.restoreProjectTabs(project),
    ]);
    // Background symbol indexing so Cmd+Click and Double Shift are instant (< 2ms).
    void this.indexProjectSymbols(project);
    void this.loadProjectTools(project);
  }

  async indexProjectSymbols(project?: ProjectSession | null, quiet = false) {
    const target = project ?? this.activeProject;
    if (!target) return;
    const key = `index:${target.info.root}`;
    // Avoid duplicate parallel index tasks for the same project
    if (this.backgroundTasks.some((t) => t.key === key)) return;
    try {
      const stats = await this.runBackgroundTask(
        `Indexing ${target.info.name}...`,
        async () => {
          const st = await LSPService.IndexWorkspace(target.info.root);
          const task = this.backgroundTasks.find((t) => t.key === key);
          if (task && st) {
            task.progress = 100;
            task.detail = `${st.files} files · ${st.symbols} symbols (${st.durationMs}ms)`;
          }
          return st;
        },
        "Scanning project files...",
        { key, initialProgress: 4, lingerMs: 700 },
      );
      if (stats && !quiet) {
        this.log(
          "lsp",
          `[${target.info.name}] Indexed ${stats.files} files (${stats.symbols} symbols) in ${stats.durationMs}ms`,
        );
      }
    } catch {
      // ignore indexing errors
    }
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

  /** Opens a Recent Projects entry; when its folder is gone, offers to take it off the list. */
  async openRecentProject(root: string) {
    try {
      const ws = await WorkspaceService.OpenFolder(root);
      if (!ws) return;
      const snap = await WorkspaceService.GetWorkspaces();
      if (snap) await this.syncSnapshot(snap);
      this.log("info", `Opened project: ${ws.name}`);
      this.notify(`Opened ${ws.name}`);
    } catch (err) {
      const msg = this.cleanErr(err);
      this.log("error", `OpenFolder: ${msg}`);
      if (/no such file|not a directory|cannot find/i.test(msg)) {
        await this.removeRecentProject(root, true);
        return;
      }
      this.notify(`Could not open folder: ${msg}`);
    }
  }

  /**
   * Takes a project off the Recent Projects list (title bar menu and Welcome screen).
   * Only the list entry goes away: the folder on disk and any open tab are not touched.
   */
  async removeRecentProject(root: string, missing = false) {
    const name = root.split(/[\\/]/).filter(Boolean).pop() ?? root;
    if (
      !(await confirmDelete({
        title: missing ? "Folder Not Found" : "Remove from Recent Projects",
        message: missing
          ? `The folder of "${name}" no longer exists. Remove it from Recent Projects?`
          : `Remove "${name}" from Recent Projects?`,
        items: [root],
        detail: "The folder on disk is not touched.",
        confirmLabel: "Remove",
      }))
    )
      return;
    try {
      const snap = await WorkspaceService.RemoveRecent(root);
      if (snap) this.recentProjects = snap.recent ?? [];
    } catch (err) {
      this.notify(`Could not remove from Recent Projects: ${this.cleanErr(err)}`);
      this.log("error", `RemoveRecent: ${this.cleanErr(err)}`);
    }
  }

  async switchProject(root: string) {
    if (this.activeProjectRoot === root) return;
    await this.handleFocusLossAutoSave();
    const target = this.projects.find((p) => p.info.root === root);
    if (!target) {
      await this.openFolder(root);
      return;
    }

    this.activeProjectRoot = root;
    if (root in this.projectMarks) delete this.projectMarks[root];
    this.quickOpenVisible = false;
    if (isLooseFilesRoot(root)) return;
    if (!target.remoteHost) {
      try {
        await WorkspaceService.SwitchWorkspace(root);
      } catch (err) {
        this.log("error", `SwitchWorkspace: ${String(err)}`);
      }
    }

    if (!target.loaded) {
      await this.ensureProjectLoaded(target);
    } else if (target.remoteHost) {
      void this.refreshGitStatusFor(target);
      if (this.isTabVisible("git")) {
        void this.refreshGitLogFor(target);
      }
    } else {
      // What the project showed when the user left it stays on screen, checked against one
      // `git status`: branches, tags, worktrees and the log reload only when HEAD, a branch
      // or the upstream moved. Every switch used to rerun the whole git refresh, 20 to 40
      // calls, even when coming back to a project after ten seconds.
      const showLog = this.isTabVisible("git");
      void this.pollGitStatusFor(target, { log: showLog }).then(() => {
        if (showLog && target === this.activeProject && this.gitLogStale(target)) {
          void this.refreshGitLogFor(target);
        }
      });
    }
  }

  /** What each project's Git Log was loaded from, by root (see gitLogStale). */
  private gitLogBasis = new Map<string, { head?: string; branches: unknown; tags: unknown }>();

  /**
   * The project's Git Log was never loaded, or was loaded before its HEAD, branches or tags
   * last changed (a background fetch reloads the branches of a project in a background tab,
   * but not its log).
   */
  private gitLogStale(project: ProjectSession): boolean {
    const b = this.gitLogBasis.get(project.info.root);
    return (
      !b ||
      b.head !== project.gitStatus?.headHash ||
      b.branches !== project.gitBranches ||
      b.tags !== project.gitTags
    );
  }

  /** Open projects in tab bar order: pinned first, then the order the user dragged them into. */
  get orderedProjects(): ProjectSession[] {
    return applyTabOrder(
      this.projects,
      (p) => p.info.root,
      this.settings.projectTabOrder ?? [],
      this.settings.pinnedProjects ?? [],
    );
  }

  isProjectPinned(root: string): boolean {
    return (this.settings.pinnedProjects ?? []).includes(root);
  }

  /** Pins or unpins a project tab. A pinned project sits first and is not closed by accident. */
  togglePinProject(root: string) {
    const pinned = this.settings.pinnedProjects ?? [];
    const nextPinned = pinned.includes(root) ? pinned.filter((r) => r !== root) : [...pinned, root];
    // Keep the current visual order as the saved one, so only the pin changes.
    const order = this.orderedProjects.map((p) => p.info.root);
    void this.saveSettings({ pinnedProjects: nextPinned, projectTabOrder: order });
  }

  /** Settings key of the active repository's branch pins (its main working tree). */
  private branchPinKey(): string {
    return branchPinKey(this.gitWorktrees, this.gitStatus?.root ?? "");
  }

  /** Full ref names of the branches pinned in the active repository, in pin order. */
  get pinnedBranchRefs(): string[] {
    const key = this.branchPinKey();
    return (key && this.settings.pinnedBranches?.[key]) || [];
  }

  private savePinnedBranchRefs(key: string, refs: string[]) {
    if (!key) return;
    const all = { ...(this.settings.pinnedBranches ?? {}) };
    if (refs.length > 0) all[key] = refs;
    else delete all[key];
    void this.saveSettings({ pinnedBranches: all });
  }

  /** Pins a branch to the top of the Git Log branch list, or unpins it. */
  togglePinBranch(fullName: string) {
    this.savePinnedBranchRefs(this.branchPinKey(), togglePin(this.pinnedBranchRefs, fullName));
  }

  /** Moves a project tab to `slot` (an index among the other tabs), within its pinned/unpinned group. */
  moveProjectTab(root: string, slot: number) {
    const ids = this.orderedProjects.map((p) => p.info.root);
    const next = moveTab(ids, root, slot, (r) => this.isProjectPinned(r));
    if (next.join("\n") === ids.join("\n")) return;
    void this.saveSettings({ projectTabOrder: next });
  }

  /** Closes every unpinned project except `keepRoot` (when given), one at a time. */
  async closeUnpinnedProjects(keepRoot?: string) {
    const roots = projectsToClose(
      this.orderedProjects.map((p) => p.info.root),
      this.settings.pinnedProjects ?? [],
      keepRoot,
    );
    for (const root of roots) await this.closeProject(root);
  }

  /** Drops a closed project from the saved tab order and pins. */
  private forgetProjectTab(root: string) {
    if (this.projects.some((p) => p.info.root === root)) return; // close was cancelled or failed
    const order = this.settings.projectTabOrder ?? [];
    const pinned = this.settings.pinnedProjects ?? [];
    if (!order.includes(root) && !pinned.includes(root)) return;
    void this.saveSettings({
      projectTabOrder: order.filter((r) => r !== root),
      pinnedProjects: pinned.filter((r) => r !== root),
    });
  }

  nextProject() {
    const list = this.orderedProjects;
    if (list.length <= 1 || !this.activeProjectRoot) return;
    const idx = list.findIndex((p) => p.info.root === this.activeProjectRoot);
    const next = list[(idx + 1) % list.length];
    if (next) void this.switchProject(next.info.root);
  }

  prevProject() {
    const list = this.orderedProjects;
    if (list.length <= 1 || !this.activeProjectRoot) return;
    const idx = list.findIndex((p) => p.info.root === this.activeProjectRoot);
    const prev = list[(idx - 1 + list.length) % list.length];
    if (prev) void this.switchProject(prev.info.root);
  }

  // ---- Terminal sessions per project & stopping what runs in them ----

  registerTerminalSession(sessionId: string, projectKey: string, label: string) {
    this.terminalSessions.set(sessionId, { projectKey, label });
    // Kept in Go too: the terminal may be shown in another window when its project closes.
    void TerminalService.Tag(sessionId, projectKey, label).catch(() => undefined);
  }

  unregisterTerminalSession(sessionId: string) {
    this.terminalSessions.delete(sessionId);
  }

  private terminalKeyFor(root: string): string {
    return root || "__default__";
  }

  /** Sessions of a project (all when null), in this window and in tool windows. */
  private async sessionsFor(
    projectKey: string | null,
  ): Promise<Record<string, { projectKey: string; label: string }>> {
    const out: Record<string, { projectKey: string; label: string }> = {};
    for (const [id, meta] of this.terminalSessions) {
      if (projectKey === null || meta.projectKey === projectKey) out[id] = meta;
    }
    const tagged = (await TerminalService.TaggedSessions(projectKey ?? "").catch(() => [])) ?? [];
    for (const t of tagged) {
      out[t.id] ??= { projectKey: t.projectKey, label: t.label };
    }
    return out;
  }

  /** What is running in the terminals of a project (all projects when projectKey is null). */
  private async runningTerminalItems(
    projectKey: string | null,
  ): Promise<Array<{ projectKey: string; label: string; detail: string }>> {
    const sessions = await this.sessionsFor(projectKey);
    const ids = Object.keys(sessions);
    if (ids.length === 0) return [];
    let activity: Awaited<ReturnType<typeof TerminalService.GetSessionActivity>>;
    try {
      activity = await TerminalService.GetSessionActivity(ids);
    } catch {
      return [];
    }
    const out: Array<{ projectKey: string; label: string; detail: string }> = [];
    for (const a of activity ?? []) {
      if (!a.busy) continue;
      const meta = sessions[a.id];
      const procs = (a.processes ?? []).filter(Boolean);
      const kind =
        a.kind === "run" ? "Run configuration" : a.kind === "command" ? "Session" : "Terminal";
      out.push({
        projectKey: meta?.projectKey ?? "",
        label:
          a.kind === "shell" ? procs.join(", ") || "process" : procs[0] || meta?.label || "process",
        detail: meta?.label ? `${kind} · ${meta.label}` : kind,
      });
    }
    return out;
  }

  private askStop(opts: {
    title: string;
    message: string;
    confirmLabel: string;
    groups: Array<{ project: string; items: Array<{ label: string; detail: string }> }>;
  }): Promise<boolean> {
    this.stopPrompt?.resolve(false);
    return new Promise<boolean>((resolve) => {
      this.stopPrompt = {
        ...opts,
        resolve: (ok: boolean) => {
          this.stopPrompt = null;
          resolve(ok);
        },
      };
    });
  }

  private projectLabel(projectKey: string): string {
    const p = this.projects.find((x) => x.info.root === projectKey);
    return (
      p?.info.name ||
      (projectKey === "__default__" ? "Terminal" : projectKey.split("/").pop() || projectKey)
    );
  }

  /**
   * Before closing a project: list what runs in its terminals (and, for the active project, the
   * debugger / test run / profiler), ask to stop it, then stop it. Returns false if cancelled.
   */
  private async stopProjectProcesses(root: string): Promise<boolean> {
    const key = this.terminalKeyFor(root);
    const items = (await this.runningTerminalItems(key)).map(({ label, detail }) => ({
      label,
      detail,
    }));
    const isActive = this.activeProjectRoot === root;
    if (isActive && this.debugState !== "idle")
      items.push({ label: "Debugger", detail: "Debug session" });
    if (isActive && this.testRunning) items.push({ label: "Tests", detail: "Test run" });
    if (isActive && this.profileRunning)
      items.push({ label: "Profiler", detail: "Profiling session" });
    if (items.length > 0) {
      const ok = await this.askStop({
        title: "Stop running processes?",
        message: `Closing ${this.projectLabel(key)} stops everything that is still running in it:`,
        confirmLabel: "Stop and Close",
        groups: [{ project: this.projectLabel(key), items }],
      });
      if (!ok) return false;
    }
    const ids = Object.keys(await this.sessionsFor(key));
    if (ids.length) {
      try {
        await TerminalService.CloseSessions(ids);
      } catch (err) {
        this.log("error", `CloseSessions: ${String(err)}`);
      }
      for (const id of ids) this.terminalSessions.delete(id);
    }
    if (isActive) {
      if (this.debugState !== "idle") await this.debugStop().catch(() => undefined);
      if (this.testRunning) await this.stopTestRun().catch(() => undefined);
      if (this.profileRunning) await this.stopProfile().catch(() => undefined);
    }
    return true;
  }

  /** Quitting with unsaved tabs or processes still running (Cmd+Q, closing the window, tray Quit). */
  async confirmQuitWithRunningProcesses() {
    let ok = false;
    try {
      ok = await this.askQuit();
    } finally {
      // Also drops the restart of a just installed update: it waits for the next start.
      if (!ok) await LifecycleService.CancelQuit();
    }
    if (ok) await LifecycleService.ConfirmQuit();
  }

  /** Settles unsaved tabs and running processes with the user; false = don't quit. */
  private async askQuit(): Promise<boolean> {
    // Unsaved tabs first: saved (auto-save) or explicitly dropped by the user, or no quit.
    if (!(await this.settleUnsavedFor(this.unsavedTabs, "Quit"))) return false;
    const items = await this.runningTerminalItems(null);
    if (items.length === 0) {
      // Everything finished in the meantime (or the sessions were never registered here).
      const busy = (await TerminalService.BusySessions().catch(() => [])) ?? [];
      if (busy.length === 0) return true;
      for (const b of busy)
        items.push({ projectKey: "", label: (b.processes ?? [])[0] || "process", detail: b.cwd });
    }
    const byProject: Record<string, Array<{ label: string; detail: string }>> = {};
    for (const it of items) {
      const name = it.projectKey ? this.projectLabel(it.projectKey) : "Other";
      (byProject[name] ??= []).push({ label: it.label, detail: it.detail });
    }
    return this.askStop({
      title: "Quit Scarp?",
      message: "These processes are still running. Quitting stops all of them:",
      confirmLabel: "Stop All and Quit",
      groups: Object.entries(byProject).map(([project, list]) => ({ project, items: list })),
    });
  }

  async closeProject(root: string) {
    const proj = this.projects.find((p) => p.info.root === root);
    if (
      proj &&
      !(await this.settleUnsavedFor(
        proj.tabs.map((tab) => ({ project: proj, tab })),
        "Close",
      ))
    ) {
      return;
    }
    if (!(await this.stopProjectProcesses(root))) return;
    this.cancelAutoFetch(root);
    this.lastAutoFetch.delete(root);
    this.behindTracker.forget(`${root}\0`);
    if (proj?.remoteHost || root === "__remote__" || isLooseFilesRoot(root)) {
      const ordered = this.orderedProjects;
      const idx = ordered.findIndex((p) => p.info.root === root);
      this.projects = this.projects.filter((p) => p.info.root !== root);
      if (this.activeProjectRoot === root) {
        const rest = ordered.filter((p) => p.info.root !== root);
        const fallback = rest[Math.max(0, idx - 1)] ?? rest[0] ?? null;
        this.activeProjectRoot = fallback?.info.root ?? null;
      }
      this.persistOpenRemoteProjects();
      this.forgetProjectTab(root);
      return;
    }
    try {
      const snap = await WorkspaceService.CloseWorkspace(root);
      if (snap) await this.syncSnapshot(snap);
    } catch (err) {
      this.log("error", `CloseWorkspace: ${String(err)}`);
    }
    this.forgetProjectTab(root);
  }

  /** ⌘⇧W. A pinned project is only closed from its tab menu. */
  closeActiveProject() {
    const root = this.activeProjectRoot;
    if (!root) return;
    if (this.isProjectPinned(root)) {
      this.notify("This project is pinned. Unpin it or use Close Project in its tab menu.");
      return;
    }
    void this.closeProject(root);
  }

  async loadDir(dirPath: string) {
    if (!this.activeProject) return;
    await this.loadDirFor(this.activeProject, dirPath);
  }

  private loadDirFor(project: ProjectSession, dirPath: string) {
    return work.run("list-folder", () => this.runLoadDirFor(project, dirPath));
  }

  private async runLoadDirFor(project: ProjectSession, dirPath: string) {
    try {
      if (project.remoteHost && project.remoteRoot) {
        const remoteDir = remotePathOf(project, dirPath);
        const listing = await RemoteService.ListRemoteDir(project.remoteHost, remoteDir);
        const entries: FileEntry[] = (listing?.entries ?? [])
          .filter((e) => this.showHidden || !e.name.startsWith("."))
          .map((e) => ({
            name: e.name,
            path: `ssh://${project.remoteHost}${e.path}`,
            relPath: remoteRelPathOf(project, e.path),
            isDir: e.isDir,
            size: e.size,
            modTime: 0,
          }));
        project.treeMap = {
          ...project.treeMap,
          [dirPath]: entries,
        };
        return;
      }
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
      this.unwatchDirs(project, [dirPath]);
    } else {
      project.expandedDirs = { ...project.expandedDirs, [dirPath]: true };
      await this.loadDirFor(project, dirPath);
    }
  }

  /**
   * Expands the Project tree down to the open file and selects it. Returns the file's path, or
   * null when there is no open file or it lies outside the project.
   */
  async revealActiveFileInTree(): Promise<string | null> {
    const project = this.activeProject;
    const tab = this.activeTab;
    if (!project || !tab || tab.diffTab) return null;
    if (tab.scratch) {
      await this.scratches.reveal(tab.id);
      return tab.id;
    }
    const dirs = foldersToReveal(project.info.root, tab.id);
    if (!dirs) return null;
    const closed = dirs.filter((d) => !project.expandedDirs[d]);
    if (closed.length > 0) {
      const next = { ...project.expandedDirs };
      for (const d of closed) next[d] = true;
      project.expandedDirs = next;
      await Promise.all(closed.map((d) => this.loadDirFor(project, d)));
    }
    project.selectedTreePath = tab.id;
    return tab.id;
  }

  collapseAll() {
    const project = this.activeProject;
    if (!project) return;
    const closed = Object.keys(project.expandedDirs).filter((d) => d !== project.info.root);
    project.expandedDirs = { [project.info.root]: true };
    this.unwatchDirs(project, closed);
  }

  /** Collapsed folders stop being watched; expanding one lists, and so watches, it again. */
  private unwatchDirs(project: ProjectSession, dirs: string[]) {
    if (project.remoteHost) return;
    for (const d of dirs) {
      if (d === project.info.root) continue;
      void WorkspaceService.UnwatchDir(project.info.root, d).catch(() => undefined);
    }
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

  openFile(filePath: string) {
    return work.run("open-file", () => this.runOpenFile(filePath));
  }

  private async runOpenFile(filePath: string) {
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
      if (this.wantsBlame(project)) void this.loadBlameFor(project, existing.relPath);
      if (!existing.isBinary && !existing.remoteHost) {
        void this.syncLSPForTab(project, existing);
        void this.loadGutterFor(project, existing.relPath);
      }
      this.persistTabsFor(project);
      return;
    }

    const scratch = this.isScratchPath(project, filePath);
    if (project.remoteHost && project.remoteRoot && !scratch) {
      const remotePath = remotePathOf(project, filePath);
      try {
        const fc = await this.runBackgroundTask(
          `Opening ${remotePath.split("/").pop() || remotePath}...`,
          () => RemoteService.ReadRemoteFile(project.remoteHost!, remotePath),
          `ssh://${project.remoteHost}`,
        );
        if (!fc) return;
        const tabId = `ssh://${project.remoteHost}${fc.path}`;
        const rel = remoteRelPathOf(project, fc.path);
        const newTab: OpenTab = {
          id: tabId,
          name: fc.name,
          relPath: rel || fc.path,
          content: fc.content,
          savedContent: fc.content,
          language: inferLanguageFromName(fc.name),
          isBinary: fc.isBinary,
          dirty: false,
          version: 1,
          docRev: 1,
          externalChange: false,
          size: fc.size,
          remoteHost: project.remoteHost,
          remotePath: fc.path,
          remoteContentSha: fc.contentSha || "",
        };
        project.tabs = [...project.tabs, newTab];
        project.activeTabId = newTab.id;
        project.selectedTreePath = tabId;
        this.recordRecentFile(project, {
          name: newTab.name,
          path: newTab.id,
          relPath: newTab.relPath,
        });
        this.log("fs", `[ssh:${project.remoteHost}] Opened ${newTab.relPath}`);
        if (this.helperStatuses[project.remoteHost]?.state === "running") {
          void this.syncLSPForTab(project, newTab);
        }
      } catch (err) {
        this.notify(`Cannot open remote file: ${this.cleanErr(err)}`);
        this.log("error", `ReadRemoteFile(${remotePath}): ${this.cleanErr(err)}`);
      }
      return;
    }

    try {
      const fc = await WorkspaceService.ReadFile(
        scratch ? SCRATCHES_ROOT : project.info.root,
        filePath,
      );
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
        scratch: scratch || undefined,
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
        if (this.wantsBlame(project)) void this.loadBlameFor(project, tab.relPath);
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

  // ================= .editorconfig =================

  async loadEditorConfig(tabId: string, force = false) {
    if (!tabId || tabId.includes("://") || (!force && this.editorConfigs[tabId])) return;
    const project = this.projects.find((p) => tabId.startsWith(p.info.root + "/"));
    if (!project || project.remoteHost) return;
    try {
      const cfg = await WorkspaceService.ResolveEditorConfig(project.info.root, tabId);
      if (cfg) this.editorConfigs = { ...this.editorConfigs, [tabId]: cfg };
    } catch {
      /* no .editorconfig support for this path */
    }
  }

  /** Indentation for a file: .editorconfig first, then the global editor settings. */
  effectiveIndent(tabId: string): { tabSize: number; indentSize: number; insertSpaces: boolean } {
    const ec = this.editorConfigs[tabId];
    const globalSize = this.settings.tabSize || 2;
    const insertSpaces = ec?.indentStyle ? ec.indentStyle === "space" : this.settings.insertSpaces;
    const indentSize = ec?.indentSize || globalSize;
    const tabSize = ec?.tabWidth || (ec?.indentStyle === "tab" ? ec?.indentSize : 0) || globalSize;
    return { tabSize, indentSize, insertSpaces };
  }

  // ================= Workspace Trust =================

  async refreshTrust(root?: string) {
    try {
      this.trustedRoots = (await TrustService.ListTrusted()) ?? [];
      const roots = root ? [root] : this.projects.map((p) => p.info.root);
      const next = { ...this.trustByRoot };
      for (const r of roots) next[r] = await TrustService.IsTrusted(r);
      this.trustByRoot = next;
    } catch {
      /* trust service unavailable: keep previous state */
    }
  }

  isProjectTrusted(root: string): boolean {
    return !!this.trustByRoot[root];
  }

  async setProjectTrust(root: string, trusted: boolean) {
    try {
      await TrustService.SetTrusted(root, trusted);
      this.trustByRoot = {};
      await this.refreshTrust();
      this.notify(trusted ? `Trusted ${root}` : `Restricted Mode enabled for ${root}`);
    } catch (err) {
      this.notify(`Could not update trust: ${String(err)}`);
    }
  }

  /**
   * Resolves true when the project is trusted; otherwise asks the user (Trust / Cancel).
   * Used before anything that executes project code: tests, debug, profiling, checks, Run Configurations.
   */
  async ensureProjectTrusted(root: string, action: string): Promise<boolean> {
    if (!root) return false;
    if (this.trustByRoot[root] === undefined) await this.refreshTrust(root);
    if (this.trustByRoot[root]) return true;
    const ok = await new Promise<boolean>((resolve) => {
      this.trustPrompt = { root, action, resolve };
    });
    this.trustPrompt = null;
    if (ok) await this.setProjectTrust(root, true);
    return ok;
  }

  /**
   * Called before a commit, push, pull or fetch. Scarp alone decides who commits and pushes: a
   * project without a Git account always asks once (the choice is pinned to the project), and
   * with no accounts at all the user is sent to add one. Resolves false when nothing was chosen.
   */
  async ensureGitAccount(project: ProjectSession, repoDir = ""): Promise<boolean> {
    if (project.remoteHost) return true;
    const root = repoDir || this.gitDirOf(project);
    let plan;
    try {
      plan = await GitAccountsService.PrepareNetwork(root);
    } catch {
      return true;
    }
    if (!plan.needsChoice) return true;
    const choice = await new Promise<string | null>((resolve) => {
      this.gitAccountPrompt = {
        projectName: project.info.name,
        remoteHost: plan.remoteHost,
        candidates: plan.candidates ?? [],
        resolve,
      };
    });
    this.gitAccountPrompt = null;
    if (choice === null) return false;
    if (choice === GIT_ACCOUNT_ADD) {
      this.openSettings("git");
      this.gitAccountAddRequest++;
      return false;
    }
    try {
      await GitAccountsService.SetProjectAccount(root, choice);
      this.gitAccountsVersion++;
    } catch (err) {
      this.notify(`Could not set the Git account: ${this.cleanErr(err)}`);
      return false;
    }
    return true;
  }

  // ================= Run Configurations =================

  /** Loads a project's configurations; each answer goes to its own project, however late. */
  async loadRunConfigs(root?: string) {
    const r = root ?? this.activeProject?.info.root ?? "";
    if (!r || this.projects.find((p) => p.info.root === r)?.remoteHost) return;
    try {
      this.runConfigsByRoot[r] = (await RunConfigService.List(r)) ?? [];
    } catch (err) {
      this.notify(`Run configurations: ${String(err)}`);
    }
  }

  /** Loads the configurations of open projects that have not been loaded yet. */
  loadMissingRunConfigs() {
    for (const p of this.projects) {
      if (!p.remoteHost && !(p.info.root in this.runConfigsByRoot)) {
        void this.loadRunConfigs(p.info.root);
      }
    }
  }

  /** Writes a project's configurations (the dialog passes the project it was opened for). */
  async saveRunConfigs(configs: RunConfig[], root?: string): Promise<boolean> {
    const r = root ?? this.activeProject?.info.root;
    if (!r) return false;
    // Taking configurations out of .scarp/run.json removes them from the team's copy (and the
    // file itself when nothing shared is left): ask first.
    const before = this.runConfigsByRoot[r] ?? [];
    const keptShared = new Set(configs.filter((c) => c.shared).map((c) => c.id));
    const unshared = before.filter((c) => c.shared && !keptShared.has(c.id));
    if (unshared.length > 0) {
      const ok = await confirmDelete({
        title: "Remove from .scarp/run.json",
        message:
          "These configurations will be removed from the project's .scarp/run.json. Ones you kept are stored by Scarp on this computer only; teammates lose them once you commit.",
        items: unshared.map((c) => c.name),
        detail: keptShared.size === 0 ? "The file .scarp/run.json will be deleted." : undefined,
        confirmLabel: "Remove",
      });
      if (!ok) return false;
    }
    try {
      await RunConfigService.Save(r, configs);
      await this.loadRunConfigs(r);
      return true;
    } catch (err) {
      this.notify(`Could not save run configurations: ${String(err)}`);
      return false;
    }
  }

  /**
   * Runs a configuration of `root` (default: the title bar's pick). A configuration of another
   * open project runs in that project: its tab is shown first, so is its output.
   */
  async runConfiguration(id?: string, root?: string) {
    if (!id) {
      const pick = this.selectedRun;
      if (pick) {
        id = pick.id;
        root = pick.root;
      }
    }
    if (root && root !== this.activeProject?.info.root) {
      if (!this.projects.some((p) => p.info.root === root)) return;
      await this.switchProject(root);
      if (this.activeProject?.info.root !== root) return;
    }
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Run Configurations are available for local projects");
      return;
    }
    if (!(project.info.root in this.runConfigsByRoot)) await this.loadRunConfigs(project.info.root);
    const cfgId = id || this.runConfigs[0]?.id;
    if (!cfgId) {
      this.runConfigModalOpen = true;
      return;
    }
    if (!(await this.ensureProjectTrusted(project.info.root, "run this configuration"))) return;
    try {
      const resolved = await RunConfigService.Resolve(project.info.root, cfgId);
      if (!resolved) return;
      await this.saveAllDirtyTabs(true);
      this.selectedRunConfigId = cfgId;
      const key = `${project.info.root}\u0000${cfgId}`;
      const env = Object.fromEntries(
        Object.entries(resolved.env ?? {}).map(([k, v]) => [k, v ?? ""]),
      );
      const existing = this.runSessions.find((r) => r.key === key);
      if (existing) {
        // Same config again: restart it in its own tab with the current settings.
        Object.assign(existing, {
          name: resolved.name,
          cwd: resolved.cwd,
          command: resolved.command,
          env,
          seq: existing.seq + 1,
          running: true,
          exitCode: null,
          hint: null,
          portBlocker: null,
          outputSessionId: null, // a new process, not the old output
        });
      } else {
        this.runSessions.push({
          key,
          configId: cfgId,
          projectRoot: project.info.root,
          name: resolved.name,
          cwd: resolved.cwd,
          command: resolved.command,
          env,
          seq: 1,
          running: true,
          exitCode: null,
          hint: null,
          sessionId: null,
          outputSessionId: null,
          portBlocker: null,
        });
      }
      this.activeRunKey = key;
      this.bottomTab = "run";
      this.bottomVisible = true;
    } catch (err) {
      this.notify(`Run failed: ${String(err)}`);
    }
  }

  /** Looks at the end of a failed run's output for a cause Scarp knows how to explain. */
  async explainRunFailure(key: string, output: string) {
    const r = this.runSessions.find((x) => x.key === key);
    if (!r) return;
    const seq = r.seq;
    try {
      const hint = await RunConfigService.ExplainFailure(r.projectRoot, r.configId, output);
      if (r.seq !== seq || r.running) return;
      r.hint = hint ?? null;
      r.portBlocker = null;
      if (hint?.action === "port-in-use" && hint.port) {
        const blocker = await PortsService.ListenerOnPort(hint.port);
        if (r.seq === seq && !r.running) r.portBlocker = blocker ?? null;
      }
    } catch {
      // A hint is a nicety: never let it get in the way of the output.
    }
  }

  /** Run tabs register how to stop them, so the Ports tool window can stop a run by its key. */
  private runStoppers = new Map<string, () => Promise<void>>();

  registerRunStopper(key: string, stop: (() => Promise<void>) | null) {
    if (stop) this.runStoppers.set(key, stop);
    else this.runStoppers.delete(key);
  }

  /** Stops a run configuration the way its Stop button does (the tab keeps its output). */
  async stopRunSession(key: string) {
    const stop = this.runStoppers.get(key);
    if (stop) {
      await stop();
      return;
    }
    // Run is in its own window: its pane stops the process there.
    if (!this.isToolWindow && this.toolDocks.run.mode === "window") {
      await ToolWindowService.Send("run", JSON.stringify({ stopRun: key })).catch(() => undefined);
    }
  }

  /** A Run pane started the process of run `seq` (the pane may be in another window). */
  runStarted(key: string, seq: number, sessionId: string) {
    const r = this.runSessions.find((x) => x.key === key);
    if (r) applyRunStart(r, seq, sessionId);
  }

  /** A Run pane saw the process of run `seq` end. Repeats (a pane shown again) change nothing. */
  runExited(key: string, seq: number, code: number, output: string) {
    const r = this.runSessions.find((x) => x.key === key);
    if (!r) return;
    const wasRunning = r.running && r.seq === seq;
    if (applyRunExit(r, seq, code, output)) void this.explainRunFailure(r.key, output);
    if (wasRunning && !this.isToolWindow) {
      const mark = runFinishMark(r.projectRoot, this.activeProjectRoot, r.name, code);
      if (mark) this.projectMarks[r.projectRoot] = mark;
    }
  }

  selectRunSession(key: string) {
    this.activeRunKey = key;
  }

  dismissRunHint(key: string) {
    const r = this.runSessions.find((x) => x.key === key);
    if (r) r.hint = null;
  }

  openRunConfigs() {
    this.runConfigModalOpen = true;
  }

  /** The run session whose terminal session is sessionId. */
  runSessionBySessionId(sessionId: string): RunSession | null {
    return this.runSessions.find((r) => r.sessionId === sessionId) ?? null;
  }

  /** Shows a run configuration's tab in the Run tool window. */
  showRunSession(key: string) {
    this.activeRunKey = key;
    this.showBottomTab("run");
  }

  /** Ports tool window: the port to highlight when it opens (from a "port in use" hint). */
  portsFocus = $state<{ port: number; seq: number } | null>(null);

  showPortsPanel(port?: number) {
    if (port) this.portsFocus = { port, seq: (this.portsFocus?.seq ?? 0) + 1 };
    this.showBottomTab("ports");
  }

  /** Docker tool window: the container to select when it opens (from the Ports tool window). */
  dockerFocus = $state<{ name: string; seq: number } | null>(null);

  showDockerContainer(name: string) {
    this.dockerFocus = { name, seq: (this.dockerFocus?.seq ?? 0) + 1 };
    this.openDockerPanel("");
  }

  editRunConfig(id: string) {
    this.selectedRunConfigId = id;
    this.runConfigDraft = null;
    this.runConfigModalOpen = true;
  }

  /** Opens configuration id rewritten as a Python configuration, for review before saving. */
  async convertRunConfigToPython(id: string) {
    const root = this.activeProject?.info.root;
    if (!root) return;
    try {
      const [converted, ok] = await RunConfigService.ConvertToPython(root, id);
      this.selectedRunConfigId = id;
      this.runConfigDraft = ok && converted ? converted : null;
      if (!ok) {
        this.notify(
          "This command does more than start Python. Change it to a Python configuration by hand.",
        );
      }
      this.runConfigModalOpen = true;
    } catch (err) {
      this.notify(`Could not convert the configuration: ${String(err)}`);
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
      const syms = await LSPService.DocumentSymbols(
        this.rootOfTab(project, tab),
        tab.language,
        tab.id,
      );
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
    if (!project || this.isActiveScratch(filePath)) return;
    try {
      const refs = await LSPService.FindReferences(
        project.info.root,
        language,
        filePath,
        line0,
        char0,
      );
      if (!refs || refs.length === 0) {
        this.notify("No usages found");
        return;
      }
      this.recordNavLocation(filePath, line0 + 1, char0 + 1);
      this.navOverlay = { kind: "references", title: "Usages", refs };
    } catch (err) {
      this.notify(`Find Usages failed: ${String(err)}`);
    }
  }

  openRenameSymbol(
    filePath: string,
    language: string,
    line0: number,
    char0: number,
    initialName = "",
  ) {
    const project = this.activeProject;
    if (!project || this.isActiveScratch(filePath)) return;
    if (!project.lspStatuses[language]?.running) {
      this.notify(
        `Start LSP server for ${language} to use Rename Symbol (see Settings -> Terminal & LSP)`,
      );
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
        newName,
      );
      if (res) {
        for (const fp of res.filesChanged ?? []) {
          const tab = project.tabs.find((t) => t.id === fp);
          if (tab) await this.reloadTabFor(project, tab.id);
        }
        this.scheduleGitRefresh(project);
        this.notify(
          `Renamed ${res.editsCount} occurrence(s) in ${(res.filesChanged ?? []).length} file(s)`,
        );
      }
    } catch (err) {
      this.notify(`Rename failed: ${String(err)}`);
    }
  }

  /** Opens a file named by its git (repository-relative) path, e.g. from a diff. */
  async openGitFile(gitRel: string) {
    const project = this.activeProject;
    if (!project) return;
    if (project.remoteHost && project.remoteRoot) {
      const path = absFromGitPath(project.remoteRoot, project.gitStatus?.root, gitRel);
      await this.openRemoteFile(project.remoteHost, path);
      return;
    }
    await this.openFile(this.absOfGitPath(project, gitRel));
  }

  /** Opens a diff tab's file for editing. */
  async openDiffFile(diff: ActiveDiffTab) {
    // Local History diffs use project paths; working tree and commit diffs use git paths.
    if (diff.kind === "local") await this.openRelFile(diff.relPath);
    else await this.openGitFile(diff.relPath);
  }

  /** Opens the diff of a commit from the file history (project path -> git path). */
  async openFileHistoryCommit(hash: string) {
    const project = this.activeProject;
    if (!project?.fileHistoryPath) return;
    await this.openCommitDiff(hash, this.gitPathOf(project, project.fileHistoryPath));
  }

  async openRelFile(relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    if (project.remoteHost && project.remoteRoot) {
      const base = project.remoteRoot.replace(/\/$/, "");
      await this.openRemoteFile(project.remoteHost, `${base}/${relPath}`);
      return;
    }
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
    // Do not send remote SSH files to local LSP or auto-save live remote server files mid-typing.
    if (tab.remoteHost) return;
    this.scheduleLSPDidChange(project, tab);
    if (this.settings.autoSaveOnIdle && tab.dirty) {
      if (this.autoSaveTimer) clearTimeout(this.autoSaveTimer);
      const delayMs = Math.max(1, this.settings.autoSaveIdleSeconds || 2) * 1000;
      this.autoSaveTimer = setTimeout(() => {
        void this.saveAllDirtyTabs(true);
      }, delayMs);
    }
  }

  async handleFocusLossAutoSave() {
    if (!this.settings.autoSaveOnFocusChange) return;
    await this.saveAllDirtyTabs(true);
  }

  async ensureSavedBeforeGit() {
    if (!this.settings.autoSaveBeforeGit) return;
    await this.saveAllDirtyTabs(true);
  }

  async saveAllDirtyTabs(silent = true) {
    let count = 0;
    for (const p of this.projects) {
      for (const tab of p.tabs) {
        if (tab.dirty && !tab.isBinary) {
          // Auto-save skips SSH files and files changed on disk meanwhile (see canAutoSave).
          if (silent && !canAutoSave(tab)) continue;
          if (await this.saveTab(p, tab.id, silent)) count++;
        }
      }
    }
    if (!silent && count > 0) {
      this.notify(`Saved ${count} file${count === 1 ? "" : "s"}`);
    }
  }

  async saveActiveTab() {
    const project = this.activeProject;
    if (!project || !project.activeTabId) return;
    await this.saveTab(project, project.activeTabId, false);
  }

  async formatActiveTab() {
    const project = this.activeProject;
    const tab = this.activeTab;
    if (!project || !tab || tab.isBinary) return;
    try {
      const res = await WorkspaceService.FormatContent(
        this.rootOfTab(project, tab),
        tab.id,
        tab.language,
        tab.content,
      );
      if (!res) return;
      if (res.changed) {
        tab.content = res.content;
        tab.dirty = tab.content !== tab.savedContent;
        tab.version += 1;
        tab.docRev += 1;
        this.notify(`Formatted ${tab.name} (${res.formatter})`);
      } else {
        this.notify(`Already formatted (${res.formatter})`);
      }
    } catch (err) {
      this.pushNotification({
        type: "warning",
        title: "Format File",
        body: this.cleanErr(err),
        group: "Editor",
      });
    }
  }

  /** Writes a tab to disk. Resolves true when it was saved. */
  private async saveTab(project: ProjectSession, tabId: string, silent = false): Promise<boolean> {
    const tab = project.tabs.find((t) => t.id === tabId);
    if (!tab || tab.isBinary) return false;
    // An automatic save never overwrites a file that changed on disk while the tab had edits:
    // the Reload / Overwrite banner (or an explicit save) decides.
    if (silent && tab.externalChange && !tab.remoteHost) return false;

    let toWrite = tab.content;
    // Never mutate editor buffer mid-typing during silent auto-save (keeps cursor & focus 100% stable!)
    if (!silent) {
      let modified = toWrite;
      const ec = this.editorConfigs[tabId];
      const trim = ec?.trimTrailingWhitespace ?? this.settings.trimTrailingWhitespace;
      const finalNewline = ec?.insertFinalNewline ?? this.settings.ensureFinalNewline;
      if (trim) {
        modified = modified.replace(/[ \t]+$/gm, "");
      }
      if (finalNewline && modified.length > 0 && !modified.endsWith("\n")) {
        modified = modified + "\n";
      }
      if (ec?.endOfLine === "crlf") {
        modified = modified.replace(/\r?\n/g, "\r\n");
      }
      if (modified !== toWrite) {
        toWrite = modified;
        tab.content = modified;
        tab.version += 1;
      }
    }

    try {
      // Handle ~/.ssh/config tab
      if (tab.remoteHost === "__ssh_config__") {
        await RemoteService.WriteSSHConfig(toWrite);
        tab.savedContent = toWrite;
        tab.dirty = tab.content !== tab.savedContent;
        tab.externalChange = false;
        tab.size = toWrite.length;
        if (!silent) {
          this.log("save", "Saved ~/.ssh/config");
          this.pushNotification({
            type: "success",
            title: "SSH Config Saved",
            body: "Updated ~/.ssh/config and reloaded host list.",
            group: "Remote SSH",
          });
        }
        await this.refreshSSHHosts();
        return true;
      }

      // Handle remote SSH file tab
      if (tab.remoteHost && tab.remotePath) {
        const host = tab.remoteHost;
        const rpath = tab.remotePath;
        try {
          const saved = await this.runBackgroundTask(
            `Uploading ${tab.name} to ${host}...`,
            () =>
              RemoteService.WriteRemoteFileChecked(
                host,
                rpath,
                toWrite,
                tab.remoteContentSha || "",
              ),
            rpath,
          );
          if (!saved) return false;
          tab.savedContent = saved.content;
          tab.remoteContentSha = saved.contentSha || "";
          tab.dirty = tab.content !== tab.savedContent;
          tab.externalChange = false;
          tab.size = saved.size;
          if (saved.warning) {
            this.pushNotification({
              type: "warning",
              title: `Saved ${tab.name} (in place)`,
              body: saved.warning,
              group: "Remote SSH",
            });
          } else if (!silent) {
            this.log("save", `[ssh:${host}] Saved ${rpath}`);
            this.notify(`Saved [${host}] ${tab.name}`);
          }
          if (this.helperStatuses[host]?.state === "running") {
            void LSPService.DidSave(project.info.root, tab.language, tab.id);
            this.scheduleTestTreeReload(project.info.root, tab.relPath);
          }
        } catch (saveErr) {
          const msg = this.cleanErr(saveErr);
          if (msg.toLowerCase().includes("conflict")) {
            tab.externalChange = true;
            this.pushNotification({
              type: "warning",
              title: `File Changed on ${host}`,
              body: `${tab.name} was modified on the server since you opened it. Reload or overwrite?`,
              group: "Remote SSH",
              sticky: true,
              actions: [
                {
                  label: "Reload from Server",
                  run: () => void this.reloadTab(tab.id),
                },
                {
                  label: "Overwrite Server File",
                  run: () => {
                    tab.remoteContentSha = "";
                    void this.saveTab(project, tab.id);
                  },
                },
              ],
            });
            return false;
          }
          throw saveErr;
        }
        return true;
      }

      const saved = await WorkspaceService.WriteFile(this.rootOfTab(project, tab), tab.id, toWrite);
      if (!saved) return false;
      tab.savedContent = saved.content;
      tab.dirty = tab.content !== tab.savedContent;
      tab.externalChange = false;
      tab.size = saved.size;
      if (!silent) {
        this.log("save", `[${project.info.name}] Saved ${tab.relPath}`);
        this.notify(`Saved ${tab.name}`);
      }
      if (tab.scratch) {
        this.shareSavedScratch(tab);
        if (project.fileHistoryPath === tab.relPath) {
          void this.loadLocalHistoryFor(project, tab.relPath);
        }
        return true;
      }
      // The Files tab has no project: no Git, language server or index to tell.
      if (isLooseFilesRoot(project.info.root)) return true;
      this.scheduleGitRefresh(project);
      void this.loadGutterFor(project, tab.relPath);
      if (this.wantsBlame(project)) void this.loadBlameFor(project, tab.relPath);
      if (project.fileHistoryPath === tab.relPath) {
        void this.loadLocalHistoryFor(project, tab.relPath);
      }
      void LSPService.DidSave(project.info.root, tab.language, tab.id);
      if (tab.relPath === ".scarp/lsp.json") void LSPService.ReloadProject(project.info.root);
      void LSPService.UpdateFileIndex(project.info.root, tab.id);
      return true;
    } catch (err) {
      if (!silent) {
        this.notify(`Save failed: ${String(err)}`);
      }
      this.log("error", `WriteFile(${tab.relPath}): ${String(err)}`);
      return false;
    }
  }

  async reloadTab(tabId: string) {
    const project = this.activeProject;
    if (!project) return;
    await this.reloadTabFor(project, tabId);
  }

  private async reloadTabFor(project: ProjectSession, tabId: string) {
    const tab = project.tabs.find((t) => t.id === tabId);
    // A diff tab is no file ("diff:working:unstaged:<path>"): reading it as one failed with an
    // error per tab after every checkout or pull. Its diff is refreshed with the git status.
    if (!tab || tab.diffTab) return;
    try {
      if (tab.remoteHost === "__ssh_config__") {
        const content = await RemoteService.ReadSSHConfig();
        tab.content = content;
        tab.savedContent = content;
        tab.dirty = false;
        tab.externalChange = false;
        tab.size = content.length;
        tab.version += 1;
        tab.docRev += 1;
        return;
      }
      if (tab.remoteHost && tab.remotePath) {
        const fc = await RemoteService.ReadRemoteFile(tab.remoteHost, tab.remotePath);
        if (!fc) return;
        tab.content = fc.content;
        tab.savedContent = fc.content;
        tab.remoteContentSha = fc.contentSha || "";
        tab.dirty = false;
        tab.externalChange = false;
        tab.size = fc.size;
        tab.version += 1;
        tab.docRev += 1;
        return;
      }
      const fc = await WorkspaceService.ReadFile(this.rootOfTab(project, tab), tab.id);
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
    const target = project.tabs.find((t) => t.id === id);
    if (target?.diffTab) {
      void this.openDiffFile(target.diffTab);
      return;
    }
    if (project.splitTabId === id && !tabId) {
      project.splitTabId = null;
      return;
    }
    project.splitTabId = id;
    if (target && !target.isBinary) {
      void this.loadGutterFor(project, target.relPath);
    }
  }

  closeSplit() {
    if (this.activeProject) this.activeProject.splitTabId = null;
  }

  closeTab(tabId: string) {
    const project = this.activeProject;
    if (!project) return;
    void this.closeTabsFor(project, [tabId]);
  }

  /** Every editor tab with unsaved changes, in all projects (the quit guard counts them). */
  get unsavedTabs(): Array<{ project: ProjectSession; tab: OpenTab }> {
    return this.projects.flatMap((project) =>
      project.tabs.filter((t) => t.dirty && !t.isBinary).map((tab) => ({ project, tab })),
    );
  }

  /**
   * Asks before unsaved edits in `tabs` are dropped. With auto-save on, local tabs are saved
   * first; SSH tabs, failed saves and files changed on disk are listed. True = go on.
   */
  private async settleUnsavedFor(
    items: Array<{ project: ProjectSession; tab: OpenTab }>,
    action: "Close" | "Quit" | "Update",
  ): Promise<boolean> {
    const projectOf = new Map(items.map((i) => [i.tab, i.project]));
    return settleUnsavedTabs(
      items.map((i) => i.tab),
      {
        autoSave: this.settings.autoSaveOnFocusChange,
        save: (t) => this.saveTab(projectOf.get(t)!, t.id, true),
        confirmDiscard: (left) =>
          confirmDelete({
            title: "Unsaved Changes",
            message: `${plural(left.length, "file")} ${left.length === 1 ? "has" : "have"} unsaved changes. ${action} without saving them? The changes are lost.`,
            items: left.map((t) =>
              t.remoteHost === "__ssh_config__"
                ? "~/.ssh/config"
                : t.remoteHost
                  ? `[${t.remoteHost}] ${t.remotePath ?? t.relPath}`
                  : t.relPath,
            ),
            detail: left.some((t) => t.externalChange)
              ? "Some of these files also changed on disk since you started editing."
              : keys("Cancel, then save with ⌘S to keep them."),
            confirmLabel: `${action} Without Saving`,
          }),
      },
    );
  }

  /** Closes tabs the user asked to close; unsaved edits are saved or the user is asked first. */
  private async closeTabsFor(project: ProjectSession, tabIds: string[]): Promise<boolean> {
    const tabs = project.tabs.filter((t) => tabIds.includes(t.id));
    if (
      !(await this.settleUnsavedFor(
        tabs.map((tab) => ({ project, tab })),
        "Close",
      ))
    ) {
      return false;
    }
    for (const id of tabIds) this.dropTabFor(project, id);
    return true;
  }

  /** Removes a tab without saving it (its file is gone, or it is a diff/view tab). */
  private dropTabFor(project: ProjectSession, tabId: string) {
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

  /** Pins or unpins a tab. Pinned tabs are kept in front of the others. */
  togglePinTab(tabId: string) {
    const project = this.activeProject;
    if (!project) return;
    const tabs = project.tabs.map((t) => (t.id === tabId ? { ...t, pinned: !t.pinned } : t));
    project.tabs = [...tabs.filter((t) => t.pinned), ...tabs.filter((t) => !t.pinned)];
    this.persistTabsFor(project);
  }

  /** Moves a file tab to `slot` (an index among the other tabs), within its pinned/unpinned group. */
  moveTab(tabId: string, slot: number) {
    const project = this.activeProject;
    if (!project) return;
    const pinned = new Set(project.tabs.filter((t) => t.pinned).map((t) => t.id));
    const ids = project.tabs.map((t) => t.id);
    const next = moveTab(ids, tabId, slot, (id) => pinned.has(id));
    if (next.join("\n") === ids.join("\n")) return;
    const byId = new Map(project.tabs.map((t) => [t.id, t]));
    project.tabs = next.map((id) => byId.get(id)!);
    this.persistTabsFor(project);
  }

  /** Closes every unpinned tab except `keepTabId` (when given). */
  closeUnpinnedTabs(keepTabId?: string) {
    const project = this.activeProject;
    if (!project) return;
    const ids = project.tabs.filter((t) => !t.pinned && t.id !== keepTabId).map((t) => t.id);
    void this.closeTabsFor(project, ids);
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
    const active = project.tabs.find((t) => t.id === project.activeTabId);
    if (active?.pinned) {
      this.notify("This tab is pinned. Unpin it or use Close Tab in its menu.");
      return;
    }
    if (active) void this.closeTabsFor(project, [active.id]);
  }

  startInlineCreate(kind: "file" | "dir", parentDir?: string) {
    const project = this.activeProject;
    if (!project) return;
    let targetDir = parentDir || project.info.root;
    if (!parentDir && project.selectedTreePath) {
      if (
        project.treeMap[project.selectedTreePath] ||
        project.selectedTreePath === project.info.root
      ) {
        targetDir = project.selectedTreePath;
      } else {
        targetDir = parentDirOf(project.selectedTreePath);
      }
    }
    this.sidebarTool = "files";
    this.sidebarVisible = true;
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

    if (project.remoteHost && project.remoteRoot) {
      const parentRemote = remotePathOf(project, req.parentDir).replace(/\/+$/, "");
      const targetRemote = `${parentRemote}/${trimmed}`;
      const targetId = `ssh://${project.remoteHost}${targetRemote}`;
      try {
        await RemoteService.CreateRemoteEntry(project.remoteHost, targetRemote, req.kind === "dir");
        await this.loadDirFor(project, req.parentDir);
        if (req.kind === "file") {
          await this.openFile(targetId);
        } else {
          project.expandedDirs = { ...project.expandedDirs, [targetId]: true };
          await this.loadDirFor(project, targetId);
        }
        this.scheduleGitRefresh(project);
      } catch (err) {
        this.notify(`Remote create failed: ${this.cleanErr(err)}`);
      }
      return;
    }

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
    if (project.remoteHost && project.remoteRoot) {
      const oldRemote = remotePathOf(project, oldPath);
      const parentRemote = parentDirOf(oldRemote);
      const newRemote = parentRemote === "/" ? `/${trimmed}` : `${parentRemote}/${trimmed}`;
      const newId = `ssh://${project.remoteHost}${newRemote}`;
      try {
        await RemoteService.RenameRemoteEntry(project.remoteHost, oldRemote, newRemote);
        await this.loadDirFor(project, parentDirOf(oldPath));
        const tab = project.tabs.find((t) => t.id === oldPath);
        if (tab) {
          tab.id = newId;
          tab.name = trimmed;
          tab.remotePath = newRemote;
          tab.relPath = remoteRelPathOf(project, newRemote) || newRemote;
          if (project.activeTabId === oldPath) project.activeTabId = newId;
        }
        this.scheduleGitRefresh(project);
      } catch (err) {
        this.notify(`Remote rename failed: ${this.cleanErr(err)}`);
      }
      return;
    }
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

  async deleteEntry(targetPath: string, isDir = false) {
    const project = this.activeProject;
    if (!project) return;
    {
      const root = project.info.root;
      const rel = targetPath.startsWith(root + "/")
        ? targetPath.slice(root.length + 1)
        : targetPath;
      const where = project.remoteHost ? ` on ${project.remoteHost}` : "";
      const ok = await confirmDelete({
        title: isDir ? "Delete Folder" : "Delete File",
        message: isDir
          ? `Delete the folder${where} with everything inside it?`
          : `Delete the file${where}?`,
        items: [rel],
        detail: "Files are removed permanently, not moved to the Trash.",
      });
      if (!ok) return;
    }
    if (project.remoteHost && project.remoteRoot) {
      try {
        await RemoteService.DeleteRemoteEntry(
          project.remoteHost,
          remotePathOf(project, targetPath),
        );
        await this.loadDirFor(project, parentDirOf(targetPath));
        const prefix = targetPath + "/";
        const toClose = project.tabs.filter((t) => t.id === targetPath || t.id.startsWith(prefix));
        // The files are deleted: drop their tabs, never save (that would bring them back).
        for (const t of toClose) this.dropTabFor(project, t.id);
        this.scheduleGitRefresh(project);
      } catch (err) {
        this.notify(`Remote delete failed: ${this.cleanErr(err)}`);
      }
      return;
    }
    try {
      await WorkspaceService.DeletePath(project.info.root, targetPath);
      await this.loadDirFor(project, parentDirOf(targetPath));

      const prefix = targetPath + "/";
      const toClose = project.tabs.filter((t) => t.id === targetPath || t.id.startsWith(prefix));
      // The files are deleted: drop their tabs, never save (that would bring them back).
      for (const t of toClose) this.dropTabFor(project, t.id);
      this.log("fs", `[${project.info.name}] Deleted ${targetPath.split("/").pop()}`);
      this.scheduleGitRefresh(project);
    } catch (err) {
      this.notify(`Delete failed: ${String(err)}`);
    }
  }

  async openQuickOpen(mode: "all" | "symbols" | "files" | "text" | "actions" | "recent" = "files") {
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
      const files =
        project.remoteHost && project.remoteRoot
          ? await RemoteService.QuickOpenRemoteFiles(project.remoteHost, project.remoteRoot, 3000)
          : await WorkspaceService.ListAllFiles(project.info.root, 5000);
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

  async searchWorkspaceSymbols(query: string): Promise<WorkspaceSymbolEntry[]> {
    const project = this.activeProject;
    if (!project || query.trim().length < 2) return [];
    try {
      const res = await LSPService.SearchWorkspaceSymbols(project.info.root, query.trim(), 60);
      return res ?? [];
    } catch {
      return [];
    }
  }

  async quickSearchText(query: string): Promise<
    Array<{
      filePath: string;
      relPath: string;
      fileName: string;
      line: number;
      col: number;
      lineText: string;
    }>
  > {
    const project = this.activeProject;
    if (!project || query.trim().length < 2) {
      this.quickSearchCall.cancel();
      return [];
    }
    try {
      // Each keystroke cancels the previous search (the backend stops scanning) and a slower,
      // older answer is dropped.
      const run = await this.quickSearchCall.run(() =>
        project.remoteHost && project.remoteRoot
          ? RemoteService.SearchRemoteInProject(
              project.remoteHost,
              project.remoteRoot,
              query.trim(),
              false,
              false,
              "",
              60,
            )
          : WorkspaceService.SearchInWorkspace(
              project.info.root,
              query.trim(),
              false,
              false,
              "",
              60,
            ),
      );
      if (run.stale) return [];
      const res = run.value;
      if (!res || !res.files) return [];
      const out: Array<{
        filePath: string;
        relPath: string;
        fileName: string;
        line: number;
        col: number;
        lineText: string;
      }> = [];
      for (const f of res.files) {
        for (const m of f.matches ?? []) {
          out.push({
            filePath: f.path,
            relPath: f.relPath,
            fileName: f.name,
            line: m.line,
            col: m.col,
            lineText: m.lineText.trim(),
          });
          if (out.length >= 45) return out;
        }
      }
      return out;
    } catch {
      return [];
    }
  }

  async runProjectSearch() {
    const project = this.activeProject;
    if (!project) return;
    if (!project.searchQuery.trim()) {
      this.projectSearchCall.cancel();
      this.searchBusy = false;
      project.searchResults = null;
      return;
    }
    this.searchBusy = true;
    try {
      // A newer search cancels this one; its late answer must not replace the newer results.
      const run = await this.projectSearchCall.run(() =>
        project.remoteHost && project.remoteRoot
          ? RemoteService.SearchRemoteInProject(
              project.remoteHost,
              project.remoteRoot,
              project.searchQuery,
              project.searchRegex,
              project.searchCase,
              project.searchGlob,
              500,
            )
          : WorkspaceService.SearchInWorkspace(
              project.info.root,
              project.searchQuery,
              project.searchRegex,
              project.searchCase,
              project.searchGlob,
              1500,
            ),
      );
      if (run.stale) return;
      project.searchResults = run.value;
      this.searchBusy = false;
    } catch (err) {
      this.notify(`Search error: ${String(err)}`);
      project.searchResults = null;
      this.searchBusy = false;
    }
  }

  async replaceInProject(targetRelPaths?: string[]) {
    const project = this.activeProject;
    if (!project || !project.searchQuery.trim()) return;
    const files = targetRelPaths ?? (project.searchResults?.files ?? []).map((f) => f.relPath);
    if (files.length === 0) return;

    this.searchBusy = true;
    try {
      const res = await WorkspaceService.ReplaceInWorkspace(
        project.info.root,
        project.searchQuery,
        project.searchReplace,
        project.searchRegex,
        project.searchCase,
        files,
      );
      if (res) {
        this.notify(`Replaced ${res.replacements} occurrence(s) in ${res.filesChanged} file(s)`);
        this.log(
          "info",
          `[${project.info.name}] Replaced ${res.replacements} in ${res.filesChanged} files`,
        );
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
    if (isLooseFilesRoot(project.info.root) || tab.scratch) return;
    void this.discoverTestsForTab(tab);
    const lang = tab.language;
    if (!lang || tab.isBinary) return;
    // Languages without any configured server are asked about once per config change.
    const noServer = this.lspNoServer.get(project.info.root);
    if (noServer?.has(lang)) return;
    try {
      let status: ServerStatus | null = project.lspStatuses[lang] ?? null;
      // While a server runs, still ask: in a monorepo each sub-project gets its own server.
      if (!status || status.running || (status.installed && !status.crashed)) {
        const prev = status;
        status = await LSPService.EnsureServer(project.info.root, lang, tab.id);
        if (status && !status.serverId) {
          if (!noServer) this.lspNoServer.set(project.info.root, new Set([lang]));
          else noServer.add(lang);
          return;
        }
        if (status) {
          project.lspStatuses = { ...project.lspStatuses, [lang]: status };
          if (!status.installed) this.notifyMissingServer(project, status);
          if (status.running && !(prev?.running && prev.serverRoot === status.serverRoot)) {
            const where =
              status.serverRoot && status.serverRoot !== project.info.root
                ? ` in ${status.serverRoot.slice(project.info.root.length + 1)}`
                : "";
            this.log("lsp", `[${project.info.name}] ${status.serverName} (${lang})${where}`);
          } else if (status.error) {
            this.log(
              "error",
              `[${project.info.name}] ${status.serverName} (${lang}): ${status.error}`,
            );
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
    if (!status?.running || tab.scratch) return;
    const key = tab.id;
    const prev = this.lspChangeTimers.get(key);
    if (prev) clearTimeout(prev);
    const timer = setTimeout(() => {
      this.lspChangeTimers.delete(key);
      void LSPService.DidChange(project.info.root, tab.language, tab.id, tab.docRev, tab.content);
    }, 180);
    this.lspChangeTimers.set(key, timer);
  }

  /** Tells once per project and server that the server binary is missing, and how to get it. */
  private notifyMissingServer(project: ProjectSession, status: ServerStatus) {
    const key = `${project.info.root}::${status.serverId}`;
    if (this.lspMissingNotified.has(key)) return;
    this.lspMissingNotified.add(key);
    // Already offered (or turned down) in the project's recommended tools.
    const covered = this.missingProjectTools(project.info.root).some((r) =>
      (r.tool.languages ?? []).includes(status.language),
    );
    if (covered) return;
    const managed = this.toolsList.some(
      (t) => t.category === "lsp" && (t.languages ?? []).includes(status.language),
    );
    this.pushNotification({
      type: "warning",
      title: `${status.serverName} is not installed`,
      body:
        `Completion, Go to Definition and diagnostics for ${status.language} need it. ` +
        (status.installHint ? `Install: ${status.installHint}` : status.error),
      group: "Language Servers",
      sticky: true,
      actions: [
        ...(managed || status.source === "built-in"
          ? [{ label: "Install…", run: () => this.openSettings("tools") }]
          : []),
        { label: "Language Servers", run: () => this.openSettings("languageServers") },
      ],
    });
  }

  /** Stops the project's language servers; open files start them again. */
  async restartLanguageServers(project?: ProjectSession | null) {
    const target = project ?? this.activeProject;
    if (!target || target.remoteHost) return;
    this.lspMissingNotified.forEach((k) => {
      if (k.startsWith(`${target.info.root}::`)) this.lspMissingNotified.delete(k);
    });
    await LSPService.RestartServer(target.info.root, "");
    this.notify(`Restarted language servers for ${target.info.name}`);
  }

  /** Restarts language servers and rebuilds the symbol index from scratch. */
  async reindexProject(project?: ProjectSession | null) {
    const target = project ?? this.activeProject;
    if (!target) return;
    await this.restartLanguageServers(target);
    await this.indexProjectSymbols(target);
  }

  /** A language server stopped on its own: show why and let the next file start it again. */
  handleLSPServerStatus(ev: ServerStatusEvent) {
    const project = this.projects.find((p) => p.info.root === ev.workspaceRoot);
    if (!project) return;
    const next = { ...project.lspStatuses };
    for (const lang of ev.languages ?? []) {
      if (next[lang]) next[lang] = { ...ev.status, language: lang, source: next[lang].source };
    }
    project.lspStatuses = next;
    this.lspConfigVersion++;
    const name = ev.status.serverName || ev.serverId;
    this.log("error", `[${project.info.name}] ${name} stopped: ${ev.status.error}`);
    this.pushNotification({
      type: "error",
      title: ev.status.crashed ? `${name} keeps crashing` : `${name} stopped`,
      body: ev.status.crashed
        ? `${ev.status.error}\n\nAutomatic restarts are off. Restart it in Settings → Language Servers.`
        : ev.status.error,
      group: "Language Servers",
      actions: [{ label: "Language Servers", run: () => this.openSettings("languageServers") }],
    });
  }

  /** Server definitions changed: forget statuses and start servers for open files again. */
  async handleLSPConfigChanged(ev: ConfigChangedEvent) {
    this.lspConfigVersion++;
    await this.loadCustomLanguages();
    for (const p of this.projects) {
      if (p.remoteHost) continue;
      if (ev.workspaceRoot && p.info.root !== ev.workspaceRoot) continue;
      this.lspNoServer.delete(p.info.root);
      p.lspStatuses = {};
      const nextDiags = { ...p.diagnosticsByFile };
      for (const tab of p.tabs) delete nextDiags[tab.id];
      p.diagnosticsByFile = nextDiags;
      for (const tab of p.tabs) {
        if (tab.isBinary) continue;
        if (tab.language === "plaintext" || this.customLanguageIds.has(tab.language)) {
          const lang = await LSPService.LanguageForFile(tab.id).catch(() => "");
          tab.language = lang || "plaintext";
        }
        await this.syncLSPForTab(p, tab);
      }
    }
  }

  /** Tells the editor which languages user-defined servers add, for names and highlighting. */
  async loadCustomLanguages(extraRoots: string[] = []) {
    const local = this.projects.filter((p) => !p.remoteHost).map((p) => p.info.root);
    const roots = [...new Set(["", ...local, ...extraRoots])];
    const map: Record<string, { label: string; syntax: string }> = {};
    for (const root of roots) {
      const list = await LSPService.ListServers(root).catch(() => null);
      for (const srv of list?.servers ?? []) {
        if (!srv.enabled || srv.builtIn) continue;
        for (const lang of srv.config.languages ?? []) {
          map[lang] = {
            label: lang.charAt(0).toUpperCase() + lang.slice(1),
            syntax: srv.config.syntax ?? "",
          };
        }
      }
    }
    this.customLanguageIds = new Set(Object.keys(map));
    setCustomLanguages(map);
  }

  private diagnosticsBatcher = createDiagnosticsBatcher(
    (root, files) =>
      work.run("lsp-diagnostics", () => {
        const project = this.projects.find((p) => p.info.root === root);
        if (!project) return;
        const next = mergeDiagnostics(project.diagnosticsByFile, files);
        if (next !== project.diagnosticsByFile) project.diagnosticsByFile = next;
      }),
    (flush) => setTimeout(flush, 50),
  );

  handleLSPDiagnostics(ev: DiagnosticsEvent) {
    this.diagnosticsBatcher.push(ev);
  }

  async lspComplete(
    filePath: string,
    language: string,
    line0: number,
    char0: number,
  ): Promise<CompletionItem[]> {
    const project = this.activeProject;
    if (!project || !project.lspStatuses[language]?.running) return [];
    if (this.isActiveScratch(filePath)) return [];
    try {
      return (await LSPService.Complete(project.info.root, language, filePath, line0, char0)) ?? [];
    } catch {
      return [];
    }
  }

  async lspHover(
    filePath: string,
    language: string,
    line0: number,
    char0: number,
  ): Promise<string> {
    const project = this.activeProject;
    if (!project || !project.lspStatuses[language]?.running) return "";
    if (this.isActiveScratch(filePath)) return "";
    try {
      const res = await LSPService.Hover(project.info.root, language, filePath, line0, char0);
      return res?.contents ?? "";
    } catch {
      return "";
    }
  }

  async lspGotoDefinition(filePath: string, language: string, line0: number, char0: number) {
    const project = this.activeProject;
    if (!project || this.isActiveScratch(filePath)) return;
    try {
      const res = await LSPService.NavigateSymbol(
        project.info.root,
        language,
        filePath,
        line0,
        char0,
      );
      if (!res || res.kind === "none" || !res.locations || res.locations.length === 0) {
        if (res?.symbol) {
          this.notify(`No declaration found for '${res.symbol}'`);
        }
        return;
      }

      // Always record the exact origin line/col so Cmd+[ (Back) returns right where you clicked!
      this.recordNavLocation(filePath, line0 + 1, char0 + 1);

      if (res.kind === "definition" && res.locations.length === 1) {
        const loc = res.locations[0];
        await this.openFileAt(loc.filePath, loc.line, loc.col);
        return;
      }

      this.navOverlay = {
        kind: "references",
        title:
          res.kind === "definition"
            ? `Declarations of '${res.symbol}'`
            : `Usages of '${res.symbol}'`,
        refs: res.locations,
      };
    } catch (err) {
      this.log("error", `NavigateSymbol: ${String(err)}`);
    }
  }

  // ===================== Local History =====================

  private async loadLocalHistoryFor(project: ProjectSession, relPath: string) {
    try {
      const snaps = await HistoryService.ListSnapshots(...this.historyKey(project, relPath));
      project.localHistorySnapshots = snaps ?? [];
    } catch (err) {
      this.log("error", `LocalHistory(${relPath}): ${String(err)}`);
      project.localHistorySnapshots = [];
    }
  }

  private openDiffInTab(project: ProjectSession, data: ActiveDiffTab) {
    project.activeConflict = null;
    project.activeDiff = null;
    const key =
      data.kind === "working"
        ? `diff:working:${data.staged ? "staged" : "unstaged"}:${data.relPath}`
        : data.kind === "commit"
          ? `diff:commit:${data.commitHash || ""}:${data.relPath}`
          : `diff:local:${data.snapshotId || ""}:${data.relPath}`;
    const fileName = data.relPath.split("/").pop() || data.relPath;
    const existing = project.tabs.find((t) => t.id === key);
    if (existing) {
      existing.diffTab = data;
      existing.version += 1;
      existing.size = (data.diff.oldContent?.length ?? 0) + (data.diff.newContent?.length ?? 0);
      project.activeTabId = existing.id;
      return;
    }
    const tab: OpenTab = {
      id: key,
      name: fileName,
      relPath: data.relPath,
      content: "",
      savedContent: "",
      language: data.diff.language || "plaintext",
      isBinary: false,
      dirty: false,
      version: 1,
      docRev: 1,
      externalChange: false,
      size: (data.diff.oldContent?.length ?? 0) + (data.diff.newContent?.length ?? 0),
      diffTab: data,
    };
    project.tabs = [...project.tabs, tab];
    project.activeTabId = tab.id;
  }

  private closeDiffTabsByKind(project: ProjectSession, kind: ActiveDiffTab["kind"]) {
    const toClose = project.tabs.filter((t) => t.diffTab?.kind === kind).map((t) => t.id);
    for (const id of toClose) {
      this.dropTabFor(project, id);
    }
  }

  async openLocalSnapshotDiff(relPath: string, snapshotId: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const sdiff = await HistoryService.GetSnapshotDiff(
        ...this.historyKey(project, relPath),
        snapshotId,
      );
      if (!sdiff) return;
      this.openDiffInTab(project, {
        kind: "local",
        repoRoot: this.gitDirOf(project),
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
      });
    } catch (err) {
      this.notify(`Local snapshot diff failed: ${String(err)}`);
    }
  }

  async restoreLocalSnapshot(relPath: string, snapshotId: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Revert to Local History",
        message: "Replace the current content of this file with the selected snapshot?",
        items: [relPath],
        detail: "The current content is saved to Local History first.",
        confirmLabel: "Revert",
      }))
    )
      return;
    try {
      const [root, rel] = this.historyKey(project, relPath);
      await HistoryService.RestoreSnapshot(root, rel, snapshotId);
      const abs = `${root}/${rel}`;
      const tab = project.tabs.find((t) => t.id === abs);
      if (tab) await this.reloadTabFor(project, tab.id);
      if (tab?.scratch) this.shareSavedScratch(tab);
      this.closeDiffTabsByKind(project, "local");
      await this.loadLocalHistoryFor(project, relPath);
      this.scheduleGitRefresh(project);
      this.log("info", `[${project.info.name}] Restored Local History snapshot for ${relPath}`);
      this.notify(`Restored ${relPath}`);
    } catch (err) {
      this.notify(`Restore failed: ${String(err)}`);
    }
  }

  // ===================== External FS Watcher =====================

  private fsQueue: FileChangeEvent[] = [];
  private fsFlushTimer: ReturnType<typeof setTimeout> | null = null;

  /** Watcher events arrive one by one; they are handled in batches (see groupFsEvents). */
  /** Files tab and scratches: only open tabs care about outside changes (no Git or index). */
  private async applyLooseFileChanges(
    project: ProjectSession,
    ops: Map<string, Set<string>>,
    scratchesOnly = false,
  ) {
    for (const [path, kinds] of ops) {
      const tab = project.tabs.find((t) => t.id === path && (!scratchesOnly || t.scratch));
      if (!tab) continue;
      // Other editors save by writing a new file over the old one: create counts as a write.
      const written = kinds.has("write") || kinds.has("create");
      if (written && !tab.dirty) {
        await this.reloadTabFor(project, tab.id);
      } else if (written || kinds.has("remove") || kinds.has("rename")) {
        tab.externalChange = true;
      }
    }
  }

  /**
   * Files the system asked Scarp to open (Finder double click, Open With, the Dock icon,
   * `scarp file`): each goes to the project that holds it, else to the Files tab.
   */
  async openExternalFiles(paths: string[]) {
    for (const path of paths) {
      try {
        const target = await WorkspaceService.OpenExternalFile(path);
        if (!target) continue;
        if (isLooseFilesRoot(target.root)) {
          this.ensureLooseFilesProject();
        } else {
          const snap = await WorkspaceService.GetWorkspaces();
          if (snap) await this.syncSnapshot(snap);
          await this.switchProject(target.root);
        }
        if (target.path) await this.openFile(target.path);
      } catch (err) {
        const msg = this.cleanErr(err);
        this.notify(`Cannot open ${path.split(/[\\/]/).pop() || path}: ${msg}`);
        this.log("error", `OpenExternalFile(${path}): ${msg}`);
      }
    }
  }

  /** The Files tab, created on first use; becomes the active project. */
  private ensureLooseFilesProject(): ProjectSession {
    let project = this.projects.find((p) => isLooseFilesRoot(p.info.root));
    if (!project) {
      const created = createProjectSession({
        root: LOOSE_FILES_ROOT,
        name: "Files",
        isGitRepo: false,
      });
      created.loaded = true;
      this.projects = [...this.projects, created];
      project = this.projects.find((p) => isLooseFilesRoot(p.info.root)) ?? created;
    }
    this.activeProjectRoot = LOOSE_FILES_ROOT;
    this.quickOpenVisible = false;
    return project;
  }

  handleFSChange(ev: FileChangeEvent) {
    if (ev.relPath === ".scarp/run.json" && ev.workspaceRoot in this.runConfigsByRoot) {
      void this.loadRunConfigs(ev.workspaceRoot);
    }
    this.fsQueue.push(ev);
    if (this.fsFlushTimer) return;
    this.fsFlushTimer = setTimeout(() => {
      this.fsFlushTimer = null;
      const events = this.fsQueue;
      this.fsQueue = [];
      void this.applyFSChanges(events);
    }, 100);
  }

  private applyFSChanges(events: FileChangeEvent[]) {
    return work.run("fs-events", () => this.runApplyFSChanges(events));
  }

  private async runApplyFSChanges(events: FileChangeEvent[]) {
    for (const [root, batch] of groupFsEvents(events)) {
      if (root === SCRATCHES_ROOT) {
        for (const p of this.projects) await this.applyLooseFileChanges(p, batch.ops, true);
        await this.scratches.onDiskChange(batch.dirs);
        continue;
      }
      const project = this.projects.find((p) => p.info.root === root);
      if (!project) continue;
      if (isLooseFilesRoot(root)) {
        await this.applyLooseFileChanges(project, batch.ops);
        continue;
      }

      const prefix = root.endsWith("/") ? root : `${root}/`;
      if (batch.ops.size === 1) {
        const [[path, ops]] = [...batch.ops];
        const rel = path.startsWith(prefix) ? path.slice(prefix.length) : path;
        this.log("fs", `[${project.info.name}] External ${[...ops].join("+")}: ${rel}`);
      } else {
        this.log("fs", `[${project.info.name}] External changes: ${batch.ops.size} files`);
      }

      for (const dir of batch.dirs) {
        if (project.expandedDirs[dir] || dir === project.info.root) {
          await this.loadDirFor(project, dir);
        }
      }

      this.scheduleGitRefresh(project, batch.ops.keys());

      for (const [path, ops] of batch.ops) {
        void LSPService.UpdateFileIndex(project.info.root, path);

        const tab = project.tabs.find((t) => t.id === path);
        if (!tab) continue;
        if (ops.has("write")) {
          if (!tab.dirty) {
            await this.reloadTabFor(project, tab.id);
          } else {
            tab.externalChange = true;
          }
        }
        if (ops.has("remove")) {
          tab.externalChange = true;
        }
      }
    }
  }

  // ===================== Git Operations =====================

  /**
   * Files changed on disk. Only the project in front is refreshed: switching to another one
   * refreshes it anyway (switchProject). A dev server writing a log or a build writing its
   * output keeps sending these events, so the refresh is the cheap poll (one `git status`),
   * not the full one with a dozen git processes.
   */
  private scheduleGitRefresh(project: ProjectSession, paths: Iterable<string> = []) {
    if (project !== this.activeProject) return;
    const key = project.info.root;
    let touched = this.gitRefreshTouched.get(key);
    if (!touched) this.gitRefreshTouched.set(key, (touched = []));
    // Only open files matter (their gutter and diff); a build can touch thousands of others.
    for (const p of paths) {
      if (!touched.includes(p) && project.tabs.some((t) => t.id === p)) touched.push(p);
    }
    const prev = this.gitRefreshTimers.get(key);
    if (prev) clearTimeout(prev);
    const timer = setTimeout(() => {
      this.gitRefreshTimers.delete(key);
      const files = this.gitRefreshTouched.get(key) ?? [];
      this.gitRefreshTouched.delete(key);
      if (project.remoteHost) {
        void this.refreshGitStatusFor(project);
        return;
      }
      void this.pollGitStatusFor(project, { log: this.isTabVisible("git"), touched: files });
    }, 250);
    this.gitRefreshTimers.set(key, timer);
  }

  async refreshGit() {
    if (!this.activeProject) return;
    await this.refreshGitFor(this.activeProject);
    void this.refreshCIStatusFor(this.activeProject, true);
  }

  private async refreshGitFor(project: ProjectSession) {
    await Promise.all([this.refreshGitStatusFor(project), this.refreshGitLogFor(project)]);
    void this.refreshRepoSummaries(project, true);
    // Both read the repository at the same time, so the log matches the refs loaded with it,
    // though its own basis was taken before they arrived.
    if (this.gitLogBasis.has(project.info.root)) {
      this.gitLogBasis.set(project.info.root, {
        head: project.gitStatus?.headHash,
        branches: project.gitBranches,
        tags: project.gitTags,
      });
    }
  }

  /**
   * The periodic poll: one `git status`, and the full refresh only when it changed. Running
   * the full refresh (about ten git processes and new arrays for every git view) every few
   * seconds kept slower machines busy enough that clicks waited seconds for their turn.
   */
  private pollGitStatusFor(
    project: ProjectSession,
    opts: { log?: boolean; touched?: readonly string[] } = {},
  ) {
    return this.gitFlights.run(project.info.root, () =>
      work.run("git-poll", () => this.runPollGitStatusFor(project, opts)),
    );
  }

  /**
   * `log`: reload the Git Log too when branches, tags or HEAD moved (a commit or checkout
   * made in a terminal). `touched`: files the watcher saw change; an open tab among them gets
   * its gutter and working diff reloaded even when `git status` reads the same.
   */
  private async runPollGitStatusFor(
    project: ProjectSession,
    opts: { log?: boolean; touched?: readonly string[] },
  ) {
    let status: RepoStatus | null;
    try {
      status = await GitService.GetStatus(this.gitDirOf(project));
    } catch {
      return;
    }
    const kind = gitPollRefresh(
      project.gitStatus,
      status,
      this.lastFullGitRefresh.get(project.info.root),
      Date.now(),
    );
    if (kind === "none") {
      const touched = opts.touched;
      if (touched?.length && project.tabs.some((t) => touched.includes(t.id))) {
        await work.run("git-refresh", () => this.refreshWorkingViews(project, status));
      }
      return;
    }
    if (kind === "status") {
      await work.run("git-refresh", () => this.applyWorkingStatus(project, status));
      return;
    }
    const before = {
      head: project.gitStatus?.headHash,
      branch: project.gitStatus?.branch,
      branches: project.gitBranches,
      tags: project.gitTags,
    };
    // Already inside this project's flight: run the refresh itself, not through the flight.
    await work.run("git-refresh", () => this.runRefreshGitStatusFor(project, status));
    const moved =
      before.head !== project.gitStatus?.headHash ||
      before.branch !== project.gitStatus?.branch ||
      before.branches !== project.gitBranches ||
      before.tags !== project.gitTags;
    if (opts.log && moved && project === this.activeProject) {
      await this.refreshGitLogFor(project);
    }
  }

  /**
   * Takes a new `git status` whose branch, HEAD and upstream are unchanged: only the changed
   * files and the views built from them (working diffs, the gutter) are reloaded.
   */
  private async applyWorkingStatus(project: ProjectSession, status: RepoStatus | null) {
    try {
      const hadConflicts = (project.gitStatus?.changes ?? []).some((c) => c.conflicted);
      project.gitStatus = keepIfSame(project.gitStatus, status);
      if (!hadConflicts && (status?.changes ?? []).some((c) => c.conflicted)) {
        void this.noteConflictStop(project);
      }
      await this.refreshWorkingViews(project, status);
    } catch (err) {
      this.log("error", `Git status: ${String(err)}`);
    }
  }

  private async refreshWorkingViews(project: ProjectSession, status: RepoStatus | null) {
    for (const t of project.tabs) {
      if (t.diffTab?.kind === "working") {
        const cur = t.diffTab;
        const fresh = await GitService.GetFileDiff(cur.repoRoot, cur.relPath, cur.staged);
        if (fresh && keepIfSame(cur.diff, fresh) !== cur.diff) t.diffTab = { ...cur, diff: fresh };
      }
    }
    if (status?.isRepo && project.activeTabId) {
      const activeT = project.tabs.find((t) => t.id === project.activeTabId);
      if (activeT && !activeT.isBinary && !activeT.diffTab) {
        void this.loadGutterFor(project, activeT.relPath);
      }
    }
  }

  private refreshGitStatusFor(project: ProjectSession, knownStatus?: RepoStatus | null) {
    return this.gitFlights.run(
      project.info.root,
      () => work.run("git-refresh", () => this.runRefreshGitStatusFor(project, knownStatus)),
      1,
    );
  }

  private async runRefreshGitStatusFor(project: ProjectSession, knownStatus?: RepoStatus | null) {
    try {
      if (project.remoteHost && project.remoteRoot) {
        const status = await RemoteService.RemoteGitStatus(project.remoteHost, project.remoteRoot);
        project.gitStatus = status;
        project.info.isGitRepo = !!status?.isRepo;
        if (status?.isRepo) {
          const branches = await RemoteService.RemoteGitBranches(
            project.remoteHost,
            project.remoteRoot,
          );
          project.gitBranches = branches ?? [];
        } else {
          project.gitBranches = [];
        }
        project.gitTags = [];
        project.gitWorktrees = [];
        project.gitStashes = [];
        project.gitAuthors = [];
        for (const t of project.tabs) {
          if (t.diffTab?.kind === "working") {
            const cur = t.diffTab;
            const fresh = await RemoteService.RemoteGitWorkingDiff(
              project.remoteHost,
              project.remoteRoot,
              cur.relPath,
              cur.staged,
            );
            if (fresh) t.diffTab = { ...cur, diff: fresh };
          }
        }
        return;
      }
      if (project.gitRepos === null) await this.loadGitRepos(project);
      const status =
        knownStatus !== undefined
          ? knownStatus
          : await GitService.GetStatus(this.gitDirOf(project));
      const hadConflicts = (project.gitStatus?.changes ?? []).some((c) => c.conflicted);
      project.gitStatus = keepIfSame(project.gitStatus, status);
      if (!hadConflicts && (status?.changes ?? []).some((c) => c.conflicted)) {
        void this.noteConflictStop(project);
      }
      if (status?.isRepo) {
        this.lastFullGitRefresh.set(project.info.root, Date.now());
        const [branches, tags, worktrees, stashes, authors, cctx, consoleEntries] =
          await Promise.all([
            GitService.GetBranches(this.gitDirOf(project)),
            GitService.GetTags(this.gitDirOf(project)),
            // An old git without `worktree list --porcelain` must not break the rest.
            GitService.GetWorktrees(this.gitDirOf(project)).catch(() => [] as WorktreeInfo[]),
            GitService.GetStashList(this.gitDirOf(project)),
            GitService.GetAuthors(this.gitDirOf(project)),
            status.state !== "normal"
              ? GitService.GetConflictContext(this.gitDirOf(project))
              : Promise.resolve(null),
            GitService.GetConsoleLog(),
          ]);
        // Unchanged data keeps the old value, so the views that show it don't re-render.
        project.gitBranches = keepIfSame(project.gitBranches, branches ?? []);
        project.gitTags = keepIfSame(project.gitTags, tags ?? []);
        project.gitWorktrees = keepIfSame(project.gitWorktrees, worktrees ?? []);
        project.gitStashes = keepIfSame(project.gitStashes, stashes ?? []);
        project.gitAuthors = keepIfSame(project.gitAuthors, authors ?? []);
        this.gitConsole = keepIfSame(this.gitConsole, consoleEntries ?? []);
        if (project.info.root === this.activeProjectRoot) {
          this.conflictContext = keepIfSame(this.conflictContext, cctx ?? null);
        }
        void this.refreshCIStatusFor(project, false);
      } else {
        project.gitBranches = [];
        project.gitTags = [];
        project.gitWorktrees = [];
        project.gitStashes = [];
        project.gitAuthors = [];
        if (project.info.root === this.activeProjectRoot) {
          this.conflictContext = null;
        }
        if (status) void this.maybeSuggestGitInit(project);
      }

      await this.refreshWorkingViews(project, status);
    } catch (err) {
      this.log("error", `Git status: ${String(err)}`);
    }
  }

  async refreshGitOnFocus() {
    const now = Date.now();
    if (now - this.lastFocusGitRefreshAt < 2000) return;
    this.lastFocusGitRefreshAt = now;
    const p = this.activeProject;
    if (!p || this.gitBusy || (!p.info.isGitRepo && !p.gitStatus?.isRepo)) return;
    if (p.remoteHost) {
      await this.refreshGitStatusFor(p);
      if (this.isTabVisible("git")) await this.refreshGitLogFor(p);
      return;
    }
    // A repository may have appeared (git init, clone) while the window was in the back.
    void this.rescanGitRepos(p).then(() => this.refreshRepoSummaries(p, true));
    // Coming back to the window is frequent: read `git status` and reload only what moved
    // (the Git Log only when HEAD, branches or tags did). Each return used to run every git
    // view's processes and redraw the whole log.
    await this.pollGitStatusFor(p, { log: this.isTabVisible("git") });
  }

  async refreshGitLog() {
    if (!this.activeProject) return;
    await this.refreshGitFor(this.activeProject);
  }

  private refreshGitLogFor(project: ProjectSession) {
    return work.run("git-log", () => this.runRefreshGitLogFor(project));
  }

  private async runRefreshGitLogFor(project: ProjectSession) {
    if (!project.info.isGitRepo && !project.gitStatus?.isRepo) return;
    void this.refreshCIStatusFor(project, false);
    // Taken before the call: refs that move while it runs leave the log marked stale.
    const basis = {
      head: project.gitStatus?.headHash,
      branches: project.gitBranches as unknown,
      tags: project.gitTags as unknown,
    };
    try {
      const entries =
        project.remoteHost && project.remoteRoot
          ? await RemoteService.RemoteGitLog(
              project.remoteHost,
              project.remoteRoot,
              project.gitLogBranchFilter,
              project.gitLogSearch,
              this.settings.gitLogLimit || 150,
            )
          : await GitService.GetLog(
              this.gitDirOf(project),
              project.gitLogBranchFilter,
              project.gitLogSearch,
              project.gitLogRegex,
              project.gitLogCase,
              project.gitLogAuthor,
              project.gitLogSince,
              project.gitLogPath,
              this.settings.gitLogLimit || 200,
            );
      // Same commits keep their objects, so only rows that changed are redrawn.
      project.gitLog = keepSameItems(project.gitLog, entries ?? [], (c) => c.hash);
      this.gitLogBasis.set(project.info.root, basis);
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
      const gone = project.gitLogBranchFilter;
      if (branchFilterGone(fullErr(err), gone)) {
        // The branch was deleted (here, in another worktree or outside Scarp): show all
        // branches instead of failing on every refresh.
        project.gitLogBranchFilter = "ALL";
        this.pushNotification({
          type: "info",
          title: "Branch Filter Cleared",
          body: `Branch '${gone}' no longer exists, so Git Log shows all branches.`,
        });
        await this.runRefreshGitLogFor(project);
        return;
      }
      this.log("error", `Git log: ${cleanErr(err)}`);
    }
  }

  async setGitLogFilter(
    branchFilter: string,
    searchQuery?: string,
    isRegex?: boolean,
    caseSensitive?: boolean,
    authorFilter?: string,
    sinceFilter?: string,
    pathFilter?: string,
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
    this.activeProject.selectedCommitHashes = [hash];
    this.activeProject.multiCommitFiles = [];
    await this.selectCommitFor(this.activeProject, hash);
  }

  async selectCommits(hashes: string[]) {
    const project = this.activeProject;
    if (!project) return;
    const uniq = Array.from(new Set(hashes.filter(Boolean)));
    if (uniq.length === 0) {
      project.selectedCommitHashes = [];
      project.multiCommitFiles = [];
      return;
    }
    if (uniq.length === 1) {
      await this.selectCommit(uniq[0]);
      return;
    }
    project.selectedCommitHashes = uniq;
    project.selectedCommitHash = uniq[0];
    project.compareView = null;
    if (project.remoteHost) {
      project.multiCommitFiles = [];
      return;
    }
    try {
      const files = await GitService.GetMultiCommitFiles(this.gitDirOf(project), uniq);
      if (project.selectedCommitHashes.length === uniq.length) {
        project.multiCommitFiles = files ?? [];
      }
    } catch (err) {
      this.log("error", `GetMultiCommitFiles: ${String(err)}`);
    }
  }

  async openMultiCommitDiff(relPath: string) {
    const project = this.activeProject;
    if (!project || project.selectedCommitHashes.length < 2) return;
    try {
      const diff = await GitService.GetMultiCommitFileDiff(
        this.gitDirOf(project),
        project.selectedCommitHashes,
        relPath,
      );
      if (!diff) return;
      this.openDiffInTab(project, {
        kind: "commit",
        repoRoot: this.gitDirOf(project),
        relPath,
        staged: false,
        commitHash: `${project.selectedCommitHashes.length} commits`,
        diff,
      });
    } catch (err) {
      this.notify(`Multi-commit diff error: ${String(err)}`);
    }
  }

  private async selectCommitFor(project: ProjectSession, hash: string) {
    project.selectedCommitHash = hash;
    project.compareView = null;
    try {
      const detail =
        project.remoteHost && project.remoteRoot
          ? await RemoteService.RemoteGitCommitDetail(project.remoteHost, project.remoteRoot, hash)
          : await GitService.GetCommitDetail(this.gitDirOf(project), hash);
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

  async refreshCIStatusFor(project: ProjectSession, force = false) {
    if (!project || project.remoteHost || !project.gitStatus?.isRepo) return;
    const key = project.info.root;
    const prevTimer = this.ciPollTimers.get(key);
    if (prevTimer) {
      clearTimeout(prevTimer);
      this.ciPollTimers.delete(key);
    }
    try {
      const ci = await GitService.GetCIStatus(this.gitDirOf(project), force);
      if (!ci) return;
      project.ciStatus = keepIfSame(project.ciStatus, ci);

      // If any workflow run is still in progress/queued, auto-poll every 12s until it finishes.
      // A run awaiting approval ("approval") waits for a person, often for hours: no fast poll.
      const hasPending =
        Object.values(ci.byBranch ?? {}).some((c) => c?.status === "pending") ||
        Object.values(ci.byCommit ?? {}).some((c) => c?.status === "pending");
      if (hasPending && this.projects.some((p) => p.info.root === key)) {
        const timer = setTimeout(() => {
          this.ciPollTimers.delete(key);
          const stillOpen = this.projects.find((p) => p.info.root === key);
          if (stillOpen) {
            void this.refreshCIStatusFor(stillOpen, true);
          }
        }, 12_000);
        this.ciPollTimers.set(key, timer);
      }
    } catch {
      // ignore offline / rate-limit errors silently
    }
  }

  getBranchCI(branchName: string): CICheckInfo | null {
    const byBranch = this.ciStatus?.byBranch;
    if (!byBranch || !branchName) return null;
    if (byBranch[branchName]) return byBranch[branchName];
    const slash = branchName.indexOf("/");
    if (slash > 0) {
      const short = branchName.slice(slash + 1);
      if (byBranch[short]) return byBranch[short];
    }
    return null;
  }

  getCommitCI(hash: string): CICheckInfo | null {
    if (!hash) return null;
    return this.activeProject?.ciCommits[hash] ?? this.ciStatus?.byCommit?.[hash] ?? null;
  }

  /**
   * Loads CI badges for the Git Log rows on screen (Settings → Git → CI Statuses From Outside
   * CI). The backend answers cached commits at once and asks GitHub only for the rest. While a
   * visible run is going, the same rows are asked again every 12 s.
   */
  async loadVisibleCommitCI(hashes: string[]) {
    const project = this.activeProject;
    if (this.ciVisiblePoll) {
      clearTimeout(this.ciVisiblePoll);
      this.ciVisiblePoll = null;
    }
    if (!project || project.remoteHost || !this.settings.gitCIOutsideStatuses || !hashes.length) {
      return;
    }
    const call = ++this.ciVisibleCall;
    try {
      const got = await GitService.GetCIStatusForCommits(this.gitDirOf(project), hashes);
      if (call !== this.ciVisibleCall || !got) return;
      const fresh = Object.entries(got).filter(
        (e): e is [string, CICheckInfo] =>
          !!e[1] && project.ciCommits[e[0]]?.summary !== e[1].summary,
      );
      if (fresh.length) {
        project.ciCommits = { ...project.ciCommits, ...Object.fromEntries(fresh) };
      }
      if (Object.values(got).some((c) => c?.status === "pending")) {
        this.ciVisiblePoll = setTimeout(() => {
          this.ciVisiblePoll = null;
          if (this.activeProject === project) void this.loadVisibleCommitCI(hashes);
        }, 12_000);
      }
    } catch {
      // offline or rate limited: the rows keep what they had
    }
  }

  requestHttpSend(tabId: string, line: number) {
    this.httpSendRequest = { tabId, line, nonce: Date.now() + Math.random() };
  }

  /**
   * Opens or copies the link to lines of a file on the repository's website (GitHub, GitLab,
   * Bitbucket, Gitea). Settings → Git → Links to the Repository Website.
   */
  async fileWebLink(relPath: string, line: number, endLine: number, mode: "open" | "copy") {
    const project = this.activeProject;
    if (!project || project.remoteHost) return;
    try {
      const link = await GitService.GetFileWebLink(
        this.gitDirOf(project),
        await this.gitPathFor(project, relPath),
        line,
        endLine,
      );
      if (!link) return;
      if (mode === "copy") {
        await navigator.clipboard?.writeText(link.url);
        this.notify(`Copied ${link.host} link`);
      } else {
        await this.openExternalURL(link.url);
      }
      if (link.note) {
        this.pushNotification({
          type: "info",
          group: "Git",
          title: "Link May Differ",
          body: link.note,
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "warning",
        group: "Git",
        title: "No Link for This File",
        body: this.cleanErr(err),
      });
    }
  }

  async openExternalURL(url: string) {
    if (!url) return;
    try {
      await GitService.OpenExternalURL(url);
    } catch {
      window.open(url, "_blank", "noopener");
    }
  }

  async openWorkingDiff(relPath: string, staged: boolean) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const diff =
        project.remoteHost && project.remoteRoot
          ? await RemoteService.RemoteGitWorkingDiff(
              project.remoteHost,
              project.remoteRoot,
              relPath,
              staged,
            )
          : await GitService.GetFileDiff(this.gitDirOf(project), relPath, staged);
      if (!diff) return;
      this.openDiffInTab(project, {
        kind: "working",
        repoRoot: this.gitDirOf(project),
        relPath,
        staged,
        diff,
      });
    } catch (err) {
      this.notify(`Diff error: ${String(err)}`);
    }
  }

  async openCommitDiff(hash: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const diff =
        project.remoteHost && project.remoteRoot
          ? await RemoteService.RemoteGitCommitFileDiff(
              project.remoteHost,
              project.remoteRoot,
              hash,
              relPath,
            )
          : await GitService.GetCommitFileDiff(this.gitDirOf(project), hash, relPath);
      if (!diff) return;
      this.openDiffInTab(project, {
        kind: "commit",
        repoRoot: this.gitDirOf(project),
        relPath,
        staged: false,
        commitHash: hash,
        diff,
      });
    } catch (err) {
      this.notify(`Commit diff error: ${String(err)}`);
    }
  }

  closeDiff() {
    const project = this.activeProject;
    if (!project) return;
    if (project.activeDiff) {
      project.activeDiff = null;
      return;
    }
    const cur = project.tabs.find((t) => t.id === project.activeTabId);
    if (cur?.diffTab) {
      this.dropTabFor(project, cur.id);
    }
  }

  async openConflictMerge(relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeDiff = null;
    try {
      const conflict = await GitService.GetConflictFile(this.gitDirOf(project), relPath);
      if (!conflict) return;
      project.activeConflict = { repoRoot: this.gitDirOf(project), relPath, conflict };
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
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await GitService.ResolveConflict(
        this.gitDirOf(project),
        relPath,
        resolvedContent,
        stageAfter,
      );
      project.activeConflict = null;
      await this.refreshGitFor(project);
      const abs = this.absOfGitPath(project, relPath);
      const tab = project.tabs.find((t) => t.id === abs);
      if (tab) await this.reloadTabFor(project, tab.id);
      const st = project.gitStatus?.state;
      const remaining = (project.gitStatus?.changes ?? []).filter((c) => c.conflicted).length;
      if (st === "rebasing" || st === "merging" || st === "cherry-picking" || st === "reverting") {
        this.conflictsDialogOpen = true;
      }
      this.pushNotification({
        type: "success",
        title: remaining === 0 ? "All Conflicts Resolved" : "Conflict Resolved",
        body:
          remaining === 0
            ? `Resolved ${relPath}. Ready to finish ${st || "operation"}.`
            : `Resolved ${relPath} (${remaining} file${remaining === 1 ? "" : "s"} remaining).`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Resolve Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async acceptConflictSide(relPath: string, side: "ours" | "theirs") {
    const project = this.activeProject;
    if (!project) return;
    // Modify/delete conflict: status "DU" = deleted on our side, "UD" = deleted on theirs.
    // Accepting the deleting side removes the file, so it needs a confirmation.
    const ch = project.gitStatus?.changes?.find((c) => c.path === relPath && c.conflicted);
    const deletes = ch && (side === "ours" ? ch.indexStatus === "D" : ch.workStatus === "D");
    if (
      deletes &&
      !(await confirmDelete({
        title: "Accept Deletion",
        message: `The ${side === "ours" ? "current" : "incoming"} side deleted this file. Accepting it removes the file from the project.`,
        items: [relPath],
        confirmLabel: "Delete File",
      }))
    )
      return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await GitService.AcceptConflictSide(this.gitDirOf(project), relPath, side);
      if (project.activeConflict?.relPath === relPath) {
        project.activeConflict = null;
      }
      await this.refreshGitFor(project);
      const abs = this.absOfGitPath(project, relPath);
      const tab = project.tabs.find((t) => t.id === abs);
      if (tab) await this.reloadTabFor(project, tab.id);
      const remaining = (project.gitStatus?.changes ?? []).filter((c) => c.conflicted).length;
      this.pushNotification({
        type: "success",
        title: remaining === 0 ? "All Conflicts Resolved" : "Conflict Resolved",
        body: `Accepted ${side === "ours" ? "yours" : "theirs"} for ${relPath}.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Accept ${side === "ours" ? "Yours" : "Theirs"} Failed`,
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /** True when an editor tab of this repo path has edits that are not saved yet. */
  private conflictUnsaved(project: ProjectSession, relPath: string): boolean {
    const abs = this.absOfGitPath(project, relPath);
    return project.tabs.some((t) => t.id === abs && t.dirty);
  }

  /** Classifies each conflicted file for the Conflicts dialog (see classifyConflictFile). */
  async scanConflictFiles(paths: string[]): Promise<Record<string, ConflictVerdict>> {
    const project = this.activeProject;
    const out: Record<string, ConflictVerdict> = {};
    if (!project) return out;
    for (const p of paths) {
      try {
        const cf = await GitService.GetConflictFile(project.info.root, p);
        if (cf) out[p] = classifyConflictFile(cf, this.conflictUnsaved(project, p));
      } catch {
        out[p] = { kind: "manual", reason: "cannot read the conflict" };
      }
    }
    return out;
  }

  /**
   * Resolves and stages every listed file whose conflicts can all be merged automatically.
   * Each file is read again right before it is written, so a file edited in the meantime is
   * left alone. Returns the paths it resolved.
   */
  async resolveSimpleConflictFiles(paths: string[], automatic = false): Promise<string[]> {
    const project = this.activeProject;
    if (!project || paths.length === 0) return [];
    const done: string[] = [];
    const failed: string[] = [];
    this.gitBusyTracker.begin(project.info.root);
    try {
      for (const p of paths) {
        try {
          const cf = await GitService.GetConflictFile(project.info.root, p);
          if (!cf) continue;
          const v = classifyConflictFile(cf, this.conflictUnsaved(project, p));
          if (v.kind !== "auto") continue;
          await GitService.ResolveConflict(project.info.root, p, v.text, true);
          done.push(p);
        } catch (err) {
          failed.push(`${p}: ${this.cleanErr(err)}`);
        }
      }
      if (done.length > 0) {
        if (project.activeConflict && done.includes(project.activeConflict.relPath)) {
          project.activeConflict = null;
        }
        await this.refreshGitFor(project);
        for (const p of done) {
          const abs = this.absOfGitPath(project, p);
          if (project.tabs.some((t) => t.id === abs)) await this.reloadTabFor(project, abs);
        }
      }
    } finally {
      this.gitBusyTracker.end(project.info.root);
    }
    if (failed.length > 0) {
      this.pushNotification({
        type: "error",
        title: "Resolve Simple Conflicts Failed",
        body: failed.join("\n"),
      });
    }
    if (done.length > 0) {
      const remaining = (project.gitStatus?.changes ?? []).filter((c) => c.conflicted).length;
      this.pushNotification({
        type: "success",
        title: automatic ? "Simple Conflicts Resolved Automatically" : "Simple Conflicts Resolved",
        body:
          `Resolved ${plural(done.length, "file")}: ${done.join(", ")}.` +
          (remaining > 0
            ? ` ${plural(remaining, "file")} still need${remaining === 1 ? "s" : ""} you.`
            : " Nothing is left to resolve."),
      });
    } else if (!automatic && failed.length === 0) {
      this.notify("No file has only simple conflicts");
    }
    return done;
  }

  /** Files resolved so far in the operation in progress (they can be reverted). */
  async listResolvedConflicts(): Promise<string[]> {
    const project = this.activeProject;
    if (!project) return [];
    try {
      return (await GitService.ListResolvedConflicts(project.info.root)) ?? [];
    } catch {
      return [];
    }
  }

  /** Puts a resolved file back into conflict; its resolved content is lost. */
  async revertConflictResolution(relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Revert Resolution",
        message:
          "The file gets its conflict markers back and is in conflict again. The resolved content is replaced.",
        items: [relPath],
        confirmLabel: "Revert Resolution",
      }))
    )
      return;
    this.gitBusyTracker.begin(project.info.root);
    try {
      await GitService.RevertConflictResolution(project.info.root, relPath);
      await this.refreshGitFor(project);
      const abs = this.absOfGitPath(project, relPath);
      if (project.tabs.some((t) => t.id === abs)) await this.reloadTabFor(project, abs);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Revert Resolution Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project.info.root);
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
    await this.ensureSavedBeforeGit();
    const cur = project.gitStatus?.branch || "HEAD";
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Merging '${targetBranch}' into '${cur}'...`,
        () => GitService.MergeBranch(this.gitDirOf(project), targetBranch),
        project.info.name,
      );
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Merge Conflicts",
          body: `Merging '${targetBranch}' into '${cur}' paused due to conflicts.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Merge")],
        });
      } else if (res === "up-to-date") {
        this.pushNotification({
          type: "info",
          title: "Already Up to Date",
          body: `'${cur}' already contains '${targetBranch}'. Nothing was merged.`,
        });
      } else {
        await this.refreshTree();
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Merge Successful",
          body: `Merged '${targetBranch}' into '${cur}'.`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Merge Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  private async reloadAllTabsFor(project: ProjectSession) {
    for (const tab of project.tabs) {
      await this.reloadTabFor(project, tab.id);
    }
    void this.indexProjectSymbols(project, true);
  }

  async abortCurrentOperation() {
    const project = this.activeProject;
    if (!project) return;
    const state = project.gitStatus?.state || "operation";
    if (
      !(await confirmDelete({
        title: `Abort ${state[0].toUpperCase()}${state.slice(1)}`,
        message: `Abort the ${state} in progress? Conflict resolutions and changes made during it are discarded.`,
        confirmLabel: "Abort",
      }))
    )
      return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runBackgroundTask(
        `Aborting ${state}...`,
        () => GitService.AbortOperation(this.gitDirOf(project)),
        project.info.name,
      );
      this.dropContinueNotice(project);
      project.activeConflict = null;
      this.closeDiffTabsByKind(project, "working");
      this.conflictsDialogOpen = false;
      this.nameClashDialog = null;
      this.conflictContext = null;
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "info",
        title: msg || "Operation Aborted",
        body: "Working tree and open files were restored to their previous state.",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Abort Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async abortMerge() {
    await this.abortCurrentOperation();
  }

  async completeMerge() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        "Completing merge commit...",
        () => GitService.CompleteMerge(this.gitDirOf(project)),
        project.info.name,
      );
      project.activeConflict = null;
      this.conflictsDialogOpen = false;
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: "Merge Completed",
        body: "All conflicts resolved and merge commit created.",
        actions: [this.actUndoLastOperation(), this.actOpenGitLog(), this.actOpenPush()],
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Complete Merge Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async abortCherryPick() {
    await this.abortCurrentOperation();
  }

  async cherryPickCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    const short = hash.slice(0, 7);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Cherry-picking ${short}...`,
        () => GitService.CherryPick(this.gitDirOf(project), hash),
        project.info.name,
      );
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Cherry-Pick Conflicts",
          body: `Cherry-pick of ${short} paused due to conflicts.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Cherry-Pick")],
        });
      } else if (res === "already-applied") {
        this.pushNotification({
          type: "info",
          title: "Already Applied",
          body: `'${project.gitStatus?.branch || "HEAD"}' already has the changes of ${short}. Nothing changed.`,
        });
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Cherry-Pick Successful",
          body: `Applied commit ${short} to '${project.gitStatus?.branch || "HEAD"}'.`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Cherry-Pick Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async revertCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    const short = hash.slice(0, 7);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Reverting ${short}...`,
        () => GitService.RevertCommit(this.gitDirOf(project), hash),
        project.info.name,
      );
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Revert Conflicts",
          body: `Reverting ${short} paused due to conflicts.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Revert")],
        });
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Commit Reverted",
          body: `Created revert commit for ${short}.`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Revert Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async resetBranch(hash: string, mode: "soft" | "mixed" | "hard") {
    const project = this.activeProject;
    if (!project) return;
    {
      const target = /^[0-9a-f]{40}$/i.test(hash) ? hash.slice(0, 7) : hash;
      const branch = project.gitStatus?.branch || "the current branch";
      const ok = await confirmDelete({
        title: `Reset ${branch} (${mode[0].toUpperCase()}${mode.slice(1)})`,
        message:
          mode === "hard"
            ? `Move ${branch} to ${target} and discard all uncommitted changes and every commit after it?`
            : mode === "mixed"
              ? `Move ${branch} to ${target}? Commits after it are removed from the branch; their changes stay in the working tree, unstaged.`
              : `Move ${branch} to ${target}? Commits after it are removed from the branch; their changes stay staged.`,
        detail: "Removed commits can be found in the Reflog for a while.",
        confirmLabel: mode === "hard" ? "Reset Hard" : "Reset",
      });
      if (!ok) return;
    }
    const short = hash.slice(0, 7);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Resetting (${mode}) to ${short}...`,
        () => GitService.ResetBranch(this.gitDirOf(project), hash, mode),
        project.info.name,
      );
      await this.refreshGitFor(project);
      if (mode === "hard") {
        await this.reloadAllTabsFor(project);
      }
      this.pushNotification({
        type: "success",
        title: "Reset Successful",
        body: `Reset '${project.gitStatus?.branch || "HEAD"}' (${mode}) to ${short}.`,
        actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Reset Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async openInteractiveRebase(commitHash: string, commitLabel: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const plan = await GitService.GetRebaseTodoFromCommit(this.gitDirOf(project), commitHash);
      if (!plan || !plan.items || plan.items.length === 0) {
        this.pushNotification({
          type: "info",
          title: "Nothing to Rebase",
          body: "No commits found between the selected commit and HEAD.",
        });
        return;
      }
      this.rebaseDialog = {
        repoRoot: this.gitDirOf(project),
        ontoHash: plan.ontoHash,
        ontoLabel: commitLabel,
        items: plan.items,
      };
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Cannot Prepare Rebase",
        body: this.cleanErr(err),
      });
    }
  }

  closeInteractiveRebase() {
    this.rebaseDialog = null;
  }

  async executeInteractiveRebase(ontoHash: string, items: RebaseTodoItem[]) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Rebasing ${items.length} commit(s)...`,
        () => GitService.ExecuteInteractiveRebase(this.gitDirOf(project), ontoHash, items),
        project.info.name,
      );
      this.rebaseDialog = null;
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Rebase Paused on Conflicts",
          body: "Resolve the conflicts in the Conflicts window, then click Continue Rebase.",
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Rebase")],
        });
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Rebase Successful",
          body: `Interactive rebase completed (${items.length} commit(s) processed).`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Interactive Rebase Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async abortRebase() {
    await this.abortCurrentOperation();
  }

  /** Continues the rebase, merge, cherry-pick or revert in progress after conflicts were resolved. */
  async continueOperation(project = this.activeProject) {
    if (!project) return;
    const op = this.operationLabel(project.gitStatus?.state);
    this.dropContinueNotice(project);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Continuing ${op.toLowerCase()}...`,
        () => GitService.ContinueOperation(this.gitDirOf(project)),
        project.info.name,
      );
      if (res === "unstaged") {
        await this.refreshGitFor(project);
        await this.showContinueBlockers(project, op);
        return;
      }
      await this.afterOperationStep(project, op, res);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Continue ${op} Failed`,
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole(), this.actAbortOperation(`Abort ${op}`)],
      });
      await this.refreshGitFor(project);
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  private dropContinueNotice(project: ProjectSession) {
    const id = this.continueNotices.get(project.info.root);
    if (id === undefined) return;
    this.continueNotices.delete(project.info.root);
    this.removeNotification(id);
  }

  /** Names what keeps the rebase from continuing and offers the way out. */
  private async showContinueBlockers(project: ProjectSession, op: string) {
    const b = await GitService.GetContinueBlockers(this.gitDirOf(project));
    const clashes = b?.nameClashes ?? [];
    const files = b?.unstaged ?? [];
    if (clashes.length > 0) {
      this.conflictsDialogOpen = false;
      this.nameClashDialog = { root: project.info.root, op, clashes };
      return;
    }
    const shown = files.slice(0, 5).join(", ");
    const more = files.length > 5 ? ` and ${files.length - 5} more` : "";
    const id = this.pushNotification({
      type: "warning",
      sticky: true,
      title: `${op} Needs All Changes Staged`,
      body: files.length
        ? `No conflicts are left, but ${files.length === 1 ? "this file has" : "these files have"} unstaged changes: ${shown}${more}`
        : `Files changed while the ${op.toLowerCase()} was about to continue. Click Continue again.`,
      actions: files.length
        ? [
            {
              label: "Stage and Continue",
              run: () => void this.stageAndContinue(project, files),
            },
            {
              label: "Show Changes",
              run: () => {
                this.conflictsDialogOpen = false;
                this.commitPanelTab = "changes";
                this.sidebarTool = "git";
                this.sidebarVisible = true;
              },
            },
            this.actAbortOperation(`Abort ${op}`),
          ]
        : [],
    });
    this.continueNotices.set(project.info.root, id);
  }

  /** Stages the files a notice named (only those still unstaged) and continues. */
  async stageAndContinue(project: ProjectSession, files: string[]) {
    const dir = this.gitDirOf(project);
    try {
      // The operation may have been aborted or finished in a terminal since the notice appeared.
      const st = await GitService.GetStatus(dir);
      if (!st || st.state === "normal") {
        this.dropContinueNotice(project);
        await this.refreshGitFor(project);
        this.pushNotification({
          type: "info",
          title: "Nothing to Continue",
          body: "The operation is no longer in progress. No files were staged.",
        });
        return;
      }
      const now = (await GitService.GetContinueBlockers(dir))?.unstaged ?? [];
      const todo = files.filter((f) => now.includes(f));
      if (todo.length > 0) await GitService.StageFiles(dir, todo);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Stage Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
      return;
    }
    await this.continueOperation(project);
  }

  /** Keeps one name of every clashing file (after a confirmation) and continues. */
  async settleNameClashes(keep: string[]) {
    const dlg = this.nameClashDialog;
    const project = this.projects.find((p) => p.info.root === dlg?.root);
    if (!dlg || !project) return;
    const dropped = dlg.clashes.flatMap((c) =>
      (c.names ?? []).map((n) => n.path).filter((p) => !keep.includes(p)),
    );
    if (
      !(await confirmDelete({
        title: "Remove Name from Git",
        message: `Git stops tracking the file under ${dropped.length === 1 ? "this name" : "these names"}. The file stays on disk under the name you keep.`,
        items: dropped,
        confirmLabel: "Remove and Continue",
      }))
    )
      return;
    this.gitBusyTracker.begin(project.info.root);
    try {
      for (const path of keep) await GitService.KeepClashingName(this.gitDirOf(project), path);
      this.nameClashDialog = null;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Remove Name Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
      await this.refreshGitFor(project);
      return;
    } finally {
      this.gitBusyTracker.end(project.info.root);
    }
    await this.continueOperation(project);
  }

  /** Skips the commit a rebase, cherry-pick or revert is stopped on and goes on with the next one. */
  async skipOperation() {
    const project = this.activeProject;
    if (!project) return;
    const op = this.operationLabel(project.gitStatus?.state);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        "Skipping commit...",
        () => GitService.SkipOperation(this.gitDirOf(project)),
        project.info.name,
      );
      this.dropContinueNotice(project);
      await this.afterOperationStep(project, op, res);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Skip Failed`,
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
      await this.refreshGitFor(project);
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  private operationLabel(state: string | undefined): string {
    switch (state) {
      case "merging":
        return "Merge";
      case "cherry-picking":
        return "Cherry-Pick";
      case "reverting":
        return "Revert";
      default:
        return "Rebase";
    }
  }

  /** Shows the result of Continue / Skip: the next stop, or the finished operation. */
  private async afterOperationStep(project: ProjectSession, op: string, res: string) {
    await this.refreshGitFor(project);
    await this.refreshTree();
    if (res === "conflicts") {
      this.conflictsDialogOpen = true;
      this.pushNotification({
        type: "warning",
        title: "Conflicts to Resolve",
        body: `Resolve the conflicts, then continue the ${op.toLowerCase()}.`,
        actions: [this.actResolveConflicts(), this.actAbortOperation(`Abort ${op}`)],
      });
      return;
    }
    if (res === "empty") {
      this.conflictsDialogOpen = false;
      this.pushNotification({
        type: "warning",
        title: "Nothing Left to Commit",
        body: "After resolving the conflicts this commit has no changes left: the target already contains them. Skip this commit to go on.",
        actions: [
          { label: "Skip Commit", run: () => void this.skipOperation() },
          this.actAbortOperation(`Abort ${op}`),
        ],
      });
      return;
    }
    if (res === "paused") {
      this.pushNotification({
        type: "info",
        title: `${op} Paused`,
        body: `Git stopped without conflicts. Make your changes, then continue the ${op.toLowerCase()}.`,
        actions: [this.actAbortOperation(`Abort ${op}`)],
      });
      return;
    }
    project.activeConflict = null;
    this.conflictsDialogOpen = false;
    await this.reloadAllTabsFor(project);
    if (res === "autostash-conflicts") {
      this.notifyAutostashConflict();
      return;
    }
    this.pushNotification({
      type: "success",
      title: `${op} Completed`,
      body: `Finished the ${op.toLowerCase()} on '${project.gitStatus?.branch || "HEAD"}'.`,
      actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
    });
  }

  /**
   * The operation finished, but putting the user's uncommitted changes back conflicted with
   * the new code. Git kept a copy in the stash list and left conflict markers in the files.
   */
  private notifyAutostashConflict() {
    this.sidebarTool = "git";
    this.sidebarVisible = true;
    this.pushNotification({
      type: "warning",
      title: "Your Changes Conflict with the Update",
      body: "The update itself finished, but your uncommitted changes clash with the new code. The files now contain both versions: resolve the conflicts in the Commit panel. A copy of your changes is kept in Stashes, so nothing is lost.",
      actions: [this.actResolveConflicts(), this.actShowStashes()],
    });
  }

  async toggleBlame() {
    const project = this.activeProject;
    if (!project) return;
    project.blameEnabled = !project.blameEnabled;
    if (project.blameEnabled && this.activeTab && !this.activeTab.isBinary) {
      await this.loadBlameFor(project, this.activeTab.relPath);
    }
  }

  /** A project-relative path (editor, file tree) as git sees it: see lib/git/repoPaths.ts. */
  private gitPathOf(project: ProjectSession, rel: string): string {
    return toGitPath(this.gitBaseOf(project), project.gitStatus?.root, rel);
  }

  /**
   * The folder git runs in for a project: the repository picked for it (in a monorepo whose
   * sub-projects have their own repositories) or the project folder. When the project folder
   * is no repository but sub-projects are, the first of them.
   */
  gitDirOf(project: ProjectSession | null | undefined): string {
    if (!project) return "";
    if (project.remoteHost) return project.info.root;
    return chooseGitDir({
      projectRoot: project.info.root,
      repos: project.gitRepos ?? [],
      chosen: this.settings.gitActiveRepo?.[project.info.root],
    });
  }

  /** The repository the Git tools of the active project work on. */
  get activeGitDir(): string {
    return this.gitDirOf(this.activeProject);
  }

  /** The repositories of the active project (more than one in a monorepo with sub-repos). */
  get activeGitRepos(): RepoLocation[] {
    return this.activeProject?.gitRepos ?? [];
  }

  /** The active repository entry of a project (null when it has none). */
  activeRepoOf(project: ProjectSession | null | undefined): RepoLocation | null {
    if (!project) return null;
    const dir = this.gitDirOf(project);
    return (project.gitRepos ?? []).find((r) => r.root === dir) ?? null;
  }

  /** Looks up the project's repositories (its own and its sub-projects'). */
  async loadGitRepos(project: ProjectSession) {
    if (project.remoteHost) {
      project.gitRepos = [];
      return;
    }
    try {
      project.gitRepos = keepIfSame(
        project.gitRepos,
        (await GitService.FindRepositories(project.info.root)) ?? [],
      );
    } catch {
      project.gitRepos = [];
    }
  }

  /** Switches the Git tools of a project to another of its repositories. */
  async setActiveGitRepo(repoRoot: string, project = this.activeProject) {
    if (!project || this.gitDirOf(project) === repoRoot) return;
    const own = (project.gitRepos ?? []).find((r) => r.rel === "");
    const next = { ...(this.settings.gitActiveRepo ?? {}) };
    if (own?.root === repoRoot || (!own && repoRoot === project.info.root)) {
      delete next[project.info.root];
    } else {
      next[project.info.root] = repoRoot;
    }
    await this.saveSettings({ gitActiveRepo: next });
    // Nothing of the previous repository may stay on screen as if it belonged to this one.
    this.closeDiffTabsByKind(project, "working");
    project.selectedCommitHashes = [];
    project.blameByRelPath = {};
    this.gitRemotes = [];
    this.branchPullRequest = null;
    await this.refreshGitFor(project);
    void this.refreshGitLog();
  }

  /** A project with more than one repository (or only sub-project ones) shows the switcher. */
  hasSeveralRepos(project: ProjectSession | null | undefined): boolean {
    if (!project || project.remoteHost) return false;
    const repos = project.gitRepos ?? [];
    return repos.length > 1 || (repos.length === 1 && repos[0].rel !== "");
  }

  /**
   * Reads the branch, outgoing/incoming commits and changes of every repository of a project
   * with several. Throttled (a few `git status` runs) unless forced: after a push or commit,
   * or when the switcher opens.
   */
  async refreshRepoSummaries(project: ProjectSession | null | undefined, force = false) {
    if (!project || !this.hasSeveralRepos(project)) return;
    const key = project.info.root;
    const now = Date.now();
    if (!force && now - (this.repoSummaryAt.get(key) ?? 0) < 15_000) return;
    this.repoSummaryAt.set(key, now);
    const roots = (project.gitRepos ?? []).map((r) => r.root);
    try {
      const list = (await GitService.GetRepoSummaries(roots)) ?? [];
      const next: Record<string, RepoSummary> = {};
      for (const s of list) next[s.root] = s;
      project.gitRepoSummaries = keepIfSame(project.gitRepoSummaries, next);
    } catch (err) {
      this.log("error", `Repository summaries: ${String(err)}`);
    }
  }

  /**
   * Looks for repositories again (an agent may have run `git init` or cloned one), at most once
   * a minute unless forced. Returns whether the list changed.
   */
  async rescanGitRepos(project: ProjectSession | null | undefined, force = false) {
    if (!project || project.remoteHost || project.gitRepos === null) return false;
    const key = project.info.root;
    const now = Date.now();
    if (!force && now - (this.repoScanAt.get(key) ?? 0) < 60_000) return false;
    this.repoScanAt.set(key, now);
    const before = project.gitRepos;
    const dirBefore = this.gitDirOf(project);
    await this.loadGitRepos(project);
    if (project.gitRepos === before) return false;
    // The repository in use is gone: the Git tools move to the one chooseGitDir picks now.
    if (this.gitDirOf(project) !== dirBefore) await this.refreshGitFor(project);
    await this.refreshRepoSummaries(project, true);
    return true;
  }

  /** Push for several repositories: those of the project with commits to push. */
  async openMultiPush(project = this.activeProject) {
    if (!project) return;
    const repos = project.gitRepos ?? [];
    const out = outgoingRepos(repos, project.gitRepoSummaries);
    if (out.length === 0) return;
    const items: MultiPushItem[] = out.map((r) => ({
      root: r.root,
      name: r.name,
      preview: null,
      error: "",
      checked: true,
    }));
    this.multiPush = { projectRoot: project.info.root, items };
    await Promise.all(
      items.map(async (it) => {
        try {
          const preview = await GitService.GetPushPreview(it.root, "");
          this.updateMultiPushItem(it.root, { preview });
        } catch (err) {
          this.updateMultiPushItem(it.root, { error: this.cleanErr(err), checked: false });
        }
      }),
    );
  }

  private updateMultiPushItem(root: string, patch: Partial<MultiPushItem>) {
    const mp = this.multiPush;
    if (!mp) return;
    this.multiPush = {
      ...mp,
      items: mp.items.map((it) => (it.root === root ? { ...it, ...patch } : it)),
    };
  }

  setMultiPushChecked(root: string, checked: boolean) {
    this.updateMultiPushItem(root, { checked });
  }

  closeMultiPush() {
    this.multiPush = null;
  }

  /** Opens the usual Push dialog for one repository of the list (diffs, target branch, tags). */
  async reviewMultiPushRepo(root: string) {
    const mp = this.multiPush;
    const project = this.projects.find((p) => p.info.root === mp?.projectRoot);
    this.multiPush = null;
    if (!project || project !== this.activeProject) return;
    await this.setActiveGitRepo(root, project);
    await this.openPushDialog("", true);
  }

  /**
   * Pushes the checked repositories one after another, each to its branch's upstream (or the
   * same-named branch, which becomes the upstream). A rejected one does not stop the others.
   * The first rejection is then explained in full with its actions, with the Git tools
   * switched to that repository so those actions apply to it.
   */
  async executeMultiPush() {
    const mp = this.multiPush;
    const project = this.projects.find((p) => p.info.root === mp?.projectRoot);
    if (!mp || !project) return;
    const items = mp.items.filter((it) => it.checked && it.preview);
    if (items.length === 0) return;
    // Accounts first, while the user is looking: a prompt halfway through a batch is easy to
    // miss. Cancelling one leaves that repository out.
    const ready: MultiPushItem[] = [];
    for (const it of items) {
      if (await this.ensureGitAccount(project, it.root)) ready.push(it);
    }
    this.multiPush = null;
    if (ready.length === 0) return;
    this.gitBusyTracker.begin(project.info.root);
    let outcomes;
    try {
      outcomes = await pushEach(ready, (it) => {
        const p = it.preview!;
        const dest = p.targetBranch || p.branch;
        return this.runGitNetworkTask(
          `Pushing '${p.branch}' of ${it.name} to ${p.remote}/${dest}...`,
          () =>
            GitService.PushBranch(it.root, p.branch, p.remote, dest, false, "").catch((e) => {
              // The whole output: the reason is often below git's progress or a hook's output.
              throw new Error(fullErr(e));
            }),
          project,
          ["push"],
          it.root,
        );
      });
    } finally {
      this.gitBusyTracker.end(project.info.root);
    }
    await this.refreshGitFor(project);
    await this.refreshRepoSummaries(project, true);

    const pushed = outcomes.filter((o) => o.ok);
    const failed = outcomes.filter((o) => !o.ok);
    if (pushed.length > 0) {
      this.pushNotification({
        type: failed.length ? "warning" : "success",
        title: failed.length
          ? `Pushed ${pushed.length} of ${outcomes.length} Repositories`
          : pushed.length === 1
            ? "Push Successful"
            : `Pushed ${pushed.length} Repositories`,
        body:
          pushed
            .map((o) => {
              const p = o.item.preview!;
              const n = p.commits?.length ?? 0;
              return `${o.item.name}: ${plural(n, "commit")} to ${p.remote}/${p.targetBranch || p.branch}`;
            })
            // One line each would be clearer, but the balloon folds line breaks.
            .join(", ") +
          (failed.length ? `. Not pushed: ${failed.map((o) => o.item.name).join(", ")}.` : ""),
        actions: [this.actOpenGitLog(), this.actOpenGitConsole()],
      });
    }
    for (const [i, o] of failed.entries()) {
      const p = o.item.preview!;
      const dest = p.targetBranch || p.branch;
      if (i === 0 && project === this.activeProject) {
        await this.setActiveGitRepo(o.item.root, project);
        await this.explainPushRejection(
          project,
          p.branch,
          p.remote,
          dest,
          "",
          o.message,
          o.item.name,
        );
      } else {
        this.pushNotification({
          type: "error",
          title: `Push Failed: ${o.item.name}`,
          body: gitErrorSummary(o.message),
          actions: [
            {
              label: "Push...",
              run: () => {
                void this.setActiveGitRepo(o.item.root, project).then(() =>
                  this.openPushDialog("", true),
                );
              },
            },
            this.actOpenGitConsole(),
          ],
        });
      }
    }
  }

  /** The project folder as git status names it (the server path for SSH projects). */
  private gitBaseOf(project: ProjectSession): string {
    return project.remoteHost && project.remoteRoot ? project.remoteRoot : project.info.root;
  }

  /** Like gitPathOf, but loads the git status first when the repository root isn't known yet. */
  private async gitPathFor(project: ProjectSession, rel: string): Promise<string> {
    if (!project.gitStatus && !project.remoteHost) await this.refreshGitStatusFor(project);
    return this.gitPathOf(project, rel);
  }

  /** The absolute path of a git (repository-relative) path, e.g. from git status. */
  private absOfGitPath(project: ProjectSession, gitRel: string): string {
    const abs = absFromGitPath(this.gitBaseOf(project), project.gitStatus?.root, gitRel);
    // SSH tabs are keyed ssh://<host><server path>.
    return project.remoteHost && project.remoteRoot ? `ssh://${project.remoteHost}${abs}` : abs;
  }

  private async loadGutterFor(project: ProjectSession, relPath: string) {
    if (!project.gitStatus?.isRepo && !project.info.isGitRepo) return;
    if (this.scratches.relOf(relPath) !== null) return; // not in the repository
    try {
      const gitPath = await this.gitPathFor(project, relPath);
      const hunks = await GitService.GetFileGutter(this.gitDirOf(project), gitPath);
      const prev = project.gutterByRelPath[relPath];
      if (prev && keepIfSame(prev, hunks ?? []) === prev) return;
      project.gutterByRelPath = { ...project.gutterByRelPath, [relPath]: hunks ?? [] };
    } catch {
      // ignore
    }
  }

  async revertGutterHunk(relPath: string, patch: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Revert Hunk",
        message: "Discard this change and restore the committed lines?",
        items: [relPath],
        confirmLabel: "Revert",
      }))
    )
      return;
    try {
      await GitService.RevertGutterHunk(this.gitDirOf(project), patch);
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

  /**
   * Blame of one line, for the gutter menu. Uses the annotations already shown, otherwise asks
   * git now: the cache is not refreshed on save while annotations are off, so it can be stale.
   */
  private async blameLineFor(relPath: string, line: number): Promise<BlameLine | null> {
    const project = this.activeProject;
    if (!project?.gitStatus?.isRepo) return null;
    let lines = this.wantsBlame(project) ? project.blameByRelPath[relPath] : undefined;
    if (!lines) {
      try {
        lines =
          (await GitService.GetBlame(
            this.gitDirOf(project),
            await this.gitPathFor(project, relPath),
          )) ?? [];
      } catch (err) {
        this.notify(`Git blame failed: ${String(err)}`);
        return null;
      }
    }
    const info = lines.find((b) => b.line === line) ?? null;
    if (!info || isUncommittedHash(info.hash)) {
      this.notify(`Line ${line} is not committed yet`);
      return null;
    }
    return info;
  }

  async showCommitForLine(relPath: string, line: number) {
    const info = await this.blameLineFor(relPath, line);
    if (info) await this.jumpToCommit(info.hash);
  }

  async copyCommitHashForLine(relPath: string, line: number) {
    const info = await this.blameLineFor(relPath, line);
    if (!info) return;
    await navigator.clipboard?.writeText(info.hash);
    this.notify(`Copied ${info.shortHash}`);
  }

  private async loadBlameFor(project: ProjectSession, relPath: string) {
    if (!project.gitStatus?.isRepo || this.scratches.relOf(relPath) !== null) return;
    try {
      const lines = await GitService.GetBlame(
        this.gitDirOf(project),
        await this.gitPathFor(project, relPath),
      );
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
        if (!project.gitStatus?.isRepo || this.scratches.relOf(relPath) !== null) {
          project.fileHistoryEntries = [];
          return;
        }
        try {
          const entries = await GitService.GetFileHistory(
            this.gitDirOf(project),
            this.gitPathOf(project, relPath),
            150,
          );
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
      await HistoryService.PutLabel(...this.historyKey(project, relPath), label);
      await this.loadLocalHistoryFor(project, relPath);
      this.notify(`Saved checkpoint "${label}"`);
    } catch (err) {
      this.notify(`Put Label failed: ${String(err)}`);
    }
  }

  async stageFiles(paths: string[]) {
    const project = this.activeProject;
    if (!project || paths.length === 0) return;
    await this.ensureSavedBeforeGit();
    try {
      if (project.remoteHost && project.remoteRoot) {
        await RemoteService.RemoteGitStage(project.remoteHost, project.remoteRoot, paths);
      } else {
        await GitService.StageFiles(this.gitDirOf(project), paths);
      }
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Stage failed: ${String(err)}`);
    }
  }

  async unstageFiles(paths: string[]) {
    const project = this.activeProject;
    if (!project || paths.length === 0) return;
    try {
      if (project.remoteHost && project.remoteRoot) {
        await RemoteService.RemoteGitUnstage(project.remoteHost, project.remoteRoot, paths);
      } else {
        await GitService.UnstageFiles(this.gitDirOf(project), paths);
      }
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Unstage failed: ${String(err)}`);
    }
  }

  async stageAll() {
    const project = this.activeProject;
    if (!project) return;
    await this.ensureSavedBeforeGit();
    try {
      if (project.remoteHost && project.remoteRoot) {
        await RemoteService.RemoteGitStage(project.remoteHost, project.remoteRoot, []);
      } else {
        await GitService.StageAll(this.gitDirOf(project));
      }
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Stage all failed: ${String(err)}`);
    }
  }

  async unstageAll() {
    const project = this.activeProject;
    if (!project) return;
    try {
      if (project.remoteHost && project.remoteRoot) {
        await RemoteService.RemoteGitUnstage(project.remoteHost, project.remoteRoot, []);
      } else {
        await GitService.UnstageAll(this.gitDirOf(project));
      }
      await this.refreshGitStatusFor(project);
    } catch (err) {
      this.notify(`Unstage all failed: ${String(err)}`);
    }
  }

  async discardFiles(paths: string[]) {
    const project = this.activeProject;
    if (!project || paths.length === 0) return;
    if (
      !(await confirmDelete({
        title: "Rollback Changes",
        message: `Discard local changes in ${plural(paths.length, "file")}? New files are deleted, modified files go back to their committed state.`,
        items: paths,
        confirmLabel: "Rollback",
      }))
    )
      return;
    try {
      if (project.remoteHost && project.remoteRoot) {
        await RemoteService.RemoteGitDiscard(project.remoteHost, project.remoteRoot, paths);
      } else {
        await GitService.DiscardFiles(this.gitDirOf(project), paths);
      }
      await this.refreshGitStatusFor(project);
      for (const rel of paths) {
        const abs = this.absOfGitPath(project, rel);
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
      await GitService.StageHunk(this.gitDirOf(project), patch);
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
      await GitService.UnstageHunk(this.gitDirOf(project), patch);
      await this.refreshGitStatusFor(project);
      this.notify("Unstaged hunk");
    } catch (err) {
      this.notify(`Unstage hunk failed: ${String(err)}`);
    }
  }

  async discardHunk(patch: string) {
    const project = this.activeProject;
    if (!project) return;
    {
      const m = /^\+\+\+ b\/(.+)$/m.exec(patch) ?? /^--- a\/(.+)$/m.exec(patch);
      const ok = await confirmDelete({
        title: "Revert Hunk",
        message: "Discard this change and restore the committed lines?",
        items: m ? [m[1]] : undefined,
        confirmLabel: "Revert",
      });
      if (!ok) return;
    }
    try {
      await GitService.DiscardHunk(this.gitDirOf(project), patch);
      await this.refreshGitStatusFor(project);
      this.notify("Reverted hunk");
    } catch (err) {
      this.notify(`Revert hunk failed: ${String(err)}`);
    }
  }

  /**
   * Puts one block of a commit's diff back the way it was before the commit, in the working
   * file. The backend places the block by its surrounding lines and writes nothing when the
   * file changed there since the commit.
   */
  async restoreCommitChunk(diff: ActiveDiffTab, range: ChunkLines) {
    const project = this.activeProject;
    if (!project || project.remoteHost || diff.kind !== "commit" || !diff.commitHash) return;
    const short = diff.commitHash.slice(0, 7);
    const ok = await confirmDelete({
      title: "Restore Lines",
      message: `Put these lines back the way they were before commit ${short}?`,
      items: [diff.relPath],
      detail:
        "Only your working copy changes; other edits in the file stay. " +
        "The current content is saved to Local History first.",
      confirmLabel: "Restore",
    });
    if (!ok) return;
    if (
      !(await this.saveBeforeCommitRestore(project, diff, `Before restoring lines from ${short}^`))
    )
      return;
    try {
      await GitService.RestoreCommitChunk(diff.repoRoot, diff.commitHash, diff.relPath, range);
      await this.afterCommitRestore(project, diff);
      this.notify(`Restored lines from before ${short}`);
    } catch (err) {
      this.notify(`Restore failed: ${this.cleanErr(err)}`);
    }
  }

  /** Writes a commit diff's file as it was before the commit (deletes it if the commit added it). */
  async restoreFileBeforeCommit(diff: ActiveDiffTab) {
    const project = this.activeProject;
    if (!project || project.remoteHost || diff.kind !== "commit" || !diff.commitHash) return;
    const short = diff.commitHash.slice(0, 7);
    let existed: boolean;
    try {
      existed = await GitService.FileExistedBeforeCommit(
        diff.repoRoot,
        diff.commitHash,
        diff.relPath,
      );
    } catch (err) {
      this.notify(`Restore failed: ${this.cleanErr(err)}`);
      return;
    }
    const uncommitted = (project.gitStatus?.changes ?? []).some((c) => c.path === diff.relPath);
    const notes: string[] = [];
    if (uncommitted) notes.push("This file has uncommitted changes; they will be overwritten.");
    notes.push("The current content is saved to Local History first.");
    const ok = await confirmDelete({
      title: existed ? "Restore Previous Version" : "Delete File",
      message: existed
        ? `Replace the file with its version from before commit ${short}?`
        : `This file did not exist before commit ${short}. Delete it from your working copy?`,
      items: [diff.relPath],
      detail: notes.join(" "),
      confirmLabel: existed ? "Restore" : "Delete",
    });
    if (!ok) return;
    if (!(await this.saveBeforeCommitRestore(project, diff, `Before restoring from ${short}^`)))
      return;
    try {
      const result = await GitService.RestoreFileBeforeCommit(
        diff.repoRoot,
        diff.commitHash,
        diff.relPath,
      );
      await this.afterCommitRestore(project, diff);
      this.notify(
        result === "deleted"
          ? `Deleted ${diff.relPath}`
          : result === "unchanged"
            ? `${diff.relPath} is already gone`
            : `Restored ${diff.relPath} from before ${short}`,
      );
    } catch (err) {
      this.notify(`Restore failed: ${this.cleanErr(err)}`);
    }
  }

  /**
   * Before a commit restore writes the file: saves its unsaved edits (so the editor and the
   * disk agree) and keeps the current content in Local History to undo from. False stops
   * the restore.
   */
  private async saveBeforeCommitRestore(
    project: ProjectSession,
    diff: ActiveDiffTab,
    label: string,
  ): Promise<boolean> {
    const abs = this.absOfGitPath(project, diff.relPath);
    const tab = project.tabs.find((t) => t.id === abs);
    if (tab?.dirty && !(await this.saveTab(project, tab.id, true))) {
      this.notify("Restore stopped: save the file first");
      return false;
    }
    const rel = projectPathOfGit(this.gitBaseOf(project), project.gitStatus?.root, diff.relPath);
    if (!rel) return true; // outside the project: Local History does not track it
    try {
      await HistoryService.PutLabel(project.info.root, rel, label);
    } catch (err) {
      const msg = this.cleanErr(err);
      // Nothing to keep when the file is not there (a file the commit deleted).
      if (!/no such file|cannot find/i.test(msg)) {
        this.notify(`Restore stopped: could not save a Local History copy (${msg})`);
        return false;
      }
    }
    return true;
  }

  private async afterCommitRestore(project: ProjectSession, diff: ActiveDiffTab) {
    const abs = this.absOfGitPath(project, diff.relPath);
    if (project.tabs.some((t) => t.id === abs)) await this.reloadTabFor(project, abs);
    await this.refreshGitStatusFor(project);
    this.log("info", `[${project.info.name}] Restored ${diff.relPath} from ${diff.commitHash}^`);
  }

  /** What Settings → Git → Commit Message rules find wrong with a message (empty when fine). */
  commitMessageProblems(message: string): string[] {
    const git = this.gitFor(this.activeProject);
    const conventional = !!git.commitConvention;
    return checkCommitMessage(message, {
      conventional,
      requireIssue: !!git.commitRequireIssue,
      issuePattern: git.commitIssuePattern ?? "",
      maxHeader: conventional ? 72 : 0,
    });
  }

  async commitChanges(andPush = false, ignoreRules = false) {
    const project = this.activeProject;
    if (!project) return;
    const msg = project.commitMessage.trim();
    const isAmend = project.commitAmend;
    if (!msg && !isAmend) {
      this.pushNotification({
        type: "warning",
        title: "Commit Message Required",
        body: "Enter a commit message before committing.",
      });
      return;
    }
    if (msg && !ignoreRules && this.gitFor(project).commitConvention === "block") {
      const problems = this.commitMessageProblems(msg);
      if (problems.length) {
        this.pushNotification({
          type: "warning",
          title: "Commit Message Doesn't Follow the Rules",
          body: `${problems.join(" ")} Nothing was committed.`,
          actions: [{ label: "Commit Anyway", run: () => void this.commitChanges(andPush, true) }],
        });
        return;
      }
    }

    if (!(await this.ensureGitAccount(project))) return;

    const stagedCount = (project.gitStatus?.changes ?? []).filter(
      (c) => !c.conflicted && (c.staged === "full" || c.staged === "partial"),
    ).length;

    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.ensureSavedBeforeGit();
      await this.runBackgroundTask(
        isAmend ? "Amending commit..." : "Committing changes...",
        () =>
          project.remoteHost && project.remoteRoot
            ? RemoteService.RemoteGitCommit(project.remoteHost, project.remoteRoot, msg, isAmend)
            : GitService.Commit(this.gitDirOf(project), msg, isAmend),
        project.info.name,
      );
      project.commitMessage = "";
      project.commitAmend = false;
      this.closeDiffTabsByKind(project, "working");
      await this.refreshGitFor(project);
      const firstLine = msg.split(/\r?\n/)[0] || "(amended)";
      const filesPart =
        stagedCount > 0 ? `${stagedCount} file${stagedCount === 1 ? "" : "s"} committed: ` : "";
      this.pushNotification({
        type: "success",
        title: isAmend ? "Commit Amended" : "Commit Successful",
        body: `${filesPart}${firstLine}`,
        actions: andPush ? [this.actOpenGitLog()] : [this.actOpenPush(), this.actOpenGitLog()],
      });
      if (andPush) {
        await this.openPushDialog();
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Commit Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async checkoutBranch(name: string) {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.confirmLeaveDetached(project))) return;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Checking out '${name}'...`,
        () =>
          project.remoteHost && project.remoteRoot
            ? RemoteService.RemoteGitCheckout(project.remoteHost, project.remoteRoot, name)
            : GitService.CheckoutBranch(this.gitDirOf(project), name),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: "Checked Out Branch",
        // A remote branch is checked out as its local branch (origin/feat → feat).
        body:
          project.gitStatus?.branch && project.gitStatus.branch !== name
            ? `Switched to '${project.gitStatus.branch}' (tracks '${name}').`
            : `Switched to '${name}'.`,
        actions: [this.actOpenGitLog()],
      });
    } catch (err) {
      const msg = this.cleanErr(err);
      if (!project.remoteHost && /would be overwritten by checkout/.test(msg)) {
        this.pushNotification({
          type: "warning",
          title: "Your Changes Block the Switch",
          body: `Some uncommitted changes touch files that are different on '${name}'. Scarp can put your changes aside (stash them), switch to '${name}', and you can bring them back later.`,
          actions: [
            { label: "Stash & Switch", run: () => void this.stashAndCheckout(name) },
            this.actOpenGitConsole(),
          ],
        });
        return;
      }
      this.pushNotification({
        type: "error",
        title: `Checkout '${name}' Failed`,
        body: msg,
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async createBranch(name: string, checkout = true, startPoint = "") {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Creating branch '${name}'...`,
        () =>
          project.remoteHost && project.remoteRoot
            ? RemoteService.RemoteGitCreateBranch(
                project.remoteHost,
                project.remoteRoot,
                name,
                startPoint,
              )
            : GitService.CreateBranch(this.gitDirOf(project), name, startPoint, checkout),
        project.info.name,
      );
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Branch Created",
        body: checkout ? `Created and checked out '${name}'.` : `Created branch '${name}'.`,
        actions: [this.actOpenGitLog()],
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Create Branch Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async renameBranch(oldName: string, newName: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Renaming '${oldName}' → '${newName}'...`,
        () => GitService.RenameBranch(this.gitDirOf(project), oldName, newName),
        project.info.name,
      );
      const pins = this.pinnedBranchRefs;
      const moved = renamePin(pins, oldName, newName);
      if (moved !== pins) this.savePinnedBranchRefs(this.branchPinKey(), moved);
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Branch Renamed",
        body: `Renamed '${oldName}' to '${newName}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Rename Branch Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async checkoutRevision(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.confirmLeaveDetached(project))) return;
    const short = hash.slice(0, 7);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Checking out ${short}...`,
        () => GitService.CheckoutRevision(this.gitDirOf(project), hash),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "info",
        title: "Checked Out Revision",
        body: `HEAD is now detached at ${short}.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Checkout Revision Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /** Stashes uncommitted changes (new files included), then switches to the branch. */
  async stashAndCheckout(name: string) {
    const project = this.activeProject;
    if (!project) return;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const stashMsg = await this.runBackgroundTask(
        `Stashing changes and switching to '${name}'...`,
        () => GitService.StashAndCheckout(this.gitDirOf(project), name),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: `Switched to '${name}'`,
        body: stashMsg
          ? `Your uncommitted changes were put aside in Stashes as "${stashMsg}". Restore them from there when you need them.`
          : `Switched to '${name}'.`,
        actions: [this.actShowStashes()],
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Checkout '${name}' Failed`,
        body: this.cleanErr(err),
        actions: [this.actShowStashes(), this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /**
   * Before leaving a detached HEAD: commits made there are on no branch and only Reflog
   * finds them afterwards, so ask first.
   */
  private async confirmLeaveDetached(project: ProjectSession): Promise<boolean> {
    if (project.remoteHost || !project.gitStatus?.detached || project.gitStatus.state !== "normal")
      return true;
    let n: number;
    try {
      n = await GitService.UnreachableAfterLeavingHead(this.gitDirOf(project));
    } catch {
      return true;
    }
    if (n === 0) return true;
    return confirmDelete({
      title: "Leave Commits Behind?",
      message: `${plural(n, "commit")} made here ${n === 1 ? "is" : "are"} not on any branch. After switching away, only Reflog can find ${n === 1 ? "it" : "them"}.`,
      detail: "Cancel and use Create Branch Here in the Commit panel to keep them on a branch.",
      confirmLabel: "Switch Anyway",
    });
  }

  /** Removes a stale .git/index.lock left by a crashed or killed Git command. */
  async removeStaleIndexLock() {
    const project = this.activeProject;
    if (!project || project.remoteHost) return;
    if (
      !(await confirmDelete({
        title: "Remove Git Lock File",
        message:
          "Git refuses to work because a lock file (.git/index.lock) is left over, usually from a Git command that crashed or was stopped. Remove it?",
        detail:
          "Only do this when no other Git program (terminal, another editor) is working in this project right now.",
        confirmLabel: "Remove Lock File",
      }))
    )
      return;
    try {
      await GitService.RemoveStaleIndexLock(this.gitDirOf(project));
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Lock File Removed",
        body: "Git can work in this project again. Retry what you were doing.",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Lock File Not Removed",
        body: this.cleanErr(err),
      });
    }
  }

  /** Moves the branch back to where it was before the last rebase, merge, pull, reset, drop, squash... */
  async undoLastOperation() {
    const project = this.activeProject;
    if (!project || project.remoteHost) return;
    let op: Awaited<ReturnType<typeof GitService.GetLastOperation>>;
    try {
      op = await GitService.GetLastOperation(this.gitDirOf(project));
    } catch (err) {
      this.pushNotification({ type: "error", title: "Undo Failed", body: this.cleanErr(err) });
      return;
    }
    if (!op) {
      this.pushNotification({
        type: "info",
        title: "Nothing to Undo",
        body: "No rebase, merge, pull, reset or history edit was done in this session. Reflog can still find older states.",
        actions: [{ label: "Open Reflog", run: () => void this.openReflogModal() }],
      });
      return;
    }
    if (!op.canUndo) {
      this.pushNotification({
        type: "warning",
        title: `Can't Undo ${op.name}`,
        body: op.reason,
        actions: [{ label: "Open Reflog", run: () => void this.openReflogModal() }],
      });
      return;
    }
    if (
      !(await confirmDelete({
        title: `Undo ${op.name}`,
        message: `Move '${op.branch}' back to where it was before the ${op.name.toLowerCase()} (${op.before.slice(0, 7)})?`,
        detail: "Uncommitted changes are kept. You can undo this again.",
        confirmLabel: "Undo",
      }))
    )
      return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runBackgroundTask(
        `Undoing ${op.name.toLowerCase()}...`,
        () => GitService.UndoLastOperation(this.gitDirOf(project)),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: `${op.name} Undone`,
        body: msg,
        actions: [
          { label: "Redo", run: () => void this.undoLastOperation() },
          this.actOpenGitLog(),
        ],
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Undo Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /** Conflict stops seen per repository in this session, for the "remember resolutions" offer. */
  private conflictStops = new Map<string, number>();
  private rerereOffered = new Set<string>();

  /**
   * Called when a repository newly has conflicts. From the second time on (conflicts keep
   * coming back, typical when rebasing often), offer once to let Git remember resolutions.
   */
  private async noteConflictStop(project: ProjectSession) {
    const root = project.info.root;
    const n = (this.conflictStops.get(root) ?? 0) + 1;
    this.conflictStops.set(root, n);
    if (n < 2 || this.rerereOffered.has(root) || project.remoteHost) return;
    this.rerereOffered.add(root);
    let state: string;
    try {
      state = await GitService.GetRerereState(this.gitDirOf(project));
    } catch {
      return;
    }
    if (state !== "off") return;
    this.pushNotification({
      type: "info",
      title: "Conflicts Again?",
      body: "Scarp can remember how you resolve conflicts in this project and apply the same fix automatically when the same conflict comes back (handy when you rebase often).",
      sticky: true,
      actions: [
        { label: "Remember Resolutions", run: () => void this.setRerere("on") },
        { label: "No, Thanks", run: () => void this.setRerere("declined") },
      ],
    });
  }

  /** Turns remembered conflict resolutions on or off for the active project ("declined" = don't offer again). */
  async setRerere(state: "on" | "off" | "declined") {
    const project = this.activeProject;
    if (!project || project.remoteHost) return;
    try {
      await GitService.SetRerereState(this.gitDirOf(project), state);
      if (state !== "declined") {
        this.pushNotification({
          type: "success",
          title:
            state === "on"
              ? "Conflict Resolutions Remembered"
              : "Conflict Resolutions Not Remembered",
          body:
            state === "on"
              ? "When the same conflict comes back, Git applies your earlier fix. Review it before continuing."
              : "Git no longer reuses earlier conflict fixes in this project.",
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Setting Not Saved",
        body: this.cleanErr(err),
      });
    }
  }

  async getRerereState(): Promise<string> {
    const project = this.activeProject;
    if (!project || project.remoteHost) return "off";
    try {
      return await GitService.GetRerereState(this.gitDirOf(project));
    } catch {
      return "off";
    }
  }

  async undoLastCommit() {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        "Undoing last commit...",
        () => GitService.UndoLastCommit(this.gitDirOf(project)),
        project.info.name,
      );
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "info",
        title: "Last Commit Undone",
        body: "Changes from the last commit were kept staged in your working tree.",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Undo Commit Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async dropCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Drop Commit",
        message:
          "Remove this commit from the branch history? Later commits are rebased on top of its parent.",
        items: [hash.slice(0, 7)],
        confirmLabel: "Drop",
      }))
    )
      return;
    const short = hash.slice(0, 7);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Dropping commit ${short}...`,
        () => GitService.DropCommit(this.gitDirOf(project), hash),
        project.info.name,
      );
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Drop Commit Paused on Conflicts",
          body: `Dropping ${short} caused conflicts.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Rebase")],
        });
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Commit Dropped",
          body: `Removed commit ${short} from branch history.`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Drop Commit Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async rewordCommit(hash: string, newMessage: string) {
    const project = this.activeProject;
    if (!project) return;
    const short = hash.slice(0, 7);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Rewording ${short}...`,
        () => GitService.RewordCommit(this.gitDirOf(project), hash, newMessage),
        project.info.name,
      );
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Commit Message Updated",
        body: `Updated commit message for ${short}.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Edit Commit Message Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async createTag(tagName: string, hash: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Creating tag '${tagName}'...`,
        () => GitService.CreateTag(this.gitDirOf(project), tagName, hash),
        project.info.name,
      );
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Tag Created",
        body: `Created tag '${tagName}' at ${hash.slice(0, 7)}.`,
        actions: [this.actOpenPush()],
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Create Tag Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async deleteRemoteBranch(remoteBranchName: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Delete Remote Branch",
        message:
          "Delete this branch on the remote? It disappears for everyone who uses the repository.",
        items: [remoteBranchName],
      }))
    )
      return;
    if (!(await this.ensureGitAccount(project))) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runBackgroundTask(
        `Deleting remote branch '${remoteBranchName}'...`,
        () => GitService.DeleteRemoteBranch(this.gitDirOf(project), "", remoteBranchName),
        project.info.name,
      );
      if (project.gitLogBranchFilter === remoteBranchName) {
        project.gitLogBranchFilter = "ALL";
      }
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Remote Branch Deleted",
        body: msg || `Deleted '${remoteBranchName}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Delete Remote Branch Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async fetchPruneRepo() {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runGitNetworkTask(
        "Fetching & pruning remotes...",
        () => GitService.FetchPrune(this.gitDirOf(project)),
        project,
        ["fetch"],
      );
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Fetch & Prune Completed",
        body: msg || "All remotes fetched and pruned.",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Fetch & Prune Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async checkoutTag(tagName: string) {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.confirmLeaveDetached(project))) return;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Checking out tag '${tagName}'...`,
        () => GitService.CheckoutTag(this.gitDirOf(project), tagName),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "info",
        title: "Checked Out Tag",
        body: `HEAD is now at tag '${tagName}' (detached HEAD).`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Checkout Tag Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async pushTag(tagName: string, remote = "") {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runGitNetworkTask(
        `Pushing tag '${tagName}'...`,
        () => GitService.PushTag(this.gitDirOf(project), remote, tagName),
        project,
        ["push"],
      );
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Tag Pushed",
        body: msg || `Pushed tag '${tagName}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Push Tag Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async deleteLocalTag(tagName: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Delete Tag",
        message: "Delete this local tag? The tag on the remote, if any, is kept.",
        items: [tagName],
      }))
    )
      return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await GitService.DeleteLocalTag(this.gitDirOf(project), tagName);
      if (project.gitLogBranchFilter === tagName) {
        project.gitLogBranchFilter = "ALL";
      }
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Local Tag Deleted",
        body: `Deleted local tag '${tagName}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Delete Tag Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async deleteRemoteTag(tagName: string, remote = "") {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Delete Remote Tag",
        message: `Delete this tag on ${remote || "the remote"}? The local tag is kept.`,
        items: [tagName],
      }))
    )
      return;
    if (!(await this.ensureGitAccount(project))) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runBackgroundTask(
        `Deleting remote tag '${tagName}'...`,
        () => GitService.DeleteRemoteTag(this.gitDirOf(project), remote, tagName),
        project.info.name,
      );
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Remote Tag Deleted",
        body: msg || `Deleted remote tag '${tagName}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Delete Remote Tag Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async deleteTagBoth(tagName: string, remote = "") {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Delete Tag Everywhere",
        message: `Delete this tag locally and on ${remote || "the remote"}?`,
        items: [tagName],
      }))
    )
      return;
    if (!(await this.ensureGitAccount(project))) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Deleting tag '${tagName}' locally & on remote...`,
        async () => {
          try {
            await GitService.DeleteRemoteTag(this.gitDirOf(project), remote, tagName);
          } catch {
            // Remote tag might not exist; still remove local tag.
          }
          await GitService.DeleteLocalTag(this.gitDirOf(project), tagName);
        },
        project.info.name,
      );
      if (project.gitLogBranchFilter === tagName) {
        project.gitLogBranchFilter = "ALL";
      }
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Tag Deleted",
        body: `Deleted tag '${tagName}' locally and on remote.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Delete Tag Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async checkoutFileFromCommit(hash: string, relPath: string, useParent = false) {
    const project = this.activeProject;
    if (!project) return;
    const ref = useParent ? `${hash}^` : hash;
    if (
      !(await confirmDelete({
        title: useParent ? "Revert File to Parent" : "Checkout File from Commit",
        message: `Overwrite the file in the working tree with its version from ${hash.slice(0, 7)}${useParent ? "^" : ""}? Uncommitted changes in it are lost.`,
        items: [relPath],
        confirmLabel: useParent ? "Revert" : "Overwrite",
      }))
    )
      return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await GitService.CheckoutFileFromCommit(this.gitDirOf(project), ref, relPath);
      await this.refreshGitFor(project);
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: useParent ? "File Reverted to Parent" : "File Restored from Commit",
        body: `Restored '${relPath}' from ${ref.slice(0, 8)}.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Restore File Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async cherryPickCommits(hashes: string[]) {
    const project = this.activeProject;
    if (!project || hashes.length === 0) return;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Cherry-picking ${hashes.length} commit(s)...`,
        () => GitService.CherryPickCommits(this.gitDirOf(project), hashes),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "CONFLICT") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Cherry-Pick Paused on Conflicts",
          body: "Resolve merge conflicts to finish cherry-picking.",
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Cherry-Pick")],
        });
      } else if (res === "already-applied") {
        this.pushNotification({
          type: "info",
          title: "Already Applied",
          body: "The branch already has the changes of these commits. Nothing changed.",
        });
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Cherry-Pick Successful",
          body: res || `Cherry-picked ${hashes.length} commit(s).`,
          actions: [this.actUndoLastOperation()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Cherry-Pick Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async dropCommits(hashes: string[]) {
    const project = this.activeProject;
    if (!project || hashes.length === 0) return;
    if (
      !(await confirmDelete({
        title: hashes.length === 1 ? "Drop Commit" : "Drop Commits",
        message: `Remove ${plural(hashes.length, "commit")} from the branch history? Later commits are rebased.`,
        items: hashes.map((h) => h.slice(0, 7)),
        confirmLabel: "Drop",
      }))
    )
      return;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Dropping ${hashes.length} commit(s)...`,
        () => GitService.DropCommits(this.gitDirOf(project), hashes),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Drop Commits Hit Conflicts",
          body: "Resolve conflicts or abort rebase.",
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Rebase")],
        });
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else {
        await this.reloadAllTabsFor(project);
        project.selectedCommitHashes = [];
        project.multiCommitFiles = [];
        this.pushNotification({
          type: "success",
          title: "Commits Dropped",
          body: `Removed ${hashes.length} commit(s) from current branch.`,
          actions: [this.actUndoLastOperation()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Drop Commits Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async squashCommits(hashes: string[], newMessage: string) {
    const project = this.activeProject;
    if (!project || hashes.length < 2) return;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Squashing ${hashes.length} commits...`,
        () => GitService.SquashCommits(this.gitDirOf(project), hashes, newMessage),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Squash Paused on Conflicts",
          body: "Resolve conflicts or abort rebase.",
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Rebase")],
        });
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else {
        await this.reloadAllTabsFor(project);
        project.selectedCommitHashes = [];
        project.multiCommitFiles = [];
        this.pushNotification({
          type: "success",
          title: "Commits Squashed",
          body: `Combined ${hashes.length} commits into one.`,
          actions: [this.actUndoLastOperation()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Squash Commits Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async openBranchCompare(targetRef: string, baseRef = "") {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo) return;
    this.branchCompareModalOpen = true;
    this.branchCompareLoading = true;
    this.branchCompareData = null;
    try {
      const data = await GitService.CompareBranches(this.gitDirOf(project), baseRef, targetRef);
      this.branchCompareData = data ?? null;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Compare Branches Failed",
        body: this.cleanErr(err),
      });
      this.branchCompareModalOpen = false;
    } finally {
      this.branchCompareLoading = false;
    }
  }

  async openBranchCompareDiff(baseRef: string, targetRef: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const diff = await GitService.GetBranchCompareFileDiff(
        this.gitDirOf(project),
        baseRef,
        targetRef,
        relPath,
      );
      if (!diff) return;
      this.branchCompareModalOpen = false;
      this.openDiffInTab(project, {
        kind: "commit",
        repoRoot: this.gitDirOf(project),
        relPath,
        staged: false,
        commitHash: `${baseRef}..${targetRef}`,
        diff,
      });
    } catch (err) {
      this.notify(`Branch diff error: ${String(err)}`);
    }
  }

  /** Git Log → More → Clean Up Branches: merged, remote-deleted and stale local branches. */
  async openBranchCleanup() {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo || project.remoteHost) return;
    this.branchCleanupList = [];
    this.branchCleanupOpen = true;
    await this.loadBranchCleanup();
  }

  async loadBranchCleanup() {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo || project.remoteHost) return;
    this.branchCleanupLoading = true;
    try {
      const list = await GitService.GetCleanupBranches(this.gitDirOf(project), {
        bases: parseWatchedBranches(this.gitFor(project).cleanupBases ?? ""),
        staleDays: this.gitFor(project).cleanupStaleDays ?? 0,
        exclude: parseWatchedBranches(this.gitFor(project).cleanupExclude ?? ""),
      });
      this.branchCleanupList = list ?? [];
    } catch (err) {
      this.notify(`Clean Up Branches: ${this.cleanErr(err)}`);
      this.branchCleanupList = [];
    } finally {
      this.branchCleanupLoading = false;
    }
  }

  /**
   * Deletes the chosen branches after a confirmation. A branch that got new commits since the
   * list was loaded is kept. The result offers Restore, which recreates each deleted branch at
   * the commit it pointed at.
   */
  async deleteCleanupBranches(selected: CleanupBranch[], warning: string): Promise<boolean> {
    const project = this.activeProject;
    if (!project || selected.length === 0) return false;
    if (
      !(await confirmDelete({
        title: "Delete Branches",
        message: `Delete ${plural(selected.length, "local branch", "local branches")}? Remote branches are not touched.`,
        items: selected.map((b) => b.name),
        detail: warning || undefined,
        confirmLabel: `Delete ${plural(selected.length, "Branch", "Branches")}`,
      }))
    )
      return false;
    const expected: Record<string, string> = {};
    for (const b of selected) expected[b.name] = b.hash;
    let res: { name: string; hash: string; error: string }[];
    try {
      res = (await GitService.DeleteBranches(this.gitDirOf(project), expected)) ?? [];
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Delete Branches Failed",
        body: this.cleanErr(err),
      });
      return false;
    }
    await this.refreshGitFor(project);
    const deleted = res.filter((r) => !r.error);
    const failed = res.filter((r) => r.error);
    const restore = async () => {
      for (const d of deleted) {
        try {
          await GitService.CreateBranch(this.gitDirOf(project), d.name, d.hash, false);
        } catch (err) {
          this.notify(`Restore '${d.name}': ${this.cleanErr(err)}`);
        }
      }
      await this.refreshGitFor(project);
      this.notify(`Restored ${plural(deleted.length, "branch", "branches")}`);
    };
    this.pushNotification({
      type: failed.length ? "warning" : "success",
      group: "Git",
      title: "Branches Cleaned Up",
      body:
        `Deleted ${plural(deleted.length, "branch", "branches")}.` +
        (failed.length ? ` Kept: ${failed.map((f) => `${f.name} (${f.error})`).join("; ")}.` : ""),
      sticky: deleted.length > 0,
      actions: deleted.length ? [{ label: "Restore", run: () => void restore() }] : [],
    });
    await this.loadBranchCleanup();
    return true;
  }

  async openReflogModal() {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo) return;
    this.reflogModalOpen = true;
    await this.loadReflog();
  }

  async loadReflog() {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo) return;
    this.reflogLoading = true;
    try {
      const rows = await GitService.GetReflog(this.gitDirOf(project), 120);
      this.reflogEntries = rows ?? [];
    } catch (err) {
      this.notify(`Reflog error: ${String(err)}`);
      this.reflogEntries = [];
    } finally {
      this.reflogLoading = false;
    }
  }

  async openRemotesModal(reason: "" | "push" = "") {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo) return;
    this.remotesModalReason = reason;
    this.remoteTests = {};
    this.remotesModalOpen = true;
    await this.loadRemotes();
  }

  async loadRemotes() {
    const project = this.activeProject;
    if (!project || !project.gitStatus?.isRepo) return;
    try {
      const list = await GitService.GetRemotes(this.gitDirOf(project));
      this.gitRemotes = list ?? [];
    } catch (err) {
      this.notify(`Remotes error: ${String(err)}`);
      this.gitRemotes = [];
    }
  }

  async addRemote(name: string, url: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.AddRemote(this.gitDirOf(project), name, url);
      await this.loadRemotes();
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Remote Added",
        body: `Added remote '${name}'.`,
      });
      if (this.remotesModalReason === "push") {
        this.closeRemotesModal();
        await this.openPushDialog();
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Add Remote Failed",
        body: this.cleanErr(err),
      });
    }
  }

  async setRemoteURL(name: string, url: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.SetRemoteURL(this.gitDirOf(project), name, url);
      await this.loadRemotes();
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Remote Updated",
        body: `Updated URL for '${name}'. Fetch to see its branches.`,
        actions: [{ label: "Fetch Now", run: () => void this.fetchRepo() }],
      });
      const { [name]: _old, ...tests } = this.remoteTests;
      this.remoteTests = tests;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Update Remote Failed",
        body: this.cleanErr(err),
      });
    }
  }

  async renameRemote(oldName: string, newName: string): Promise<boolean> {
    const project = this.activeProject;
    if (!project) return false;
    try {
      await GitService.RenameRemote(this.gitDirOf(project), oldName, newName);
      await this.loadRemotes();
      await this.refreshGitFor(project);
      const { [oldName]: _old, ...tests } = this.remoteTests;
      this.remoteTests = tests;
      this.pushNotification({
        type: "success",
        title: "Remote Renamed",
        body: `'${oldName}' → '${newName}'.`,
      });
      return true;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Rename Remote Failed",
        body: this.cleanErr(err),
      });
      return false;
    }
  }

  async removeRemote(name: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Remove Remote",
        message:
          "Remove this remote from the repository? Its remote-tracking branches are removed too.",
        items: [name],
        confirmLabel: "Remove",
      }))
    )
      return;
    try {
      await GitService.RemoveRemote(this.gitDirOf(project), name);
      await this.loadRemotes();
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: "Remote Removed",
        body: `Removed remote '${name}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Remove Remote Failed",
        body: this.cleanErr(err),
      });
    }
  }

  closeRemotesModal() {
    this.remotesModalOpen = false;
    this.remotesModalReason = "";
    this.remoteTests = {};
  }

  /** Test Connection: can this project reach the remote with its Git account? */
  async testRemote(name: string) {
    const project = this.activeProject;
    if (!project || project.remoteHost) return;
    if (!(await this.ensureGitAccount(project))) return;
    this.remoteTests = { ...this.remoteTests, [name]: "testing" };
    try {
      const res = await GitService.TestRemote(this.gitDirOf(project), name);
      if (res) this.remoteTests = { ...this.remoteTests, [name]: res };
    } catch (err) {
      this.remoteTests = {
        ...this.remoteTests,
        [name]: { ok: false, branches: 0, empty: false, error: this.cleanErr(err) },
      };
    }
  }

  private projectByRoot(root: string): ProjectSession | undefined {
    return this.projects.find((p) => p.info.root === root);
  }

  /** Opens Initialize Git for a folder of the project (the project folder by default). */
  async openInitGit(dir = "", projectRoot = "") {
    const project = projectRoot ? this.projectByRoot(projectRoot) : this.activeProject;
    if (!project) return;
    if (project.remoteHost) {
      this.notify("Initialize Git is available for local projects");
      return;
    }
    const target = dir || project.info.root;
    try {
      const preview = await GitService.PreviewInit(target);
      if (!preview) return;
      // A folder that already is a repository still opens the dialog: pick another one there.
      this.gitInitDialog = { projectRoot: project.info.root, dir: target, preview };
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Initialize Git Failed",
        body: this.cleanErr(err),
      });
    }
  }

  /** Re-reads what git init would do in another folder (the dialog's folder field changed). */
  async previewInitGit(dir: string): Promise<InitPreview | null> {
    try {
      return await GitService.PreviewInit(dir);
    } catch {
      return null;
    }
  }

  /**
   * Runs git init with the dialog's choices, then (optionally) the first commit. The commit
   * goes through the project's Git account like any other, so the account is chosen first.
   */
  async initGitRepository(
    opts: InitOptions,
    commit: boolean,
    message: string,
    createOnHost = false,
  ): Promise<boolean> {
    const dlg = this.gitInitDialog;
    const project = dlg ? this.projectByRoot(dlg.projectRoot) : undefined;
    if (!dlg || !project) return false;
    let res;
    try {
      res = await GitService.InitRepository(dlg.dir, opts);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Initialize Git Failed",
        body: this.cleanErr(err),
      });
      return false;
    }
    if (!res) return false;
    this.gitInitDialog = null;
    await this.afterRepositoryCreated(project, res.root);
    const warnings = [...(res.warnings ?? [])];
    let committed = "";
    if (commit) {
      if (await this.ensureGitAccount(project, res.root)) {
        try {
          committed = await GitService.InitialCommit(res.root, message);
        } catch (err) {
          warnings.push(`The first commit was not created: ${this.cleanErr(err)}`);
        }
      } else {
        warnings.push("The first commit was not created: no Git account was chosen.");
      }
      await this.refreshGitFor(project);
    }
    const branch = opts.branch || "main";
    const hasRemote = !!opts.remoteURL?.trim();
    this.pushNotification({
      type: warnings.length ? "warning" : "success",
      title: "Git Repository Initialized",
      body: [
        `${committed ? `${committed} on` : "Created with"} branch ${branch}.`,
        ...warnings,
      ].join("\n"),
      actions: hasRemote
        ? [this.actOpenPush()]
        : [{ label: "Add Remote...", run: () => void this.openRemotesModal() }],
    });
    if (createOnHost) this.openCreateRemoteRepo(res.root, project.info.root);
    return true;
  }

  /** Opens Create Repository for the active project's repository (or the one given). */
  openCreateRemoteRepo(repoRoot = "", projectRoot = "") {
    const project = projectRoot ? this.projectByRoot(projectRoot) : this.activeProject;
    if (!project || project.remoteHost) return;
    const root = repoRoot || project.gitStatus?.root || project.info.root;
    const name = (root.split("/").filter(Boolean).pop() ?? "")
      .replace(/[^A-Za-z0-9._-]+/g, "-")
      .replace(/^-+|-+$/g, "");
    this.createRepoDialog = { projectRoot: project.info.root, repoRoot: root, name };
  }

  /**
   * Creates the repository on the host, adds it as a remote (origin when free), binds the
   * project to that account (its token pushes) and, when asked, opens Push.
   */
  async createRemoteRepo(input: CreateRepoInput, push: boolean): Promise<boolean> {
    const dlg = this.createRepoDialog;
    const project = dlg ? this.projectByRoot(dlg.projectRoot) : undefined;
    if (!dlg || !project) return false;
    let created;
    try {
      created = await GitAccountsService.CreateRemoteRepository(input);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Create Repository Failed",
        body: this.cleanErr(err),
      });
      return false;
    }
    if (!created) return false;
    this.createRepoDialog = null;
    const problems: string[] = [];
    let remoteName = "origin";
    try {
      const existing = (await GitService.GetRemotes(dlg.repoRoot)) ?? [];
      // origin taken (another host): name the new remote after its host instead.
      if (existing.some((r) => r.name === "origin")) {
        remoteName = (created.fullName.split("/")[0] || "new").toLowerCase();
      }
      await GitService.AddRemote(dlg.repoRoot, remoteName, created.cloneUrl);
    } catch (err) {
      problems.push(`Could not add it as a remote: ${this.cleanErr(err)}`);
    }
    try {
      await GitAccountsService.SetProjectAccount(dlg.repoRoot, input.accountId);
      this.gitAccountsVersion++;
    } catch (err) {
      problems.push(`Could not use the account for this project: ${this.cleanErr(err)}`);
    }
    await this.refreshGitFor(project);
    if (this.remotesModalOpen) await this.loadRemotes();
    this.pushNotification({
      type: problems.length ? "warning" : "success",
      title: `Created ${created.fullName}`,
      body: [
        `${created.private ? "Private" : "Public"} repository, added as remote '${remoteName}'.`,
        ...problems,
      ].join("\n"),
      actions: [
        { label: "Open in Browser", run: () => void this.openExternalURL(created.htmlUrl) },
      ],
    });
    if (push && !problems.length) {
      if (this.remotesModalReason === "push" || this.remotesModalOpen) this.closeRemotesModal();
      if (project.gitStatus?.headHash) await this.openPushDialog();
    }
    return true;
  }

  /** A repository was just created under the project: show it in the Git tools. */
  private async afterRepositoryCreated(project: ProjectSession, repoRoot: string) {
    const notice = this.gitInitNotice.get(project.info.root);
    if (notice !== undefined) this.removeNotification(notice);
    this.gitInitNotice.delete(project.info.root);
    await this.loadGitRepos(project);
    if (this.gitDirOf(project) !== repoRoot && project.gitRepos?.some((r) => r.root === repoRoot)) {
      await this.setActiveGitRepo(repoRoot, project);
      return;
    }
    await this.refreshGitFor(project);
  }

  /**
   * Offers Initialize Git once per session for a local project without a repository (never for
   * the home folder, a folder inside another repository, or a monorepo with repositories in
   * its sub-projects). "Never for This Project" is remembered.
   */
  private async maybeSuggestGitInit(project: ProjectSession) {
    const root = project.info.root;
    if (project.remoteHost || this.gitInitSuggested.has(root)) return;
    this.gitInitSuggested.add(root);
    if ((this.settings.gitInitDismissed ?? []).includes(root)) return;
    let preview: InitPreview | null;
    try {
      preview = await GitService.PreviewInit(root);
    } catch {
      return;
    }
    if (
      !preview ||
      preview.alreadyRepo ||
      preview.outerRepo ||
      preview.isHome ||
      (preview.nestedRepos ?? []).length > 0
    )
      return;
    const id = this.pushNotification({
      type: "info",
      title: "This Project Isn't Under Git",
      body: `${project.info.name} has no Git repository yet. Initialize one to track changes and push them to a remote.`,
      timeoutMs: 20000,
      actions: [
        { label: "Initialize Git...", run: () => void this.openInitGit("", root) },
        {
          label: "Never for This Project",
          run: () =>
            void this.saveSettings({
              gitInitDismissed: [...(this.settings.gitInitDismissed ?? []), root],
            }),
        },
      ],
    });
    this.gitInitNotice.set(root, id);
  }

  openStashModal(paths: string[] = []) {
    this.stashPatchMode = "stash";
    this.stashPatchPaths = [...paths];
    this.stashPatchModalOpen = true;
  }

  openPatchModal() {
    this.stashPatchMode = "patch";
    this.stashPatchPaths = [];
    this.stashPatchModalOpen = true;
  }

  /** Opens the Commit tool window on its Stashes view. */
  showStashes() {
    this.sidebarTool = "git";
    this.sidebarVisible = true;
    this.commitPanelTab = "stashes";
    void this.refreshGit();
  }

  private actShowStashes(): NotificationAction {
    return { label: "Show Stashes", run: () => this.showStashes() };
  }

  /** Turns Git's stash errors into something a person can act on. */
  private stashErrText(err: unknown): string {
    const raw = this.cleanErr(err);
    if (/CONFLICT/.test(raw)) {
      return "The stash was restored, but some files conflict with your current code. Resolve the conflicts in the Commit panel. The stash is kept, so nothing is lost.";
    }
    if (/would be overwritten/.test(raw)) {
      return "Some files in this stash were changed after it was saved and are not committed yet. Commit or stash your current changes first, then try again.";
    }
    if (/already exists, no checkout/.test(raw) || /could not restore untracked files/.test(raw)) {
      return "Some new files from this stash already exist in the project. Move or delete them, then try again.";
    }
    if (/already exists/.test(raw) && /branch/.test(raw)) {
      return "A branch with this name already exists. Choose another name.";
    }
    return raw;
  }

  /** Copies all uncommitted changes to tracked files (staged or not) as one patch. */
  async copyChangesPatch() {
    const project = this.activeProject;
    if (!project) return;
    try {
      const patch = await GitService.CreateChangesPatch(this.gitDirOf(project));
      if (!patch.trim()) {
        this.pushNotification({
          type: "info",
          title: "Nothing to Copy",
          body: "There are no changes to tracked files. New files are included once they are staged.",
        });
        return;
      }
      await navigator.clipboard.writeText(patch);
      const files = patch.split("\n").filter((l) => l.startsWith("diff --git ")).length;
      this.pushNotification({
        type: "success",
        title: "Patch Copied",
        body: `Copied changes in ${plural(files, "file")} to the clipboard.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Copy Patch Failed",
        body: this.cleanErr(err),
      });
    }
  }

  /** Saves all uncommitted changes to tracked files as a .patch file the user picks. */
  async saveChangesPatch() {
    const project = this.activeProject;
    if (!project) return;
    try {
      const branch = this.gitStatus?.branch || project.info.name;
      const dest = await PathPickService.PickSave({
        title: "Save Changes as Patch",
        fileName: `${branch.replace(/[^\w.-]+/g, "-")}.patch`,
        startDir: "~/Desktop",
      });
      if (!dest) return;
      const files = await GitService.SaveChangesPatch(this.gitDirOf(project), dest);
      this.pushNotification({
        type: "success",
        title: "Patch Saved",
        body: `Saved changes in ${plural(files, "file")} to ${dest}.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Save Patch Failed",
        body: this.cleanErr(err),
      });
    }
  }

  /** Dry-runs a patch: null when it applies cleanly, else Git's reason. No notifications. */
  async checkPatchQuiet(patchContent: string): Promise<string | null> {
    const project = this.activeProject;
    if (!project) return "No project is open.";
    try {
      await GitService.ApplyPatchContent(this.gitDirOf(project), patchContent, true);
      return null;
    } catch (err) {
      return this.cleanErr(err);
    }
  }

  /** `git stash branch`: new branch from the stash's base commit, stash applied and dropped. */
  async stashBranch(ref: string, branch: string): Promise<boolean> {
    const project = this.activeProject;
    if (!project) return false;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Creating branch ${branch} from ${ref}...`,
        () => GitService.StashBranch(this.gitDirOf(project), ref, branch),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: "Branch Created from Stash",
        body: `Switched to ${branch} with the stashed changes restored. The stash was removed.`,
      });
      return true;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "New Branch from Stash Failed",
        body: this.stashErrText(err),
        actions: [this.actOpenGitConsole()],
      });
      return false;
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async stashSaveWithOptions(
    message: string,
    includeUntracked: boolean,
    keepIndex: boolean,
    paths: string[] = [],
  ) {
    const project = this.activeProject;
    if (!project) return;
    await this.ensureSavedBeforeGit();
    const fileCount = (this.gitStatus?.changes ?? []).filter(
      (c) => includeUntracked || !c.untracked,
    ).length;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await GitService.StashSaveOptions(
        this.gitDirOf(project),
        message,
        includeUntracked,
        keepIndex,
        paths,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      this.stashPatchModalOpen = false;
      this.pushNotification({
        type: "success",
        title: "Changes Stashed",
        body:
          (paths.length > 0
            ? `Put ${plural(paths.length, "file")} on the shelf.`
            : `Put ${plural(fileCount, "changed file")} on the shelf.`) +
          " Restore them anytime from the Stashes tab.",
        actions: [
          {
            label: "Restore",
            run: () => void this.stashPop("stash@{0}"),
          },
          this.actShowStashes(),
        ],
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Stash Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async createAndCopyPatch(paths: string[] = [], staged = false): Promise<string> {
    const project = this.activeProject;
    if (!project) return "";
    try {
      const patch = await GitService.CreatePatch(this.gitDirOf(project), paths, staged);
      if (!patch.trim()) {
        this.pushNotification({
          type: "info",
          title: "Empty Patch",
          body: "No diff changes to export as patch.",
        });
        return "";
      }
      await navigator.clipboard.writeText(patch);
      this.pushNotification({
        type: "success",
        title: "Patch Copied to Clipboard",
        body: `Copied unified diff (${patch.split("\n").length} lines).`,
      });
      return patch;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Create Patch Failed",
        body: this.cleanErr(err),
      });
      return "";
    }
  }

  async applyPatch(patchContent: string, checkOnly = false): Promise<boolean> {
    const project = this.activeProject;
    if (!project) return false;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await GitService.ApplyPatchContent(
        this.gitDirOf(project),
        patchContent,
        checkOnly,
      );
      if (!checkOnly) {
        await this.refreshGitFor(project);
        await this.refreshTree();
        await this.reloadAllTabsFor(project);
        this.stashPatchModalOpen = false;
      }
      this.pushNotification({
        type: "success",
        title: checkOnly ? "Patch Check Passed" : "Patch Applied",
        body: msg,
      });
      return true;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: checkOnly ? "Patch Check Failed" : "Apply Patch Failed",
        body: this.cleanErr(err),
      });
      return false;
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async setBranchUpstream(branch: string, upstream: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.SetBranchUpstream(this.gitDirOf(project), branch, upstream);
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "success",
        title: upstream ? "Upstream Updated" : "Upstream Unset",
        body: upstream
          ? `Branch '${branch}' now tracks '${upstream}'.`
          : `Unset upstream tracking for '${branch}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Update Upstream Failed",
        body: this.cleanErr(err),
      });
    }
  }

  async openCommitOnWeb(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const urls = await GitService.GetWebURLs(this.gitDirOf(project), hash, "");
      if (urls?.commitUrl) {
        await this.openExternalURL(urls.commitUrl);
      } else {
        this.notify("No web remote URL found for this repository.");
      }
    } catch (err) {
      this.notify(`Open commit failed: ${String(err)}`);
    }
  }

  async createPROnWeb(branch = "") {
    const project = this.activeProject;
    if (!project) return;
    const targetBranch = branch || project.gitStatus?.branch || "";
    try {
      const urls = await GitService.GetWebURLs(this.gitDirOf(project), "", targetBranch);
      if (urls?.prUrl) {
        await this.openExternalURL(urls.prUrl);
      } else if (urls?.repoUrl) {
        await this.openExternalURL(urls.repoUrl);
      } else {
        this.notify("No GitHub/GitLab/Bitbucket remote configured.");
      }
    } catch (err) {
      this.notify(`Open PR URL failed: ${String(err)}`);
    }
  }

  /**
   * Push. In a project with several repositories, the list of those with commits to push
   * opens instead when commits wait outside the active one (unless `onlyActive`, or a branch
   * was named).
   */
  async openPushDialog(branch = "", onlyActive = false) {
    const project = this.activeProject;
    if (!project) return;
    if (!branch && !onlyActive && this.hasSeveralRepos(project)) {
      await this.rescanGitRepos(project);
      await this.refreshRepoSummaries(project, true);
      if (
        pushDialogKind(this.gitDirOf(project), project.gitRepos ?? [], project.gitRepoSummaries) ===
        "multi"
      ) {
        await this.openMultiPush(project);
        return;
      }
    }
    if (!project.gitStatus?.isRepo) return;
    if (project.remoteHost && project.remoteRoot) {
      this.gitBusyTracker.begin(project?.info.root);
      try {
        const res = await this.runBackgroundTask(
          `Pushing ${project.info.name} (${project.remoteHost})...`,
          () => RemoteService.RemoteGitPush(project.remoteHost!, project.remoteRoot!, false),
          `ssh://${project.remoteHost}`,
        );
        await this.refreshGitFor(project);
        this.pushNotification({
          type: /up-to-date/i.test(res) ? "info" : "success",
          title: /up-to-date/i.test(res) ? "Nothing to Push" : "Remote Push Successful",
          body: res || `Pushed ${project.gitStatus?.branch || "HEAD"} on ${project.remoteHost}.`,
        });
      } catch (err) {
        this.pushNotification({
          type: "error",
          title: "Remote Push Failed",
          body: this.cleanErr(err),
        });
      } finally {
        this.gitBusyTracker.end(project?.info.root);
      }
      return;
    }
    // Nowhere to push yet: add a remote first, then the push continues.
    if (!project.gitStatus.hasRemote) {
      await this.openRemotesModal("push");
      return;
    }
    try {
      const preview = await this.runBackgroundTask(
        "Preparing push preview...",
        () => GitService.GetPushPreview(this.gitDirOf(project), branch),
        project.info.name,
      );
      if (preview) {
        this.pushDialog = preview;
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Push Preview Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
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
    pushTags = "",
    /** Force push that replaces exactly this remote commit (the one the user was shown). */
    expectedRemoteSha = "",
  ) {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    const dest = targetBranch || branch;
    if (expectedRemoteSha) forceWithLease = true;
    const commitCount = this.pushDialog?.commits?.length ?? 0;
    // The push runs in the background: its progress and result live in the notification
    // balloon, so the dialog closes right away (a pre-push hook can take minutes).
    this.pushDialog = null;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runGitNetworkTask(
        `${forceWithLease ? "Force-pushing" : "Pushing"} '${branch}' to ${remote}/${dest}...`,
        () =>
          expectedRemoteSha
            ? GitService.ForcePushWithLease(
                this.gitDirOf(project),
                branch,
                remote,
                dest,
                expectedRemoteSha,
                pushTags,
              )
            : GitService.PushBranch(
                this.gitDirOf(project),
                branch,
                remote,
                dest,
                forceWithLease,
                pushTags,
              ),
        project,
        ["push"],
      );
      await this.refreshGitFor(project);
      setTimeout(() => void this.refreshCIStatusFor(project, true), 5000);
      if (/everything up-to-date/i.test(msg)) {
        this.pushNotification({
          type: "info",
          title: "Nothing to Push",
          body: `Branch '${branch}' is already up to date with ${remote}/${dest}.`,
          actions: [this.actOpenGitLog()],
        });
      } else {
        const countLabel =
          commitCount > 0 ? `${commitCount} commit${commitCount === 1 ? "" : "s"} ` : "";
        const tagLabel = pushTags ? ` (+ ${pushTags} tags)` : "";
        this.pushNotification({
          type: "success",
          title: forceWithLease ? "Force Push Successful" : "Push Successful",
          body: `Pushed ${countLabel}from '${branch}' to ${remote}/${dest}${tagLabel}.`,
          actions: [this.actOpenGitLog(), this.actOpenGitConsole()],
        });
      }
    } catch (err) {
      // The whole output: the reason is often below git's progress lines or a hook's output.
      await this.explainPushRejection(project, branch, remote, dest, pushTags, fullErr(err));
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /** Tells why a push was rejected and offers the action that fits (update first, or force with lease). */
  private async explainPushRejection(
    project: ProjectSession,
    branch: string,
    remote: string,
    dest: string,
    pushTags: string,
    message: string,
    /** Named in each title when the push was one of several repositories. */
    repoName = "",
  ) {
    const target = `${remote}/${dest}`;
    const pushNotification = (n: Parameters<typeof this.pushNotification>[0]) =>
      this.pushNotification(repoName ? { ...n, title: `${n.title} (${repoName})` } : n);
    const shown = cleanErr(message);
    const retry: NotificationAction = {
      label: "Push...",
      run: () => void this.openPushDialog(branch),
    };
    let r: Awaited<ReturnType<typeof GitService.ExplainPushRejection>>;
    try {
      r = await GitService.ExplainPushRejection(
        this.gitDirOf(project),
        branch,
        remote,
        dest,
        message,
      );
    } catch {
      r = null;
    }
    await this.refreshGitFor(project);
    const isCurrent = project.gitStatus?.branch === branch;
    const remoteOnly = (r?.remoteCommits ?? []).map(
      (c) => `${c.shortHash}  ${c.subject}  (${c.author}, ${c.relDate})`,
    );
    const more =
      r && r.incoming > remoteOnly.length ? `\n…and ${r.incoming - remoteOnly.length} more` : "";
    const listText = remoteOnly.length
      ? `\n\nOnly on ${target}:\n${remoteOnly.join("\n")}${more}`
      : "";
    switch (r?.kind) {
      case "behind": {
        const rr = r;
        const actions: NotificationAction[] = isCurrent
          ? [
              {
                label: "Update & Push",
                run: () => void this.updateThenPush(branch, remote, dest, pushTags),
              },
            ]
          : [retry];
        if (rr.remoteSha) {
          actions.push({
            label: "Overwrite Remote...",
            run: () => void this.forcePushWithLease(rr, pushTags, remoteOnly, false),
          });
        }
        actions.push(this.actOpenGitLog());
        pushNotification({
          type: "warning",
          title: "Push Rejected: Remote Has New Commits",
          body:
            (rr.incoming > 0
              ? `${target} has ${plural(rr.incoming, "commit")} you don't have yet (someone else pushed). `
              : `${target} has commits you don't have yet. `) +
            (isCurrent
              ? "Update your branch with them, then push again."
              : `Check out '${branch}', update it, then push again.`) +
            listText,
          sticky: true,
          actions,
        });
        return;
      }
      case "rewritten": {
        const rr = r;
        pushNotification({
          type: "warning",
          title: "Push Rejected: Branch Was Rewritten",
          body:
            `You changed commits that were already pushed (rebase, amend or squash). ${target} still has the old ${rr.incoming === 1 ? "version" : "versions"} of your own work. A force push (with lease) replaces ${rr.incoming === 1 ? "it" : "them"} with yours.` +
            listText,
          sticky: true,
          actions: [
            {
              label: "Force Push...",
              run: () => void this.forcePushWithLease(rr, pushTags, remoteOnly, true),
            },
            this.actOpenGitLog(),
          ],
        });
        return;
      }
      case "stale-lease":
        pushNotification({
          type: "warning",
          title: "Force Push Refused",
          body: `Someone pushed to ${target} after your last look, so forcing would delete their work. Fetch, look at their commits, then update your branch.`,
          actions: [{ label: "Fetch", run: () => void this.fetchRepo() }, this.actOpenGitLog()],
        });
        return;
      case "protected":
        pushNotification({
          type: "error",
          title: "Branch Is Protected",
          body: `The server does not allow pushing to '${dest}' directly. Push your work to a new branch and open a pull request.\n\n${shown}`,
          actions: [retry, this.actOpenGitConsole()],
        });
        return;
      case "too-large":
        pushNotification({
          type: "error",
          title: "File Too Large for the Server",
          body: `The server refused a file over its size limit. Remove the file from your unpushed commits (or track it with Git LFS) and push again.\n\n${shown}`,
          actions: [this.actOpenGitLog(), this.actOpenGitConsole()],
        });
        return;
      case "network":
        pushNotification({
          type: "error",
          title: "Push Failed: Can't Reach the Server",
          body: `The connection to ${remote} failed, so the push did not finish. Check the network and try again.\n\n${gitErrorSummary(message)}`,
          actions: [retry, this.actOpenGitConsole()],
        });
        return;
      case "local-hook":
        pushNotification({
          type: "error",
          title: "Pre-push Hook Failed",
          body: `A check in this repository (pre-push hook) failed, so nothing was sent to ${target}. Fix what it reports and push again.\n\n${hookOutputTail(message)}`,
          actions: [retry, this.actOpenGitConsole()],
        });
        return;
      case "hook-declined":
        pushNotification({
          type: "error",
          title: "Push Declined by the Server",
          body: `A check on the server refused this push. Its message:\n\n${shown}`,
          actions: [retry, this.actOpenGitConsole()],
        });
        return;
    }
    pushNotification({
      type: "error",
      title: "Push Failed",
      body: gitErrorSummary(message),
      actions: [retry, this.actOpenGitConsole()],
    });
  }

  /** "Update & Push": brings the remote commits in with the chosen strategy, then pushes again. */
  private async updateThenPush(branch: string, remote: string, dest: string, pushTags: string) {
    const pushAgain = async () => {
      await this.executePush(branch, remote, dest, false, pushTags);
    };
    const project = this.activeProject;
    // The push was rejected because the remote moved while there are local commits to push:
    // a fast-forward cannot work, so ask for Rebase or Merge right away.
    if (project && updateStrategy(this.settings.gitUpdateStrategy) === "ff-only") {
      this.notifyDiverged(project, "", project.gitStatus?.branch || branch, pushAgain);
      return;
    }
    const res = await this.updateBranch("");
    if (res === undefined || res === "conflicts" || res === "autostash-conflicts") return;
    await this.executePush(branch, remote, dest, false, pushTags);
  }

  /**
   * Force push after an explicit confirmation that lists the remote commits it removes. The
   * lease is pinned to the remote commit the user was shown, so anything pushed after that
   * makes it fail. Plain --force is never used.
   */
  private async forcePushWithLease(
    r: {
      branch: string;
      remote: string;
      targetBranch: string;
      remoteSha: string;
      shared: boolean;
      incoming: number;
    },
    pushTags: string,
    remoteOnly: string[],
    ownCommits: boolean,
  ) {
    const target = `${r.remote}/${r.targetBranch}`;
    if (
      !(await confirmDelete({
        title: ownCommits ? "Force Push" : "Overwrite Remote Branch",
        message: ownCommits
          ? `Replace ${target} with your local '${r.branch}'? These old versions of your commits are removed from ${target}:`
          : `Replace ${target} with your local '${r.branch}'? These commits are NOT in your branch and will be removed from ${target}:`,
        items: remoteOnly.length ? remoteOnly : [`${plural(r.incoming, "commit")}`],
        detail:
          (r.shared
            ? `'${r.targetBranch}' is a shared branch: everyone who already pulled it will have to reset their copy. `
            : "") + "If anyone pushes in the meantime, Scarp refuses the push.",
        confirmLabel: ownCommits ? "Force Push" : "Overwrite Remote",
      }))
    )
      return;
    await this.executePush(r.branch, r.remote, r.targetBranch, true, pushTags, r.remoteSha);
  }

  async openRangeFileDiff(baseRef: string, headRef: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetRangeFileDiff(
        this.gitDirOf(project),
        baseRef,
        headRef,
        relPath,
      );
      if (!diff) return;
      this.openDiffInTab(project, {
        kind: "commit",
        repoRoot: this.gitDirOf(project),
        relPath,
        staged: false,
        commitHash: headRef,
        diff,
      });
    } catch (err) {
      this.notify(`Diff error: ${String(err)}`);
    }
  }

  async pushUpToCommit(hash: string) {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    const branch = project.gitStatus?.branch || "";
    const short = hash.slice(0, 7);
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const msg = await this.runGitNetworkTask(
        `Pushing '${branch}' up to ${short}...`,
        () => GitService.PushUpToCommit(this.gitDirOf(project), hash, branch, "origin"),
        project,
        ["push"],
      );
      await this.refreshGitFor(project);
      setTimeout(() => void this.refreshCIStatusFor(project, true), 5000);
      if (/everything up-to-date/i.test(msg)) {
        this.pushNotification({
          type: "info",
          title: "Nothing to Push",
          body: `Commit ${short} is already on origin/${branch}.`,
        });
      } else {
        this.pushNotification({
          type: "success",
          title: "Push Successful",
          body: `Pushed '${branch}' up to ${short} → origin/${branch}.`,
          actions: [this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Push Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async compareRefWithLocal(ref: string, label: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const files = await GitService.CompareRefWithLocal(this.gitDirOf(project), ref);
      project.compareView = { ref, label, files: files ?? [] };
      this.bottomTab = "git";
      this.bottomVisible = true;
      if (!files || files.length === 0) {
        this.pushNotification({
          type: "info",
          title: "No Differences",
          body: `Working tree matches ${label}.`,
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Compare Failed",
        body: this.cleanErr(err),
      });
    }
  }

  async openRefWorkingDiff(ref: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetRefWorkingFileDiff(this.gitDirOf(project), ref, relPath);
      if (!diff) return;
      this.openDiffInTab(project, {
        kind: "commit",
        repoRoot: this.gitDirOf(project),
        relPath,
        staged: false,
        commitHash: ref,
        diff,
      });
    } catch (err) {
      this.notify(`Diff error: ${String(err)}`);
    }
  }

  async deleteBranch(name: string, force = false) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: force ? "Force Delete Branch" : "Delete Branch",
        message: force
          ? "Delete this local branch even if it is not merged? Its unmerged commits will be lost."
          : "Delete this local branch? Git refuses if it is not fully merged.",
        items: [name],
        confirmLabel: force ? "Force Delete" : "Delete",
      }))
    )
      return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Deleting branch '${name}'...`,
        () => GitService.DeleteBranch(this.gitDirOf(project), name, force),
        project.info.name,
      );
      if (project.gitLogBranchFilter === name) {
        project.gitLogBranchFilter = "ALL";
      }
      if (this.pinnedBranchRefs.includes(`refs/heads/${name}`)) {
        this.savePinnedBranchRefs(
          this.branchPinKey(),
          togglePin(this.pinnedBranchRefs, `refs/heads/${name}`),
        );
      }
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "info",
        title: "Branch Deleted",
        body: `Deleted branch '${name}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Delete '${name}' Failed`,
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /** Short label of a worktree: its folder name. */
  worktreeLabel(wt: WorktreeInfo): string {
    return worktreeName(wt.path);
  }

  /** Switches to the worktree's project tab, opening it first if it isn't open yet. */
  async openWorktree(wt: WorktreeInfo) {
    const open = openProjectRootFor(
      this.projects.map((p) => p.info.root),
      wt,
    );
    if (open) {
      await this.switchProject(open);
      return;
    }
    // The trees of this repository that already have tabs, taken before opening.
    const siblings = (this.activeProject?.gitWorktrees ?? [])
      .map((w) =>
        openProjectRootFor(
          this.projects.map((p) => p.info.root),
          w,
        ),
      )
      .filter((r): r is string => !!r);
    await this.openFolder(wt.path);
    const root = openProjectRootFor(
      this.projects.map((p) => p.info.root),
      wt,
    );
    if (!root || siblings.length === 0) return;
    // Put the new tab right after its repository's other trees, not at the end of the bar.
    const ids = this.orderedProjects.map((p) => p.info.root);
    const slot = slotAfterGroup(ids, root, siblings);
    if (slot >= 0) this.moveProjectTab(root, slot);
  }

  async revealWorktree(wt: WorktreeInfo) {
    const project = this.activeProject;
    if (!project) return;
    try {
      await GitService.RevealWorktree(this.gitDirOf(project), wt.path);
    } catch (err) {
      this.notify(`Could not open folder: ${this.cleanErr(err)}`);
    }
  }

  /**
   * Removes a linked worktree's folder (its branch stays). Uncommitted changes there are lost,
   * so the dialog says how many there are, and git is only forced when the user saw that.
   */
  async removeWorktree(wt: WorktreeInfo, afterBringIn = false) {
    const project = this.activeProject;
    if (!project || wt.isMain || wt.isCurrent) return;
    const name = this.worktreeLabel(wt);
    const dirty = wt.changes > 0;
    const branchSafe = afterBringIn || wt.newCommits === 0;
    const answer = await confirmDeleteWithOption({
      title: "Remove Worktree",
      message: `Delete worktree '${name}' with all its files from disk?`,
      items: [wt.path],
      detail: dirty
        ? `It has ${plural(wt.changes, "uncommitted change")}. They will be lost.`
        : "Its commits stay in the repository unless you delete the branch too.",
      confirmLabel: dirty ? "Remove with Changes" : "Remove",
      option: wt.branch
        ? {
            label: `Also delete branch '${wt.branch}'`,
            hint:
              wt.newCommits > 0 && !afterBringIn
                ? `${plural(wt.newCommits, "commit")} on it ${wt.newCommits === 1 ? "is" : "are"} not in this branch and will be lost.`
                : "Its work is already in this branch.",
            checked: branchSafe,
          }
        : undefined,
    });
    if (!answer.ok) return;
    // Its project tab goes first: the folder is about to disappear.
    const openRoot = openProjectRootFor(
      this.projects.map((p) => p.info.root),
      wt,
    );
    if (openRoot) {
      await this.closeProject(openRoot);
      if (this.projects.some((p) => p.info.root === openRoot)) return; // close was cancelled
      await this.switchProject(project.info.root);
    }
    this.gitBusyTracker.begin(project.info.root);
    try {
      await this.runBackgroundTask(
        `Removing worktree '${name}'...`,
        () => GitService.RemoveWorktree(this.gitDirOf(project), wt.path, dirty, answer.option),
        project.info.name,
      );
      this.pushNotification({
        type: "info",
        title: "Worktree Removed",
        body:
          answer.option && wt.branch
            ? `Removed worktree '${name}' and branch '${wt.branch}'.`
            : `Removed worktree '${name}'.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Remove Worktree '${name}' Failed`,
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project.info.root);
      await this.refreshGitFor(project);
    }
  }

  /** Opens the "Bring into This Tree" preview for another worktree. Nothing changes yet. */
  async openBringIn(wt: WorktreeInfo) {
    const project = this.activeProject;
    if (!project || wt.isCurrent) return;
    this.bringIn = { wt, preview: null, error: "", busy: false };
    try {
      const preview = await GitService.PreviewBringIn(this.gitDirOf(project), wt.path);
      if (this.bringIn?.wt === wt) this.bringIn.preview = preview;
    } catch (err) {
      if (this.bringIn?.wt === wt) this.bringIn.error = this.cleanErr(err);
    }
  }

  /**
   * Brings the previewed work into this tree: "merge" keeps the commits (conflicts open the
   * usual resolve flow), "squash" adds them as one commit. Runs in this tree only.
   */
  async runBringIn(mode: "merge" | "squash", message: string) {
    const project = this.activeProject;
    const st = this.bringIn;
    if (!project || !st?.preview) return;
    const { wt, preview } = st;
    const name = this.worktreeLabel(wt);
    st.busy = true;
    st.error = "";
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Bringing work from '${name}'...`,
        () =>
          mode === "squash"
            ? GitService.BringInSquash(this.gitDirOf(project), wt.path, message)
            : GitService.MergeBranch(this.gitDirOf(project), preview.source),
        project.info.name,
      );
      this.bringIn = null;
      await this.refreshGitFor(project);
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Merge Conflicts",
          body: `Bringing '${preview.sourceLabel}' into '${preview.target}' stopped at conflicts. Resolve them, or abort to go back.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Merge")],
        });
        return;
      }
      if (res === "up-to-date") {
        this.pushNotification({
          type: "info",
          title: "Nothing to Bring In",
          body: `'${preview.target}' already contains the work from '${name}'. Nothing changed.`,
        });
        return;
      }
      await this.refreshTree();
      await this.reloadAllTabsFor(project);
      const fresh = project.gitWorktrees.find((w) => w.path === wt.path) ?? wt;
      this.pushNotification({
        type: "success",
        title: "Work Brought In",
        body: `${plural(preview.commits?.length ?? 0, "commit")} from '${name}' ${
          mode === "squash" ? "added as one commit to" : "merged into"
        } '${preview.target}'. Done with that tree?`,
        actions: [
          this.actUndoLastOperation(),
          { label: "Remove Worktree…", run: () => void this.removeWorktree(fresh, true) },
        ],
      });
    } catch (err) {
      if (this.bringIn) {
        this.bringIn.busy = false;
        this.bringIn.error = this.cleanErr(err);
      }
    } finally {
      this.gitBusyTracker.end(project.info.root);
    }
  }

  /** Shows the other tree's branch compared with this one. */
  async compareWithWorktree(wt: WorktreeInfo) {
    await this.openBranchCompare(wt.branch || wt.head);
  }

  /** Creates a worktree (new or existing branch) and opens it as a tab next to this repository. */
  async createWorktree(path: string, branch: string, newBranch: boolean, startPoint: string) {
    const project = this.activeProject;
    if (!project) return false;
    try {
      await this.runBackgroundTask(
        `Creating worktree '${branch}'...`,
        () =>
          GitService.CreateWorktree(this.gitDirOf(project), path, branch, newBranch, startPoint),
        project.info.name,
      );
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Create Worktree Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
      return false;
    }
    await this.refreshGitFor(project);
    const wt = project.gitWorktrees.find((w) => samePath(w.path, path));
    if (wt) await this.openWorktree(wt);
    return true;
  }

  /** Forgets worktrees whose folders were deleted outside Scarp. */
  async pruneWorktrees() {
    const project = this.activeProject;
    if (!project) return;
    const stale = project.gitWorktrees.filter((w) => w.prunable && !w.locked);
    if (stale.length === 0) {
      this.notify("No missing worktrees to prune");
      return;
    }
    if (
      !(await confirmDelete({
        title: "Prune Worktrees",
        message: "Forget these worktrees? Their folders no longer exist on disk.",
        items: stale.map((w) => w.path),
        detail: "Only git's records are removed. Branches stay.",
        confirmLabel: "Prune",
      }))
    )
      return;
    try {
      const pruned = await GitService.PruneWorktrees(this.gitDirOf(project));
      this.notify(`Pruned ${plural(pruned?.length ?? 0, "worktree")}`);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Prune Worktrees Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      await this.refreshGitFor(project);
    }
  }

  async fetchRepo() {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runGitNetworkTask(
        "Fetching remotes...",
        () =>
          project.remoteHost && project.remoteRoot
            ? RemoteService.RemoteGitFetch(project.remoteHost, project.remoteRoot)
            : GitService.Fetch(this.gitDirOf(project)),
        project,
        ["fetch"],
      );
      await this.refreshGitFor(project);
      const refLines = (res || "")
        .split(/\r?\n/)
        .map((l) => l.trim())
        .filter((l) => l.includes("->") || l.startsWith("*") || l.startsWith("-"));
      if (refLines.length > 0) {
        this.pushNotification({
          type: "success",
          title: "Fetch Successful",
          body:
            refLines.length === 1
              ? refLines[0]
              : `Updated ${refLines.length} remote refs (${project.info.name}).`,
          actions: [this.actOpenGitLog(), this.actOpenGitConsole()],
        });
      } else {
        this.pushNotification({
          type: "info",
          title: "Fetch Successful",
          body: "All branches are already up to date with remotes.",
          actions: [this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Fetch Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /** Updates a branch; resolves to the backend result ("conflicts", ...), or undefined when it failed. */
  async updateBranch(
    branchName = "",
    strategyOverride?: UpdateStrategy,
    afterUpdate?: () => Promise<void>,
  ): Promise<string | undefined> {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    await this.ensureSavedBeforeGit();
    const strategy = strategyOverride || updateStrategy(this.settings.gitUpdateStrategy);
    const autoStash = this.settings.gitAutoStash;
    const label = branchName || project.gitStatus?.branch || "HEAD";
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runGitNetworkTask(
        `Updating '${label}' (${strategyLabel(strategy)})...`,
        () =>
          project.remoteHost && project.remoteRoot
            ? RemoteService.RemoteGitPull(project.remoteHost, project.remoteRoot, strategy)
            : GitService.UpdateBranch(this.gitDirOf(project), branchName, strategy, autoStash),
        project,
        ["pull", "fetch"],
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Update Paused on Conflicts",
          body: `Updating '${label}' paused due to merge conflicts.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort")],
        });
      } else if (res === "diverged") {
        this.notifyDiverged(project, branchName, label, afterUpdate);
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else if (/up to date|up-to-date/i.test(res)) {
        this.pushNotification({
          type: "info",
          title: "All Files Are Up to Date",
          body: `Branch '${label}' is already synchronized with remote.`,
        });
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: branchName ? "Branch Updated" : "Project Updated",
          body: res || `Updated '${label}' (${strategyLabel(strategy)}).`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog(), this.actOpenGitConsole()],
        });
      }
      return res;
    } catch (err) {
      const text = fullErr(err);
      if (!project.remoteHost && text.includes("no longer exists on the server")) {
        // The remote branch was deleted (often after its pull request was merged).
        const branch = branchName || project.gitStatus?.branch || "";
        this.pushNotification({
          type: "warning",
          title: "Remote Branch Was Deleted",
          body: `${cleanErr(text)}.\n\nPush '${label}' to create it again, or unset its upstream to keep the branch local only. Your commits stay as they are.`,
          sticky: true,
          actions: [
            { label: "Push...", run: () => void this.openPushDialog(branch) },
            { label: "Unset Upstream", run: () => void this.unsetUpstream(project, branch) },
          ],
        });
        return;
      }
      this.pushNotification({
        type: "error",
        title: "Update Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  /** Makes a local branch stop tracking its (deleted) remote branch. Commits are not touched. */
  private async unsetUpstream(project: ProjectSession, branch: string) {
    try {
      await GitService.UnsetUpstream(this.gitDirOf(project), branch);
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "info",
        title: "Upstream Unset",
        body: `'${branch}' is now a local branch only.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Unset Upstream Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    }
  }

  /**
   * A Fast-forward Only update was refused: the branch and its remote both have new commits.
   * Nothing changed; offer to update once with Rebase or Merge (the setting stays as it is).
   */
  private notifyDiverged(
    project: ProjectSession,
    branchName: string,
    label: string,
    afterUpdate?: () => Promise<void>,
  ) {
    const st = project.gitStatus;
    const counts =
      st && st.ahead > 0 && st.behind > 0
        ? ` has ${plural(st.ahead, "local commit")} and the remote has ${plural(st.behind, "new commit")}`
        : " and its remote branch both have new commits";
    const suffix = afterUpdate ? " & Push" : "";
    this.pushNotification({
      type: "warning",
      title: "Can't Fast-forward",
      body: `'${label}'${counts}, so it can't simply move forward. Nothing was changed. Rebase puts your commits on top of the remote ones; Merge adds a merge commit.`,
      sticky: true,
      actions: [
        ...DIVERGED_FALLBACKS.map((s) => ({
          label: `${strategyLabel(s)}${suffix}`,
          run: () => void this.updateWithFallback(branchName, s, afterUpdate),
        })),
        this.actOpenGitLog(),
      ],
    });
  }

  private async updateWithFallback(
    branchName: string,
    strategy: UpdateStrategy,
    afterUpdate?: () => Promise<void>,
  ) {
    const res = await this.updateBranch(branchName, strategy);
    if (res === undefined || res === "conflicts" || res === "autostash-conflicts") return;
    if (afterUpdate) await afterUpdate();
  }

  async pullRebase(remoteBranch = "") {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    const cur = project.gitStatus?.branch || "HEAD";
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runGitNetworkTask(
        remoteBranch
          ? `Pulling & rebasing onto '${remoteBranch}'...`
          : `Pulling & rebasing '${cur}'...`,
        () => GitService.PullRebase(this.gitDirOf(project), remoteBranch),
        project,
        ["pull"],
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Rebase Paused on Conflicts",
          body: `Pull --rebase onto '${remoteBranch || "upstream"}' paused on conflicts.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Rebase")],
        });
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else if (/up to date|up-to-date/i.test(res)) {
        this.pushNotification({
          type: "info",
          title: "All Files Are Up to Date",
          body: `Branch '${cur}' is already synchronized.`,
        });
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Pull & Rebase Successful",
          body: remoteBranch
            ? `Rebased '${cur}' onto '${remoteBranch}'.`
            : `Updated '${cur}' via rebase.`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Pull --rebase Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async rebaseOnto(target: string) {
    const project = this.activeProject;
    if (!project) return;
    await this.ensureSavedBeforeGit();
    const cur = project.gitStatus?.branch || "HEAD";
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Rebasing '${cur}' onto '${target}'...`,
        () => GitService.RebaseOnto(this.gitDirOf(project), target),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Rebase Paused on Conflicts",
          body: `Rebasing '${cur}' onto '${target}' hit conflicts. Resolve them to continue.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Rebase")],
        });
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else if (res === "up-to-date") {
        this.pushNotification({
          type: "info",
          title: "Branch Up to Date",
          body: `'${cur}' is already up to date with '${target}'.`,
        });
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Rebase Successful",
          body: `Successfully rebased '${cur}' onto '${target}'.`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Rebase Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async checkoutAndRebase(branch: string, onto: string) {
    const project = this.activeProject;
    if (!project) return;
    await this.ensureSavedBeforeGit();
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runBackgroundTask(
        `Checkout '${branch}' & rebase onto '${onto}'...`,
        () => GitService.CheckoutAndRebase(this.gitDirOf(project), branch, onto),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.refreshTree();
      if (res === "conflicts") {
        this.sidebarTool = "git";
        this.sidebarVisible = true;
        this.conflictsDialogOpen = true;
        this.pushNotification({
          type: "warning",
          title: "Rebase Paused on Conflicts",
          body: `Checked out '${branch}', rebase onto '${onto}' paused due to conflicts.`,
          actions: [this.actResolveConflicts(), this.actAbortOperation("Abort Rebase")],
        });
      } else if (res === "autostash-conflicts") {
        await this.reloadAllTabsFor(project);
        this.notifyAutostashConflict();
      } else if (res === "up-to-date") {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "info",
          title: "Checked Out · Already Up to Date",
          body: `Switched to '${branch}' — already based on '${onto}'.`,
        });
      } else {
        await this.reloadAllTabsFor(project);
        this.pushNotification({
          type: "success",
          title: "Checkout & Rebase Successful",
          body: `Switched to '${branch}' and rebased onto '${onto}'.`,
          actions: [this.actUndoLastOperation(), this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Checkout & Rebase Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async pushRepo() {
    const project = this.activeProject;
    if (!project) return;
    if (!(await this.ensureGitAccount(project))) return;
    const cur = project.gitStatus?.branch || "HEAD";
    this.gitBusyTracker.begin(project?.info.root);
    try {
      const res = await this.runGitNetworkTask(
        `Pushing '${cur}'...`,
        () => GitService.Push(this.gitDirOf(project)),
        project,
        ["push"],
      );
      await this.refreshGitFor(project);
      if (/everything up-to-date/i.test(res || "")) {
        this.pushNotification({
          type: "info",
          title: "Nothing to Push",
          body: `Branch '${cur}' is already synchronized with remote.`,
        });
      } else {
        this.pushNotification({
          type: "success",
          title: "Push Successful",
          body: `Pushed '${cur}' to remote.`,
          actions: [this.actOpenGitLog()],
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Push Failed",
        body: this.cleanErr(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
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
    if (
      !(await confirmDelete({
        title: "Clear Git Console",
        message: "Delete the Git console log?",
        confirmLabel: "Clear",
      }))
    )
      return;
    try {
      await GitService.ClearConsoleLog();
      this.gitConsole = [];
    } catch {
      // ignore
    }
  }

  async revealGitCommandLog() {
    try {
      await GitService.RevealCommandLog();
    } catch (err) {
      this.notify(`Cannot open the git log file: ${String(err)}`);
    }
  }

  async inspectStash(ref: string, label: string) {
    const project = this.activeProject;
    if (!project) return;
    try {
      const files = await GitService.GetStashFiles(this.gitDirOf(project), ref);
      project.compareView = { kind: "stash", ref, label: `${ref}: ${label}`, files: files ?? [] };
      this.bottomTab = "git";
      this.bottomVisible = true;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Stash Preview Failed",
        body: this.cleanErr(err),
      });
    }
  }

  async openStashFileDiff(ref: string, relPath: string) {
    const project = this.activeProject;
    if (!project) return;
    project.activeConflict = null;
    try {
      const diff = await GitService.GetStashFileDiff(this.gitDirOf(project), ref, relPath);
      if (!diff) return;
      this.openDiffInTab(project, {
        kind: "commit",
        repoRoot: this.gitDirOf(project),
        relPath,
        staged: false,
        commitHash: ref,
        diff,
      });
    } catch (err) {
      this.notify(`Stash diff error: ${String(err)}`);
    }
  }

  async stashApply(ref: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Applying ${ref}...`,
        () => GitService.StashApply(this.gitDirOf(project), ref),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: "Stash Applied",
        body: "The changes are back in your working tree. The stash is still in the list.",
      });
    } catch (err) {
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "error",
        title: "Could Not Apply Stash",
        body: this.stashErrText(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async stashPop(ref: string) {
    const project = this.activeProject;
    if (!project) return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Restoring ${ref}...`,
        () => GitService.StashPop(this.gitDirOf(project), ref),
        project.info.name,
      );
      await this.refreshGitFor(project);
      await this.reloadAllTabsFor(project);
      this.pushNotification({
        type: "success",
        title: "Stash Restored",
        body: "The changes are back in your working tree and the stash was removed.",
      });
    } catch (err) {
      await this.refreshGitFor(project);
      this.pushNotification({
        type: "error",
        title: "Could Not Restore Stash",
        body: this.stashErrText(err),
        actions: [this.actOpenGitConsole()],
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  async stashDrop(ref: string) {
    const project = this.activeProject;
    if (!project) return;
    if (
      !(await confirmDelete({
        title: "Drop Stash",
        message: "Delete this stash? The changes saved in it will be lost for good.",
        items: [ref],
        confirmLabel: "Drop",
      }))
    )
      return;
    this.gitBusyTracker.begin(project?.info.root);
    try {
      await this.runBackgroundTask(
        `Dropping ${ref}...`,
        () => GitService.StashDrop(this.gitDirOf(project), ref),
        project.info.name,
      );
      await this.refreshGitStatusFor(project);
      this.pushNotification({
        type: "info",
        title: "Stash Dropped",
        body: `Removed ${ref}.`,
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Stash Drop Failed",
        body: this.cleanErr(err),
      });
    } finally {
      this.gitBusyTracker.end(project?.info.root);
    }
  }

  // ==================== Remote SSH & Docker ====================

  private ensureSessionForRemoteTabs(): ProjectSession {
    if (this.activeProject) return this.activeProject;
    const existing = this.projects.find((p) => p.info.root === "__remote__");
    if (existing) {
      this.activeProjectRoot = "__remote__";
      return existing;
    }
    const virtual = createProjectSession({
      root: "__remote__",
      name: "Remote",
      isGitRepo: false,
    });
    virtual.loaded = true;
    this.projects = [...this.projects, virtual];
    this.activeProjectRoot = "__remote__";
    return this.projects.find((p) => p.info.root === "__remote__") ?? virtual;
  }

  async refreshSSHHosts() {
    try {
      const [hosts, st] = await Promise.all([
        RemoteService.ListSSHHosts(),
        RemoteService.GetRemoteState().catch(() => null),
      ]);
      this.sshHosts = hosts ?? [];
      if (st) {
        this.remoteRecentByHost = normalizeRecentMap(st.recentByHost);
        this.applyHelperPolicies(st.helperPolicyByHost);
      }
    } catch (err) {
      this.log("error", `ListSSHHosts: ${this.cleanErr(err)}`);
    }
  }

  openRemoteFolderPicker(alias: string, initialPath?: string, replaceRoot?: string) {
    const remembered = this.remoteRecentByHost[alias]?.[0];
    this.remoteFolderPicker = {
      alias,
      initialPath: initialPath || remembered || "~",
      replaceRoot,
    };
  }

  closeRemoteFolderPicker() {
    this.remoteFolderPicker = null;
  }

  async removeRememberedRemoteFolder(alias: string, remotePath: string) {
    if (
      !(await confirmDelete({
        title: "Forget Saved Folder",
        message: `Remove this folder from the saved folders of ${alias}? Nothing is deleted on the server.`,
        items: [remotePath],
        confirmLabel: "Remove",
      }))
    )
      return;
    try {
      const st = await RemoteService.RemoveRememberedRemoteFolder(alias, remotePath);
      if (st) {
        this.remoteRecentByHost = normalizeRecentMap(st.recentByHost);
        this.applyHelperPolicies(st.helperPolicyByHost);
      }
    } catch (err) {
      this.log("error", `RemoveRememberedRemoteFolder: ${this.cleanErr(err)}`);
    }
  }

  private persistOpenRemoteProjects() {
    const open = this.projects
      .filter((p) => !!p.remoteHost && !!p.remoteRoot)
      .map((p) => ({
        host: p.remoteHost!,
        root: p.remoteRoot!,
        name: p.info.name,
      }));
    void RemoteService.SaveOpenRemoteProjects(open).catch(() => {});
  }

  async saveSSHHost(host: SSHHost, originalAlias = "") {
    try {
      await RemoteService.SaveSSHHost(host, originalAlias);
      await this.refreshSSHHosts();
      this.pushNotification({
        type: "success",
        title: originalAlias ? "SSH Host Updated" : "SSH Host Added",
        body: `Saved "${host.alias}" to ~/.ssh/config.`,
        group: "Remote SSH",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Save SSH Host Failed",
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
      throw err;
    }
  }

  async getSSHHostAuth(alias: string): Promise<HostAuth | null> {
    try {
      return await RemoteService.GetHostAuth(alias);
    } catch {
      return null;
    }
  }

  /** Saves how Scarp signs in to a host; an empty password keeps the saved one. */
  async setSSHHostAuth(
    alias: string,
    originalAlias: string,
    mode: "key" | "password",
    savePassword: boolean,
    password: string,
  ) {
    try {
      await RemoteService.SetHostAuth(alias, originalAlias, mode, savePassword, password);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Save SSH Sign-in Failed",
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
      throw err;
    }
  }

  async deleteSSHHost(alias: string) {
    if (
      !(await confirmDelete({
        title: "Remove SSH Host",
        message: "Remove this host from ~/.ssh/config?",
        items: [alias],
        confirmLabel: "Remove",
      }))
    )
      return;
    try {
      await RemoteService.DeleteSSHHost(alias);
      if (this.activeRemoteHost === alias) {
        this.activeRemoteHost = null;
        this.remoteDirEntries = [];
      }
      const nextInfo = { ...this.sshConnectedInfo };
      delete nextInfo[alias];
      this.sshConnectedInfo = nextInfo;
      await this.refreshSSHHosts();
      this.pushNotification({
        type: "info",
        title: "SSH Host Removed",
        body: `Removed "${alias}" from ~/.ssh/config.`,
        group: "Remote SSH",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Delete SSH Host Failed",
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  async openSSHConfigFile() {
    try {
      const content = await RemoteService.ReadSSHConfig();
      const cfgPath = (await RemoteService.GetSSHConfigPath()) || "~/.ssh/config";
      const project = this.ensureSessionForRemoteTabs();
      project.activeDiff = null;
      project.activeConflict = null;
      const tabId = "ssh-config://local";
      const existing = project.tabs.find((t) => t.id === tabId);
      if (existing) {
        existing.content = content;
        existing.savedContent = content;
        existing.dirty = false;
        existing.version += 1;
        project.activeTabId = existing.id;
      } else {
        project.tabs = [
          ...project.tabs,
          {
            id: tabId,
            name: "ssh/config",
            relPath: cfgPath,
            content,
            savedContent: content,
            language: "shell",
            isBinary: false,
            dirty: false,
            version: 1,
            docRev: 1,
            externalChange: false,
            size: content.length,
            remoteHost: "__ssh_config__",
            remotePath: cfgPath,
          },
        ];
        project.activeTabId = tabId;
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Cannot Open ~/.ssh/config",
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  async connectSSHHost(alias: string) {
    this.remoteBusy = true;
    try {
      const info = await this.runBackgroundTask(
        `Connecting to ${alias}...`,
        () => RemoteService.ConnectHost(alias),
        "OpenSSH ControlMaster",
      );
      if (!info) return;
      this.sshConnectedInfo = { ...this.sshConnectedInfo, [alias]: info };
      this.activeRemoteHost = alias;
      await this.refreshSSHHosts();
      await this.browseRemoteDir(alias, info.homeDir || "~");
      this.pushNotification({
        type: "success",
        title: `Connected to ${alias}`,
        body: `${info.hostname || alias} · ${info.osInfo || "Linux"} (${info.latencyMs}ms)${info.hasDocker ? " · Docker ready" : ""}`,
        group: "Remote SSH",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `SSH Connect Failed (${alias})`,
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    } finally {
      this.remoteBusy = false;
    }
  }

  async disconnectSSHHost(alias: string) {
    try {
      await RemoteService.DisconnectHost(alias);
      const nextInfo = { ...this.sshConnectedInfo };
      delete nextInfo[alias];
      this.sshConnectedInfo = nextInfo;
      if (this.activeRemoteHost === alias) {
        this.activeRemoteHost = null;
        this.remoteDirEntries = [];
      }
      await this.refreshSSHHosts();
      this.notify(`Disconnected from ${alias}`);
    } catch (err) {
      this.log("error", `DisconnectHost(${alias}): ${this.cleanErr(err)}`);
    }
  }

  async browseRemoteDir(alias: string, dirPath: string) {
    this.remoteBusy = true;
    try {
      const listing = await RemoteService.ListRemoteDir(alias, dirPath);
      if (!listing) return;
      this.activeRemoteHost = alias;
      this.remoteDirPath = listing.path || dirPath;
      this.remoteDirEntries = listing.entries ?? [];
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Remote Browse Failed (${alias})`,
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    } finally {
      this.remoteBusy = false;
    }
  }

  async openRemoteFile(alias: string, remotePath: string) {
    try {
      const fc = await this.runBackgroundTask(
        `Reading ${remotePath.split("/").pop() || remotePath}...`,
        () => RemoteService.ReadRemoteFile(alias, remotePath),
        `ssh://${alias}`,
      );
      if (!fc) return;
      const project = this.ensureSessionForRemoteTabs();
      project.activeDiff = null;
      project.activeConflict = null;
      const tabId = `ssh://${alias}${fc.path}`;
      const existing = project.tabs.find((t) => t.id === tabId);
      if (existing) {
        if (!existing.dirty) {
          existing.content = fc.content;
          existing.savedContent = fc.content;
          existing.size = fc.size;
          existing.isBinary = fc.isBinary;
          existing.version += 1;
        }
        project.activeTabId = existing.id;
      } else {
        project.tabs = [
          ...project.tabs,
          {
            id: tabId,
            name: fc.name,
            relPath: `[${alias}] ${fc.path}`,
            content: fc.content,
            savedContent: fc.content,
            language: inferLanguageFromName(fc.name),
            isBinary: fc.isBinary,
            dirty: false,
            version: 1,
            docRev: 1,
            externalChange: false,
            size: fc.size,
            remoteHost: alias,
            remotePath: fc.path,
          },
        ];
        project.activeTabId = tabId;
      }
      this.log("fs", `[ssh:${alias}] Opened ${fc.path}`);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Cannot Read Remote File`,
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  async createRemoteEntry(alias: string, dirPath: string, name: string, isDir: boolean) {
    const clean = name.trim().replace(/^\/+|\/+$/g, "");
    if (!clean) return;
    const base = dirPath.endsWith("/") ? dirPath.slice(0, -1) : dirPath;
    const targetPath = `${base}/${clean}`;
    try {
      await RemoteService.CreateRemoteEntry(alias, targetPath, isDir);
      await this.browseRemoteDir(alias, dirPath);
      if (!isDir) {
        await this.openRemoteFile(alias, targetPath);
      }
      this.notify(`Created ${isDir ? "folder" : "file"} ${clean} on ${alias}`);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Remote Create Failed",
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  async renameRemoteEntry(alias: string, oldPath: string, newName: string) {
    const clean = newName.trim().replace(/^\/+|\/+$/g, "");
    if (!clean) return;
    const parent = parentDirOf(oldPath);
    const newPath = parent === "/" ? `/${clean}` : `${parent}/${clean}`;
    try {
      await RemoteService.RenameRemoteEntry(alias, oldPath, newPath);
      await this.browseRemoteDir(alias, this.remoteDirPath);
      this.notify(`Renamed to ${clean} on ${alias}`);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Remote Rename Failed",
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  async deleteRemoteEntry(alias: string, targetPath: string) {
    if (
      !(await confirmDelete({
        title: "Delete on Server",
        message: `Delete this path on ${alias}? Folders are deleted with everything inside them.`,
        items: [targetPath],
        detail: "This runs rm -rf on the server and cannot be undone.",
      }))
    )
      return;
    try {
      await RemoteService.DeleteRemoteEntry(alias, targetPath);
      await this.browseRemoteDir(alias, this.remoteDirPath);
      this.notify(`Deleted ${targetPath.split("/").pop() || targetPath} on ${alias}`);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Remote Delete Failed",
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  async connectRemoteTab(alias: string) {
    const remembered = this.remoteRecentByHost[alias]?.[0];
    if (remembered) {
      const existingSaved = this.projects.find(
        (p) => p.info.root === `ssh://${alias}${remembered}`,
      );
      if (existingSaved) {
        this.activeProjectRoot = existingSaved.info.root;
        this.sidebarTool = "files";
        this.sidebarVisible = true;
        if (!existingSaved.loaded) {
          await this.ensureProjectLoaded(existingSaved);
        }
        return;
      }
    }

    const tabRoot = `ssh://${alias}`;
    let session = this.projects.find((p) => p.info.root === tabRoot);
    if (!session) {
      session = createProjectSession({
        root: tabRoot,
        name: alias,
        isGitRepo: false,
      });
      session.remoteHost = alias;
      session.remoteRoot = "";
      session.loaded = true;
      this.projects = [...this.projects, session];
      session = this.projects.find((p) => p.info.root === tabRoot) ?? session;
    }
    session.remoteStatus = "connecting";
    session.remoteError = "";
    this.activeProjectRoot = tabRoot;
    this.sidebarTool = "files";
    this.sidebarVisible = true;
    this.remoteBusy = true;

    try {
      const info = await this.runBackgroundTask(
        `Connecting to ${alias}...`,
        () => RemoteService.ConnectHost(alias),
        "OpenSSH ControlMaster",
      );
      if (!info) return;
      this.sshConnectedInfo = { ...this.sshConnectedInfo, [alias]: info };
      await this.refreshSSHHosts();

      const liveSession = this.projects.find((p) => p.info.root === tabRoot);
      if (!liveSession) return; // user closed the tab while connecting
      liveSession.remoteStatus = "connected";
      liveSession.remoteError = "";
      void this.probeRemoteHelper(alias);

      const savedDir = this.remoteRecentByHost[alias]?.[0];
      if (savedDir) {
        await this.openRemoteProject(alias, savedDir, tabRoot);
      } else {
        this.pushNotification({
          type: "success",
          title: `Connected to ${alias}`,
          body: `${info.hostname || alias} · ${info.osInfo || "Linux"} (${info.latencyMs}ms). Choose a folder to open.`,
          group: "Remote SSH",
        });
        this.openRemoteFolderPicker(alias, info.homeDir || "~", tabRoot);
      }
    } catch (err) {
      const msg = this.cleanErr(err);
      const liveSession = this.projects.find((p) => p.info.root === tabRoot);
      if (liveSession) {
        liveSession.remoteStatus = "error";
        liveSession.remoteError = msg;
      }
      this.pushNotification({
        type: "error",
        title: `SSH Connect Failed (${alias})`,
        body: msg,
        group: "Remote SSH",
      });
    } finally {
      this.remoteBusy = false;
    }
  }

  async openRemoteProject(alias: string, remotePath = "~", replaceRoot?: string) {
    this.remoteBusy = true;
    try {
      const [connInfo, projInfo] = await this.runBackgroundTask(
        `Opening ${alias}:${remotePath}...`,
        async () => {
          const ci = await RemoteService.ConnectHost(alias);
          const pi = await RemoteService.ResolveRemoteProject(alias, remotePath);
          return [ci, pi] as const;
        },
        `ssh://${alias}`,
      );
      if (connInfo) {
        this.sshConnectedInfo = { ...this.sshConnectedInfo, [alias]: connInfo };
      }
      if (!projInfo) return;

      const remembered = await RemoteService.RememberRemoteFolder(alias, projInfo.root).catch(
        () => null,
      );
      if (remembered) {
        this.remoteRecentByHost = normalizeRecentMap(remembered.recentByHost);
      }

      const rootId = `ssh://${alias}${projInfo.root}`;
      const existing = this.projects.find((p) => p.info.root === rootId);
      if (existing) {
        if (replaceRoot && replaceRoot !== rootId) {
          this.projects = this.projects.filter((p) => p.info.root !== replaceRoot);
        }
        existing.remoteStatus = "connected";
        existing.remoteError = "";
        this.activeProjectRoot = existing.info.root;
        this.sidebarTool = "files";
        this.sidebarVisible = true;
        this.persistOpenRemoteProjects();
        await this.refreshTree();
        return;
      }

      const session = createProjectSession({
        root: rootId,
        name: projInfo.name,
        isGitRepo: projInfo.isGitRepo,
      });
      session.remoteHost = alias;
      session.remoteRoot = projInfo.root;
      session.remoteStatus = "connected";
      session.remoteError = "";
      session.loaded = true;

      if (replaceRoot) {
        const idx = this.projects.findIndex((p) => p.info.root === replaceRoot);
        if (idx >= 0) {
          const next = [...this.projects];
          next[idx] = session;
          this.projects = next;
        } else {
          this.projects = [...this.projects, session];
        }
      } else {
        this.projects = [...this.projects, session];
      }
      this.activeProjectRoot = rootId;
      this.sidebarTool = "files";
      this.sidebarVisible = true;
      this.persistOpenRemoteProjects();

      const reactiveSession = this.projects.find((p) => p.info.root === rootId) ?? session;
      await Promise.all([
        this.loadDirFor(reactiveSession, rootId),
        this.refreshGitFor(reactiveSession),
        this.refreshSSHHosts(),
      ]);
      void this.probeRemoteHelper(alias, projInfo.root);

      this.pushNotification({
        type: "success",
        title: `Opened Remote Project`,
        body: `[SSH: ${alias}] ${projInfo.root}`,
        group: "Remote SSH",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Cannot Open Remote Project (${alias})`,
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    } finally {
      this.remoteBusy = false;
    }
  }

  // ===================== Remote Helper (scarp-server) =====================

  handleHelperStatus(st: HelperStatus) {
    if (!st?.host) return;
    const prev = this.helperStatuses[st.host];
    this.helperStatuses = { ...this.helperStatuses, [st.host]: st };
    if (st.policy) {
      this.helperPolicyByHost = { ...this.helperPolicyByHost, [st.host]: st.policy };
    }
    if (st.state === "running" && prev?.state !== "running") {
      for (const proj of this.projects) {
        if (proj.remoteHost === st.host && proj.remoteRoot) {
          const trusted = !!this.trustByRoot[proj.info.root];
          void RemoteService.OpenRemoteWorkspace(st.host, proj.remoteRoot, trusted)
            .then(() => this.detectRemoteTools(st.host, proj.remoteRoot!))
            .catch(() => {});
          for (const tab of proj.tabs) {
            if (!tab.isBinary && tab.language) {
              void this.syncLSPForTab(proj, tab);
            }
          }
        }
      }
    }
  }

  async handleRemoteFSChange(ev: RemoteFSChangeEvent) {
    if (!ev?.host || !ev.events?.length) return;
    const rootId = `ssh://${ev.host}${ev.root}`;
    const project = this.projects.find((p) => p.info.root === rootId);
    if (!project) return;

    const dirsToRefresh: Record<string, true> = {};
    for (const item of ev.events) {
      const parentIdx = item.sshPath.lastIndexOf("/");
      const parentDir = parentIdx > 0 ? item.sshPath.slice(0, parentIdx) : rootId;
      if (parentDir === rootId || project.expandedDirs[parentDir]) {
        dirsToRefresh[parentDir] = true;
      }

      if (!item.isDir) {
        const openTab = project.tabs.find((t) => t.id === item.sshPath);
        if (openTab) {
          if (item.kind === "deleted" || openTab.dirty) {
            openTab.externalChange = true;
          } else {
            try {
              const fc = await RemoteService.ReadRemoteFile(ev.host, item.path);
              if (fc && !openTab.dirty) {
                openTab.content = fc.content;
                openTab.savedContent = fc.content;
                openTab.remoteContentSha = fc.contentSha || "";
                openTab.size = fc.size;
                openTab.version++;
                openTab.externalChange = false;
              }
            } catch {
              // ignore transient read races during atomic renames
            }
          }
        }
      }
    }

    for (const dir of Object.keys(dirsToRefresh)) {
      void this.loadDirFor(project, dir);
    }
  }

  async probeRemoteHelper(alias: string, remoteRoot?: string) {
    if (!alias) return;
    try {
      const st = await RemoteService.ProbeHelper(alias);
      if (st) {
        this.handleHelperStatus(st);
        if (st.state === "running" && remoteRoot) {
          const rootId = `ssh://${alias}${remoteRoot}`;
          await RemoteService.OpenRemoteWorkspace(alias, remoteRoot, !!this.trustByRoot[rootId]);
          void this.detectRemoteTools(alias, remoteRoot);
        }
      }
    } catch {
      // Plain SSH stays active if probing fails.
    }
  }

  async refreshHelperStatus(alias: string) {
    try {
      const st = await RemoteService.GetHelperStatus(alias);
      if (st) this.helperStatuses = { ...this.helperStatuses, [alias]: st };
    } catch {
      // ignore
    }
  }

  async installRemoteHelper(alias: string) {
    if (!alias) return;
    try {
      const st = await this.runBackgroundTask(
        `Installing Scarp helper on ${alias}…`,
        () => RemoteService.InstallHelper(alias),
        "~/.scarp-server",
      );
      if (st) {
        this.handleHelperStatus(st);
        if (st.state === "running") {
          this.pushNotification({
            type: "success",
            title: `Scarp Helper Ready on ${alias}`,
            body: `scarp-server ${st.version} running (fast search, live watching & remote LSP enabled).`,
            group: "Remote SSH",
          });
        }
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Helper Install Failed (${alias})`,
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  dismissHelperPrompt(alias: string) {
    this.helperPromptDismissed = { ...this.helperPromptDismissed, [alias]: true };
  }

  async setRemoteHelperPolicy(alias: string, policy: "ask" | "auto" | "never") {
    if (!alias) return;
    try {
      const st = await RemoteService.SetHelperPolicy(alias, policy);
      this.helperPolicyByHost = { ...this.helperPolicyByHost, [alias]: policy };
      if (st) this.helperStatuses = { ...this.helperStatuses, [alias]: st };
    } catch (err) {
      this.notify(`Could not update helper setting: ${this.cleanErr(err)}`);
    }
  }

  async restartRemoteHelper(alias: string) {
    if (!alias) return;
    try {
      const st = await this.runBackgroundTask(
        `Restarting helper on ${alias}…`,
        () => RemoteService.RestartHelper(alias),
        alias,
      );
      if (st) this.handleHelperStatus(st);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Helper Restart Failed (${alias})`,
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  async reindexRemoteWorkspace(alias: string, remoteRoot: string) {
    if (!alias || !remoteRoot) return;
    try {
      await this.runBackgroundTask(
        `Reindexing ${alias}:${remoteRoot}…`,
        () => RemoteService.ReindexRemoteWorkspace(alias, remoteRoot),
        alias,
      );
      await this.refreshHelperStatus(alias);
      this.notify(`Reindexed ${alias}:${remoteRoot}`);
    } catch (err) {
      this.notify(`Reindex failed: ${this.cleanErr(err)}`);
    }
  }

  async detectRemoteTools(alias: string, remoteRoot: string) {
    if (!alias || !remoteRoot) return;
    try {
      const res = await RemoteService.DetectRemoteTools(alias, remoteRoot);
      if (res) {
        const key = `ssh://${alias}${remoteRoot}`;
        this.remoteToolsByRoot = { ...this.remoteToolsByRoot, [key]: res };
      }
    } catch {
      // ignore when helper not running
    }
  }

  async removeRemoteHelper(alias: string) {
    if (!alias) return;
    const ok = await confirmDelete({
      title: `Remove the Scarp helper from ${alias}?`,
      message:
        "Deletes ~/.scarp-server on the server (binary, index and logs). Your project files are not touched.",
      confirmLabel: "Remove Helper",
    });
    if (!ok) return;
    try {
      await this.runBackgroundTask(
        `Removing Scarp helper from ${alias}…`,
        () => RemoteService.RemoveHelper(alias),
        "~/.scarp-server",
      );
      this.helperPolicyByHost = { ...this.helperPolicyByHost, [alias]: "never" };
      this.pushNotification({
        type: "info",
        title: `Removed Scarp Helper from ${alias}`,
        body: "Deleted ~/.scarp-server and switched this server to plain SSH.",
        group: "Remote SSH",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Remove Helper Failed (${alias})`,
        body: this.cleanErr(err),
        group: "Remote SSH",
      });
    }
  }

  /**
   * ssh options that let a terminal reuse Scarp's signed-in connection to alias, so a
   * password host does not ask again. null when the person cancelled the sign-in; [] when
   * the connection failed (the terminal's own ssh then shows what is wrong).
   */
  private async sshTerminalOptions(alias: string): Promise<string[] | null> {
    try {
      return (await RemoteService.TerminalSSHArgs(alias)) ?? [];
    } catch (err) {
      const msg = this.cleanErr(err);
      return msg.includes("sign-in cancelled") ? null : [];
    }
  }

  async openSSHTerminal(alias: string, remoteDir?: string) {
    const opts = await this.sshTerminalOptions(alias);
    if (!opts) return;
    this.bottomTab = "terminal";
    this.bottomVisible = true;
    if (remoteDir && remoteDir.trim() !== "") {
      const safeDir = remoteDir.replace(/'/g, "'\\''");
      this.queueTerminalCmd({
        seq: this.termCmdSeq++,
        title: `ssh: ${alias}`,
        program: "ssh",
        args: [...opts, "-t", alias, `cd -- '${safeDir}' && exec "\${SHELL:-/bin/sh}" -l`],
      });
    } else {
      this.queueTerminalCmd({
        seq: this.termCmdSeq++,
        title: `ssh: ${alias}`,
        program: "ssh",
        args: [...opts, alias],
      });
    }
  }

  async openDockerExecTerminal(hostAlias: string, container: string) {
    const isRemote = hostAlias.trim() !== "" && hostAlias !== "local";
    const opts = isRemote ? await this.sshTerminalOptions(hostAlias) : [];
    if (!opts) return;
    this.bottomTab = "terminal";
    this.bottomVisible = true;
    if (!isRemote) {
      this.queueTerminalCmd({
        seq: this.termCmdSeq++,
        title: `exec: ${container}`,
        program: "docker",
        args: [
          "exec",
          "-it",
          container,
          "sh",
          "-c",
          "command -v bash >/dev/null 2>&1 && exec bash || exec sh",
        ],
      });
    } else {
      const safeName = container.replace(/'/g, "'\\''");
      this.queueTerminalCmd({
        seq: this.termCmdSeq++,
        title: `exec: ${hostAlias}/${container}`,
        program: "ssh",
        args: [
          ...opts,
          "-t",
          hostAlias,
          `docker exec -it -- '${safeName}' sh -c 'command -v bash >/dev/null 2>&1 && exec bash || exec sh'`,
        ],
      });
    }
  }

  async refreshDocker(hostAlias?: string) {
    if (hostAlias !== undefined) {
      this.dockerTargetHost = hostAlias;
    }
    const target = this.dockerTargetHost;
    this.dockerBusy = true;
    try {
      const res = await this.runBackgroundTask(
        `Loading Docker (${target || "Local"})...`,
        () => RemoteService.ListDockerResources(target),
        target ? `ssh://${target}` : "local docker",
      );
      this.dockerResources = res;
    } catch (err) {
      this.dockerResources = {
        host: target,
        available: false,
        error: this.cleanErr(err),
        containers: [],
        images: [],
        volumes: [],
      };
    } finally {
      this.dockerBusy = false;
    }
  }

  async dockerContainerAction(
    container: string,
    action: "start" | "stop" | "restart" | "pause" | "unpause" | "rm",
  ) {
    if (
      action === "rm" &&
      !(await confirmDelete({
        title: "Remove Container",
        message: "Remove this Docker container? Data not stored in a volume will be lost.",
        items: [container],
        confirmLabel: "Remove",
      }))
    )
      return;
    const target = this.dockerTargetHost;
    this.dockerBusy = true;
    try {
      await this.runBackgroundTask(
        `Docker ${action}: ${container}...`,
        () => RemoteService.ContainerAction(target, container, action),
        target || "Local Docker",
      );
      await this.refreshDocker(target);
      this.pushNotification({
        type: "success",
        title: `Container ${action}`,
        body: `${container} (${target || "Local"})`,
        group: "Docker",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Docker ${action} Failed`,
        body: this.cleanErr(err),
        group: "Docker",
      });
    } finally {
      this.dockerBusy = false;
    }
  }

  async dockerComposeAction(project: string, action: "start" | "stop" | "restart") {
    const target = this.dockerTargetHost;
    this.dockerBusy = true;
    try {
      await this.runBackgroundTask(
        `Compose ${action}: ${project}...`,
        () => RemoteService.ComposeAction(target, project, action),
        target || "Local Docker",
      );
      await this.refreshDocker(target);
      this.pushNotification({
        type: "success",
        title: `Compose Stack ${action}`,
        body: `${project} (${target || "Local"})`,
        group: "Docker",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: `Compose ${action} Failed`,
        body: this.cleanErr(err),
        group: "Docker",
      });
    } finally {
      this.dockerBusy = false;
    }
  }

  async inspectDockerContainer(container: string) {
    const target = this.dockerTargetHost;
    try {
      const info = await RemoteService.InspectContainer(target, container);
      this.dockerInspect = info;
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Docker Inspect Failed",
        body: this.cleanErr(err),
        group: "Docker",
      });
    }
  }

  async removeDockerImage(id: string, force = false, label = "") {
    if (
      !(await confirmDelete({
        title: "Remove Image",
        message: force
          ? "Force-remove this Docker image, even if containers use it?"
          : "Remove this Docker image?",
        items: [label && !label.startsWith("<none>") ? `${label} (${id})` : id],
        confirmLabel: "Remove",
      }))
    )
      return;
    const target = this.dockerTargetHost;
    try {
      await RemoteService.RemoveDockerImage(target, id, force);
      await this.refreshDocker(target);
      this.notify(`Removed image ${id}`);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Remove Image Failed",
        body: this.cleanErr(err),
        group: "Docker",
      });
    }
  }

  async removeDockerVolume(name: string) {
    if (
      !(await confirmDelete({
        title: "Remove Volume",
        message: "Remove this Docker volume? All data stored in it will be lost.",
        items: [name],
        confirmLabel: "Remove",
      }))
    )
      return;
    const target = this.dockerTargetHost;
    try {
      await RemoteService.RemoveDockerVolume(target, name);
      await this.refreshDocker(target);
      this.notify(`Removed volume ${name}`);
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Remove Volume Failed",
        body: this.cleanErr(err),
        group: "Docker",
      });
    }
  }

  openDockerPanel(hostAlias?: string) {
    const target = hostAlias !== undefined ? hostAlias : (this.activeProject?.remoteHost ?? "");
    this.dockerSyncedRoot = this.activeProjectRoot ?? "";
    if (hostAlias !== undefined && this.toolDocks.docker.mode === "window" && !this.isToolWindow) {
      this.requestDockerHost(hostAlias);
    }
    this.bottomTab = "docker";
    this.bottomVisible = true;
    void this.refreshSSHHosts();
    void this.refreshDocker(target);
  }

  private requestDockerHost(host: string) {
    this.dockerHostRequest = { host, seq: (this.dockerHostRequest?.seq ?? 0) + 1 };
  }

  async streamDockerLogsInline(container: string, tailLines = 250) {
    const target = this.dockerTargetHost;
    if (this.dockerLogStream?.streamId) {
      void RemoteService.StopContainerLogs(this.dockerLogStream.streamId).catch(() => {});
    }
    try {
      const streamId = await RemoteService.StartContainerLogs(target, container, tailLines);
      this.dockerLogStream = {
        streamId,
        host: target,
        container,
        lines: [],
        closed: false,
        paused: false,
      };
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Docker Logs Failed",
        body: this.cleanErr(err),
        group: "Docker",
      });
    }
  }

  async openDockerLogs(container: string, tailLines = 250) {
    this.bottomTab = "docker";
    this.bottomVisible = true;
    await this.streamDockerLogsInline(container, tailLines);
  }

  async stopDockerLogs() {
    const cur = this.dockerLogStream;
    if (!cur) return;
    if (cur.streamId) {
      await RemoteService.StopContainerLogs(cur.streamId).catch(() => {});
    }
    cur.closed = true;
  }

  clearDockerLogs() {
    if (this.dockerLogStream) {
      this.dockerLogStream.lines = [];
    }
  }

  toggleDockerLogsPause() {
    if (this.dockerLogStream) {
      this.dockerLogStream.paused = !this.dockerLogStream.paused;
    }
  }

  private dockerLogBatcher = createLogLineBatcher(
    (streamId, lines) =>
      work.run("docker-log", () => {
        const cur = this.dockerLogStream;
        if (!cur || cur.streamId !== streamId) return;
        cur.lines = appendLogLines(cur.lines, lines);
      }),
    (flush) => setTimeout(flush, 50),
  );

  handleDockerLogEvent(ev: DockerLogEvent) {
    const cur = this.dockerLogStream;
    if (!cur || cur.streamId !== ev.streamId) return;
    if (ev.closed) {
      this.dockerLogBatcher.flush(); // lines that came before the close stay before it
      cur.closed = true;
      if (ev.error) {
        cur.lines = appendLogLines(cur.lines, [`[stream closed: ${ev.error}]`]);
      }
      return;
    }
    if (cur.paused) return;
    this.dockerLogBatcher.push(ev.streamId, ev.line);
  }

  // ==================== Diagnostics: Memory & Storage ====================

  estimateProjectUIBufferBytes(root: string): { tabsCount: number; bytes: number } {
    const p = this.projects.find((item) => item.info.root === root);
    if (!p) return { tabsCount: 0, bytes: 0 };
    let bytes = 0;
    for (const t of p.tabs) {
      // JS UTF-16 strings use ~2 bytes per char; content + savedContent are kept in memory.
      bytes += (t.content.length + t.savedContent.length) * 2 + 512;
    }
    for (const entries of Object.values(p.treeMap)) {
      bytes += entries.length * 180;
    }
    bytes += p.gitLog.length * 260;
    for (const lines of Object.values(p.blameByRelPath)) {
      bytes += lines.length * 140;
    }
    for (const hunks of Object.values(p.gutterByRelPath)) {
      bytes += hunks.length * 160;
    }
    for (const diags of Object.values(p.diagnosticsByFile)) {
      bytes += diags.length * 180;
    }
    if (p.activeDiff?.diff) {
      bytes +=
        ((p.activeDiff.diff.oldContent?.length ?? 0) +
          (p.activeDiff.diff.newContent?.length ?? 0)) *
        2;
    }
    return { tabsCount: p.tabs.length, bytes };
  }

  async refreshResourceUsage(silent = false) {
    if (!silent) this.usageLoading = true;
    try {
      const res = await DiagService.GetResourceUsage();
      if (res) this.resourceUsage = res;
    } catch (err) {
      if (!silent) this.log("error", `GetResourceUsage: ${this.cleanErr(err)}`);
    } finally {
      if (!silent) this.usageLoading = false;
    }
  }

  async runMemoryGC() {
    this.usageLoading = true;
    try {
      const res = await DiagService.RunGC();
      if (res) this.resourceUsage = res;
      this.notify("Garbage collection completed");
    } catch (err) {
      this.log("error", `RunGC: ${this.cleanErr(err)}`);
    } finally {
      this.usageLoading = false;
    }
  }

  async clearProjectHistoryCache(root: string, name: string) {
    if (
      !(await confirmDelete({
        title: "Clear Local History",
        message: `Delete all Local History snapshots of ${name}? You will not be able to restore earlier versions of its files.`,
        confirmLabel: "Clear",
      }))
    )
      return;
    this.usageLoading = true;
    try {
      const res = await DiagService.ClearProjectHistory(root);
      if (res) this.resourceUsage = res;
      this.pushNotification({
        type: "success",
        title: "Local History Cleared",
        body: `Cleared snapshots for ${name}.`,
        group: "Storage",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Failed to Clear History",
        body: this.cleanErr(err),
        group: "Storage",
      });
    } finally {
      this.usageLoading = false;
    }
  }

  async clearAllHistoryCache() {
    if (
      !(await confirmDelete({
        title: "Clear All Local History",
        message:
          "Delete the Local History snapshots of every project? You will not be able to restore earlier versions of files.",
        confirmLabel: "Clear",
      }))
    )
      return;
    this.usageLoading = true;
    try {
      const res = await DiagService.ClearAllHistory();
      if (res) this.resourceUsage = res;
      this.pushNotification({
        type: "success",
        title: "All Local History Cleared",
        body: "Removed all Local History snapshots from disk.",
        group: "Storage",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Failed to Clear Local History",
        body: this.cleanErr(err),
        group: "Storage",
      });
    } finally {
      this.usageLoading = false;
    }
  }

  async clearProjectIndexCache(root: string, name: string) {
    if (
      !(await confirmDelete({
        title: "Clear Index",
        message: `Delete the search and symbol index of ${name}? It is rebuilt the next time it is needed.`,
        confirmLabel: "Clear",
      }))
    )
      return;
    this.usageLoading = true;
    try {
      const res = await DiagService.ClearProjectIndex(root);
      if (res) this.resourceUsage = res;
      this.notify(`Cleared in-memory symbol index for ${name}`);
    } catch (err) {
      this.log("error", `ClearProjectIndex: ${this.cleanErr(err)}`);
    } finally {
      this.usageLoading = false;
    }
  }

  async dropInactiveIndexes() {
    if (
      !(await confirmDelete({
        title: "Drop Inactive Indexes",
        message:
          "Delete the indexes of projects that are not open? They are rebuilt when a project is opened again.",
        confirmLabel: "Drop",
      }))
    )
      return;
    this.usageLoading = true;
    try {
      const res = await DiagService.DropInactiveIndexes();
      if (res) this.resourceUsage = res;
      this.notify("Dropped symbol indexes of inactive projects");
    } catch (err) {
      this.log("error", `DropInactiveIndexes: ${this.cleanErr(err)}`);
    } finally {
      this.usageLoading = false;
    }
  }

  async clearWebKitDiskCache() {
    if (
      !(await confirmDelete({
        title: "Clear WebKit Cache",
        message: "Delete the WebKit disk cache?",
        confirmLabel: "Clear",
      }))
    )
      return;
    this.usageLoading = true;
    try {
      const res = await DiagService.ClearWebKitCache();
      if (res) this.resourceUsage = res;
      this.pushNotification({
        type: "success",
        title: "WebView Cache Cleared",
        body: "Removed WebKit/WebView disk cache files.",
        group: "Storage",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Failed to Clear WebView Cache",
        body: this.cleanErr(err),
        group: "Storage",
      });
    } finally {
      this.usageLoading = false;
    }
  }

  async clearManagedToolsDiskCache() {
    if (
      !(await confirmDelete({
        title: "Clear Managed Tools",
        message:
          "Delete the language servers and tools Scarp downloaded? They are downloaded again when needed.",
        confirmLabel: "Clear",
      }))
    )
      return;
    this.usageLoading = true;
    try {
      const res = await DiagService.ClearManagedTools();
      if (res) this.resourceUsage = res;
      await this.refreshTools(true);
      await this.refreshLSPForLanguages(
        ["python", "go", "typescript", "tsx", "javascript", "jsx", "svelte", "rust"],
        false,
      );
      this.pushNotification({
        type: "success",
        title: "Language Tools Cleared",
        body: "Removed all Scarp-managed LSP servers and formatters.",
        group: "Storage",
      });
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Failed to Clear Language Tools",
        body: this.cleanErr(err),
        group: "Storage",
      });
    } finally {
      this.usageLoading = false;
    }
  }

  // ===================== Built-in Languages & Tools Manager =====================

  private dismissedToolsKey(root: string) {
    return `scarp.tools.dismissed:${root}`;
  }

  dismissedTools(root: string): string[] {
    void this.dismissedToolsRev;
    try {
      const v = JSON.parse(localStorage.getItem(this.dismissedToolsKey(root)) ?? "[]");
      return Array.isArray(v) ? v : [];
    } catch {
      return [];
    }
  }

  /** Turns the "missing tools" notification for a project off (the given tools) or back on (none). */
  setDismissedTools(root: string, ids: string[]) {
    if (ids.length === 0) localStorage.removeItem(this.dismissedToolsKey(root));
    else localStorage.setItem(this.dismissedToolsKey(root), JSON.stringify(ids));
    this.dismissedToolsRev++;
  }

  /** Language servers and formatters the project's languages need that are not installed. */
  missingProjectTools(root: string): ProjectTool[] {
    return (this.projectTools[root] ?? []).filter(
      (r) => r.tool.category !== "debugger" && !r.tool.installed && !r.tool.installing,
    );
  }

  /**
   * Finds the tools the project's languages use (sub-projects of a monorepo included), and offers
   * the missing language servers and formatters once per session in one notification.
   */
  async loadProjectTools(project: ProjectSession, notify = true) {
    if (project.remoteHost) return;
    const root = project.info.root;
    const tools: ProjectTool[] | null = await ToolsService.ProjectTools(root).catch(() => null);
    if (!tools) return;
    this.projectTools = { ...this.projectTools, [root]: tools };
    if (!notify || this.recommendationsNotified.has(root)) return;
    const dismissed = new Set(this.dismissedTools(root));
    const offer = this.missingProjectTools(root).filter((r) => !dismissed.has(r.tool.id));
    if (offer.length === 0) return;
    this.recommendationsNotified.add(root);
    this.pushNotification({
      type: "info",
      title: `Recommended tools for ${project.info.name}`,
      body: `For full language support: ${offer.map((r) => r.tool.name).join(", ")}.`,
      group: "Tools",
      sticky: true,
      actions: [
        {
          label: offer.length > 1 ? "Install All" : "Install",
          run: () => void this.installProjectTools(project, offer),
        },
        { label: "Show List", run: () => this.openSettings("projectTools") },
        {
          label: "Not for This Project",
          run: () =>
            this.setDismissedTools(root, [
              ...new Set([...dismissed, ...offer.map((r) => r.tool.id)]),
            ]),
        },
      ],
    });
  }

  async installProjectTools(project: ProjectSession, tools: ProjectTool[]) {
    for (const r of tools) {
      if (!r.tool.prereqReady) {
        this.pushNotification({
          type: "warning",
          title: `${r.tool.name} needs ${r.tool.requires}`,
          body: r.tool.prereqHint,
          group: "Tools",
        });
        continue;
      }
      await this.installTool(r.tool.id);
    }
    await this.loadProjectTools(project, false);
  }

  async refreshTools(silent = false) {
    if (!silent) this.toolsLoading = true;
    try {
      const list = await ToolsService.ListTools();
      if (list) this.toolsList = list;
    } catch (err) {
      if (!silent) this.log("error", `ListTools: ${this.cleanErr(err)}`);
    } finally {
      if (!silent) this.toolsLoading = false;
    }
  }

  handleToolProgress(ev: ToolProgressEvent) {
    this.toolProgressById = { ...this.toolProgressById, [ev.id]: ev };
    const taskKey = `tool:${ev.id}`;
    const task = this.backgroundTasks.find((t) => t.key === taskKey);
    if (task) {
      task.detail = ev.message;
    }
    if (ev.done) {
      setTimeout(() => {
        const cur = this.toolProgressById[ev.id];
        if (cur && cur.done && cur.stage === ev.stage) {
          const next = { ...this.toolProgressById };
          delete next[ev.id];
          this.toolProgressById = next;
        }
      }, 3500);
    }
  }

  async installTool(id: string) {
    const existing = this.toolsList.find((t) => t.id === id);
    const label = existing?.name ?? id;
    const isUpdate = existing?.source === "managed";
    await this.runBackgroundTask(
      isUpdate ? `Updating ${label}` : `Installing ${label}`,
      async () => {
        // Optimistically mark as installing in local list
        this.toolsList = this.toolsList.map((t) => (t.id === id ? { ...t, installing: true } : t));
        try {
          const updated = await ToolsService.InstallTool(id);
          await this.refreshTools(true);
          if (this.activeProject) void this.loadProjectTools(this.activeProject, false);
          if (updated && updated.category === "lsp") {
            await this.refreshLSPForLanguages(updated.languages ?? [], true);
          }
          if (updated && updated.category === "debugger") {
            void this.refreshDebugAdapters();
          }
          void this.refreshResourceUsage(true);
          this.pushNotification({
            type: "success",
            title: isUpdate ? `${label} Updated` : `${label} Installed`,
            body: updated?.version ? `Ready (${updated.version}).` : "Ready to use in Scarp.",
            group: "Tools",
          });
        } catch (err) {
          await this.refreshTools(true);
          this.pushNotification({
            type: "error",
            title: `Failed to Install ${label}`,
            body: this.cleanErr(err),
            group: "Tools",
          });
        }
      },
      "Preparing...",
      { key: `tool:${id}` },
    );
  }

  async uninstallTool(id: string) {
    const existing = this.toolsList.find((t) => t.id === id);
    const label = existing?.name ?? id;
    this.toolsList = this.toolsList.map((t) => (t.id === id ? { ...t, installing: true } : t));
    try {
      const updated = await ToolsService.UninstallTool(id);
      await this.refreshTools(true);
      if (this.activeProject) void this.loadProjectTools(this.activeProject, false);
      if (updated && updated.category === "debugger") {
        void this.refreshDebugAdapters();
      }
      if (existing?.category === "lsp") {
        await this.refreshLSPForLanguages(existing.languages ?? [], false);
      }
      void this.refreshResourceUsage(true);
      this.pushNotification({
        type: "info",
        title: `${label} Removed`,
        body:
          updated?.source === "system"
            ? "Removed Scarp-managed copy; system binary remains available."
            : "Removed from Scarp tools folder.",
        group: "Tools",
      });
    } catch (err) {
      await this.refreshTools(true);
      this.pushNotification({
        type: "error",
        title: `Failed to Remove ${label}`,
        body: this.cleanErr(err),
        group: "Tools",
      });
    }
  }

  private async refreshLSPForLanguages(languages: string[], startMatchingTabs: boolean) {
    const langSet = new Set(languages);
    if (langSet.size === 0) return;
    for (const p of this.projects) {
      if (p.remoteHost) continue;
      const nextStatuses = { ...p.lspStatuses };
      let touched = false;
      for (const lang of langSet) {
        if (lang in nextStatuses) {
          delete nextStatuses[lang];
          touched = true;
        }
      }
      if (touched) {
        p.lspStatuses = nextStatuses;
      }
      if (!startMatchingTabs) {
        // Clear stale diagnostics for tabs of uninstalled languages
        const nextDiags = { ...p.diagnosticsByFile };
        for (const tab of p.tabs) {
          if (langSet.has(tab.language) && tab.id in nextDiags) {
            delete nextDiags[tab.id];
          }
        }
        p.diagnosticsByFile = nextDiags;
        continue;
      }
      for (const tab of p.tabs) {
        if (!tab.isBinary && langSet.has(tab.language)) {
          await this.syncLSPForTab(p, tab);
        }
      }
    }
  }

  // ===================== Auto-Updater (GitHub Releases) =====================

  handleUpdateProgress(ev: UpdateProgressEvent) {
    this.updateProgress = ev;
    const task = this.backgroundTasks.find((t) => t.key === "updater:install");
    if (task) {
      task.detail = ev.message;
      task.progress = ev.percent > 0 ? ev.percent : null;
    }
  }

  async checkForUpdates(silent = false) {
    if (this.updateChecking) return;
    this.updateChecking = true;
    try {
      const info = await UpdaterService.CheckForUpdates();
      if (!info) return;
      this.updateInfo = info;
      this.appVersion = info.currentVersion || this.appVersion;
      if (info.available) {
        const shouldNotify = !silent || this.lastNotifiedUpdateVer !== info.latestVersion;
        if (shouldNotify) {
          this.lastNotifiedUpdateVer = info.latestVersion;
          const actions: NotificationAction[] = [];
          if (info.frontendOnly) {
            actions.push({
              label: "Update Now",
              run: () => void this.installAvailableUpdate(),
            });
          } else if (info.canSelfUpdate) {
            actions.push({
              label: "Update & Restart",
              run: () => void this.installAvailableUpdate(),
            });
          } else if (info.releaseUrl) {
            actions.push({
              label: "Open Release Page",
              run: () => void this.openExternalURL(info.releaseUrl),
            });
          }
          actions.push({
            label: "View in Settings",
            run: () => this.openSettings("interface"),
          });
          this.notifications = this.notifications.filter(
            (n) => !(n.group === "Updates" && n.title === `Scarp v${info.latestVersion} Available`),
          );
          this.pushNotification({
            type: "info",
            title: `Scarp v${info.latestVersion} Available`,
            body: info.frontendOnly
              ? `You are running v${info.currentVersion}. This update changes only the interface: Scarp reloads its windows without restarting.`
              : info.canSelfUpdate
                ? `You are running v${info.currentVersion}. Click Update & Restart to install automatically.`
                : `You are running v${info.currentVersion}. ${info.updateHint}`,
            group: "Updates",
            sticky: true,
            actions,
          });
        }
      } else if (!silent) {
        this.notifications = this.notifications.filter(
          (n) => !(n.group === "Updates" && n.title === "Scarp is Up to Date"),
        );
        this.pushNotification({
          type: "success",
          title: "Scarp is Up to Date",
          body: `You are running the latest version (v${info.currentVersion}).`,
          group: "Updates",
        });
      }
    } catch (err) {
      if (!silent) {
        this.notifications = this.notifications.filter(
          (n) => !(n.group === "Updates" && n.title === "Update Check Failed"),
        );
        this.pushNotification({
          type: "error",
          title: "Update Check Failed",
          body: this.cleanErr(err),
          group: "Updates",
        });
      }
    } finally {
      this.updateChecking = false;
    }
  }

  async installAvailableUpdate() {
    const info = this.updateInfo;
    if (info?.available && info.frontendOnly) {
      await this.applyFrontendUpdate(info);
      return;
    }
    if (!info || !info.available || !info.assetUrl || this.updateInstalling) return;
    this.updateInstalling = true;
    this.updateProgress = {
      stage: "downloading",
      percent: 1,
      message: `Preparing Scarp v${info.latestVersion}...`,
      done: false,
      error: "",
    };
    try {
      await this.runBackgroundTask(
        `Updating to Scarp v${info.latestVersion}`,
        async () => {
          await UpdaterService.DownloadAndInstallUpdate(
            info.assetUrl,
            info.assetName,
            info.checksumsUrl || "",
          );
        },
        "Downloading release...",
        { key: "updater:install", initialProgress: 1 },
      );
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Update Failed",
        body: this.cleanErr(err),
        group: "Updates",
      });
    } finally {
      this.updateInstalling = false;
    }
  }

  /**
   * Installs a release that changed only the interface and reloads the windows, without a
   * restart. The reload ends every terminal session and loses unsaved edits, so both are
   * settled with the user first, as before quitting.
   */
  async applyFrontendUpdate(info: UpdateInfo) {
    if (this.updateInstalling) return;
    if (!(await this.settleUnsavedFor(this.unsavedTabs, "Update"))) return;
    const items = await this.runningTerminalItems(null);
    if (items.length > 0) {
      const byProject: Record<string, Array<{ label: string; detail: string }>> = {};
      for (const it of items) {
        const name = it.projectKey ? this.projectLabel(it.projectKey) : "Other";
        (byProject[name] ??= []).push({ label: it.label, detail: it.detail });
      }
      const ok = await this.askStop({
        title: `Update to Scarp v${info.latestVersion}?`,
        message: "These processes are still running. Reloading the interface stops all of them:",
        confirmLabel: "Stop All and Update",
        groups: Object.entries(byProject).map(([project, list]) => ({ project, items: list })),
      });
      if (!ok) return;
    }
    this.updateInstalling = true;
    this.updateProgress = {
      stage: "downloading",
      percent: 1,
      message: `Preparing Scarp v${info.latestVersion}...`,
      done: false,
      error: "",
    };
    try {
      await this.runBackgroundTask(
        `Updating to Scarp v${info.latestVersion}`,
        async () => {
          await UpdaterService.ApplyFrontendUpdate(
            info.frontendManifestUrl,
            info.frontendAssetUrl,
            info.checksumsUrl || "",
          );
        },
        "Downloading the new interface...",
        { key: "updater:install", initialProgress: 1 },
      );
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Update Failed",
        body: this.cleanErr(err),
        group: "Updates",
      });
      this.updateInstalling = false;
    }
    // On success the windows reload with the new interface; nothing more to do here.
  }

  // ===================== Quick Fix (Alt+Enter) & Smart Refactorings =====================

  async openQuickFix(filePath: string, language: string, line0: number, col0: number) {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Quick Fix is available for local projects");
      return;
    }
    const tab = project.tabs.find((t) => t.id === filePath);
    if (!tab || tab.scratch) return;
    try {
      const actions = await LSPService.GetCodeActions(
        project.info.root,
        language,
        filePath,
        tab.content,
        line0,
        col0,
        line0,
        col0,
      );
      if (!actions || actions.length === 0) {
        this.notify("No Quick Fixes or Auto-Imports at cursor");
        return;
      }
      this.navOverlay = {
        kind: "quickfix",
        filePath,
        line1: line0 + 1,
        actions,
      };
    } catch (err) {
      this.notify(`Quick Fix error: ${this.cleanErr(err)}`);
    }
  }

  async applyCodeAction(action: CodeActionItem) {
    const project = this.activeProject;
    if (!project) return;
    this.navOverlay = null;
    try {
      // Flush active dirty tab first so disk edits align with buffer
      await this.saveAllDirtyTabs(true);
      const modified = await LSPService.ApplyCodeActionEdits(action.edits ?? []);
      for (const fp of modified ?? []) {
        const tab = project.tabs.find((t) => t.id === fp);
        if (tab) await this.reloadTabFor(project, tab.id);
      }
      this.notify(`Applied: ${action.title}`);
    } catch (err) {
      this.notify(`Failed to apply Quick Fix: ${this.cleanErr(err)}`);
    }
  }

  openExtractFunction(filePath: string, language: string, startLine: number, endLine: number) {
    const suggested = language === "python" ? "extracted_helper" : "extractedHelper";
    this.navOverlay = {
      kind: "extract-fn",
      filePath,
      language,
      startLine,
      endLine,
      suggestedName: suggested,
    };
  }

  async commitExtractFunction(newName: string) {
    const ov = this.navOverlay;
    if (!ov || ov.kind !== "extract-fn") return;
    const project = this.activeProject;
    const tab = project?.tabs.find((t) => t.id === ov.filePath);
    if (!tab) return;
    this.navOverlay = null;
    try {
      const res = await LSPService.ExtractFunction(
        ov.language,
        tab.content,
        ov.startLine,
        ov.endLine,
        newName,
      );
      if (res) {
        this.updateTabContent(tab.id, res.content);
        tab.docRev++;
        this.notify(res.summary || `Extracted ${newName}`);
      }
    } catch (err) {
      this.notify(`Extract Function failed: ${this.cleanErr(err)}`);
    }
  }

  openExtractVariable(
    filePath: string,
    language: string,
    line1: number,
    startCol0: number,
    endCol0: number,
  ) {
    const suggested = language === "python" ? "extracted_value" : "extractedValue";
    this.navOverlay = {
      kind: "extract-var",
      filePath,
      language,
      line1,
      startCol0,
      endCol0,
      suggestedName: suggested,
    };
  }

  async commitExtractVariable(varName: string) {
    const ov = this.navOverlay;
    if (!ov || ov.kind !== "extract-var") return;
    const project = this.activeProject;
    const tab = project?.tabs.find((t) => t.id === ov.filePath);
    if (!tab) return;
    this.navOverlay = null;
    try {
      const res = await LSPService.ExtractVariable(
        ov.language,
        tab.content,
        ov.line1,
        ov.startCol0,
        ov.endCol0,
        varName,
      );
      if (res) {
        this.updateTabContent(tab.id, res.content);
        tab.docRev++;
        this.notify(res.summary || `Extracted variable ${varName}`);
      }
    } catch (err) {
      this.notify(`Extract Variable failed: ${this.cleanErr(err)}`);
    }
  }

  openMoveSymbol(filePath: string, language: string, symbolName: string, startLine: number) {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Move Symbol is available for local projects");
      return;
    }
    const ext =
      filePath.split(".").pop() || (language === "python" ? "py" : language === "go" ? "go" : "ts");
    const snake = symbolName
      .replace(/([a-z0-9])([A-Z])/g, "$1_$2")
      .toLowerCase()
      .replace(/[^a-z0-9_]/g, "");
    const dir = filePath.startsWith(project.info.root + "/")
      ? filePath
          .slice(project.info.root.length + 1)
          .split("/")
          .slice(0, -1)
          .join("/")
      : "";
    const suggestedTarget = (dir ? `${dir}/` : "") + `${snake || "extracted"}.${ext}`;
    this.navOverlay = {
      kind: "move-symbol",
      filePath,
      language,
      symbolName,
      startLine,
      suggestedTarget,
    };
  }

  async commitMoveSymbol(targetRelPath: string) {
    const ov = this.navOverlay;
    if (!ov || ov.kind !== "move-symbol") return;
    const project = this.activeProject;
    if (!project) return;
    this.navOverlay = null;
    try {
      await this.saveAllDirtyTabs(true);
      const res = await LSPService.MoveSymbolToFile(
        project.info.root,
        ov.language,
        ov.filePath,
        targetRelPath,
        ov.symbolName,
        ov.startLine,
      );
      await this.refreshTree();
      for (const fp of res?.modifiedFiles ?? []) {
        const tab = project.tabs.find((t) => t.id === fp);
        if (tab) await this.reloadTabFor(project, tab.id);
      }
      this.notify(res?.summary || `Moved ${ov.symbolName} to ${targetRelPath}`);
    } catch (err) {
      this.notify(`Move Symbol failed: ${this.cleanErr(err)}`);
    }
  }

  // ===================== Built-in Test Runner =====================

  async discoverTestsForTab(tab: OpenTab) {
    if (!tab || tab.isBinary || tab.id.startsWith("ssh://")) return;
    if (
      !["go", "python", "typescript", "tsx", "javascript", "jsx", "rust"].includes(tab.language)
    ) {
      return;
    }
    try {
      const items = await TestRunnerService.DiscoverFileTests(tab.id, tab.language, tab.content);
      this.testsByFile = { ...this.testsByFile, [tab.id]: items ?? [] };
    } catch {
      // ignore discovery errors
    }
  }

  /** Finds every test of the active project (all sub-projects) for the Tests tree. */
  async loadTestTree() {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.testTree = null;
      return;
    }
    const root = project.info.root;
    this.testTreeLoading = true;
    this.testTreeError = "";
    try {
      const call = await this.testTreeCall.run(() => TestRunnerService.DiscoverProjectTests(root));
      if (call.stale) return;
      const res = call.value;
      const tree = {
        root,
        projects: res?.projects ?? [],
        items: res?.items ?? [],
        truncated: res?.truncated ?? false,
      };
      this.testTree = tree;
      const roots = buildTree(tree.projects, tree.items);
      this.testSelected = [...pruneSelection(roots, this.loadTestSelection(root))];
      if (this.settings.testTreeTools) {
        const known = new Set(roots.flatMap((r) => r.leaves));
        const h = parseHistory(this.readStorage(this.testHistoryKey(root)));
        // A truncated walk misses tests that still exist: keep their history.
        this.testHistory = tree.truncated ? h : pruneHistory(h, known);
        if (this.testRelated?.root === root) void this.refreshRelatedTests();
      }
    } catch (err) {
      this.testTreeError = this.cleanErr(err);
    } finally {
      this.testTreeLoading = false;
    }
  }

  private testTreeReloadTimer: ReturnType<typeof setTimeout> | null = null;

  /** A saved file may add, rename or remove tests: refresh the tree soon (debounced). */
  private scheduleTestTreeReload(root: string, path: string) {
    if (this.testTree?.root !== root) return;
    if (!/(_test\.go|\.rs|\.py|\.(test|spec)\.[cm]?[jt]sx?|\.scarp\/tests\.json)$/.test(path))
      return;
    if (this.testTreeReloadTimer) clearTimeout(this.testTreeReloadTimer);
    this.testTreeReloadTimer = setTimeout(() => {
      this.testTreeReloadTimer = null;
      if (this.testTree?.root === root) void this.loadTestTree();
    }, 800);
  }

  private testSelectionKey(root: string) {
    return `scarp.testSelection:${root}`;
  }

  private loadTestSelection(root: string): string[] {
    try {
      const v = JSON.parse(localStorage.getItem(this.testSelectionKey(root)) ?? "[]");
      return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
    } catch {
      return [];
    }
  }

  /** Checked tests of the tree; remembered per project for the next start. */
  setTestSelection(ids: Iterable<string>) {
    this.testSelected = [...ids];
    const root = this.testTree?.root;
    if (!root) return;
    try {
      if (this.testSelected.length === 0) localStorage.removeItem(this.testSelectionKey(root));
      else localStorage.setItem(this.testSelectionKey(root), JSON.stringify(this.testSelected));
    } catch {
      // storage full or disabled: the selection just isn't remembered
    }
  }

  private testHistoryKey(root: string) {
    return `scarp.testHistory:${root}`;
  }

  private readStorage(key: string): string | null {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  }

  /** Adds a finished run to the project's history (only with the Tests extras turned on). */
  private recordTestHistory(summary: TestRunSummary) {
    const root = this.testTree?.root;
    if (!this.settings.testTreeTools || !root || !summary.cases?.length) return;
    const { history } = recordRun(this.testHistory, summary.cases, Date.now(), summary.durationMs);
    this.testHistory = history;
    try {
      localStorage.setItem(this.testHistoryKey(root), JSON.stringify(history));
    } catch {
      // storage full or disabled: the history lasts for this session only
    }
  }

  async clearTestHistory() {
    const root = this.testTree?.root;
    const ok = await confirmDelete({
      title: "Clear Test History",
      message: `Forget the statuses, durations and past runs of ${plural(Object.keys(this.testHistory.tests).length, "test")}?`,
      detail: "New failures and flaky tests are found again from the next runs on.",
      confirmLabel: "Clear History",
    });
    if (!ok || this.testTree?.root !== root) return;
    this.testHistory = emptyHistory();
    if (!root) return;
    try {
      localStorage.removeItem(this.testHistoryKey(root));
    } catch {
      // nothing stored
    }
  }

  /**
   * Related tests of the file open in the editor. Lives in the store, not the Tests view, so a
   * Tests tool in its own window asks the main window, whose editor has the file.
   */
  async loadRelatedTestsForActiveFile() {
    const project = this.activeProject;
    const root = project && !project.remoteHost ? project.info.root : "";
    const tab = this.activeTab;
    if (!tab || tab.remoteHost || !root || !tab.id.startsWith(root + "/")) {
      this.notify("Open a file of this project in the editor first");
      return;
    }
    await this.loadRelatedTests("file", tab.id);
  }

  /**
   * Finds the test files related to a change. scope "uncommitted" takes the git status,
   * "branch" what the branch changed since it left its base (origin/HEAD, main or master), and
   * "file" the given file alone.
   */
  async loadRelatedTests(scope: "uncommitted" | "branch" | "file", file = "") {
    const project = this.activeProject;
    const tree = this.testTree;
    if (!project || project.remoteHost || !tree || tree.root !== project.info.root) return;
    const root = tree.root;
    const prev = this.testRelated;
    this.testRelated = {
      root,
      scope,
      subject: scope === "file" ? file : prev?.scope === scope ? prev.subject : "",
      files: prev?.root === root && prev.scope === scope ? prev.files : [],
      changedCount: 0,
      loading: true,
      error: "",
    };
    try {
      const call = await this.testRelatedCall.run(async () => {
        let changed: string[];
        let subject = file;
        if (scope === "file") {
          changed = [file];
        } else {
          const st = project.gitStatus;
          if (!st?.isRepo) throw new Error("The project is not a git repository");
          if (scope === "uncommitted") {
            changed = (st.changes ?? []).map((c) => `${st.root}/${c.path}`);
            subject = "";
          } else {
            const res = await GitService.BranchChangedFiles(root, "");
            changed = res?.files ?? [];
            subject = res?.base ?? "";
          }
        }
        const testFiles = [...new Set(tree.items.map((it) => it.filePath))];
        const files =
          changed.length === 0
            ? []
            : ((await TestRunnerService.RelatedTests({
                workspaceRoot: root,
                changed,
                testFiles,
              })) ?? []);
        return { files, subject, changedCount: changed.length };
      });
      if (call.stale || this.testRelated?.root !== root) return;
      this.testRelated = {
        root,
        scope,
        subject: call.value.subject,
        files: call.value.files,
        changedCount: call.value.changedCount,
        loading: false,
        error: "",
      };
    } catch (err) {
      if (this.testRelated?.root !== root) return;
      this.testRelated = { ...this.testRelated, loading: false, error: this.cleanErr(err) };
    }
  }

  /** Runs the related-tests search again with its scope (after a save or a new tree). */
  refreshRelatedTests() {
    const r = this.testRelated;
    if (!r) return;
    void this.loadRelatedTests(r.scope, r.scope === "file" ? r.subject : "");
  }

  closeRelatedTests() {
    this.testRelated = null;
  }

  private pendingTestCases: TestCaseResult[] = [];
  private testCaseFlush: ReturnType<typeof setTimeout> | null = null;

  /** Results reach the tree in batches: a big run reports thousands of cases per second. */
  private queueTestResult(c: TestCaseResult) {
    this.pendingTestCases.push(c);
    if (this.testCaseFlush) return;
    this.testCaseFlush = setTimeout(() => this.flushTestResults(), 120);
  }

  private flushTestResults() {
    if (this.testCaseFlush) clearTimeout(this.testCaseFlush);
    this.testCaseFlush = null;
    const batch = this.pendingTestCases;
    this.pendingTestCases = [];
    if (batch.length === 0) return;
    for (const c of batch) this.testResults.set(c.id, c);
  }

  handleTestEvent(ev: TestEvent) {
    if (ev.type === "started") {
      this.testRunId = ev.runId;
      this.testRunning = true;
      this.testRunnerName = ev.runner || "";
      this.testCommand = ev.cmd || "";
      this.testCases = [];
      this.testOutputLines = [];
      this.testSummary = null;
      return;
    }
    // Late events of a run that was stopped for a newer one.
    if (this.testRunId && ev.runId !== this.testRunId) return;
    if (ev.type === "output" && ev.line !== undefined) {
      this.testOutputLines = [...this.testOutputLines.slice(-3000), ev.line];
    } else if (ev.type === "case" && ev.case) {
      const c = ev.case;
      const idx = this.testCases.findIndex((x) => x.id === c.id);
      if (idx >= 0) {
        const next = [...this.testCases];
        next[idx] = c;
        this.testCases = next;
      } else {
        this.testCases = [...this.testCases, c];
      }
      this.queueTestResult(c);
    } else if (ev.type === "finished") {
      this.finishTestRun(ev.summary ?? null);
    }
  }

  /** Ends a run: final results win, and tests that never reported lose their spinner. */
  private finishTestRun(summary: TestRunSummary | null) {
    this.testRunning = false;
    if (summary) {
      this.testSummary = summary;
      if (summary.cases?.length) this.testCases = summary.cases;
      this.recordTestHistory(summary);
      for (const c of summary.cases ?? []) this.pendingTestCases.push(c);
    }
    this.flushTestResults();
    for (const id of this.testRunLeaves) {
      if (this.testResults.get(id)?.status === "running") this.testResults.delete(id);
    }
    this.testRunLeaves = [];
  }

  /**
   * Runs tree targets. leaves are the tree tests the run covers: they show as running until
   * their results arrive.
   */
  async runTestTargets(targets: RunTarget[], leaves: string[]) {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Test Runner is available for local projects");
      return;
    }
    if (targets.length === 0) {
      this.notify("No tests selected");
      return;
    }
    if (!(await this.ensureProjectTrusted(project.info.root, "run tests"))) return;
    await this.saveAllDirtyTabs(true);
    this.lastTestRun = { kind: "targets", targets, leaves };
    this.bottomTab = "tests";
    this.bottomVisible = true;
    this.testRunning = true;
    this.testCases = [];
    this.testOutputLines = [];
    this.testSummary = null;
    for (const id of leaves) {
      const prev = this.testResults.get(id);
      this.testResults.set(id, {
        id,
        parentId: "",
        name: prev?.name ?? "",
        suite: prev?.suite ?? "",
        filePath: prev?.filePath ?? "",
        status: "running",
        durationMs: 0,
        output: "",
      });
    }
    this.testRunLeaves = leaves;
    try {
      const summary = await TestRunnerService.RunSelected({
        workspaceRoot: project.info.root,
        targets: targets.map((t) => ({
          projectId: t.projectId,
          filePath: t.filePath,
          tests: t.tests.map((it) => ({
            id: it.id,
            name: it.name,
            suite: it.suite,
            filePath: it.filePath,
            line: it.line,
            kind: it.kind,
            runner: "",
          })),
        })),
      });
      if (summary && (!this.testRunId || summary.runId === this.testRunId)) {
        this.finishTestRun(summary);
      }
    } catch (err) {
      this.testOutputLines = [...this.testOutputLines, `Error: ${this.cleanErr(err)}`];
      this.finishTestRun(null);
      this.pushNotification({
        type: "error",
        title: "Test Run Failed",
        body: this.cleanErr(err),
        group: "Tests",
      });
    } finally {
      this.testRunning = false;
    }
  }

  /** Runs one file, or one test / class / describe in it (editor gutter, Run File Tests). */
  async runTests(opts?: {
    filePath?: string;
    language?: string;
    testName?: string;
    suiteName?: string;
  }) {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Test Runner is available for local projects");
      return;
    }
    if (!(await this.ensureProjectTrusted(project.info.root, "run tests"))) return;
    const tab = this.activeTab;
    const filePath = opts?.filePath ?? tab?.id ?? "";
    const language = opts?.language ?? tab?.language ?? "";
    if (!filePath || !language) {
      this.notify("Open a test file first");
      return;
    }
    await this.saveAllDirtyTabs(true);
    const req = { filePath, language, testName: opts?.testName, suiteName: opts?.suiteName };
    this.lastTestRun = { kind: "file", req };
    this.bottomTab = "tests";
    this.bottomVisible = true;
    this.testRunning = true;
    this.testCases = [];
    this.testOutputLines = [];
    this.testSummary = null;
    try {
      const summary = await TestRunnerService.RunTests({
        workspaceRoot: project.info.root,
        filePath,
        language,
        testName: opts?.testName ?? "",
        suiteName: opts?.suiteName ?? "",
      });
      if (summary && (!this.testRunId || summary.runId === this.testRunId)) {
        this.finishTestRun(summary);
      }
    } catch (err) {
      this.testOutputLines = [...this.testOutputLines, `Error: ${this.cleanErr(err)}`];
      this.pushNotification({
        type: "error",
        title: "Test Run Failed",
        body: this.cleanErr(err),
        group: "Tests",
      });
    } finally {
      this.testRunning = false;
    }
  }

  async rerunLastTests() {
    const last = this.lastTestRun;
    if (last?.kind === "targets") await this.runTestTargets(last.targets, last.leaves);
    else if (last?.kind === "file") await this.runTests(last.req);
    else await this.runTests();
  }

  async stopTestRun() {
    await TestRunnerService.StopTestRun();
    this.testRunning = false;
  }

  /** Debugs one test from the tree with the visual debugger. */
  async debugTestItem(item: { name: string; suite: string; filePath: string }) {
    const f = item.filePath;
    const language = f.endsWith(".py")
      ? "python"
      : f.endsWith(".go")
        ? "go"
        : f.endsWith(".rs")
          ? "rust"
          : /\.[cm]?tsx?$/.test(f)
            ? "typescript"
            : "javascript";
    await this.startDebug({
      filePath: f,
      language,
      mode: "test",
      testName: item.name,
      suiteName: item.suite,
    });
  }

  /** Adds or replaces a user-defined test command (.scarp/tests.json). */
  async saveTestCommand(cmd: TestCommand): Promise<string | null> {
    const root = this.activeProject?.info.root;
    if (!root || this.activeProject?.remoteHost) return "Test commands need a local project";
    try {
      const list = (await TestRunnerService.ListTestCommands(root)) ?? [];
      const i = cmd.id ? list.findIndex((c) => c.id === cmd.id) : -1;
      if (i >= 0) list[i] = cmd;
      else list.push(cmd);
      await TestRunnerService.SaveTestCommands(root, list);
      await this.loadTestTree();
      return null;
    } catch (err) {
      return this.cleanErr(err);
    }
  }

  async removeTestCommand(id: string, name: string) {
    const root = this.activeProject?.info.root;
    if (!root) return;
    if (
      !(await confirmDelete({
        title: "Remove Test Command",
        message: `Remove the test command "${name}"? It is deleted from .scarp/tests.json.`,
        confirmLabel: "Remove",
      }))
    )
      return;
    try {
      const list = (await TestRunnerService.ListTestCommands(root)) ?? [];
      await TestRunnerService.SaveTestCommands(
        root,
        list.filter((c) => c.id !== id),
      );
      await this.loadTestTree();
    } catch (err) {
      this.notify(`Cannot remove the test command: ${this.cleanErr(err)}`);
    }
  }

  // ===================== Visual Debugger (DAP) =====================

  async refreshDebugAdapters() {
    const root = this.activeProject?.remoteHost ? "" : (this.activeProject?.info.root ?? "");
    try {
      const map = await DebugService.CheckAdapters(root);
      if (map) {
        const clean: Record<string, AdapterStatus> = {};
        for (const [k, v] of Object.entries(map)) {
          if (v) clean[k] = v;
        }
        this.debugAdapters = clean;
      }
    } catch {
      // ignore
    }
  }

  async toggleBreakpoint(filePath: string, line1: number) {
    if (!filePath || line1 < 1) return;
    const cur = this.breakpointsByFile[filePath] ?? [];
    const exists = cur.includes(line1);
    const next = exists ? cur.filter((l) => l !== line1) : [...cur, line1].sort((a, b) => a - b);
    if (next.length === 0) {
      const copy = { ...this.breakpointsByFile };
      delete copy[filePath];
      this.breakpointsByFile = copy;
    } else {
      this.breakpointsByFile = { ...this.breakpointsByFile, [filePath]: next };
    }
    if (this.debugState !== "idle") {
      try {
        await DebugService.SetBreakpoints(filePath, next);
      } catch {
        // ignore live sync error
      }
    }
  }

  async clearAllBreakpoints() {
    if (Object.keys(this.breakpointsByFile).length === 0) return;
    if (
      !(await confirmDelete({
        title: "Remove All Breakpoints",
        message: "Remove every breakpoint in the project?",
        confirmLabel: "Remove",
      }))
    )
      return;
    const files = Object.keys(this.breakpointsByFile);
    this.breakpointsByFile = {};
    if (this.debugState !== "idle") {
      for (const f of files) {
        try {
          await DebugService.SetBreakpoints(f, []);
        } catch {
          // ignore
        }
      }
    }
  }

  async startDebug(opts?: {
    filePath?: string;
    language?: string;
    mode?: "debug" | "test";
    testName?: string;
    suiteName?: string;
    args?: string[];
  }) {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Visual Debugger is available for local projects");
      return;
    }
    if (!(await this.ensureProjectTrusted(project.info.root, "start the debugger"))) return;
    const tab = this.activeTab;
    const filePath = opts?.filePath ?? tab?.id ?? "";
    const language = opts?.language ?? tab?.language ?? "";
    if (
      !filePath ||
      !["go", "python", "typescript", "tsx", "javascript", "jsx", "rust"].includes(language)
    ) {
      this.notify("Open a Go, Python, Rust or TypeScript/JS file to start the Visual Debugger");
      return;
    }
    await this.saveAllDirtyTabs(true);
    this.bottomTab = "debug";
    this.bottomVisible = true;
    this.debugConsoleLines = [`Starting ${language} debugger for ${filePath.split("/").pop()}...`];
    this.debugFrames = [];
    this.debugVariables = [];
    this.debugChildVars = {};
    this.debugPausedLoc = null;
    try {
      const info = await DebugService.StartDebug({
        workspaceRoot: project.info.root,
        filePath,
        language,
        mode:
          opts?.mode ??
          (filePath.includes("_test.go") || filePath.includes("test_") ? "test" : "debug"),
        testName: opts?.testName ?? "",
        suiteName: opts?.suiteName ?? "",
        args: opts?.args ?? [],
        breakpoints: this.breakpointsByFile,
      });
      if (info) {
        this.debugSession = info;
        this.debugState = (info.state as "idle" | "running" | "paused") || "running";
      }
    } catch (err) {
      const msg = this.cleanErr(err);
      this.debugState = "idle";
      this.debugConsoleLines = [...this.debugConsoleLines, `Error: ${msg}`];
      this.pushNotification({
        type: "error",
        title: "Debugger Failed to Start",
        body: msg,
        group: "Debug",
        actions: msg.includes("Languages & Tools")
          ? [{ label: "Open Languages & Tools", run: () => this.openSettings("tools") }]
          : undefined,
      });
    }
  }

  async handleDebugEvent(ev: DebugEvent) {
    if (ev.type === "started") {
      this.debugState = "running";
      if (ev.message) this.debugConsoleLines = [...this.debugConsoleLines, ev.message];
    } else if (ev.type === "output" && ev.output) {
      const lines = ev.output.replace(/\r\n/g, "\n").split("\n");
      this.debugConsoleLines = [
        ...this.debugConsoleLines.slice(-1500),
        ...lines.filter((l, i) => i < lines.length - 1 || l !== ""),
      ];
    } else if (ev.type === "continued") {
      this.debugState = "running";
      this.debugPausedLoc = null;
      this.debugFrames = [];
      this.debugVariables = [];
    } else if (ev.type === "stopped") {
      this.debugState = "paused";
      try {
        const frames = (await DebugService.GetStackFrames()) ?? [];
        this.debugFrames = frames;
        if (frames.length > 0) {
          await this.selectDebugFrame(frames[0]);
        }
      } catch (err) {
        this.debugConsoleLines = [...this.debugConsoleLines, `Stack error: ${this.cleanErr(err)}`];
      }
    } else if (ev.type === "terminated") {
      this.debugState = "idle";
      this.debugSession = null;
      this.debugPausedLoc = null;
      this.debugFrames = [];
      this.debugVariables = [];
      this.debugChildVars = {};
      this.debugConsoleLines = [...this.debugConsoleLines, "Debug session finished."];
    }
  }

  async selectDebugFrame(frame: StackFrame) {
    this.debugSelectedFrameId = frame.id;
    this.debugChildVars = {};
    if (frame.file && frame.line > 0) {
      this.debugPausedLoc = { file: frame.file, line: frame.line };
      await this.openFileAt(frame.file, frame.line, frame.col || 1);
    }
    try {
      const vars = await DebugService.GetVariables(frame.id, 0);
      this.debugVariables = vars ?? [];
    } catch {
      this.debugVariables = [];
    }
  }

  async expandDebugVariable(varRef: number) {
    if (varRef <= 0) return;
    if (this.debugChildVars[varRef]) {
      const next = { ...this.debugChildVars };
      delete next[varRef];
      this.debugChildVars = next;
      return;
    }
    try {
      const children = await DebugService.GetVariables(this.debugSelectedFrameId, varRef);
      this.debugChildVars = { ...this.debugChildVars, [varRef]: children ?? [] };
    } catch {
      // ignore
    }
  }

  async evaluateDebugExpression(expr: string): Promise<string> {
    if (!expr.trim() || this.debugState !== "paused") return "";
    try {
      const res = await DebugService.Evaluate(this.debugSelectedFrameId, expr);
      const out = res ? `${res.result}${res.type ? ` (${res.type})` : ""}` : "";
      this.debugConsoleLines = [...this.debugConsoleLines, `> ${expr}`, `  = ${out}`];
      return out;
    } catch (err) {
      const msg = this.cleanErr(err);
      this.debugConsoleLines = [...this.debugConsoleLines, `> ${expr}`, `  ! ${msg}`];
      return `Error: ${msg}`;
    }
  }

  async debugContinue() {
    try {
      await DebugService.Continue();
      this.debugState = "running";
      this.debugPausedLoc = null;
    } catch (err) {
      this.notify(this.cleanErr(err));
    }
  }

  async debugStepOver() {
    try {
      await DebugService.StepOver();
    } catch (err) {
      this.notify(this.cleanErr(err));
    }
  }

  async debugStepInto() {
    try {
      await DebugService.StepInto();
    } catch (err) {
      this.notify(this.cleanErr(err));
    }
  }

  async debugStepOut() {
    try {
      await DebugService.StepOut();
    } catch (err) {
      this.notify(this.cleanErr(err));
    }
  }

  async debugPause() {
    try {
      await DebugService.Pause();
    } catch (err) {
      this.notify(this.cleanErr(err));
    }
  }

  async debugStop() {
    await DebugService.StopDebug();
    this.debugState = "idle";
    this.debugSession = null;
    this.debugPausedLoc = null;
    this.debugFrames = [];
    this.debugVariables = [];
  }

  // ===================== Project-Wide Error Checker (Go / Python / TS) =====================

  async runProjectCheck(target: "auto" | "go" | "python" | "typescript" = "auto") {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Project Error Check is available for local projects");
      return;
    }
    if (
      !(await this.ensureProjectTrusted(
        project.info.root,
        "run project checks (go vet, tsc, ruff)",
      ))
    )
      return;
    await this.saveAllDirtyTabs(true);
    this.bottomTab = "problems";
    this.bottomVisible = true;
    this.projectCheckBusy = true;
    try {
      const res = await this.runBackgroundTask(
        `Checking ${target === "auto" ? "project" : target} errors...`,
        () => LSPService.RunProjectDiagnostics(project.info.root, target),
        project.info.name,
        { key: "diag:check" },
      );
      if (res) {
        this.projectCheckSummary = res.summary || "";
        const nextDiags: Record<string, Diagnostic[]> = {};
        for (const [fp, list] of Object.entries(res.diagnosticsByFile ?? {})) {
          if (Array.isArray(list)) nextDiags[fp] = list;
        }
        project.diagnosticsByFile = nextDiags;
        this.pushNotification({
          type: res.totalErrors > 0 ? "warning" : "success",
          title: res.totalErrors > 0 ? `Found ${res.totalErrors} Error(s)` : "No Errors Found",
          body: res.summary,
          group: "Diagnostics",
        });
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Project Check Failed",
        body: this.cleanErr(err),
        group: "Diagnostics",
      });
    } finally {
      this.projectCheckBusy = false;
    }
  }

  // ===================== Built-in CPU & Memory Profiler (Go / Python / TS) =====================

  async runProfile(modeOverride?: "cpu" | "memory") {
    const project = this.activeProject;
    if (!project || project.remoteHost) {
      this.notify("Profiler is available for local projects");
      return;
    }
    const tab = this.activeTab;
    if (
      !tab ||
      !["go", "python", "typescript", "tsx", "javascript", "jsx"].includes(tab.language)
    ) {
      this.notify("Open a Go, Python, or TypeScript/JS file to profile");
      return;
    }
    if (
      this.activeProject &&
      !(await this.ensureProjectTrusted(this.activeProject.info.root, "profile code"))
    )
      return;
    if (modeOverride) this.profileMode = modeOverride;
    const mode = this.profileMode;
    await this.saveAllDirtyTabs(true);
    this.bottomTab = "profiler";
    this.bottomVisible = true;
    this.profileRunning = true;
    try {
      const rep = await this.runBackgroundTask(
        `Profiling ${tab.name} (${mode.toUpperCase()})...`,
        () =>
          ProfilerService.RunProfile({
            workspaceRoot: project.info.root,
            filePath: tab.id,
            language: tab.language,
            mode,
            testName: "",
          }),
        project.info.name,
        { key: "profiler:run" },
      );
      if (rep) {
        this.profileReport = rep;
        this.notify(`Profile complete (${rep.tool}): ${rep.totalLabel}`);
      }
    } catch (err) {
      this.pushNotification({
        type: "error",
        title: "Profile Failed",
        body: this.cleanErr(err),
        group: "Profiler",
      });
    } finally {
      this.profileRunning = false;
    }
  }

  async stopProfile() {
    await ProfilerService.StopProfile();
    this.profileRunning = false;
  }
}

export const ide = new IDEStore();
