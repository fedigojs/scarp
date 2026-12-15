/**
 * State of the CI tool window: which Woodpecker server builds the open project, its pipelines,
 * the open pipeline's workflows and steps, and the log of the chosen step (streamed while the
 * step runs).
 */
import { Events } from "@wailsio/runtime";
import * as CIService from "../../../bindings/scarp/internal/ci/service";
import type {
  LogEvent,
  LogLine,
  Pipeline,
  ProjectCI,
  Server,
  Step,
} from "../../../bindings/scarp/internal/ci/models";
import { ide } from "../state/ide.svelte";
import { confirmDelete } from "../state/confirm.svelte";
import {
  CURRENT_BRANCH,
  DEFAULT_CI_FILTERS,
  filterPipelines,
  isOpen,
  mergeFirstPage,
  woodpeckerLink,
  type CIFilters,
} from "./ciView";

/** Lines kept for one step: a long build can print far more than is worth holding. */
const MAX_LOG_LINES = 20000;
const PAGE_SIZE = 30;
const FILTERS_KEY = "scarp.ci.filters";

/** The list filters, remembered per project. */
function loadFilters(root: string): CIFilters {
  try {
    const all = JSON.parse(localStorage.getItem(FILTERS_KEY) ?? "{}") as Record<string, CIFilters>;
    return { ...DEFAULT_CI_FILTERS, ...(all[root] ?? {}), query: "" };
  } catch {
    return { ...DEFAULT_CI_FILTERS };
  }
}

function saveFilters(root: string, f: CIFilters) {
  try {
    const all = JSON.parse(localStorage.getItem(FILTERS_KEY) ?? "{}") as Record<string, CIFilters>;
    all[root] = { ...f, query: "" };
    localStorage.setItem(FILTERS_KEY, JSON.stringify(all));
  } catch {
    // storage full or blocked: the filters just are not remembered
  }
}

class CIState {
  servers = $state<Server[]>([]);
  project = $state<ProjectCI | null>(null);
  projectRoot = $state("");
  error = $state("");
  loading = $state(false);

  pipelines = $state<Pipeline[]>([]);
  filters = $state<CIFilters>({ ...DEFAULT_CI_FILTERS });
  /** Pages loaded so far, and whether the server may have more. */
  page = $state(1);
  hasMore = $state(false);
  loadingMore = $state(false);

  /** The loaded pipelines after the local filters (text, mine, hide awaiting approval). */
  get shown(): Pipeline[] {
    return filterPipelines(this.pipelines, this.filters, this.project?.login ?? "");
  }

  /** Changes filters; the server-side ones reload the list from its first page. */
  setFilters(patch: Partial<CIFilters>) {
    const next = { ...this.filters, ...patch };
    const reload =
      next.status !== this.filters.status ||
      next.event !== this.filters.event ||
      next.branch !== this.filters.branch;
    this.filters = next;
    if (this.projectRoot) saveFilters(this.projectRoot, next);
    if (reload) {
      this.pipelines = [];
      this.page = 1;
      void this.refresh();
    }
  }

  private serverFilter() {
    const f = this.filters;
    return {
      status: f.status,
      event: f.event,
      branch: f.branch === CURRENT_BRANCH ? this.branch : f.branch,
    };
  }

  /** Loads the next page of the list. */
  async loadMore() {
    const root = this.root;
    if (!root || !this.project?.found || this.loadingMore || !this.hasMore) return;
    this.loadingMore = true;
    const call = this.listCall;
    try {
      const next = (await CIService.Pipelines(root, this.serverFilter(), this.page + 1)) ?? [];
      if (call !== this.listCall) return;
      const have = this.pipelines.map((p) => p.number);
      this.pipelines = [...this.pipelines, ...next.filter((p) => !have.includes(p.number))];
      this.page += 1;
      this.hasMore = next.length === PAGE_SIZE;
    } catch (err) {
      this.error = ide.cleanErr(err);
    } finally {
      this.loadingMore = false;
    }
  }

  open = $state<Pipeline | null>(null);
  openError = $state("");
  step = $state<Step | null>(null);
  log = $state<LogLine[]>([]);
  logError = $state("");
  logLoading = $state(false);
  /** The log is streaming (the step is running). */
  following = $state(false);
  private streamId = "";
  private listCall = 0;
  private openCall = 0;
  private logCall = 0;

  constructor() {
    Events.On("ci:log", (ev: { data?: LogEvent }) => {
      const e = ev.data;
      if (!e || e.streamId !== this.streamId) return;
      if (e.lines?.length) this.appendLog(e.lines);
      if (e.done) {
        this.following = false;
        this.streamId = "";
        if (e.error) this.logError = e.error;
        void this.refreshOpen();
      }
    });
  }

  private appendLog(lines: LogLine[]) {
    const next = this.log.concat(lines);
    this.log = next.length > MAX_LOG_LINES ? next.slice(next.length - MAX_LOG_LINES) : next;
  }

  private get root(): string {
    const p = ide.activeProject;
    return p && !p.remoteHost ? p.info.root : "";
  }

  get branch(): string {
    return ide.gitStatus?.isRepo ? ide.gitStatus.branch : "";
  }

  async loadServers() {
    try {
      this.servers = (await CIService.ListServers()) ?? [];
    } catch (err) {
      this.error = ide.cleanErr(err);
    }
  }

  /** Saves a server after the backend has checked its token. Throws the reason it failed. */
  async saveServer(url: string, token: string): Promise<Server> {
    const srv = await CIService.SaveServer(url, token);
    await this.loadServers();
    this.project = null;
    void this.refresh(true);
    return srv;
  }

