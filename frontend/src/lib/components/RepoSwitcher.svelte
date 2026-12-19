<script lang="ts">
  // Picks which repository of a project the Git tools work on, when its sub-projects have their
  // own (backend/, frontend/...). Shown only when the project has more than one repository (or
  // only sub-project ones). The menu shows each repository's branch, commits to push and
  // changes, so work an agent committed in another repository is not missed.
  import { ide } from "../state/ide.svelte";
  import { otherOutgoing, outgoingRepos, repoSummaryText } from "../git/multiRepo";

  interface Props {
    /** panel: labelled row (Commit panel, Git Log); compact: status bar; toolbar: title bar. */
    variant?: "panel" | "compact" | "toolbar";
  }
  let { variant = "panel" }: Props = $props();

  let menu = $state<{ x: number; y: number; up: boolean } | null>(null);
  let project = $derived(ide.activeProject);
  let repos = $derived(ide.activeGitRepos);
  let current = $derived(ide.activeRepoOf(project));
  let sums = $derived(project?.gitRepoSummaries ?? {});
  let visible = $derived(ide.hasSeveralRepos(project));
  let elsewhere = $derived(otherOutgoing(current?.root ?? "", repos, sums));
  let anyOutgoing = $derived(outgoingRepos(repos, sums).length > 0);
  let dotTitle = $derived(
    elsewhere
      .map((r) => `${r.name} has ${sums[r.root]?.outgoing ?? 0} commit(s) to push`)
      .join("\n"),
  );

  function open(e: MouseEvent) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const up = variant === "compact";
    menu = { x: r.left, y: up ? window.innerHeight - r.top + 4 : r.bottom + 4, up };
    // Fresh numbers when the user looks; a new repository too.
    const p = ide.activeProject;
    void ide.rescanGitRepos(p).then(() => ide.refreshRepoSummaries(p, true));
  }

  function pick(root: string) {
    menu = null;
    void ide.setActiveGitRepo(root);
  }

  function onKeydown(e: KeyboardEvent) {
    if (menu && e.key === "Escape") {
      e.preventDefault();
      menu = null;
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

{#snippet btn()}
  <button
    type="button"
    class="repo-switch {variant}"
    class:open={!!menu}
    title={`Repository the Git tools work on: ${current?.root ?? "none"}. This project has ${repos.length} repositories; click to switch.`}
    onclick={open}
  >
    <svg
      viewBox="0 0 16 16"
      width={variant === "toolbar" ? 13 : 11}
      height={variant === "toolbar" ? 13 : 11}
      fill="none"
      stroke="currentColor"
      stroke-width="1.4"
    >
      <rect x="2.5" y="2.5" width="11" height="11" rx="2" />
      <path d="M5.5 6h5M5.5 9h3" />
    </svg>
    <span class="nm">{current?.name ?? "No repository"}</span>
    {#if elsewhere.length > 0}
      <span class="dot" title={dotTitle} aria-label={dotTitle}></span>
    {/if}
    <svg
      class="chev"
      viewBox="0 0 12 12"
      width="10"
      height="10"
      fill="none"
      stroke="currentColor"
      stroke-width="1.5"
    >
      <path d="M3 4.5 6 7.5l3-3" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
  </button>
{/snippet}

{#if visible}
  {#if variant === "panel"}
    <div class="repo-row"><span class="lbl">Repository</span>{@render btn()}</div>
  {:else}
    {@render btn()}
  {/if}
{/if}

{#if menu}
  <button
    type="button"
    class="backdrop"
    aria-label="Close repository menu"
    onclick={() => (menu = null)}
  ></button>
  <div
    class="repo-menu"
    role="menu"
    style:left={`${menu.x}px`}
    style:top={menu.up ? undefined : `${menu.y}px`}
    style:bottom={menu.up ? `${menu.y}px` : undefined}
  >
    <div class="hdr">Repositories of This Project</div>
    {#each repos as r (r.root)}
      {@const s = sums[r.root]}
      <button
        type="button"
        class="row"
        class:current={r.root === current?.root}
        role="menuitem"
        title={r.root}
        onclick={() => pick(r.root)}
      >
        <span class="check">{r.root === current?.root ? "✓" : ""}</span>
        <span class="col">
          <span class="name">{r.name}{r.rel === "" ? " (project folder)" : ""}</span>
          <span class="sum" class:err={!!s?.error}>{repoSummaryText(s)}</span>
        </span>
        {#if s && !s.error && s.outgoing > 0}
          <span class="pill out" title={`${s.outgoing} commit(s) to push`}>↗{s.outgoing}</span>
        {/if}
        {#if s && !s.error && s.behind > 0}
          <span class="pill in" title={`${s.behind} commit(s) to pull`}>↙{s.behind}</span>
        {/if}
      </button>
    {/each}
    <div class="sep"></div>
    <button
      type="button"
      class="row action"
      role="menuitem"
      disabled={!anyOutgoing || ide.gitBusy}
      onclick={() => {
        menu = null;
        void ide.openMultiPush();
      }}
    >
      <span class="check"></span>Push Repositories…
    </button>
    <button
      type="button"
      class="row action"
      role="menuitem"
      onclick={() => {
        menu = null;
        void ide.openInitGit();
      }}
    >
      <span class="check"></span>Initialize Git in a Folder…
    </button>
    <button
      type="button"
      class="row action"
      role="menuitem"
      onclick={() => {
        menu = null;
        const p = ide.activeProject;
        void ide.rescanGitRepos(p, true).then(() => ide.refreshGit());
      }}
    >
      <span class="check"></span>Find Repositories Again
    </button>
  </div>
{/if}

<style>
  .repo-row {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 8px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .lbl {
    font-size: 11px;
    color: var(--text-secondary);
  }
  .repo-switch {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    max-width: 180px;
    height: 20px;
    padding: 0 6px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-subtle);
    background: var(--bg-elevated);
    color: var(--text-primary);
    font-size: 11px;
    cursor: var(--cursor-action);
  }
  .repo-switch.compact {
    border: none;
    background: none;
    height: auto;
    padding: 0 4px;
    color: inherit;
  }
  .repo-switch.toolbar {
    --wails-draggable: no-drag;
    height: 26px;
    max-width: 200px;
    gap: 6px;
    padding: 0 8px;
    border: none;
    border-radius: 5px;
    background: transparent;
    font-size: 12.5px;
    font-weight: 500;
    flex-shrink: 0;
  }
  .repo-switch:hover,
  .repo-switch.open {
    background: var(--bg-hover);
  }
  .repo-switch.toolbar:hover,
  .repo-switch.toolbar.open {
    background: color-mix(in srgb, var(--text-primary) 7%, transparent);
  }
  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .repo-switch:not(.toolbar) .nm {
    font-family: var(--font-mono);
  }
  .chev {
    opacity: 0.6;
    flex-shrink: 0;
  }
  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--green);
    flex-shrink: 0;
  }
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 999;
    background: transparent;
    border: none;
    cursor: default;
  }
  .repo-menu {
    position: fixed;
    z-index: 1000;
    min-width: 260px;
    max-width: 380px;
    max-height: 70vh;
    overflow-y: auto;
    padding: 4px;
    border-radius: 8px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-elevated);
    box-shadow: 0 8px 28px rgba(0, 0, 0, 0.35);
    font-size: 12px;
  }
  .hdr {
    padding: 4px 8px 6px;
    font-size: 11px;
    color: var(--text-secondary);
  }
  .row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 8px;
    border: none;
    border-radius: 5px;
    background: none;
    color: var(--text-primary);
    text-align: left;
    cursor: var(--cursor-action);
  }
  .row:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .row:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .row.current .name {
    font-weight: 600;
  }
  .check {
    width: 12px;
    flex-shrink: 0;
    color: var(--accent);
  }
  .col {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .name,
  .sum {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .sum {
    font-size: 11px;
    color: var(--text-secondary);
    font-family: var(--font-mono);
  }
  .sum.err {
    color: var(--red);
  }
  .pill {
    font-size: 11px;
    font-family: var(--font-mono);
    padding: 0 4px;
    border-radius: 4px;
  }
  .pill.out {
    color: var(--green);
  }
  .pill.in {
    color: var(--blue);
  }
  .sep {
    height: 1px;
    margin: 4px 2px;
    background: var(--border-subtle);
  }
</style>
