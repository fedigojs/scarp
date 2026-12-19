<script lang="ts">
  import { keys, runShortcutLabel } from "../ui/keys";
  import { strategyLabel } from "../git/updateStrategy";
  import Icon from "../icons/Icon.svelte";
  import { ide } from "../state/ide.svelte";
  import BranchPopup from "./BranchPopup.svelte";
  import RepoSwitcher from "./RepoSwitcher.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import ScarpLogo from "./ScarpLogo.svelte";
  import { reorderable } from "../actions/reorderable.svelte";
  import { trackFullscreen } from "../state/fullscreen";
  import { barSection, openToolbarSettings, toolbarUi } from "../state/toolbarMenu.svelte";
  import {
    titleGitDropZone,
    titleGitPlacement,
    titlebarLeftInset,
    type TitleGitPlacement,
  } from "../state/toolbarPrefs";
  import { projectAvatar } from "../ui/projectAvatar";
  import { runningPickValues, runToolbarState } from "../state/runToolbar";
  import { parsePickValue, pickValue } from "../state/runConfigList";
  import {
    openProjectRootFor,
    worktreeBadges,
    worktreeColor,
    worktreeName,
  } from "../git/worktreeView";

  const isMac =
    typeof navigator !== "undefined" &&
    /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);

  let projectMenuOpen = $state(false);
  let recentCtx = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  let branchPopupOpen = $state(false);
  let branchBtnEl: HTMLButtonElement | undefined = $state();
  let branchPopupLeft = $state(180);
  let worktreeMenuOpen = $state(false);
  let worktreeBtnEl: HTMLButtonElement | undefined = $state();
  let worktreeMenuLeft = $state(180);
  /** The tree switcher only appears when the repository has more than one working tree. */
  let worktrees = $derived(ide.activeProject?.remoteHost ? [] : ide.gitWorktrees);
  let currentWorktree = $derived(
    worktrees.length > 1 ? worktrees.find((w) => w.isCurrent) : undefined,
  );
  let runRoot = $derived(ide.activeProject?.info.root ?? "");
  let runPick = $derived(ide.selectedRun);
  let runState = $derived(runToolbarState(ide.runSessions, runRoot, runPick));
  let runningPicks = $derived(runningPickValues(ide.runSessions));
  let runGroups = $derived(ide.runConfigGroups);
  let selectedRunName = $derived(
    runPick
      ? ((ide.runConfigsByRoot[runPick.root] ?? []).find((c) => c.id === runPick.id)?.name ?? "")
      : "",
  );

  /** Stop: the selected configuration when it runs, else a menu of what runs in this project. */
  function onStopClick(e: MouseEvent) {
    if (runState.selected) {
      void ide.stopRunSession(runState.selected.key);
      return;
    }
    const runs = runState.running;
    if (runs.length === 1) {
      void ide.stopRunSession(runs[0].key);
      return;
    }
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    recentCtx = {
      x: r.left,
      y: r.bottom + 4,
      items: [
        ...runs.map((run) => ({
          label: `Stop '${run.name}'`,
          action: () => void ide.stopRunSession(run.key),
        })),
        { divider: true },
        {
          label: "Stop All",
          action: () => {
            for (const run of runs) void ide.stopRunSession(run.key);
          },
        },
      ],
    };
  }

  /** Full screen hides the traffic lights, so the title bar stops leaving room for them. */
  let fullscreen = $state(false);
  $effect(() => {
    if (!isMac) return;
    return trackFullscreen((v) => (fullscreen = v));
  });

  let gitPlacement = $derived(titleGitPlacement(ide.settings));
  let gitBarEl: HTMLElement | undefined = $state();
  let rightBarEl: HTMLElement | undefined = $state();
  let headerEl: HTMLElement | undefined = $state();
  /** A Git button is being dragged, and the place it would move the group to. */
  let zoneDrag = $state(false);
  let zoneHover = $state<string | null>(null);

  function setPlacement(place: TitleGitPlacement) {
    void ide.saveSettings({ titleGitPlacement: place });
  }

  function placementMenu(): ContextMenuItem[] {
    return gitPlacement === "center"
      ? [{ label: "Move Git Buttons to the Left", action: () => setPlacement("left") }]
      : [{ label: "Move Git Buttons to the Center", action: () => setPlacement("center") }];
  }

  const gitDropZone = {
    at(x: number, y: number) {
      const r = headerEl?.getBoundingClientRect();
      if (!r || y > r.bottom + 40) return null;
      return titleGitDropZone(x - r.left, r.width, gitPlacement);
    },
    hover(zone: string | null, dragging: boolean) {
      zoneHover = zone;
      zoneDrag = dragging;
    },
    drop(zone: string) {
      if (zone === "left" || zone === "center") setPlacement(zone);
    },
  };

  /** Right click on the empty title bar: Toolbar Settings for both of its button groups. */
  function onTitlebarContextMenu(e: MouseEvent) {
    if (!ide.settings.toolbarCustomize || e.defaultPrevented) return;
    if ((e.target as HTMLElement).closest("button, select, input, a, [role='menu']")) return;
    e.preventDefault();
    const sections = [
      gitBarEl && barSection(gitBarEl, "titleGitBar", "Git Buttons"),
      rightBarEl && barSection(rightBarEl, "titleRightBar", "Right Buttons"),
    ].filter((x) => !!x);
    toolbarUi.menu = {
      x: e.clientX,
      y: e.clientY,
      items: [
        ...(gitBarEl ? placementMenu() : []),
        ...(gitBarEl ? [{ divider: true }] : []),
        {
          label: "Toolbar Settings…",
          action: () => openToolbarSettings("Title Bar", sections),
        },
      ],
    };
  }

  let openRoots = $derived(ide.projects.map((p) => p.info.root));
  let activeAvatar = $derived(ide.workspace ? projectAvatar(ide.workspace.name) : null);
