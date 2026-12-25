<script lang="ts">
  import { onMount } from "svelte";
  import { Events } from "@wailsio/runtime";
  import type { Activity as MCPActivity } from "../../../bindings/scarp/internal/mcpserver/models";
  import { ide } from "../state/ide.svelte";
  import { ci } from "../ci/ci.svelte";
  import { CI_GLYPH, CI_STATE_LABEL, ciAgo, ciDuration, ciKind } from "../ci/ciView";
  import { getLanguageMeta } from "../editor/languages";
  import type { CursorInfo } from "../editor/CodeEditor.svelte";
  import ScarpLogo from "./ScarpLogo.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import RepoSwitcher from "./RepoSwitcher.svelte";

  interface Props {
    cursor: CursorInfo;
  }

  let { cursor }: Props = $props();

  let lspMenu = $state<{ x: number; y: number } | null>(null);
  const lspMenuItems: ContextMenuItem[] = [
    { label: "Restart Language Servers", action: () => void ide.restartLanguageServers() },
    { label: "Reindex Project", action: () => void ide.reindexProject() },
    { divider: true },
    { label: "Language Servers…", action: () => ide.openSettings("languageServers") },
    { label: "Install Tools…", action: () => ide.openSettings("tools") },
  ];

  // Pull request of the current branch + PR review/activity notifications: looked up when
  // the project or branch changes, and re-checked every 3 minutes (throttled in the store).
  $effect(() => {
    void ide.activeProject?.info.root;
    void ide.gitStatus?.branch;
    void ide.refreshBranchPullRequest();
    void ide.refreshPullRequestActivity();
  });
  onMount(() => {
    const t = setInterval(() => {
      void ide.refreshBranchPullRequest();
      void ide.refreshPullRequestActivity();
    }, 3 * 60_000);
    return () => clearInterval(t);
  });
  const branchPr = $derived(
    ide.branchPullRequest &&
      ide.branchPullRequest.branch === ide.gitStatus?.branch &&
      ide.branchPullRequest.root === ide.activeProject?.info.root
      ? ide.branchPullRequest.pr
      : null,
  );
  const reviewRequestedPrs = $derived(
    ide.prReviewRequested && ide.prReviewRequested.root === ide.activeProject?.info.root
      ? ide.prReviewRequested.items
      : [],
  );
  // The current branch's latest pipeline (Settings → Git → CI Tool Window → Status Bar).
  $effect(() => {
    void ide.gitStatus?.branch;
    void ide.activeProject?.info.root;
    if (ide.settings.ciStatusBar) ci.refreshBranchStatus();
  });
  const branchCI = $derived(ide.settings.ciStatusBar ? ci.branchLatest : null);
  const branchCIKind = $derived(branchCI ? ciKind(branchCI.status) : "off");
  const branchCITitle = $derived.by(() => {
    const p = branchCI;
    if (!p) return "";
    const now = Math.floor(Date.now() / 1000);
    const took = ciDuration(p.started, p.finished, now);
    const lines = [
      `CI: ${p.name ? `${p.name} ` : ""}#${p.seq || p.number} ${CI_STATE_LABEL[p.status] ?? p.status}${took ? ` · ${took}` : ""}`,
      (p.message ?? "").split("\n")[0],
      `${p.branch} · ${p.commit.slice(0, 8)} · ${p.author} · ${ciAgo(p.created, now)}`,
      "Click to open it in the CI tool window",
    ];
    return lines.filter(Boolean).join("\n");
  });

  // The last thing an AI client read (Settings → Privacy & Security → AI Assistants).
  let mcpLast = $state<MCPActivity | null>(null);
  $effect(() =>
    Events.On("mcp:activity", (ev: { data?: MCPActivity }) => {
      if (ev?.data) mcpLast = ev.data;
    }),
  );
  const mcpTitle = $derived(
    mcpLast
      ? `AI clients may read from Scarp\nLast: ${mcpLast.tool} in ${mcpLast.project}, ${new Date(mcpLast.at * 1000).toLocaleTimeString()}\nClick for settings`
      : "AI clients may read from Scarp; none has asked yet\nClick for settings",
  );

  const branchPrState = $derived(
    branchPr ? (branchPr.state === "open" && branchPr.draft ? "draft" : branchPr.state) : "",
  );

  let langMeta = $derived(ide.activeTab ? getLanguageMeta(ide.activeTab.language) : null);
  let changesCount = $derived(ide.gitStatus?.changes?.length ?? 0);
  let errCount = $derived(ide.totalProblemErrors);
  let warnCount = $derived(ide.totalProblemWarnings);
  let appRamTitle = $derived.by(() => {
    const u = ide.resourceUsage;
    const m = u?.memory;
    if (!m) return "";
    const f = (b: number) =>
      b >= 1024 ** 3 ? `${(b / 1024 ** 3).toFixed(2)} GB` : `${Math.round(b / 1024 ** 2)} MB`;
    const lines = [
      `Total ${f(m.totalAppBytes)}`,
      `  Scarp core ${f(m.mainProcessBytes)}`,
      `  WebView ${f(m.webViewBytes)}`,
    ];
    if (m.lspServersBytes > 0) lines.push(`  Language servers ${f(m.lspServersBytes)}`);
    if (m.terminalsBytes > 0) {
      lines.push(`  Terminals ${f(m.terminalsBytes)}`);
      const top = (u.terminals ?? [])
        .flatMap((t) => t.topProcesses ?? [])
        .sort((a, b) => b.bytes - a.bytes)
        .slice(0, 5);
      for (const p of top) lines.push(`    ${p.name} ${f(p.bytes)}`);
    }
    lines.push("Click for details");
    return lines.join("\n");
  });

  let appRamLabel = $derived.by(() => {
    const bytes = ide.resourceUsage?.memory?.totalAppBytes ?? 0;
    if (bytes <= 0) return "";
    const mb = bytes / (1024 * 1024);
    return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${Math.round(mb)} MB`;
  });

  function cycleIndent() {
    const s = ide.settings;
    if (s.insertSpaces && s.tabSize === 2) {
      void ide.saveSettings({ insertSpaces: true, tabSize: 4 });
      ide.notify("Indentation: Spaces: 4");
    } else if (s.insertSpaces && s.tabSize === 4) {
      void ide.saveSettings({ insertSpaces: false, tabSize: 4 });
      ide.notify("Indentation: Tabs: 4");
    } else {
      void ide.saveSettings({ insertSpaces: true, tabSize: 2 });
      ide.notify("Indentation: Spaces: 2");
    }
  }

  onMount(() => {
    void ide.refreshResourceUsage(true);
    // Measuring lists every process of the system (ps): not while the window is behind others.
    const timer = setInterval(() => {
      if (!document.hidden && document.hasFocus()) void ide.refreshResourceUsage(true);
    }, 10000);
    return () => clearInterval(timer);
  });
</script>

{#if lspMenu}
  <ContextMenu x={lspMenu.x} y={lspMenu.y} items={lspMenuItems} onClose={() => (lspMenu = null)} />
{/if}

<footer class="statusbar">
  <div class="left">
    <RepoSwitcher variant="compact" />
    <button
      type="button"
      class="status-item git-chip"
      onclick={() => {
        ide.bottomTab = "git";
        ide.bottomVisible = !ide.bottomVisible;
        if (ide.bottomVisible) void ide.refreshGitLog();
      }}
      title="Toggle Git Log (Cmd+9)"
    >
      <svg
        viewBox="0 0 16 16"
        width="11"
        height="11"
        fill="none"
        stroke="currentColor"
        stroke-width="1.5"
      >
        <circle cx="4.5" cy="3.5" r="1.6" />
        <circle cx="4.5" cy="12.5" r="1.6" />
        <circle cx="11.5" cy="6.5" r="1.6" />
        <path d="M4.5 5.1v5.8M4.5 5.5c0 2 7 0 7 2.5" />
      </svg>
      {#if ide.gitStatus?.isRepo}
        <span class="mono">{ide.gitStatus.branch || "HEAD"}</span>
        {#if ide.gitStatus.ahead > 0 && ide.gitStatus.behind > 0}
          <span
            class="ab-diverged"
            title={`Diverged from remote: ${ide.gitStatus.ahead} outgoing (↗) & ${ide.gitStatus.behind} incoming (↙) — Update/Rebase or Force Push`}
          >
            <span class="ab out">↗{ide.gitStatus.ahead}</span>
            <span class="ab in">↙{ide.gitStatus.behind}</span>
          </span>
        {:else}
          {#if ide.gitStatus.ahead > 0}
            <span class="ab out" title={`${ide.gitStatus.ahead} outgoing commit(s) to push`}>
              ↗{ide.gitStatus.ahead}
            </span>
          {/if}
          {#if ide.gitStatus.behind > 0}
            <span class="ab in" title={`${ide.gitStatus.behind} incoming commit(s) to pull`}>
              ↙{ide.gitStatus.behind}
            </span>
          {/if}
        {/if}
        {#if changesCount > 0}
          <span class="chg">· {changesCount} changed</span>
        {/if}
      {:else}
        <span class="muted">No Git</span>
      {/if}
    </button>
    {#if ide.gitStatus && !ide.gitStatus.isRepo && ide.activeProject && !ide.activeProject.remoteHost}
      <button
        type="button"
        class="status-item"
        title="Put this project under Git"
        onclick={() => void ide.openInitGit()}
      >
        Initialize Git…
      </button>
    {/if}
    {#if branchPr}
      <button
        type="button"
        class="status-item pr-chip pr-{branchPrState}"
        title={`Pull request #${branchPr.number} (${branchPrState}): ${branchPr.title}`}
        onclick={() => ide.showPullRequest({ number: branchPr.number })}
      >
        PR #{branchPr.number}
      </button>
    {/if}
    {#if branchCI}
      <button
        type="button"
        class="status-item ci-chip"
        title={branchCITitle}
        onclick={() => branchCI && void ci.show(branchCI.number)}
      >
        <span class="ci-ico {branchCIKind}">
          {branchCIKind === "run" ? "" : CI_GLYPH[branchCIKind]}
        </span>
        #{branchCI.seq || branchCI.number}
      </button>
    {/if}
    {#if reviewRequestedPrs.length > 0}
      <button
        type="button"
        class="status-item pr-chip pr-review-req"
        title={`Pull requests waiting for your review:\n${reviewRequestedPrs.map((p) => `#${p.number} ${p.title} (${p.author})`).join("\n")}`}
        onclick={() => ide.showPullRequest({ filter: "review" })}
      >
        Review ({reviewRequestedPrs.length})
      </button>
    {/if}

    {#if ide.gitStatus?.isRepo && ide.gitStatus.state && ide.gitStatus.state !== "normal"}
      <span class="sep"></span>
      <span class="op-pill">
        <span class="op-lbl">{ide.gitStatus.state.toUpperCase()}</span>
        {#if ide.gitStatus.changes?.some((c) => c.conflicted)}
          <button type="button" class="op-act" onclick={() => ide.openConflictsDialog()}>
            Conflicts
          </button>
        {/if}
        <button
          type="button"
          class="op-act danger"
          disabled={ide.gitBusy}
          onclick={() => void ide.abortCurrentOperation()}
        >
          Abort
        </button>
      </span>
    {/if}

    {#if errCount > 0 || warnCount > 0}
      <span class="sep"></span>
      <button
        type="button"
        class="status-item git-chip mono"
        title="Open Problems panel"
        onclick={() => {
          ide.bottomTab = "problems";
          ide.bottomVisible = true;
        }}
      >
        {#if errCount > 0}<span class="err">✕ {errCount}</span>{/if}
        {#if warnCount > 0}<span class="warn">▲ {warnCount}</span>{/if}
      </button>
    {/if}

    {#if ide.toast}
      <span class="sep"></span>
      <span class="toast-inline">{ide.toast}</span>
    {/if}
  </div>

  <!-- Background Tasks progress widget in StatusBar -->
  {#if ide.backgroundTasks.length > 0}
    {@const currentTask = ide.backgroundTasks[ide.backgroundTasks.length - 1]}
    <div class="bg-task-wrap">
      <button
        type="button"
        class="bg-task-btn"
        onclick={() => (ide.backgroundPopupOpen = !ide.backgroundPopupOpen)}
        title="View running background tasks"
      >
        <span class="bg-label">{currentTask.title}</span>
        {#if ide.backgroundTasks.length > 1}
          <span class="bg-more">+{ide.backgroundTasks.length - 1}</span>
        {/if}
        <span class="bg-track" aria-hidden="true">
          {#if currentTask.progress !== null}
            <span class="bg-bar-det" style:width={`${Math.max(4, currentTask.progress)}%`}></span>
          {:else}
            <span class="bg-bar"></span>
          {/if}
        </span>
      </button>

      {#if ide.backgroundPopupOpen}
        <div class="bg-popup" role="dialog" aria-label="Background Tasks">
          <div class="bg-pop-hdr">
            <span>Background Tasks ({ide.backgroundTasks.length})</span>
            <button
              type="button"
              class="bg-pop-x"
              onclick={() => (ide.backgroundPopupOpen = false)}
            >
              ×
            </button>
          </div>
          {#each ide.backgroundTasks as t (t.id)}
            <div class="bg-pop-row">
              <div class="bg-pop-top">
                <span class="bg-pop-title">{t.title}</span>
                {#if t.detail}
                  <span class="bg-pop-det">{t.detail}</span>
                {/if}
              </div>
              <div class="bg-track wide">
                <span class="bg-bar"></span>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  <div class="right">
    {#if ide.settings.mcpServer}
      <button
        type="button"
        class="status-item git-chip mono"
        class:lsp-on={!!mcpLast}
        class:muted={!mcpLast}
        title={mcpTitle}
        onclick={() => ide.openSettings("privacy")}
      >
        MCP
      </button>
      <span class="sep"></span>
    {/if}
    {#if ide.activeConflict}
      <span class="status-item mono err">3-WAY MERGE · {ide.activeConflict.relPath}</span>
    {:else if ide.activeDiff}
      <span class="status-item mono">DIFF · {ide.activeDiff.diff.path}</span>
    {:else if ide.activeTab && !ide.activeTab.isBinary}
      {#if ide.activeTabLSPStatus}
        <button
          type="button"
          class="status-item git-chip mono"
          class:lsp-on={ide.activeTabLSPStatus.running}
          class:muted={!ide.activeTabLSPStatus.running}
          class:lsp-err={!ide.activeTabLSPStatus.running && !!ide.activeTabLSPStatus.error}
          title={ide.activeTabLSPStatus.running
            ? `LSP active: ${ide.activeTabLSPStatus.serverName} — click for actions`
            : ide.activeTabLSPStatus.error
              ? `${ide.activeTabLSPStatus.serverName}: ${ide.activeTabLSPStatus.error}`
              : `${ide.activeTabLSPStatus.serverName} not installed — click for actions`}
          onclick={(e) => {
            const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
            lspMenu = { x: r.left, y: r.top - 4 - 5 * 26 };
          }}
        >
          LSP: {ide.activeTabLSPStatus.running
            ? ide.activeTabLSPStatus.serverName
            : ide.activeTabLSPStatus.crashed
              ? `${ide.activeTabLSPStatus.serverName} (crashed)`
              : `${ide.activeTabLSPStatus.serverName} (off)`}
        </button>
        <span class="sep"></span>
      {/if}
      <button
        type="button"
        class="status-item git-chip mono"
        title="Go to Line (Cmd+L)"
        onclick={() => ide.openGoToLine()}
      >
        Ln {cursor.line}, Col {cursor.col}
        {#if cursor.selectedChars > 0}
          <span class="muted">({cursor.selectedChars})</span>
        {/if}
      </button>
      <span class="sep"></span>
      <button
        type="button"
        class="status-item git-chip mono"
        title="Click to cycle indentation (Spaces: 2 / Spaces: 4 / Tabs: 4)"
        onclick={cycleIndent}
      >
        {ide.settings.insertSpaces
          ? `Spaces: ${ide.settings.tabSize}`
          : `Tabs: ${ide.settings.tabSize}`}
      </button>
      <span class="sep"></span>
      <button
        type="button"
        class="status-item git-chip mono"
        class:lsp-on={ide.settings.wordWrap}
        title="Toggle Word Wrap"
        onclick={() => void ide.saveSettings({ wordWrap: !ide.settings.wordWrap })}
      >
        {ide.settings.wordWrap ? "Wrap: On" : "Wrap"}
      </button>
      <span class="sep"></span>
      <span class="status-item">
        <span class="lang-dot" style:background={langMeta?.color}></span>
        {langMeta?.label}
      </span>
      <span class="sep"></span>
      <span class="status-item">UTF-8</span>
    {:else}
      <span class="status-item muted mono brand-chip">
        <ScarpLogo size={12} />
        <span>Scarp {ide.appVersion}</span>
      </span>
    {/if}

    {#if ide.updateInfo?.available}
      <span class="sep"></span>
      <button
        type="button"
        class="status-item git-chip mono update-pill"
        title={`Scarp v${ide.updateInfo.latestVersion} available — click to update`}
        onclick={() => ide.openSettings("interface")}
      >
        ↑ v{ide.updateInfo.latestVersion}
      </button>
    {/if}

    {#if appRamLabel}
      <span class="sep"></span>
      <button
        type="button"
        class="status-item git-chip mono mem-chip"
        title={appRamTitle}
        onclick={() => ide.openSettings("usage")}
      >
        {appRamLabel}
      </button>
    {/if}
  </div>
</footer>

<style>
  .statusbar {
    height: var(--statusbar-h);
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 8px;
    background: var(--bg-bar);
    border-top: 1px solid var(--border-subtle);
    font-size: 11.5px;
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .left,
  .right {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .status-item {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--text-secondary);
    padding: 0 4px;
    height: 18px;
    border-radius: 2px;
  }

  .mono {
    font-family: var(--font-mono);
    font-size: 10.5px;
  }

  .pr-chip {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
  }
  .pr-chip:hover {
    background: var(--bg-hover);
  }
  .pr-open {
    color: #4ec97d;
  }
  .pr-draft,
  .pr-closed {
    color: var(--text-muted);
  }
  .pr-merged {
    color: #a371f7;
  }

  .ci-chip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-family: var(--font-mono);
    font-size: 10px;
  }
  .ci-chip:hover {
    background: var(--bg-hover);
  }
  .ci-ico {
    width: 11px;
    height: 11px;
    border-radius: 50%;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 7px;
    font-weight: 700;
    color: var(--text-muted);
    box-sizing: border-box;
  }
  .ci-ico.ok {
    color: #0b1911;
    background: #4ec97d;
  }
  .ci-ico.fail {
    color: #fff;
    background: #e0535c;
  }
  .ci-ico.queued {
    color: #e5c07b;
    box-shadow: inset 0 0 0 1px #e5c07b;
  }
  .ci-ico.wait,
  .ci-ico.off {
    box-shadow: inset 0 0 0 1px var(--text-muted);
  }
  .ci-ico.run {
    border: 2px solid color-mix(in srgb, #e5c07b 30%, transparent);
    border-top-color: #e5c07b;
    animation: ci-spin 0.9s linear infinite;
  }
  @keyframes ci-spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .ci-ico.run {
      animation: none;
      border-color: #e5c07b;
    }
  }

  .pr-review-req {
    color: #e8a33d;
    font-weight: 600;
  }

  .git-chip:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .ab {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
  }

  .ab.out {
    color: #4ec97d;
  }

  .ab.in {
    color: #5b9bf8;
  }

  .ab-diverged {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding: 0 4px;
    height: 15px;
    border-radius: 3px;
    background: rgba(229, 192, 123, 0.11);
    border: 1px solid rgba(229, 192, 123, 0.35);
  }

  .mem-chip {
    color: var(--text-muted);
  }

  .brand-chip {
    gap: 5px;
  }

  .update-pill {
    color: var(--accent-text);
    background: color-mix(in srgb, var(--accent) 14%, transparent);
    font-weight: 600;
  }

  .update-pill:hover {
    background: color-mix(in srgb, var(--accent) 28%, transparent);
    color: var(--text-bright);
  }

  .ab {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--accent-text);
  }

  .chg {
    color: var(--dirty);
  }

  .err {
    color: var(--red);
  }

  .warn {
    color: var(--yellow);
  }

  .lsp-on {
    color: var(--green);
  }

  .toast-inline {
    color: var(--accent-text);
    font-size: 11px;
  }

  .lang-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
  }

  .sep {
    width: 1px;
    height: 10px;
    background: var(--border-subtle);
  }

  .muted {
    color: var(--text-muted);
  }

  .op-pill {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 0 5px;
    height: 17px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--red) 16%, transparent);
    border: 1px solid color-mix(in srgb, var(--red) 40%, transparent);
  }

  .op-lbl {
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 700;
    color: var(--red);
  }

  .op-act {
    font-size: 10px;
    color: var(--text-primary);
    padding: 0 4px;
    height: 14px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
  }

  .op-act:hover:not(:disabled) {
    background: color-mix(in srgb, var(--text-primary) 16%, transparent);
  }

  .op-act.danger {
    color: var(--red);
  }

  .op-act.danger:hover:not(:disabled) {
    background: var(--red);
    color: var(--on-red);
  }

  .bg-task-wrap {
    position: relative;
    display: inline-flex;
    align-items: center;
  }

  .bg-task-btn {
    height: 19px;
    padding: 0 8px;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    color: var(--text-primary);
    font-size: 11px;
  }

  .bg-task-btn:hover {
    background: var(--bg-hover);
  }

  .bg-label {
    max-width: 240px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-primary);
  }

  .bg-more {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--accent-text);
  }

  .bg-track {
    width: 88px;
    height: 5px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--text-primary) 9%, transparent);
    overflow: hidden;
    position: relative;
    flex-shrink: 0;
  }

  .bg-track.wide {
    width: 100%;
    height: 4px;
  }

  .bg-bar {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 38%;
    border-radius: 3px;
    background: linear-gradient(90deg, var(--blue), var(--accent-text));
    animation: scarp-indeterminate 1.15s ease-in-out infinite;
  }

  .bg-bar-det {
    display: block;
    height: 100%;
    border-radius: 3px;
    background: linear-gradient(90deg, var(--blue), var(--accent-text));
    transition: width 0.12s linear;
  }

  @keyframes scarp-indeterminate {
    0% {
      left: -40%;
    }
    100% {
      left: 105%;
    }
  }

  .bg-popup {
    position: absolute;
    bottom: 24px;
    left: 50%;
    transform: translateX(-50%);
    width: 300px;
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 10px 28px var(--shadow-color);
    z-index: 96;
    overflow: hidden;
  }

  .bg-pop-hdr {
    height: 28px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-secondary);
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-elevated);
  }

  .bg-pop-x {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    color: var(--text-muted);
    font-size: 14px;
  }

  .bg-pop-x:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .bg-pop-row {
    padding: 8px 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .bg-pop-row + .bg-pop-row {
    border-top: 1px solid var(--border-subtle);
  }

  .bg-pop-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .bg-pop-title {
    font-size: 11.5px;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .bg-pop-det {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
  }
</style>
