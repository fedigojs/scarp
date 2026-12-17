<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { ci } from "../ci/ci.svelte";
  import {
    activeFilterCount,
    CURRENT_BRANCH,
    DEFAULT_CI_FILTERS,
    CI_GLYPH,
    CI_STATE_LABEL,
    ciAgo,
    ciDuration,
    ciKind,
    eventChoices,
    isOpen,
    isServiceStep,
    PROVIDER_LABEL,
    statusChoices,
    woodpeckerLink,
  } from "../ci/ciView";
  import CILog from "./CILog.svelte";
  import CIRunWorkflow from "./CIRunWorkflow.svelte";
  import type { DeployOptions, Pipeline, Step } from "../../../bindings/scarp/internal/ci/models";

  interface Props {
    /** The panel is on screen: only then it refreshes. */
    active: boolean;
  }

  let { active }: Props = $props();

  let nowSec = $state(Math.floor(Date.now() / 1000));
  let serverUrl = $state("");
  let token = $state("");
  let saving = $state(false);
  let saveError = $state("");
  let fullMessage = $state(false);

  // Woodpecker servers seen in the CI badges of this project: offered when none is added yet.
  let seenServers = $derived.by(() => {
    const out: string[] = [];
    const p = ide.activeProject;
    const infos = [
      ...Object.values(p?.ciCommits ?? {}),
      ...Object.values(ide.ciStatus?.byCommit ?? {}),
    ];
    for (const c of infos) {
      const link = woodpeckerLink(c?.url ?? "");
      if (link && !out.includes(link.origin)) out.push(link.origin);
    }
    return out;
  });

  $effect(() => {
    if (!serverUrl && seenServers.length) serverUrl = seenServers[0];
  });

  // Reload when the panel shows, when the project changes, and on a timer while on screen:
  // faster while something runs.
  $effect(() => {
    if (active && ci.unseenFailures) ci.markSeen();
  });

  $effect(() => {
    if (!active) return;
    void ide.activeProject?.info.root;
    const stop = ci.startPolling();
    const clock = setInterval(() => (nowSec = Math.floor(Date.now() / 1000)), 1000);
    return () => {
      stop();
      clearInterval(clock);
    };
  });

  $effect(() => {
    if (active && ci.view === "deployments" && ci.project?.found) void ci.loadDeployments();
  });

  $effect(() => {
    void ci.open?.number;
    fullMessage = false;
  });

  let provider = $derived(ci.project?.provider ?? "woodpecker");
  let providerName = $derived(PROVIDER_LABEL[provider] ?? provider);
  let STATUSES = $derived(statusChoices(provider));
  let EVENTS = $derived(eventChoices(provider));

  function num(p: Pipeline): number {
    return p.seq || p.number;
  }

  // Column widths, dragged by the handles between the columns and remembered.
  const COLS_KEY = "scarp.ci.cols";
  function loadCols(): [number, number] {
    try {
      const v = JSON.parse(localStorage.getItem(COLS_KEY) ?? "null");
      if (Array.isArray(v) && v.length === 2) return [Number(v[0]) || 380, Number(v[1]) || 240];
    } catch {
      // defaults
    }
    return [380, 240];
  }
  let cols = $state(loadCols());

  function startResize(e: PointerEvent, which: 0 | 1) {
    e.preventDefault();
    const startX = e.clientX;
    const start = cols[which];
    const el = e.currentTarget as HTMLElement;
    el.setPointerCapture(e.pointerId);
    const move = (ev: PointerEvent) => {
      const w = Math.round(start + ev.clientX - startX);
      cols[which] = Math.max(which === 0 ? 220 : 150, Math.min(900, w));
    };
    const up = () => {
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", up);
      try {
        localStorage.setItem(COLS_KEY, JSON.stringify(cols));
      } catch {
        // not remembered
      }
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", up);
  }

  function resetCols(which: 0 | 1) {
    cols[which] = which === 0 ? 380 : 240;
    try {
      localStorage.setItem(COLS_KEY, JSON.stringify(cols));
    } catch {
      // not remembered
    }
  }

  function onListKey(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      ci.openRelative(e.key === "ArrowDown" ? 1 : -1);
      void Promise.resolve().then(() =>
        document.querySelector(".ci .pl.sel")?.scrollIntoView({ block: "nearest" }),
      );
    }
  }

  // The Deploy form of the open pipeline: a target and variables (SITE=staff…), with what earlier
  // deploys and the project's Woodpecker config suggest.
  // Run Workflow (GitHub Actions workflow_dispatch): needs Allow Actions and Run Workflows.
  let runWorkflowOpen = $state(false);
  const canRunWorkflows = $derived(
    !!ci.project?.found &&
      ci.project.provider === "github" &&
      ide.settings.ciAllowActions &&
      ide.settings.ciRunWorkflows,
  );

  let deployForm = $state<{ target: string; vars: { key: string; value: string }[] } | null>(null);
  let deployOpts = $state<DeployOptions>({ targets: [], variables: {} });

  $effect(() => {
    void ci.open?.number;
    deployForm = null;
  });

  async function toggleDeploy(p: Pipeline) {
    if (deployForm) {
      deployForm = null;
      return;
    }
    deployOpts = await ci.deployOptions();
    const vars = Object.keys(deployOpts.variables ?? {}).map((key) => ({
      key,
      value: p.variables?.[key] ?? "",
    }));
    deployForm = {
      target: p.event === "deployment" ? p.deployTo : (deployOpts.targets?.[0] ?? ""),
      vars,
    };
  }

  async function submitDeploy(p: Pipeline) {
    if (!deployForm) return;
    const vars: Record<string, string> = {};
    for (const r of deployForm.vars) if (r.key.trim()) vars[r.key.trim()] = r.value;
    if (await ci.deploy(p, deployForm.target.trim(), vars)) deployForm = null;
  }

  function buildSteps(steps: Step[]): Step[] {
    return steps.filter((st) => !isServiceStep(st));
  }
  function serviceSteps(steps: Step[]): Step[] {
    return steps.filter(isServiceStep);
  }

  async function addServer() {
    saving = true;
    saveError = "";
    try {
      await ci.saveServer(serverUrl, token);
      token = "";
    } catch (err) {
      saveError = ide.cleanErr(err);
    } finally {
      saving = false;
    }
  }

  function pipelineTitle(p: Pipeline): string {
    const first = (p.message ?? "").split("\n")[0];
    if (p.event === "deployment")
      return `Deploy to ${p.deployTo || "?"}${first ? ` — ${first}` : ""}`;
    return first || `${p.event} ${p.branch}`;
  }

  function stepTitle(s: Step): string {
    const label = CI_STATE_LABEL[s.state] ?? s.state;
    const parts = [label];
    if (s.exitCode) parts.push(`exit code ${s.exitCode}`);
    if (s.error) parts.push(s.error);
    return parts.join(" · ");
  }

  // Branches to filter by: the repository's remote branches, without the remote name.
  let branchOptions = $derived.by(() => {
    const names: string[] = [];
    for (const b of ide.gitBranches) {
      if (!b.isRemote) continue;
      const slash = b.name.indexOf("/");
      const name = slash > 0 ? b.name.slice(slash + 1) : b.name;
      if (name && name !== "HEAD" && !names.includes(name)) names.push(name);
    }
    const chosen = ci.filters.branch;
    if (chosen && chosen !== CURRENT_BRANCH && !names.includes(chosen)) names.push(chosen);
    return names.sort((a, b) => a.localeCompare(b));
  });

  let shown = $derived(ci.shown);
  let filterCount = $derived(activeFilterCount(ci.filters));

  function selectValue(e: Event): string {
    return (e.currentTarget as HTMLSelectElement).value;
  }

  function notStartedText(p: Pipeline): string {
    if (p.status === "blocked") return "awaiting approval";
    if (p.status === "pending") return "queued";
    if (p.status === "declined") return "declined";
    return "not started";
  }