</script>

<!-- svelte-ignore a11y_no_static_element_interactions (right click only, for Toolbar Settings) -->
<header
  class="titlebar"
  class:centered={gitPlacement === "center"}
  class:zone-dragging={zoneDrag}
  bind:this={headerEl}
  style:padding-left={`${titlebarLeftInset(isMac, fullscreen)}px`}
  oncontextmenu={onTitlebarContextMenu}
>
  <div class="left" class:drop-hover={zoneHover === "left"}>
    <!-- Project Switcher widget right after macOS traffic lights -->
    <div class="proj-menu-wrap">
      <button
        type="button"
        class="widget-btn proj-btn"
        class:open={projectMenuOpen}
        onclick={() => (projectMenuOpen = !projectMenuOpen)}
        title={ide.workspace ? ide.workspace.root : "Open Project (Cmd+O)"}
      >
        {#if ide.workspace && activeAvatar}
          <span class="avatar" style:background={activeAvatar.bg} style:color={activeAvatar.fg}>
            {activeAvatar.initials}
          </span>
          {#if ide.activeProject?.remoteHost}
            <span class="ssh-pill">SSH:{ide.activeProject.remoteHost}</span>
          {/if}
          <span class="proj-name">{ide.workspace.name}</span>
        {:else}
          <ScarpLogo size={15} />
          <span class="proj-name">Scarp</span>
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

      {#if projectMenuOpen}
        <button
          type="button"
          class="menu-backdrop"
          aria-label="Close project menu"
          onclick={() => (projectMenuOpen = false)}
        ></button>
        <div class="proj-menu" role="menu">
          <button
            type="button"
            class="pm-item primary"
            role="menuitem"
            onclick={() => {
              projectMenuOpen = false;
              void ide.openFolderDialog();
            }}
          >
            <span>Open Project in New Tab...</span>
            <kbd>{keys("⌘O")}</kbd>
          </button>

          {#if ide.projects.length > 0}
            <div class="pm-sep"></div>
            <div class="pm-hdr">Open Projects</div>
            {#each ide.projects as p (p.info.root)}
              {@const av = projectAvatar(p.info.name)}
              <button
                type="button"
                class="pm-item"
                class:current={p.info.root === ide.activeProjectRoot}
                role="menuitem"
                onclick={() => {
                  projectMenuOpen = false;
                  void ide.switchProject(p.info.root);
                }}
              >
                <span class="avatar sm" style:background={av.bg} style:color={av.fg}>
                  {av.initials}
                </span>
                <span class="pm-name">{p.info.name}</span>
                {#if p.gitStatus?.isRepo && p.gitStatus.branch}
                  <span class="pm-branch">{p.gitStatus.branch}</span>
                {/if}
              </button>
            {/each}
          {/if}

          {#if ide.recentProjects.length > 0}
            <div class="pm-sep"></div>
            <div class="pm-hdr">Recent Projects</div>
            {#each ide.recentProjects as r (r.root)}
              {@const av = projectAvatar(r.name)}
              <div class="pm-recent">
                <button
                  type="button"
                  class="pm-item"
                  role="menuitem"
                  onclick={() => {
                    projectMenuOpen = false;
                    void ide.openRecentProject(r.root);
                  }}
                  oncontextmenu={(e) => {
                    e.preventDefault();
                    recentCtx = {
                      x: e.clientX,
                      y: e.clientY,
                      items: [
                        {
                          label: "Open",
                          action: () => {
                            projectMenuOpen = false;
                            void ide.openRecentProject(r.root);
                          },
                        },
                        { divider: true },
                        {
                          label: "Remove from Recent Projects",
                          danger: true,
                          action: () => {
                            projectMenuOpen = false;
                            void ide.removeRecentProject(r.root);
                          },
                        },
                      ],
                    };
                  }}
                >
                  <span class="avatar sm" style:background={av.bg} style:color={av.fg}>
                    {av.initials}
                  </span>
                  <div class="pm-col">
                    <span class="pm-name">{r.name}</span>
                    <span class="pm-path">{r.root}</span>
                  </div>
                </button>
                <button
                  type="button"
                  class="pm-remove"
                  title="Remove from Recent Projects"
                  aria-label="Remove {r.name} from Recent Projects"
                  onclick={() => {
                    projectMenuOpen = false;
                    void ide.removeRecentProject(r.root);
                  }}
                >
                  ×
                </button>
              </div>
            {/each}
          {/if}
        </div>
      {/if}
    </div>

    <!-- Working tree switcher: which worktree of the repository this project is -->
    {#if currentWorktree}
      {@const cw = currentWorktree}
      <button
        bind:this={worktreeBtnEl}
        type="button"
        class="widget-btn wt-btn"
        class:open={worktreeMenuOpen}
        style:--wtc={worktreeColor(worktrees, cw)}
        title={`Working tree ${cw.path}${cw.isMain ? " (main)" : ""}. The repository has ${worktrees.length} working trees; click to switch.`}
        onclick={() => {
          projectMenuOpen = false;
          branchPopupOpen = false;
          if (!worktreeMenuOpen && worktreeBtnEl) {
            worktreeMenuLeft = Math.round(worktreeBtnEl.getBoundingClientRect().left);
          }
          worktreeMenuOpen = !worktreeMenuOpen;
        }}
      >
        <span class="wt-sq" aria-hidden="true"></span>
        <span class="wt-name">{worktreeName(cw.path)}</span>
        <span class="wt-cnt">{worktrees.length}</span>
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
      {#if worktreeMenuOpen}
        <button
          type="button"
          class="menu-backdrop"
          aria-label="Close working tree menu"
          onclick={() => (worktreeMenuOpen = false)}
        ></button>
        <div class="proj-menu wt-menu" role="menu" style:left={`${worktreeMenuLeft}px`}>
          <div class="pm-hdr">Working Trees of This Repository</div>
          {#each worktrees as wt (wt.path)}
            {@const openRoot = openProjectRootFor(openRoots, wt)}
            {@const usable = !wt.bare && !wt.prunable}
            <button
              type="button"
              class="pm-item wt-item"
              class:current={wt.isCurrent}
              role="menuitem"
              disabled={!usable}
              style:--wtc={worktreeColor(worktrees, wt)}
              title={wt.path}
              onclick={() => {
                worktreeMenuOpen = false;
                if (!wt.isCurrent) void ide.openWorktree(wt);
              }}
            >
              <span class="wt-sq" aria-hidden="true"></span>
              <span class="pm-col wt-col">
                <span class="pm-name">{worktreeName(wt.path)}</span>
                <span class="pm-path">
                  {wt.bare ? "bare" : wt.branch || `detached @${wt.head.slice(0, 7)}`}
                </span>
              </span>
              {#each worktreeBadges(wt) as b (b.kind)}
                <span class="wt-pill {b.kind}" title={b.title}>{b.text}</span>
              {/each}
              <span class="wt-open">
                {wt.isCurrent ? "this tab" : openRoot ? "open" : usable ? "open as tab" : ""}
              </span>
            </button>
          {/each}
        </div>
      {/if}
    {/if}

    <!-- Which repository, when the project's sub-projects have their own -->
    <RepoSwitcher variant="toolbar" />

    <!-- Borderless Branch widget -> opens BranchPopup -->
    {#if ide.gitStatus?.isRepo}
      <button
        bind:this={branchBtnEl}
        type="button"
        class="widget-btn branch-btn"
        class:open={branchPopupOpen}
        onclick={() => {
          projectMenuOpen = false;
          if (!branchPopupOpen && branchBtnEl) {
            branchPopupLeft = Math.round(branchBtnEl.getBoundingClientRect().left);
          }
          branchPopupOpen = !branchPopupOpen;
        }}
        title="Git Branches & Actions"
      >
        <Icon name="branch" size={14} />
        <span class="branch-name">{ide.gitStatus.branch || "HEAD"}</span>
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

      {#if branchPopupOpen}
        <BranchPopup left={branchPopupLeft} onClose={() => (branchPopupOpen = false)} />
      {/if}

      {#if gitPlacement === "left"}
        {@render gitIcons()}
      {/if}
    {:else if ide.workspace}
      <div class="git-icons">
        <button
          type="button"
          class="icon-btn"
          disabled={!ide.canNavigateBack}
          onclick={() => void ide.navigateBack()}
          title={keys("Navigate Back (⌘[)")}
        >
          <Icon name="back" size={15} />
        </button>
        <button
          type="button"
          class="icon-btn"
          disabled={!ide.canNavigateForward}
          onclick={() => void ide.navigateForward()}
          title={keys("Navigate Forward (⌘])")}
        >
          <Icon name="forward" size={15} />
        </button>
      </div>
    {/if}
  </div>

  {#if gitPlacement === "center"}
    <div class="center" class:drop-hover={zoneHover === "center"}>
      {#if ide.gitStatus?.isRepo}
        {@render gitIcons()}
      {/if}
    </div>
  {:else if zoneDrag}
    <div class="center-drop" class:drop-hover={zoneHover === "center"} aria-hidden="true"></div>
  {/if}

  <div
    class="right"
    bind:this={rightBarEl}
    use:reorderable={{ bar: "titleRightBar", axis: "x", title: "Title Bar: Right Buttons" }}
  >
    {#if ide.workspace && !ide.activeProject?.remoteHost}
      <div data-rid="run" data-label="Run Configurations" class="run-widget">
        {#if !ide.isProjectTrusted(ide.activeProject?.info.root ?? "")}
          <button
            type="button"
            class="restricted"
            title="Restricted Mode: project binaries and commands don't run until you trust this project. Click to trust."
            onclick={() =>
              void ide.ensureProjectTrusted(
                ide.activeProject?.info.root ?? "",
                "use all features of this project",
              )}
          >
            🛡 Restricted
          </button>
        {/if}
        {#if runPick}
          <select
            class="run-select"
            value={pickValue(runPick)}
            onchange={(e) => {
              const pick = parsePickValue((e.currentTarget as HTMLSelectElement).value);
              if (pick) ide.selectRun(pick);
            }}
            title={runPick.root === runRoot
              ? "Run Configuration"
              : `Run Configuration of ${runGroups.find((g) => g.root === runPick.root)?.name ?? "another project"}`}
          >
            {#if runGroups.length === 1}
              {@render runOptions(runGroups[0].root, runGroups[0].configs)}
            {:else}
              {#each runGroups as g (g.root)}
                <optgroup label={g.name}>
                  {@render runOptions(g.root, g.configs)}
                </optgroup>
              {/each}
            {/if}
          </select>
        {/if}
        {#if runState.selected}
          <button
            type="button"
            class="icon-btn run-btn rerun"
            onclick={() => void ide.runConfiguration()}
            title={`Rerun '${selectedRunName}' (${runShortcutLabel()})`}
            aria-label={`Rerun '${selectedRunName}'`}
          >
            <svg
              viewBox="0 0 16 16"
              width="14"
              height="14"
              fill="none"
              stroke="currentColor"
              stroke-width="1.45"
            >
              <path
                d="M13 8a5 5 0 1 1-1.4-3.5M13 2.75v2.75h-2.75"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
            <span class="run-dot" aria-hidden="true"></span>
          </button>
        {:else}
          <button
            type="button"
            class="icon-btn run-btn"
            onclick={() => void ide.runConfiguration()}
            title={runPick
              ? `Run '${selectedRunName}' (${runShortcutLabel()})`
              : "Add Run Configuration..."}
          >
            <Icon name="run" size={14} />
          </button>
        {/if}
        {#if runState.running.length > 0}
          <button
            type="button"
            class="icon-btn stop-btn"
            onclick={onStopClick}
            title={runState.selected
              ? `Stop '${selectedRunName}'`
              : runState.running.length === 1
                ? `Stop '${runState.running[0].name}'`
                : "Stop..."}
            aria-label="Stop"
          >
            <svg viewBox="0 0 16 16" width="11" height="11" fill="currentColor">
              <rect x="3" y="3" width="10" height="10" rx="1.5" />
            </svg>
            {#if !runState.selected && runState.running.length > 1}
              <span class="stop-count">{runState.running.length}</span>
            {/if}
          </button>
        {/if}
        <button
          type="button"
          class="icon-btn"
          onclick={() => (ide.runConfigModalOpen = true)}
          title="Edit Run Configurations..."
        >
          <Icon name="run-configs" size={14} />
        </button>
        <span class="tb-sep" aria-hidden="true"></span>
      </div>
    {/if}
    <button
      data-rid="notifications"
      type="button"
      class="icon-btn notif-btn"
      class:active={ide.notificationsDrawerOpen}
      onclick={() => ide.toggleNotificationsDrawer()}
      title="Notifications"
    >
      <Icon name="notifications" size={14} />
      {#if ide.unreadNotificationCount > 0}
        <span class="notif-dot" class:err={ide.hasUnreadError}></span>
      {/if}
    </button>
    <button
      data-rid="settings"
      type="button"
      class="icon-btn"
      class:active={ide.settingsOpen}
      onclick={() => ide.openSettings()}
      title="Settings (Cmd+,)"
    >
      <Icon name="settings" size={15} />
    </button>
  </div>
</header>

{#if recentCtx}
  <ContextMenu
    x={recentCtx.x}
    y={recentCtx.y}
    items={recentCtx.items}
    onClose={() => (recentCtx = null)}
  />
{/if}

{#snippet gitIcons()}
  <div
    class="git-icons"
    bind:this={gitBarEl}
    use:reorderable={{
      bar: "titleGitBar",
      axis: "x",
      title: "Title Bar: Git Buttons",
      menuExtra: placementMenu,
      dropZone: ide.settings.toolbarCustomize ? gitDropZone : undefined,
    }}
  >
    <button
      data-rid="back"
      type="button"
      class="icon-btn"
      disabled={!ide.canNavigateBack}
      onclick={() => void ide.navigateBack()}
      title={keys("Navigate Back (⌘[)")}
    >
      <Icon name="back" size={15} />
    </button>
    <button
      data-rid="forward"
      type="button"
      class="icon-btn"
      disabled={!ide.canNavigateForward}
      onclick={() => void ide.navigateForward()}
      title={keys("Navigate Forward (⌘])")}
    >
      <Icon name="forward" size={15} />
    </button>
    <span data-rid="sep" class="tb-sep" aria-hidden="true"></span>
    <button
      data-rid="commit"
      type="button"
      class="icon-btn"
      onclick={() => {
        ide.sidebarTool = "git";
        ide.sidebarVisible = true;
        void ide.refreshGit();
      }}
      title={keys("Commit... (⌘K)")}
    >
      <Icon name="commit" size={15} />
    </button>
    <button
      data-rid="fetch"
      type="button"
      class="icon-btn"
      disabled={ide.gitBusy}
      onclick={() => void ide.fetchRepo()}
      title="Fetch All Remotes (download remote changes without modifying local branch)"
    >
      <Icon name="fetch" size={15} />
    </button>
    <button
      data-rid="update"
      type="button"
      class="icon-btn"
      disabled={ide.gitBusy}
      onclick={() => void ide.updateBranch("")}
      title={`Update Project — Fetch + ${strategyLabel(ide.settings.gitUpdateStrategy)} (${keys("⌘T")})`}
    >
      <Icon name="pull" size={15} />
    </button>
    <button
      data-rid="push"
      type="button"
      class="icon-btn"
      disabled={ide.gitBusy}
      onclick={() => void ide.openPushDialog()}
      title={keys("Push Commits... (⇧⌘K)")}
    >
      <Icon name="push" size={15} />
    </button>
  </div>
{/snippet}

{#snippet runOptions(root: string, configs: { id: string; name: string }[])}
  {#each configs as c (c.id)}
    {@const value = pickValue({ root, id: c.id })}
    <option {value}>{runningPicks.has(value) ? `● ${c.name}` : c.name}</option>
  {/each}
{/snippet}

<style>
  .titlebar {
    height: var(--titlebar-h);
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 12px;
    align-items: center;
    padding: 0 10px 0 10px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-subtle);
    --wails-draggable: drag;
    flex-shrink: 0;
  }

  /* Git buttons in the middle: the two sides share what is left, so the middle is the
     middle of the window. */
  .titlebar.centered {
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
  }

  /* While a Git button is dragged the release must reach the page, not start a window drag. */
  .titlebar.zone-dragging {
    --wails-draggable: no-drag;
    position: relative;
  }

  .center {
    display: flex;
    align-items: center;
    justify-content: center;
    min-width: 0;
    border-radius: var(--radius-sm);
  }

  /* Where the Git buttons would go, shown while one of them is dragged. */
  .center-drop {
    position: absolute;
    left: calc(50% - 110px);
    width: 220px;
    top: 5px;
    bottom: 5px;
    border: 1px dashed var(--border-strong);
    border-radius: var(--radius-sm);
    pointer-events: none;
  }

  .drop-hover {
    outline: 1px dashed var(--accent-fill);
    outline-offset: 2px;
  }

  .center-drop.drop-hover {
    outline: none;
    border-color: var(--accent-fill);
    background: var(--bg-hover);
  }

  .left,
  .right {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }

  .right {
    justify-content: flex-end;
  }

  .proj-menu-wrap {
    --wails-draggable: no-drag;
    position: relative;
    display: inline-flex;
    align-items: center;
  }

  .widget-btn {
    --wails-draggable: no-drag;
    height: 26px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    border-radius: 5px;
    background: transparent;
    color: var(--text-primary);
    font-size: 12.5px;
    font-weight: 500;
    transition: background 0.1s;
    flex-shrink: 0;
  }

  .widget-btn:hover,
  .widget-btn.open {
    background: color-mix(in srgb, var(--text-primary) 7%, transparent);
  }

  .avatar {
    width: 18px;
    height: 18px;
    border-radius: 4px;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.02em;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .avatar.sm {
    width: 17px;
    height: 17px;
    font-size: 9px;
  }

  .ssh-pill {
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 600;
    padding: 0 5px;
    height: 16px;
    line-height: 16px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--green) 18%, transparent);
    border: 1px solid color-mix(in srgb, var(--green) 42%, transparent);
    color: var(--green);
    flex-shrink: 0;
  }

  .proj-name {
    max-width: 150px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chev {
    color: var(--text-muted);
    flex-shrink: 0;
  }

  /* Working tree chip: the tree's own color, so two trees of one repo never look alike. */
  .wt-btn {
    color: var(--wtc);
    border: 1px solid color-mix(in srgb, var(--wtc) 55%, transparent);
    background: color-mix(in srgb, var(--wtc) 9%, transparent);
    font-family: var(--font-mono);
    font-size: 11.5px;
    max-width: 220px;
    height: 22px;
  }
  .wt-sq {
    width: 9px;
    height: 9px;
    border-radius: 2px;
    background: var(--wtc);
    flex-shrink: 0;
  }
  .wt-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .wt-cnt {
    font-size: 10px;
    opacity: 0.7;
  }
  .wt-menu {
    max-width: 460px;
    min-width: 340px;
  }
  .wt-item:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .wt-col {
    flex: 1;
  }
  .wt-pill {
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 600;
    line-height: 14px;
    padding: 0 4px;
    border-radius: 7px;
    white-space: nowrap;
    flex-shrink: 0;
  }
  .wt-pill.new {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 16%, transparent);
  }
  .wt-pill.changes {
    color: var(--orange);
    background: color-mix(in srgb, var(--orange) 16%, transparent);
  }
  .wt-pill.state {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 16%, transparent);
  }
  .wt-pill.locked,
  .wt-pill.missing,
  .wt-pill.here {
    color: var(--text-muted);
    background: var(--bg-active);
    font-weight: 400;
  }
  .wt-pill.here {
    display: none;
  }
  .wt-open {
    font-size: 10.5px;
    color: var(--text-muted);
    min-width: 62px;
    text-align: right;
    flex-shrink: 0;
  }

  .branch-btn {
    color: var(--text-secondary);
    font-weight: 400;
    max-width: 190px;
  }

  .branch-btn:hover {
    color: var(--text-primary);
  }

  .branch-name {
    font-size: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ab {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
  }

  .ab.out {
    color: #4ec97d;
    font-weight: 600;
  }

  .ab.in {
    color: #5b9bf8;
    font-weight: 600;
  }

  .ab-diverged {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0 5px;
    height: 17px;
    border-radius: 3px;
    background: rgba(229, 192, 123, 0.11);
    border: 1px solid rgba(229, 192, 123, 0.38);
  }

  .git-icons {
    --wails-draggable: no-drag;
    display: inline-flex;
    align-items: center;
    gap: 1px;
    margin-left: 2px;
  }

  .run-widget {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    --wails-draggable: no-drag;
  }

  .run-select {
    --wails-draggable: no-drag;
    max-width: 160px;
    height: 22px;
    padding: 0 6px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-secondary);
    font-size: 12px;
  }

  .run-btn {
    color: var(--green) !important;
  }

  .run-btn.rerun {
    position: relative;
  }

  .run-dot {
    position: absolute;
    right: 2px;
    bottom: 2px;
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--green);
    box-shadow: 0 0 0 1.5px var(--bg-elevated);
  }

  .stop-btn {
    position: relative;
    color: var(--red) !important;
  }

  .stop-count {
    position: absolute;
    right: 0;
    bottom: 0;
    font-size: 9px;
    line-height: 1;
    font-weight: 600;
    color: var(--red);
  }

  .restricted {
    --wails-draggable: no-drag;
    height: 22px;
    padding: 0 8px;
    border-radius: 11px;
    border: 1px solid color-mix(in srgb, var(--yellow) 45%, transparent);
    background: color-mix(in srgb, var(--yellow) 12%, transparent);
    color: var(--yellow);
    font-size: 11px;
    cursor: var(--cursor-action);
  }

  .icon-btn {
    --wails-draggable: no-drag;
    width: 24px;
    height: 24px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: 4px;
    color: var(--text-muted);
    transition:
      background 0.1s,
      color 0.1s;
  }

  .icon-btn:hover:not(:disabled) {
    background: color-mix(in srgb, var(--text-primary) 7%, transparent);
    color: var(--text-primary);
  }

  .icon-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .icon-btn.active {
    color: var(--text-primary);
    background: color-mix(in srgb, var(--text-primary) 9%, transparent);
  }

  .menu-backdrop {
    position: fixed;
    inset: 0;
    z-index: 140;
    cursor: default;
  }

  .proj-menu {
    position: fixed;
    top: 36px;
    left: 76px;
    min-width: 260px;
    max-width: 360px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 16px 40px var(--shadow-color);
    padding: 4px;
    display: flex;
    flex-direction: column;
    z-index: 150;
  }

  .pm-hdr {
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-muted);
    padding: 5px 8px 3px;
  }

  .pm-sep {
    height: 1px;
    margin: 4px 2px;
    background: var(--border-subtle);
  }

  .pm-item {
    width: 100%;
    padding: 5px 8px;
    border-radius: 4px;
    display: flex;
    align-items: center;
    gap: 8px;
    text-align: left;
    font-size: 12px;
    color: var(--text-primary);
  }

  .pm-item:hover {
    background: var(--accent-fill);
    color: var(--on-accent);
  }

  .pm-item:hover .pm-branch,
  .pm-item:hover .pm-path,
  .pm-item:hover kbd {
    color: color-mix(in srgb, var(--on-accent) 78%, transparent);
  }

  .pm-item.primary {
    justify-content: space-between;
    font-weight: 500;
  }

  .pm-item.current {
    background: color-mix(in srgb, var(--text-primary) 6%, transparent);
  }

  .pm-recent {
    position: relative;
  }

  .pm-recent .pm-item {
    padding-right: 28px;
  }

  .pm-remove {
    position: absolute;
    top: 50%;
    right: 6px;
    transform: translateY(-50%);
    width: 18px;
    height: 18px;
    display: none;
    align-items: center;
    justify-content: center;
    border-radius: 4px;
    font-size: 14px;
    line-height: 1;
    color: color-mix(in srgb, var(--on-accent) 78%, transparent);
  }

  .pm-recent:hover .pm-remove,
  .pm-remove:focus-visible {
    display: flex;
  }

  .pm-remove:hover {
    color: var(--on-accent);
    background: color-mix(in srgb, var(--on-accent) 18%, transparent);
  }

  .pm-recent:hover .pm-item {
    background: var(--accent-fill);
    color: var(--on-accent);
  }

  .pm-recent:hover .pm-item .pm-path {
    color: color-mix(in srgb, var(--on-accent) 78%, transparent);
  }

  .pm-col {
    min-width: 0;
    display: flex;
    flex-direction: column;
  }

  .pm-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pm-branch {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .notif-btn {
    position: relative;
  }

  .notif-dot {
    position: absolute;
    top: 4px;
    right: 4px;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--accent-fill);
    box-shadow: 0 0 0 1.5px var(--bg-elevated);
  }

  .notif-dot.err {
    background: var(--red);
  }

  .tb-sep {
    width: 1px;
    height: 14px;
    background: var(--bg-active);
    margin: 0 2px;
  }

  .pm-path {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pm-item kbd {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }
</style>
