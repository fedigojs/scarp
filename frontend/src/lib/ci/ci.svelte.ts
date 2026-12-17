/**
 * State of the CI tool window: which CI builds the open project (a Woodpecker server, or GitHub
 * Actions), its pipelines and deployments, the open pipeline's workflows and steps, and the log
 * of the chosen step (streamed while a Woodpecker step runs). It also watches the user's own
 * pipelines in the background and tells when one fails.
 */
import { Events } from "@wailsio/runtime";
import { untrack } from "svelte";
import * as CIService from "../../../bindings/scarp/internal/ci/service";
import type {
  DeployOptions,
  Deployment,
  DispatchRefs,
  DispatchWorkflow,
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
  githubRunLink,
  findStep,
  isOpen,
  mergeFirstPage,
  stepLogPlan,
  type StepLogPlan,
  woodpeckerLink,
  type CIFilters,
} from "./ciView";

/** Lines kept for one step: a long build can print far more than is worth holding. */
const MAX_LOG_LINES = 20000;
const PAGE_SIZE = 30;
const FILTERS_KEY = "scarp.ci.filters";
/** How often the user's own pipelines are checked while the tool window is closed. */
const WATCH_MS = 60_000;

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
  /** The list column shows pipelines or, per deploy target, what runs there. */
  view = $state<"pipelines" | "deployments">("pipelines");
  deployments = $state<Deployment[]>([]);
  deploymentsLoading = $state(false);
  deploymentsError = $state("");
  /** The user's own pipelines that failed since the CI tool window was last looked at. */
  unseenFailures = $state(0);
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
  /** How the chosen step's log is shown; "wait" while GitHub holds the job's log back. */
  logPlan = $state<StepLogPlan>("none");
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

  /** GitHub has no live log and a request budget per hour: poll it less often. */
  get pollMs(): number {
    const gh = this.project?.provider === "github";
    if (this.busy) return gh ? 10_000 : 3000;
    return gh ? 30_000 : 15_000;
  }

  async loadDeployments() {
    const root = this.root;
    if (!root || !this.project?.found) return;
    this.deploymentsLoading = true;
    try {
      const list = (await CIService.Deployments(root)) ?? [];
      if (root !== this.root) return;
      this.deployments = list;
      this.deploymentsError = "";
    } catch (err) {
      this.deploymentsError = ide.cleanErr(err);
    } finally {
      this.deploymentsLoading = false;
    }
  }

  /** Moves the selection in the list by delta and opens that pipeline (↑ ↓ in the list). */
  openRelative(delta: number) {
    const list = this.shown;
    if (!list.length) return;
    const at = list.findIndex((p) => p.number === this.open?.number);
    const next = at < 0 ? 0 : Math.min(list.length - 1, Math.max(0, at + delta));
    if (list[next] && list[next].number !== this.open?.number)
      void this.openPipeline(list[next].number);
  }

  private watched = new Map<number, { status: string; branch: string }>();
  private watchRoot = "";
  private watchTimer: ReturnType<typeof setTimeout> | null = null;

  /**
   * With Settings → Git → CI Tool Window: Notify About Failures (off by default), checks the
   * user's own pipelines every minute, also while the tool window is closed, and
   * tells when one that was running fails (or a failed one passes again). Only with a known
   * user: anonymous GitHub requests are too few to spend on this.
   */
  startWatching() {
    if (this.watchTimer) return;
    const run = async () => {
      try {
        await this.watchOnce();
      } catch {
        // offline or a server down: try again next minute
      } finally {
        this.watchTimer = setTimeout(run, WATCH_MS);
      }
    };
    this.watchTimer = setTimeout(run, 5000);
  }

  private async watchOnce() {
    const root = this.root;
    if (!root || document.hidden || !ide.settings.ciNotifyFailures) {
      this.watched.clear();
      return;
    }
    if (root !== this.watchRoot) {
      this.watchRoot = root;
      this.watched.clear();
    }
    const project = await this.watchProject(root);
    if (!project?.found || !project.login || root !== this.root) return;
    const list = (await CIService.Pipelines(root, { status: "", event: "", branch: "" }, 1)) ?? [];
    if (root !== this.root) return;
    const me = project.login.toLowerCase();
    const first = this.watched.size === 0;
    for (const p of list) {
      if (p.author.toLowerCase() !== me) continue;
      const before = this.watched.get(p.number)?.status;
      this.watched.set(p.number, { status: p.status, branch: p.branch });
      if (first || before === undefined || before === p.status) continue;
      if (isOpen(before) && (p.status === "failure" || p.status === "error")) this.tellFailed(p);
      else if (isOpen(before) && p.status === "success" && this.lastFailedOn(p.branch, p.number))
        this.tellFixed(p);
    }
    if (this.watched.size > 200) this.watched = new Map([...this.watched.entries()].slice(-100));
  }

  /** The user's previous pipeline on the branch failed: a pass now is worth telling. */
  /** The latest pipeline of the checked-out branch, for the status bar (Settings → Git). */
  branchLatest = $state<Pipeline | null>(null);
  private branchTimer: ReturnType<typeof setTimeout> | null = null;
  private branchKey = "";

  /** Keeps branchLatest current: faster while it runs, and only with the setting on. */
  startBranchStatus() {
    if (this.branchTimer) return;
    const run = async () => {
      let wait = 60_000;
      try {
        wait = await this.branchStatusOnce();
      } catch {
        // offline or a server down: try again later
      } finally {
        this.branchTimer = setTimeout(run, wait);
      }
    };
    this.branchTimer = setTimeout(run, 3000);
  }

  /** Re-reads the branch's latest pipeline soon (the branch changed, the setting was turned on). */
  refreshBranchStatus() {
    if (!this.branchTimer) return;
    clearTimeout(this.branchTimer);
    this.branchTimer = null;
    this.startBranchStatus();
  }

  private async branchStatusOnce(): Promise<number> {
    const root = this.root;
    const branch = this.branch;
    if (!root || !branch || !ide.settings.ciStatusBar) {
      this.branchLatest = null;
      this.branchKey = "";
      return 10_000;
    }
    const key = `${root}\n${branch}`;
    if (key !== this.branchKey) {
      this.branchKey = key;
      this.branchLatest = null;
    }
    if (document.hidden) return 30_000;
    const project = await this.watchProject(root);
    if (!project?.found) {
      this.branchLatest = null;
      return 60_000;
    }
    const list = (await CIService.Pipelines(root, { status: "", event: "", branch }, 1)) ?? [];
    if (key !== `${this.root}\n${this.branch}`) return 1000;
    // A deploy of the branch is not its build: show the newest pipeline that is not one.
    this.branchLatest = list.find((p) => p.event !== "deployment") ?? null;
    const gh = project.provider === "github";
    const moving = !!this.branchLatest && isOpen(this.branchLatest.status);
    return moving ? (gh ? 15_000 : 5000) : gh ? 120_000 : 60_000;
  }

  private watchProjects = new Map<string, { info: ProjectCI; at: number }>();

  /**
   * The project's CI for the watcher: the tool window's when it shows this project, otherwise
   * asked at most every 10 minutes (a miss too, so a repository without CI costs no requests).
   */
  private async watchProject(root: string): Promise<ProjectCI | null> {
    if (root === this.projectRoot && this.project) return this.project;
    const hit = this.watchProjects.get(root);
    if (hit && Date.now() - hit.at < 600_000) return hit.info;
    const info = await CIService.Project(root);
    this.watchProjects.set(root, { info, at: Date.now() });
    return info;
  }

  private lastFailedOn(branch: string, before: number): boolean {
    let prev: { n: number; status: string } | null = null;
    for (const [n, w] of this.watched) {
      if (n >= before || w.branch !== branch) continue;
      if (!prev || n > prev.n) prev = { n, status: w.status };
    }
    return prev?.status === "failure";
  }

  private seq(p: Pipeline): number {
    return p.seq || p.number;
  }

  private tellFailed(p: Pipeline) {
    if (!(ide.isToolVisible("ci") && this.open?.number === p.number)) this.unseenFailures++;
    ide.pushNotification({
      type: "error",
      group: "CI",
      title: `${p.name || "Pipeline"} #${this.seq(p)} failed`,
      body: `${p.branch ? `${p.branch}: ` : ""}${(p.message ?? "").split("\n")[0]}`,
      actions: [{ label: "Show in CI", run: () => void this.show(p.number) }],
    });
  }

  private tellFixed(p: Pipeline) {
    ide.pushNotification({
      type: "success",
      group: "CI",
      title: `${p.name || "Pipeline"} #${this.seq(p)} passed`,
      body: `${p.branch ? `${p.branch}: ` : ""}${(p.message ?? "").split("\n")[0]}`,
      actions: [{ label: "Show in CI", run: () => void this.show(p.number) }],
    });
  }

  /** The tool window was looked at: its badge goes away. */
  markSeen() {
    this.unseenFailures = 0;
  }

  private get root(): string {
    const p = ide.activeProject;
    return p && !p.remoteHost ? ide.gitDirOf(p) : "";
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

  /**
   * Loads the panel's data now and keeps it fresh while the panel is on screen: faster while
   * something runs. Returns the function that stops it. Runs untracked: the effect that starts it
   * must not depend on what it reads and changes (pipelines, project), or it restarts forever.
   */
  startPolling(): () => void {
    return untrack(() => {
      void this.loadServers();
      void this.refresh();
      let timer: ReturnType<typeof setTimeout>;
      const loop = () => {
        timer = setTimeout(
          () => {
            if (!document.hidden) {
              if (this.view === "deployments") void this.loadDeployments();
              else void this.refresh();
              if (this.open && isOpen(this.open.status)) void this.refreshOpen();
            }
            loop();
          },
          this.view === "deployments" ? 60_000 : this.pollMs,
        );
      };
      loop();
      return () => clearTimeout(timer);
    });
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
      this.deployments = [];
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
      // A step that was waiting has started (follow it now), or the job whose log GitHub held
      // back has finished (load it now). GitHub's job can end long after the chosen step did.
      const cur = this.step;
      if (cur && !this.following && !this.log.length) {
        const now = findStep(p.workflows, cur.id);
        const plan = now && stepLogPlan(this.project?.provider, now.step, now.job);
        if (now && plan !== "none" && plan !== this.logPlan) void this.openStep(now.step);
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
    this.logPlan = "none";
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
    const job = findStep(open.workflows, step.id)?.job;
    const plan = stepLogPlan(this.project?.provider, step, job);
    this.logPlan = plan;
    if (plan === "none" || plan === "wait") return;
    const call = this.logCall;
    this.logLoading = true;
    try {
      if (plan === "follow") {
        const id = await CIService.FollowStepLog(root, open.number, step.id);
        if (call !== this.logCall) {
          void CIService.StopFollow(id);
          return;
        }
        this.streamId = id;
        this.following = true;
      } else {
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
    if (!this.root) return false;
    const run = githubRunLink(url);
    if (run) {
      await this.refresh();
      const p = this.project;
      if (p?.provider !== "github" || p.fullName.toLowerCase() !== run.fullName) return false;
      await this.show(run.id);
      return true;
    }
    const link = woodpeckerLink(url);
    if (!link) return false;
    if (!this.servers.length) await this.loadServers();
    if (!this.servers.some((s) => s.url === link.origin)) return false;
    await this.refresh();
    const p = this.project;
    if (!p?.found || p.serverUrl !== link.origin || p.repoId !== link.repoId) return false;
    await this.show(link.number);
    return true;
  }

  /** The action being sent ("approve", "cancel"…), so its button shows it is busy. */
  actionBusy = $state("");

  private label(p: Pipeline): string {
    const title = (p.message ?? "").split("\n")[0];
    return `${p.name ? `${p.name} ` : ""}#${p.seq || p.number}${title ? ` (${title})` : ""}`;
  }

  /** Runs an action, reports a failure, and reloads the list and the pipeline it touched. */
  private async act(what: string, run: () => Promise<number | void>, open?: number) {
    this.actionBusy = what;
    try {
      const n = await run();
      await this.refresh();
      const next = typeof n === "number" && n > 0 ? n : open;
      if (next) await this.openPipeline(next);
    } catch (err) {
      ide.pushNotification({
        type: "error",
        group: "CI",
        title: `${what[0].toUpperCase()}${what.slice(1)} failed`,
        body: ide.cleanErr(err),
      });
    } finally {
      this.actionBusy = "";
    }
  }

  async approve(p: Pipeline) {
    const root = this.root;
    if (!root) return;
    const ok = await confirmDelete({
      title: "Approve Pipeline",
      message: `Approve and start ${this.label(p)} on ${p.branch || "its branch"}?`,
      confirmLabel: "Approve",
    });
    if (!ok) return;
    await this.act("approve", () => CIService.ApprovePipeline(root, p.number), p.number);
  }

  async decline(p: Pipeline) {
    const root = this.root;
    if (!root) return;
    const ok = await confirmDelete({
      title: "Decline Pipeline",
      message: `Decline ${this.label(p)}? It will not run; a new push or a restart runs it again.`,
      confirmLabel: "Decline",
    });
    if (!ok) return;
    await this.act("decline", () => CIService.DeclinePipeline(root, p.number), p.number);
  }

  async cancel(p: Pipeline) {
    const root = this.root;
    if (!root) return;
    const deploy = p.event === "deployment";
    const ok = await confirmDelete({
      title: "Cancel Pipeline",
      message: `Stop ${this.label(p)}?${deploy ? ` A deploy stopped halfway may leave ${p.deployTo || "the target"} half-updated.` : ""}`,
      confirmLabel: "Stop Pipeline",
    });
    if (!ok) return;
    await this.act("cancel", () => CIService.CancelPipeline(root, p.number), p.number);
  }

  /** Runs a finished pipeline again; a deploy deploys again, so that asks first. */
  async restart(p: Pipeline, onlyFailed = false) {
    const root = this.root;
    if (!root) return;
    if (p.event === "deployment") {
      const ok = await confirmDelete({
        title: "Deploy Again",
        message: `Run the deploy ${this.label(p)} again? It deploys ${p.commit.slice(0, 8)} to ${p.deployTo || "its target"} once more.`,
        confirmLabel: "Deploy Again",
        typeToConfirm: /prod/i.test(p.deployTo) ? p.deployTo : undefined,
      });
      if (!ok) return;
    }
    await this.act(
      "restart",
      () => CIService.RestartPipeline(root, p.number, onlyFailed),
      p.number,
    );
  }

  /** Deploys the commit of a pipeline (Woodpecker); production targets need their name typed. */
  async deploy(p: Pipeline, target: string, variables: Record<string, string>): Promise<boolean> {
    const root = this.root;
    if (!root) return false;
    const vars = Object.entries(variables).filter(([k]) => k.trim());
    const ok = await confirmDelete({
      title: `Deploy to ${target}`,
      message: `Deploy ${p.commit.slice(0, 8)} (${p.branch || "no branch"}) to ${target}?`,
      items: vars.map(([k, v]) => `${k} = ${v}`),
      confirmLabel: "Deploy",
      typeToConfirm: /prod/i.test(target) ? target : undefined,
    });
    if (!ok) return false;
    await this.act("deploy", () =>
      CIService.DeployPipeline(root, p.number, target, Object.fromEntries(vars)),
    );
    return true;
  }

  /** Branches a GitHub workflow can be run on, the repository's default first. */
  async dispatchRefs(): Promise<DispatchRefs> {
    const root = this.root;
    if (!root) return { default: "", branches: [] };
    return (await CIService.DispatchRefs(root)) ?? { default: "", branches: [] };
  }

  /** Workflows with a workflow_dispatch trigger in their file on ref, with its inputs. */
  async dispatchWorkflows(ref: string): Promise<DispatchWorkflow[]> {
    const root = this.root;
    if (!root) return [];
    return (await CIService.DispatchWorkflows(root, ref)) ?? [];
  }

  /**
   * Runs a GitHub workflow on ref with inputs, after asking; a workflow or input that names
   * production needs that word typed. The new run opens when GitHub says which it is.
   */
  async runWorkflow(
    wf: DispatchWorkflow,
    ref: string,
    inputs: Record<string, string>,
  ): Promise<boolean> {
    const root = this.root;
    if (!root) return false;
    const items = Object.entries(inputs).map(([k, v]) => `${k} = ${v}`);
    const prod = [wf.name, ...Object.values(inputs)].find((v) => /prod/i.test(v));
    const ok = await confirmDelete({
      title: `Run ${wf.name}`,
      message: `Run the workflow ${wf.name} (${wf.path}) on ${ref}?`,
      items,
      confirmLabel: "Run Workflow",
      typeToConfirm: prod,
    });
    if (!ok) return false;
    let started = false;
    await this.act("run", async () => {
      const id = await CIService.RunWorkflow(root, wf.id, ref, inputs);
      started = true;
      // GitHub lists a dispatched run a moment after it accepts it.
      if (!id) setTimeout(() => void this.refresh(), 3000);
      return id;
    });
    return started;
  }

  async deployOptions(): Promise<DeployOptions> {
    const root = this.root;
    const empty: DeployOptions = { targets: [], variables: {} };
    if (!root) return empty;
    try {
      return (await CIService.DeployOptions(root)) ?? empty;
    } catch {
      return empty;
    }
  }

  /** Open the CI tool window on a pipeline (from a badge in the Git Log). */
  async show(number?: number) {
    ide.showBottomTab("ci");
    this.view = "pipelines";
    await this.refresh();
    if (number && this.project?.found) await this.openPipeline(number);
  }
}

export const ci = new CIState();
