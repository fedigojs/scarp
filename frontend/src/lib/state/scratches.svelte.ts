import * as WorkspaceService from "../../../bindings/scarp/internal/workspace/service";
import type {
  AppSettings,
  FileEntry,
  ScratchesInfo,
} from "../../../bindings/scarp/internal/workspace/models";
import { confirmDelete } from "./confirm.svelte";
import { foldersToReveal } from "./treeReveal";
import { canDrop, isUnder, parentOf, type DropTarget } from "./scratchPaths";

/** What the scratches need from the IDE: the project in front and the open editor tabs. */
export interface ScratchHost {
  projectRoot(): string;
  showHidden(): boolean;
  /** Saves unsaved edits of open scratches at or under path ("" = all); true = none are left. */
  saveTabs(path: string): Promise<boolean>;
  /** Like saveTabs, but asks about edits that could not be saved. False = the user canceled. */
  settleTabs(): Promise<boolean>;
  /** Open tabs follow a renamed or moved file or folder. */
  retargetTabs(from: string, to: string): void;
  /** Closes the tabs at or under path ("" = all) without saving. */
  dropTabs(path: string): void;
  openFile(path: string): Promise<unknown>;
  applySettings(cfg: AppSettings): void;
  notify(message: string): void;
  errorText(err: unknown): string;
}

/** A New Scratch File dialog that is open, with what it starts from. */
export interface NewScratchDraft {
  content: string;
  ext: string;
  /** A folder picked in the tree; "" = choose between the project and Shared. */
  dir: string;
  shared: boolean;
}

/**
 * The Scratches section under the Project tree: files in one ordinary folder the user chose,
 * split into the active project's subfolder and everything else (internal/workspace/scratches.go).
 */
export class ScratchesState {
  info = $state<ScratchesInfo | null>(null);
  /** Listings by folder path. */
  tree = $state<Record<string, FileEntry[]>>({});
  expanded = $state<Record<string, boolean>>({});
  sectionOpen = $state(true);
  projectOpen = $state(true);
  sharedOpen = $state(false);
  selected = $state<string | null>(null);
  draft = $state<NewScratchDraft | null>(null);
  /** The Choose Project Folder dialog is open. */
  binding = $state(false);
  private loadSeq = 0;

  constructor(private host: ScratchHost) {}

  /** The scratch folder while it can be used, else "". */
  get root(): string {
    return this.info?.status === "ready" ? this.info.root : "";
  }

  projectEntries = $derived<FileEntry[]>(
    this.info?.projectPath ? (this.tree[this.info.projectPath] ?? []) : [],
  );
  /** Everything but the project's own subfolder. */
  sharedEntries = $derived<FileEntry[]>(
    this.info
      ? (this.tree[this.info.root] ?? []).filter((e) => e.path !== this.info?.projectPath)
      : [],
  );

  /** A scratch tab's shown path (~/Scratches/a/b.md) relative to the scratch folder, else null. */
  relOf(shownPath: string): string | null {
    const shown = this.root ? (this.info?.display ?? "") : "";
    return isUnder(shown, shownPath) ? shownPath.slice(shown.length + 1) : null;
  }

  /** Asks the backend where the folder stands for the active project and lists what is open. */
  async load(): Promise<void> {
    const seq = ++this.loadSeq;
    try {
      const info = await WorkspaceService.GetScratches(this.host.projectRoot());
      if (seq !== this.loadSeq) return;
      this.info = info;
      if (info?.status !== "ready") {
        this.tree = {};
        return;
      }
      await this.reload();
    } catch (err) {
      this.host.notify(`Scratches: ${this.host.errorText(err)}`);
    }
  }

  private async reload() {
    const info = this.info;
    if (!info?.root) return;
    const dirs = [info.root, ...Object.keys(this.expanded).filter((d) => isUnder(info.root, d))];
    if (info.projectPath && !dirs.includes(info.projectPath)) dirs.push(info.projectPath);
    await Promise.all(dirs.map((d) => this.list(d)));
  }

  private async list(dir: string) {
    const root = this.root;
    try {
      const entries = (await WorkspaceService.ListScratches(dir, this.host.showHidden())) ?? [];
      if (root === this.root) this.tree = { ...this.tree, [dir]: entries };
    } catch {
      // The folder is gone (deleted or moved by another program): so is its row.
      const { [dir]: _t, ...tree } = this.tree;
      const { [dir]: _e, ...expanded } = this.expanded;
      this.tree = tree;
      this.expanded = expanded;
    }
  }

  async toggle(dir: string) {
    if (this.expanded[dir]) {
      const { [dir]: _closed, ...rest } = this.expanded;
      this.expanded = rest;
      void WorkspaceService.UnwatchScratches(dir).catch(() => undefined);
      return;
    }
    this.expanded = { ...this.expanded, [dir]: true };
    await this.list(dir);
  }

