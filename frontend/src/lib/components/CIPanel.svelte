<script lang="ts">
  import { tick } from "svelte";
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
    isOpen,
    stripAnsi,
    woodpeckerLink,
  } from "../ci/ciView";
  import type { Pipeline, Step } from "../../../bindings/scarp/internal/ci/models";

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
  let logEl = $state<HTMLDivElement | null>(null);
  let stickToEnd = $state(true);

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
    if (!active) return;
    void ide.activeProject?.info.root;
    void ci.loadServers();
    void ci.refresh();
    let timer: ReturnType<typeof setTimeout>;
    const loop = () => {
      timer = setTimeout(
        () => {
          nowSec = Math.floor(Date.now() / 1000);
          if (!document.hidden) {
            void ci.refresh();
            if (ci.open && isOpen(ci.open.status)) void ci.refreshOpen();
          }
          loop();
        },
        ci.busy ? 3000 : 15000,
      );
    };
    loop();
    const clock = setInterval(() => (nowSec = Math.floor(Date.now() / 1000)), 1000);
    return () => {
      clearTimeout(timer);
      clearInterval(clock);
    };
  });

  // Follow the end of a streaming log unless the user scrolled up to read.
  $effect(() => {
    void ci.log.length;
    if (!logEl || !stickToEnd) return;
    void tick().then(() => {
      if (logEl) logEl.scrollTop = logEl.scrollHeight;
    });
  });

  function onLogScroll() {
    if (!logEl) return;
    stickToEnd = logEl.scrollHeight - logEl.scrollTop - logEl.clientHeight < 30;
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

  const STATUSES: [string, string][] = [
    ["", "All statuses"],
    ["failure", "Failed"],
    ["running", "Running"],
    ["pending", "Queued"],
    ["blocked", "Awaiting approval"],
    ["success", "Success"],
    ["killed", "Killed"],
    ["canceled", "Canceled"],
    ["declined", "Declined"],
  ];
  const EVENTS: [string, string][] = [
    ["", "All events"],
    ["push", "Push"],
    ["pull_request", "Pull request"],
    ["deployment", "Deployment"],
    ["manual", "Manual"],
    ["tag", "Tag"],
    ["release", "Release"],
    ["cron", "Cron"],
  ];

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
        Woodpecker · <b>{ci.project.fullName}</b>
      </span>
      <span class="spacer"></span>
      <button
        type="button"
        class="link"
        title="Open the repository in Woodpecker"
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
      onclick={() => void ci.refresh(true)}
    >
      ⟳
    </button>
  </div>

  {#if !ide.activeProject || ide.activeProject.remoteHost}
    <div class="empty">Open a local project to see its CI pipelines.</div>
  {:else if ci.error && !ci.project?.found}
    <div class="empty err">{ci.error}</div>
  {:else if ci.project && !ci.project.found}
    <div class="setup">
      {#if ci.project.reason === "no-server"}
        <p class="lead">Connect a Woodpecker server to see this project's pipelines here.</p>
      {:else if ci.project.reason === "not-built"}
        <p class="lead">
          None of your Woodpecker servers builds <b>{ci.project.fullName}</b>. Add the server that
          does, or activate the repository on it.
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
    <div class="filters">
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
    </div>
    <div class="cols">
      <div class="list">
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
            onclick={() => void ci.openPipeline(p.number)}
          >
            <span class="dot {kind}" title={CI_STATE_LABEL[p.status] ?? p.status}>
              {CI_GLYPH[kind]}
            </span>
            <span class="pl-main">
              <span class="pl-title">
                <span class="num">#{p.number}</span>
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

      <div class="steps">
        {#if ci.openError}
          <div class="row-err">{ci.openError}</div>
        {:else if !ci.open}
          <div class="empty">Choose a pipeline.</div>
        {:else}
          <div class="steps-head">
            <span class="dot {ciKind(ci.open.status)}">{CI_GLYPH[ciKind(ci.open.status)]}</span>
            <b>#{ci.open.number}</b>
            <span class="muted">{CI_STATE_LABEL[ci.open.status] ?? ci.open.status}</span>
            <span class="spacer"></span>
            <button
              type="button"
              class="link"
              title="Open this pipeline in Woodpecker"
              onclick={() => void ide.openExternalURL(ci.open?.webUrl ?? "")}
            >
              ↗
            </button>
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
            {#each wf.steps ?? [] as st (st.id)}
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
          {/each}
        {/if}
      </div>

      <div class="log" bind:this={logEl} onscroll={onLogScroll}>
        {#if !ci.step}
          <div class="empty">Choose a step to see its log.</div>
        {:else}
          {#if ci.logError}<div class="row-err">{ci.logError}</div>{/if}
          {#if ci.logLoading}<div class="empty">Loading…</div>{/if}
          {#if !ci.logLoading && !ci.log.length && !ci.logError}
            <div class="empty">
              {ci.step.state === "pending" || ci.step.state === "blocked"
                ? "The step has not started."
                : ci.following
                  ? "Waiting for output…"
                  : "No output."}
            </div>
          {/if}
          {#each ci.log as l, i (i)}
            <div class="ln" class:meta={l.type !== 0}>
              <span class="no">{l.line + 1}</span><span class="tx">{stripAnsi(l.text)}</span>
            </div>
          {/each}
          {#if ci.following}<div class="live">● live</div>{/if}
        {/if}
      </div>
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
    cursor: pointer;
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
    cursor: pointer;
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
    cursor: pointer;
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
    cursor: pointer;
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
    grid-template-columns: minmax(260px, 34%) minmax(180px, 220px) 1fr;
  }
  .list,
  .steps,
  .log {
    overflow: auto;
    min-height: 0;
  }
  .list,
  .steps {
    border-right: 1px solid var(--border-subtle);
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
    cursor: pointer;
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
  .dot.run {
    color: #1c1608;
    background: #e5c07b;
    animation: ci-pulse 1.4s ease-in-out infinite;
  }
  .dot.queued {
    color: #e5c07b;
    box-shadow: inset 0 0 0 1px #e5c07b;
  }
  .dot.wait {
    color: var(--text-primary);
    box-shadow: inset 0 0 0 1px var(--text-muted);
  }
  @keyframes ci-pulse {
    50% {
      opacity: 0.45;
    }
  }
  .log {
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.45;
    padding: 4px 0;
  }
  .ln {
    display: flex;
    white-space: pre-wrap;
    word-break: break-all;
  }
  .ln.meta {
    color: var(--text-muted);
  }
  .no {
    flex-shrink: 0;
    width: 48px;
    padding-right: 10px;
    text-align: right;
    color: var(--text-muted);
    user-select: none;
  }
  .tx {
    flex: 1;
    min-width: 0;
  }
  .live {
    padding: 4px 10px;
    color: #e5c07b;
  }
</style>