</script>

<div class="ci">
  <div class="bar">
    {#if ci.project?.found}
      <span class="where" title={ci.project.serverUrl}>
        {providerName} · <b>{ci.project.fullName}</b>
      </span>
      <div class="seg" role="tablist">
        <button
          type="button"
          role="tab"
          aria-selected={ci.view === "pipelines"}
          class:on={ci.view === "pipelines"}
          onclick={() => (ci.view = "pipelines")}
        >
          Pipelines
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={ci.view === "deployments"}
          class:on={ci.view === "deployments"}
          title="What each deploy target runs now"
          onclick={() => (ci.view = "deployments")}
        >
          Deployments
        </button>
      </div>
      <span class="spacer"></span>
      {#if canRunWorkflows}
        <button
          type="button"
          class="act"
          class:on={runWorkflowOpen}
          title="Run a workflow that has a workflow_dispatch trigger, like Run workflow on GitHub"
          onclick={() => (runWorkflowOpen = !runWorkflowOpen)}
        >
          Run Workflow…
        </button>
      {/if}
      <button
        type="button"
        class="link"
        title="Open the repository in {providerName}"
        onclick={() => void ide.openExternalURL(ci.project?.webUrl ?? "")}
      >
        Open in Browser ↗
      </button>
    {:else}
      <span class="where">CI</span>
      <span class="spacer"></span>
    {/if}
    <button
      type="button"
      class="refresh"
      title="Refresh"
      disabled={ci.loading}
      onclick={() => void (ci.view === "deployments" ? ci.loadDeployments() : ci.refresh(true))}
    >
      ⟳
    </button>
  </div>

  {#if canRunWorkflows && runWorkflowOpen}
    {#key ci.project?.fullName}<CIRunWorkflow onclose={() => (runWorkflowOpen = false)} />{/key}
  {/if}

  {#if !ide.activeProject || ide.activeProject.remoteHost}
    <div class="empty">Open a local project to see its CI pipelines.</div>
  {:else if ci.error && !ci.project?.found}
    <div class="empty err">{ci.error}</div>
  {:else if ci.project && !ci.project.found}
    <div class="setup">
      {#if ci.project.reason === "no-server"}
        <p class="lead">
          Connect a Woodpecker server to see this project's pipelines here. Projects on GitHub that
          use GitHub Actions show up without one.
        </p>
      {:else if ci.project.reason === "not-built"}
        <p class="lead">
          Neither your Woodpecker servers nor GitHub Actions build <b>{ci.project.fullName}</b>. Add
          the Woodpecker server that does, or activate the repository on it. A private GitHub
          repository needs its account in Settings → Git.
        </p>
      {:else}
        <p class="lead">
          This project has no <code>origin</code> remote, so no server can be asked.
        </p>
      {/if}
      {#if ci.project.reason !== "no-remote"}
        <div class="form">
          <input
            class="field"
            placeholder="https://ci.example.org"
            bind:value={serverUrl}
            list="ci-seen-servers"
            spellcheck="false"
          />
          <datalist id="ci-seen-servers">
            {#each seenServers as s (s)}<option value={s}></option>{/each}
          </datalist>
          <input
            class="field"
            type="password"
            placeholder="Personal access token"
            bind:value={token}
            autocomplete="off"
          />
          <button
            type="button"
            class="primary"
            disabled={saving || !serverUrl.trim() || !token.trim()}
            onclick={() => void addServer()}
          >
            {saving ? "Checking…" : "Connect"}
          </button>
        </div>
        {#if saveError}<p class="err">{saveError}</p>{/if}
        <p class="hint">
          Create the token in Woodpecker: your avatar → <b>User settings</b> →
          <b>Personal access token</b>. It is checked against the server and kept in the system
          keychain. Servers are also managed in Settings → Git → CI Servers.
        </p>
      {/if}
    </div>
  {:else if ci.project?.found}
    {#if ci.view === "pipelines"}<div class="filters">
        <input
          class="search"
          type="search"
          placeholder="Filter: #number, message, commit, author, branch"
          value={ci.filters.query}
          oninput={(e) => ci.setFilters({ query: (e.currentTarget as HTMLInputElement).value })}
          spellcheck="false"
        />
        <select
          class="sel"
          class:on={!!ci.filters.status}
          value={ci.filters.status}
          onchange={(e) => ci.setFilters({ status: selectValue(e) })}
          title="Status"
        >
          {#each STATUSES as [v, label] (v)}<option value={v}>{label}</option>{/each}
        </select>
        <select
          class="sel"
          class:on={!!ci.filters.event}
          value={ci.filters.event}
          onchange={(e) => ci.setFilters({ event: selectValue(e) })}
          title="Event"
        >
          {#each EVENTS as [v, label] (v)}<option value={v}>{label}</option>{/each}
        </select>
        <select
          class="sel br-sel"
          class:on={!!ci.filters.branch}
          value={ci.filters.branch}
          onchange={(e) => ci.setFilters({ branch: selectValue(e) })}
          title="Branch"
        >
          <option value="">All branches</option>
          <option value={CURRENT_BRANCH}>Current branch{ci.branch ? ` (${ci.branch})` : ""}</option>
          {#each branchOptions as b (b)}<option value={b}>{b}</option>{/each}
        </select>
        <label
          class="toggle"
          title={ci.project.login
            ? `Only pipelines by ${ci.project.login}`
            : "Only your pipelines (the token's user)"}
        >
          <input
            type="checkbox"
            checked={ci.filters.mine}
            onchange={(e) => ci.setFilters({ mine: (e.currentTarget as HTMLInputElement).checked })}
          />
          Mine
        </label>
        <label class="toggle" title="Hide pipelines that wait for a maintainer to approve them">
          <input
            type="checkbox"
            checked={ci.filters.hideBlocked}
            onchange={(e) =>
              ci.setFilters({ hideBlocked: (e.currentTarget as HTMLInputElement).checked })}
          />
          Hide awaiting approval
        </label>
        {#if filterCount || ci.filters.query}
          <button
            type="button"
            class="link"
            title="Clear all filters"
            onclick={() => ci.setFilters({ ...DEFAULT_CI_FILTERS })}
          >
            Reset
          </button>
        {/if}
      </div>{/if}
    <div class="cols" style:grid-template-columns="{cols[0]}px 5px {cols[1]}px 5px minmax(0, 1fr)">
      {#if ci.view === "deployments"}
        <div class="list">
          {#if ci.deploymentsError}<div class="row-err">{ci.deploymentsError}</div>{/if}
          {#if !ci.deployments.length && !ci.deploymentsLoading && !ci.deploymentsError}
            <div class="empty">No deployments found.</div>
          {:else if !ci.deployments.length && ci.deploymentsLoading}
            <div class="empty">Loading…</div>
          {/if}
          {#each ci.deployments as d (d.target)}
            <div class="dep">
              <div class="dep-target">{d.target || "(no target)"}</div>
              {#each [d.current, d.latest] as p, k (k)}
                {#if p}
                  {@const kind = ciKind(p.status)}
                  <button
                    type="button"
                    class="pl"
                    class:sel={!!p.number && ci.open?.number === p.number}
                    disabled={!p.number}
                    title={p.number ? "Open this deploy" : (p.webUrl ?? "")}
                    onclick={() => p.number && void ci.openPipeline(p.number)}
                  >
                    <span class="dot {kind}">{CI_GLYPH[kind]}</span>
                    <span class="pl-main">
                      <span class="pl-title">
                        <span class="dep-kind">{k === 0 ? "Deployed" : "Last attempt"}</span>
                        {#if p.number}<span class="num">#{num(p)}</span>{/if}
                        {(p.message ?? "").split("\n")[0]}
                      </span>
                      <span class="pl-meta">
                        {#if p.branch}<span class="br">{p.branch}</span>{/if}
                        <span class="sha">{p.commit.slice(0, 8)}</span>
                        <span>{p.author}</span>
                      </span>
                    </span>
                    <span class="pl-time">
                      <span class="muted">{CI_STATE_LABEL[p.status] ?? p.status}</span>
                      <span class="muted">{ciAgo(p.finished || p.created, nowSec)}</span>
                    </span>
                  </button>
                {/if}
              {/each}
            </div>
          {/each}
        </div>
      {:else}
        <div class="list" tabindex="0" role="listbox" aria-label="Pipelines" onkeydown={onListKey}>
          {#if ci.error}<div class="row-err">{ci.error}</div>{/if}
          {#if !shown.length && !ci.loading}
            <div class="empty">
              {ci.pipelines.length || filterCount || ci.filters.query
                ? "No pipelines match the filters."
                : "No pipelines."}
            </div>
          {/if}
          {#each shown as p (p.number)}
            {@const kind = ciKind(p.status)}
            <button
              type="button"
              class="pl"
              class:sel={ci.open?.number === p.number}
              tabindex="-1"
              onclick={() => void ci.openPipeline(p.number)}
            >
              <span class="dot {kind}" title={CI_STATE_LABEL[p.status] ?? p.status}>
                {CI_GLYPH[kind]}
              </span>
              <span class="pl-main">
                <span class="pl-title">
                  <span class="num">#{num(p)}</span>
                  {#if p.name}<span class="wfname">{p.name}</span>{/if}
                  {pipelineTitle(p)}
                </span>
                <span class="pl-meta">
                  <span class="ev">{p.event}</span>
                  {#if p.branch}<span class="br">{p.branch}</span>{/if}
                  <span class="sha">{p.commit.slice(0, 8)}</span>
                  <span>{p.author}</span>
                </span>
              </span>
              <span class="pl-time">
                <span class:muted={!p.started}>
                  {ciDuration(p.started, p.finished, nowSec) || notStartedText(p)}
                </span>
                <span class="muted">{ciAgo(p.created, nowSec)}</span>
              </span>
            </button>
          {/each}
          {#if ci.hasMore}
            <button
              type="button"
              class="more"
              disabled={ci.loadingMore}
              onclick={() => void ci.loadMore()}
            >
              {ci.loadingMore ? "Loading…" : "Load more"}
            </button>
          {/if}
          {#if shown.length !== ci.pipelines.length}
            <div class="count">
              {shown.length} of {ci.pipelines.length} loaded pipelines match the filters
            </div>
          {/if}
        </div>
      {/if}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="grip"
        title="Drag to resize, double-click to reset"
        onpointerdown={(e) => startResize(e, 0)}
        ondblclick={() => resetCols(0)}
      ></div>

      <div class="steps">
        {#if ci.openError}
          <div class="row-err">{ci.openError}</div>
        {:else if !ci.open}
          <div class="empty">Choose a pipeline.</div>
        {:else}
          {@const o = ci.open}
          <div class="head">
            <div class="steps-head">
              <span class="dot {ciKind(o.status)}">{CI_GLYPH[ciKind(o.status)]}</span>
              <b>#{num(o)}</b>
              {#if o.name}<span class="wfname">{o.name}</span>{/if}
              <span class="muted">{CI_STATE_LABEL[o.status] ?? o.status}</span>
              <span class="spacer"></span>
              <button
                type="button"
                class="link"
                title="Open this pipeline in {providerName}"
                onclick={() => void ide.openExternalURL(o.webUrl ?? "")}
              >
                ↗
              </button>
            </div>
            {#if o.message}
              <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
              <div
                class="msg"
                class:full={fullMessage}
                title={fullMessage ? "" : "Click to show the whole message"}
                onclick={() => (fullMessage = !fullMessage)}
              >
                {o.event === "deployment" ? pipelineTitle(o) : o.message}
              </div>
            {/if}
            <div class="facts">
              <span class="ev">{o.event}</span>
              {#if o.deployTo}<span>→ <b>{o.deployTo}</b></span>{/if}
              {#if o.branch}<span class="br" title="Branch">{o.branch}</span>{/if}
              {#if o.commit}
                <button
                  type="button"
                  class="sha link"
                  title="Show this commit in the Git Log"
                  onclick={() => void ide.jumpToCommit(o.commit)}
                >
                  {o.commit.slice(0, 8)}
                </button>
              {/if}
              {#if o.author}<span>{o.author}</span>{/if}
            </div>
            <div class="facts muted">
              <span title="Created">{ciAgo(o.created, nowSec)}</span>
              {#if o.started}<span title="Duration">
                  {ciDuration(o.started, o.finished, nowSec)}
                </span>{/if}
            </div>
            {#if Object.keys(o.variables ?? {}).length}
              <div class="facts vars">
                {#each Object.entries(o.variables ?? {}) as [k, v] (k)}<span class="var">
                    {k}=<b>{v}</b>
                  </span>{/each}
              </div>
            {/if}
            {#if !ide.settings.ciAllowActions}
              <div class="facts muted ro">
                Read only. Approve, Restart and Deploy are in
                <button type="button" class="link" onclick={() => ide.openSettings("git")}>
                  Settings → Git → CI Tool Window
                </button>.
              </div>
            {:else}<div class="actions">
                {#if o.status === "blocked"}
                  <button
                    type="button"
                    class="act primary"
                    disabled={!!ci.actionBusy}
                    onclick={() => void ci.approve(o)}
                  >
                    {ci.actionBusy === "approve" ? "Approving…" : "Approve"}
                  </button>
                  <button
                    type="button"
                    class="act"
                    disabled={!!ci.actionBusy}
                    onclick={() => void ci.decline(o)}
                  >
                    Decline
                  </button>
                {:else if isOpen(o.status)}
                  <button
                    type="button"
                    class="act"
                    disabled={!!ci.actionBusy}
                    onclick={() => void ci.cancel(o)}
                  >
                    {ci.actionBusy === "cancel" ? "Stopping…" : "Cancel"}
                  </button>
                {:else}
                  <button
                    type="button"
                    class="act"
                    disabled={!!ci.actionBusy}
                    title={o.event === "deployment"
                      ? "Run this deploy again"
                      : "Run the pipeline again on the same commit"}
                    onclick={() => void ci.restart(o)}
                  >
                    {ci.actionBusy === "restart"
                      ? "Restarting…"
                      : provider === "github"
                        ? "Rerun All"
                        : "Restart"}
                  </button>
                  {#if provider === "github" && o.status === "failure"}
                    <button
                      type="button"
                      class="act"
                      disabled={!!ci.actionBusy}
                      onclick={() => void ci.restart(o, true)}
                    >
                      Rerun Failed
                    </button>
                  {/if}
                  {#if provider === "woodpecker" && o.event !== "pull_request"}
                    <button
                      type="button"
                      class="act"
                      class:on={!!deployForm}
                      disabled={!!ci.actionBusy}
                      title="Deploy this commit to a target"
                      onclick={() => void toggleDeploy(o)}
                    >
                      Deploy…
                    </button>
                  {/if}
                {/if}
              </div>{/if}
            {#if deployForm && ide.settings.ciAllowActions}
              <div class="deploy">
                <label class="dl">
                  <span>Target</span>
                  <input
                    class="field"
                    list="ci-deploy-targets"
                    bind:value={deployForm.target}
                    placeholder="prod, staging…"
                    spellcheck="false"
                  />
                </label>
                <datalist id="ci-deploy-targets">
                  {#each deployOpts.targets ?? [] as t (t)}<option value={t}></option>{/each}
                </datalist>
                {#each deployForm.vars as row, i (i)}
                  <div class="dl var-row">
                    <input
                      class="field key"
                      bind:value={row.key}
                      placeholder="VARIABLE"
                      spellcheck="false"
                    />
                    <span>=</span>
                    <input
                      class="field"
                      list="ci-deploy-var-{i}"
                      bind:value={row.value}
                      placeholder="value"
                      spellcheck="false"
                    />
                    <datalist id="ci-deploy-var-{i}">
                      {#each deployOpts.variables?.[row.key] ?? [] as v (v)}<option value={v}
                        ></option>{/each}
                    </datalist>
                    <button
                      type="button"
                      class="link"
                      title="Remove this variable"
                      onclick={() => deployForm?.vars.splice(i, 1)}
                    >
                      ×
                    </button>
                  </div>
                {/each}
                <div class="dl-actions">
                  <button
                    type="button"
                    class="link"
                    onclick={() => deployForm?.vars.push({ key: "", value: "" })}
                  >
                    + Variable
                  </button>
                  <span class="spacer"></span>
                  <button type="button" class="act" onclick={() => (deployForm = null)}>
                    Cancel
                  </button>
                  <button
                    type="button"
                    class="act primary"
                    disabled={!deployForm.target.trim() || !!ci.actionBusy}
                    onclick={() => void submitDeploy(o)}
                  >
                    {ci.actionBusy === "deploy" ? "Deploying…" : "Deploy"}
                  </button>
                </div>
              </div>
            {/if}
          </div>
          {#if ci.open.status === "blocked"}
            <div class="note">Awaiting approval from a maintainer.</div>
          {/if}
          {#each ci.open.errors ?? [] as e, i (i)}
            <div class="row-err">{e}</div>
          {/each}
          {#each ci.open.workflows ?? [] as wf (wf.id)}
            <div class="wf">
              <span class="dot {ciKind(wf.state)}">{CI_GLYPH[ciKind(wf.state)]}</span>
              <span class="wf-name">{wf.name}</span>
              <span class="muted">{ciDuration(wf.started, wf.finished, nowSec)}</span>
            </div>
            {#each buildSteps(wf.steps ?? []) as st (st.id)}
              {@const kind = ciKind(st.state)}
              <button
                type="button"
                class="st"
                class:sel={ci.step?.id === st.id}
                title={stepTitle(st)}
                onclick={() => void ci.openStep(st)}
              >
                <span class="dot sm {kind}">{CI_GLYPH[kind]}</span>
                <span class="st-name">{st.name}</span>
                <span class="muted">{ciDuration(st.started, st.finished, nowSec)}</span>
              </button>
            {/each}
            {#if serviceSteps(wf.steps ?? []).length}
              <div
                class="svc-head"
                title="Containers that run beside the steps, such as a database"
              >
                Services
              </div>
              {#each serviceSteps(wf.steps ?? []) as st (st.id)}
                {@const kind = ciKind(st.state)}
                <button
                  type="button"
                  class="st svc"
                  class:sel={ci.step?.id === st.id}
                  title="Service · {stepTitle(st)}"
                  onclick={() => void ci.openStep(st)}
                >
                  <span class="dot sm {kind === 'fail' ? 'fail' : 'svc-dot'}">⚙</span>
                  <span class="st-name">{st.name}</span>
                </button>
              {/each}
            {/if}
          {/each}
        {/if}
      </div>

      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="grip"
        title="Drag to resize, double-click to reset"
        onpointerdown={(e) => startResize(e, 1)}
        ondblclick={() => resetCols(1)}
      ></div>

      <CILog />
    </div>
  {:else}
    <div class="empty">Loading…</div>
  {/if}
</div>

<style>
  .ci {
    display: flex;
    flex-direction: column;
    height: 100%;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
    background: var(--bg-editor);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 5px 10px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .where {
    color: var(--text-secondary);
  }
  .where b {
    color: var(--text-primary);
    font-weight: 600;
  }
  .toggle {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    -webkit-user-select: none;
    user-select: none;
  }
  .spacer {
    flex: 1;
  }
  .refresh,
  .link {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    font: inherit;
  }
  .refresh {
    font-size: 14px;
  }
  .refresh:disabled {
    opacity: 0.5;
  }
  .link:hover,
  .refresh:hover {
    color: var(--text-primary);
  }
  .empty {
    padding: 14px;
    color: var(--text-muted);
  }
  .err,
  .row-err {
    color: var(--red);
  }
  .row-err {
    padding: 6px 10px;
    white-space: pre-wrap;
  }
  .setup {
    padding: 14px 16px;
    max-width: 640px;
  }
  .lead {
    margin: 0 0 10px;
  }
  .form {
    display: flex;
    gap: 6px;
  }
  .field {
    flex: 1;
    min-width: 0;
    padding: 4px 8px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
  }
  .primary {
    padding: 4px 12px;
    border-radius: 4px;
    border: 1px solid var(--accent-fill);
    background: var(--accent-fill);
    color: var(--on-accent);
    font: inherit;
    cursor: var(--cursor-action);
  }
  .primary:hover:not(:disabled) {
    background: var(--accent-hover);
    border-color: var(--accent-hover);
  }
  .primary:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .hint {
    margin-top: 10px;
    color: var(--text-muted);
    line-height: 1.5;
  }
  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 10px;
    padding: 5px 10px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .search {
    flex: 1;
    min-width: 180px;
    max-width: 380px;
    padding: 3px 8px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
  }
  .sel {
    padding: 2px 4px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-secondary);
    font: inherit;
  }
  .sel.on {
    color: var(--text-primary);
    border-color: var(--accent-fill);
  }
  .br-sel {
    max-width: 200px;
  }
  .more {
    display: block;
    width: calc(100% - 20px);
    margin: 8px 10px;
    padding: 4px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    cursor: var(--cursor-action);
  }
  .more:hover:not(:disabled) {
    color: var(--text-primary);
    background: var(--bg-hover);
  }
  .count {
    padding: 4px 10px 10px;
    color: var(--text-muted);
    font-size: 11px;
  }
  .cols {
    flex: 1;
    min-height: 0;
    display: grid;
  }
  .list,
  .steps {
    overflow: auto;
    min-height: 0;
    min-width: 0;
  }
  .list:focus-visible {
    outline: 1px solid var(--accent-fill);
    outline-offset: -1px;
  }
  .grip {
    cursor: col-resize;
    background: var(--border-subtle);
    background-clip: content-box;
    padding: 0 2px;
  }
  .grip:hover {
    background-color: var(--accent-fill);
  }
  .seg {
    display: inline-flex;
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    overflow: hidden;
  }
  .seg button {
    padding: 1px 8px;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    cursor: var(--cursor-action);
  }
  .seg button.on {
    background: var(--bg-selected);
    color: var(--text-primary);
  }
  .wfname {
    padding: 0 5px;
    margin-right: 4px;
    border-radius: 3px;
    background: rgba(255, 255, 255, 0.06);
    color: var(--text-secondary);
    font-size: 11px;
  }
  .head {
    border-bottom: 1px solid var(--border-subtle);
    padding-bottom: 6px;
    /* The message, branch and commit are copied as often as read. */
    -webkit-user-select: text;
    user-select: text;
  }
  .head button {
    -webkit-user-select: none;
    user-select: none;
  }
  .head .steps-head {
    border-bottom: none;
  }
  .msg {
    /* margin, not padding: padding inside a clamped box shows the top of the hidden line */
    margin: 0 10px 4px;
    color: var(--text-primary);
    white-space: pre-wrap;
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    cursor: var(--cursor-action);
  }
  .msg.full {
    display: block;
    cursor: default;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 10px;
    padding: 1px 10px;
    font-size: 11px;
    color: var(--text-secondary);
  }
  .facts .link {
    padding: 0;
    color: var(--accent-text);
  }
  .vars {
    padding-top: 3px;
  }
  .var {
    font-family: var(--font-mono);
    font-size: 10.5px;
  }
  .ro {
    padding-top: 6px;
  }
  .ro .link {
    padding: 0;
    color: var(--accent-text);
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding: 6px 10px 0;
  }
  .act {
    padding: 2px 10px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-primary);
    font: inherit;
    font-size: 11.5px;
    cursor: var(--cursor-action);
  }
  .act:hover:not(:disabled),
  .act.on {
    background: var(--bg-hover);
  }
  .act.primary {
    padding: 2px 10px;
    background: var(--accent-fill);
    border-color: var(--accent-fill);
    color: var(--on-accent);
  }
  .act.primary:hover:not(:disabled) {
    background: var(--accent-hover);
    border-color: var(--accent-hover);
  }
  .act:disabled {
    opacity: 0.55;
    cursor: default;
  }
  .deploy {
    margin: 8px 10px 0;
    padding: 8px;
    border: 1px solid var(--border-subtle);
    border-radius: 5px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .dl {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .dl > span:first-child {
    width: 44px;
    color: var(--text-secondary);
  }
  .deploy .field {
    flex: 1;
    min-width: 0;
    padding: 2px 6px;
  }
  .deploy .field.key {
    flex: 0 0 90px;
    font-family: var(--font-mono);
  }
  .dl-actions {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .svc-head {
    padding: 6px 10px 2px 26px;
    font-size: 10.5px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-muted);
  }
  .st.svc {
    color: var(--text-secondary);
  }
  .dot.svc-dot {
    background: transparent;
    color: var(--text-muted);
    font-size: 11px;
  }
  .dep {
    border-bottom: 1px solid var(--border-subtle);
    padding-bottom: 2px;
  }
  .dep-target {
    padding: 8px 10px 2px;
    font-weight: 600;
  }
  .dep-kind {
    color: var(--text-muted);
    font-size: 11px;
    margin-right: 4px;
  }
  .pl:disabled {
    cursor: default;
  }
  .pl,
  .st {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: var(--cursor-action);
  }
  .pl {
    padding: 5px 10px;
    border-bottom: 1px solid color-mix(in srgb, var(--border-subtle) 60%, transparent);
  }
  .pl:hover,
  .st:hover {
    background: var(--bg-hover);
  }
  .pl.sel,
  .st.sel {
    background: var(--bg-selected);
  }
  .pl-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .pl-title,
  .pl-meta {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .num {
    color: var(--text-muted);
  }
  .pl-meta {
    display: flex;
    gap: 8px;
    color: var(--text-muted);
    font-size: 11px;
  }
  .br {
    color: var(--text-secondary);
  }
  .sha {
    font-family: var(--font-mono);
  }
  .pl-time {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 2px;
    font-size: 11px;
    white-space: nowrap;
  }
  .muted {
    color: var(--text-muted);
  }
  .steps-head,
  .wf {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 10px;
  }
  .steps-head {
    border-bottom: 1px solid var(--border-subtle);
  }
  .note {
    padding: 6px 10px;
    color: var(--text-secondary);
  }
  .wf {
    margin-top: 4px;
  }
  .wf-name {
    flex: 1;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .st {
    padding: 3px 10px 3px 26px;
  }
  .st-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dot {
    width: 15px;
    height: 15px;
    flex-shrink: 0;
    border-radius: 50%;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 9px;
    font-weight: 700;
    color: var(--text-muted);
    background: rgba(255, 255, 255, 0.06);
  }
  .dot.sm {
    width: 13px;
    height: 13px;
    font-size: 8px;
  }
  .dot.ok {
    color: #0b1911;
    background: #4ec97d;
  }
  .dot.fail {
    color: #fff;
    background: #e0535c;
  }
  /* Running: a turning ring, not a dot inside a pulsing disc (which read as a broken icon). */
  .dot.run {
    box-sizing: border-box;
    font-size: 0;
    background: transparent;
    border: 2px solid color-mix(in srgb, #e5c07b 30%, transparent);
    border-top-color: #e5c07b;
    animation: ci-spin 0.9s linear infinite;
  }
  .dot.queued {
    color: #e5c07b;
    box-shadow: inset 0 0 0 1px #e5c07b;
  }
  .dot.wait {
    color: var(--text-primary);
    box-shadow: inset 0 0 0 1px var(--text-muted);
  }
  @keyframes ci-spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .dot.run {
      animation: none;
      border-color: #e5c07b;
    }
  }
</style>