  async removeServer(url: string) {
    const ok = await confirmDelete({
      title: "Remove CI Server",
      message: `Remove ${url} from Scarp? Its token is deleted from the keychain; the server itself is not touched.`,
      confirmLabel: "Remove",
    });
    if (!ok) return;
    try {
      await CIService.RemoveServer(url);
    } catch (err) {
      ide.notify(`Remove CI server failed: ${ide.cleanErr(err)}`);
    }
    await this.loadServers();
    this.project = null;
    void this.refresh(true);
  }

  /** Finds the project's server (when the project changed) and reloads the pipeline list. */
  async refresh(force = false) {
    const root = this.root;
    if (!root) {
      this.project = null;
      this.pipelines = [];
      return;
    }
    if (root !== this.projectRoot) {
      this.projectRoot = root;
      this.project = null;
      this.pipelines = [];
      this.page = 1;
      this.filters = loadFilters(root);
      this.closePipeline();
    }
    const call = ++this.listCall;
    this.loading = true;
    try {
      if (!this.project || force) {
        const project = await CIService.Project(root);
        if (call !== this.listCall) return;
        this.project = project;
      }
      if (!this.project?.found) {
        this.pipelines = [];
        this.error = "";
        return;
      }
      const list = (await CIService.Pipelines(root, this.serverFilter(), 1)) ?? [];
      if (call !== this.listCall) return;
      this.pipelines = mergeFirstPage(list, this.pipelines);
      if (this.page === 1) this.hasMore = list.length === PAGE_SIZE;
      this.error = "";
    } catch (err) {
      if (call === this.listCall) this.error = ide.cleanErr(err);
    } finally {
      if (call === this.listCall) this.loading = false;
    }
  }

  /** Anything on screen still moving: the panel refreshes faster while it is. */
  get busy(): boolean {
    return (
      this.pipelines.some((p) => isOpen(p.status)) || (!!this.open && isOpen(this.open.status))
    );
  }

  /** Opens a pipeline and picks the step worth looking at: the failed one, else the running one. */
  async openPipeline(number: number) {
    const root = this.root;
    if (!root) return;
    const call = ++this.openCall;
    this.openError = "";
    try {
      const p = await CIService.Pipeline(root, number);
      if (call !== this.openCall || !p) return;
      this.open = p;
      const steps = p.workflows?.flatMap((w) => w.steps ?? []) ?? [];
      const pick =
        steps.find((s) => s.state === "failure" || s.state === "error" || s.state === "killed") ??
        steps.find((s) => s.state === "running") ??
        null;
      if (pick) void this.openStep(pick);
      else this.clearStep();
    } catch (err) {
      if (call === this.openCall) this.openError = ide.cleanErr(err);
    }
  }

  /** Re-reads the open pipeline (step states), keeping the chosen step and its log. */
  async refreshOpen() {
    const root = this.root;
    const open = this.open;
    if (!root || !open) return;
    const call = this.openCall;
    try {
      const p = await CIService.Pipeline(root, open.number);
      if (call !== this.openCall || !p) return;
      this.open = p;
      // A step that was waiting has started: follow it now.
      const cur = this.step;
      if (cur && !this.following && !this.log.length) {
        const now = p.workflows?.flatMap((w) => w.steps ?? []).find((s) => s.id === cur.id);
        if (now && now.state === "running") void this.openStep(now);
      }
    } catch {
      // keep what is shown; the next refresh tries again
    }
  }

  closePipeline() {
    this.openCall++;
    this.open = null;
    this.openError = "";
    this.clearStep();
  }

  private clearStep() {
    this.stopFollow();
    this.logCall++;
    this.step = null;
    this.log = [];
    this.logError = "";
    this.logLoading = false;
  }

  private stopFollow() {
    if (this.streamId) void CIService.StopFollow(this.streamId);
    this.streamId = "";
    this.following = false;
  }

  async openStep(step: Step) {
    const root = this.root;
    const open = this.open;
    if (!root || !open) return;
    this.clearStep();
    this.step = step;
    const call = this.logCall;
    this.logLoading = true;
    try {
      if (step.state === "running") {
        const id = await CIService.FollowStepLog(root, open.number, step.id);
        if (call !== this.logCall) {
          void CIService.StopFollow(id);
          return;
        }
        this.streamId = id;
        this.following = true;
      } else if (step.state !== "pending" && step.state !== "blocked") {
        const lines = await CIService.StepLog(root, open.number, step.id);
        if (call !== this.logCall) return;
        this.log = (lines ?? []).slice(-MAX_LOG_LINES);
      }
    } catch (err) {
      if (call === this.logCall) this.logError = ide.cleanErr(err);
    } finally {
      if (call === this.logCall) this.logLoading = false;
    }
  }

  /**
   * Opens a CI link (a badge in the Git Log) in the CI tool window when it is a pipeline of the
   * project's own Woodpecker server and repository. False when it is not: the caller opens it
   * in the browser.
   */
  async showLink(url: string): Promise<boolean> {
    const link = woodpeckerLink(url);
    if (!link || !this.root) return false;
    if (!this.servers.length) await this.loadServers();
    if (!this.servers.some((s) => s.url === link.origin)) return false;
    await this.refresh();
    const p = this.project;
    if (!p?.found || p.serverUrl !== link.origin || p.repoId !== link.repoId) return false;
    await this.show(link.number);
    return true;
  }

  /** Open the CI tool window on a pipeline (from a badge in the Git Log). */
  async show(number?: number) {
    ide.showBottomTab("ci");
    await this.refresh();
    if (number && this.project?.found) await this.openPipeline(number);
  }
}

export const ci = new CIState();