  /** Opens the part and the folders that hold path and selects it. */
  async reveal(path: string) {
    const info = this.info;
    const base = info && isUnder(info.projectPath, path) ? info.projectPath : this.root;
    const dirs = foldersToReveal(base, path);
    if (!info || !dirs) return;
    this.sectionOpen = true;
    if (base === info.projectPath) this.projectOpen = true;
    else this.sharedOpen = true;
    const next = { ...this.expanded };
    for (const d of dirs) next[d] = true;
    this.expanded = next;
    this.selected = path;
    await Promise.all(dirs.map((d) => this.list(d)));
  }

  /** Another program changed these folders. */
  async onDiskChange(dirs: Iterable<string>) {
    if (!this.root) return;
    const changed = [...dirs];
    // The project's subfolder may have appeared or gone.
    if (changed.includes(this.root)) return this.load();
    await Promise.all(changed.filter((d) => this.tree[d]).map((d) => this.list(d)));
  }

  // ===== Folder and binding =====

  /** Uses another scratch folder (and turns scratches on). Resolves to an error text or "". */
  async setFolder(folder: string, create = false): Promise<string> {
    if (!(await this.host.settleTabs())) return "";
    try {
      const cfg = await WorkspaceService.SetScratchesFolder(folder, create);
      this.host.dropTabs("");
      this.tree = {};
      this.expanded = {};
      if (cfg) this.host.applySettings(cfg);
      await this.load();
      return "";
    } catch (err) {
      return this.host.errorText(err);
    }
  }

  async bind(name: string) {
    try {
      this.info = await WorkspaceService.BindScratches(this.host.projectRoot(), name);
      await this.reload();
    } catch (err) {
      this.host.notify(this.host.errorText(err));
    }
  }

  // ===== Files =====

  newFile(draft: Partial<NewScratchDraft> = {}) {
    this.draft = { content: "", ext: ".txt", dir: "", shared: false, ...draft };
  }

  /** Creates a scratch and opens it. Resolves to an error text or "". */
  async create(name: string, draft: NewScratchDraft): Promise<string> {
    try {
      const entry = await WorkspaceService.CreateScratch({
        projectRoot: this.host.projectRoot(),
        dir: draft.dir,
        shared: draft.shared,
        name,
        content: draft.content,
      });
      this.sectionOpen = true;
      if (draft.dir) this.expanded = { ...this.expanded, [draft.dir]: true };
      else if (draft.shared) this.sharedOpen = true;
      else this.projectOpen = true;
      await this.load();
      if (entry) {
        this.selected = entry.path;
        await this.host.openFile(entry.path);
      }
      return "";
    } catch (err) {
      return this.host.errorText(err);
    }
  }

  async createFolder(parentDir: string, name: string) {
    if (!name.trim()) return;
    await this.change("Create folder", async () => {
      await WorkspaceService.CreateScratchFolder(parentDir, name);
      if (parentDir && parentDir !== this.root) {
        this.expanded = { ...this.expanded, [parentDir]: true };
      }
    });
  }

  async rename(path: string, name: string) {
    await this.change("Rename", async () => {
      await this.host.saveTabs(path);
      const entry = await WorkspaceService.RenameScratch(path, name);
      if (entry) this.follow(path, entry.path);
    });
  }

  /** Moves a scratch to a folder or to one of the two parts. */
  async move(path: string, target: DropTarget) {
    const info = this.info;
    if (!info || !canDrop(path, target, info.root, info.projectPath)) return;
    await this.change("Move", async () => {
      await this.host.saveTabs(path);
      const entry =
        target === "project"
          ? await WorkspaceService.MoveScratchToProject(path, this.host.projectRoot())
          : await WorkspaceService.MoveScratch(path, target === "shared" ? "" : target);
      if (entry) this.follow(path, entry.path);
    });
  }

  async trash(entry: FileEntry) {
    // Saved first, so that the Trash gets the latest text.
    const saved = await this.host.saveTabs(entry.path);
    const ok = await confirmDelete({
      title: "Move to Trash",
      message: entry.isDir
        ? "Move this scratch folder with everything inside it to the Trash?"
        : "Move this scratch file to the Trash?",
      items: [entry.relPath],
      detail: saved
        ? "You can put it back from the Trash."
        : "It has unsaved edits that could not be saved; those will be lost.",
      confirmLabel: "Move to Trash",
    });
    if (!ok) return;
    await this.change("Move to Trash", async () => {
      await WorkspaceService.TrashScratch(entry.path);
      this.host.dropTabs(entry.path);
    });
  }

  private follow(from: string, to: string) {
    this.host.retargetTabs(from, to);
    if (this.selected === from) this.selected = to;
    const expanded: Record<string, boolean> = {};
    for (const dir of Object.keys(this.expanded)) {
      expanded[dir === from || isUnder(from, dir) ? to + dir.slice(from.length) : dir] = true;
    }
    this.expanded = expanded;
  }

  /** Runs a change of the scratch folder, reports a failure and shows what is there now. */
  private async change(what: string, run: () => Promise<void>) {
    try {
      await run();
    } catch (err) {
      this.host.notify(`${what} failed: ${this.host.errorText(err)}`);
    }
    await this.load();
  }

  /** The folder a new item goes to when `entry` is selected. */
  dirOf(entry: FileEntry): string {
    return entry.isDir ? entry.path : parentOf(entry.path);
  }
}
