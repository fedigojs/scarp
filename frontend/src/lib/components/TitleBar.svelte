<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import BranchPopup from "./BranchPopup.svelte";
  import ScarpLogo from "./ScarpLogo.svelte";
  import { reorderable } from "../actions/reorderable.svelte";

  const AVATAR_PALETTE = [
    { bg: "#20523c", fg: "#7de0a8" },
    { bg: "#213f6e", fg: "#8cb8ff" },
    { bg: "#493163", fg: "#caa6fa" },
    { bg: "#574023", fg: "#edc079" },
    { bg: "#1e4b52", fg: "#7cd8e6" },
    { bg: "#5c2a31", fg: "#f2969f" },
  ];

  function projectAvatar(name: string) {
    let hash = 0;
    for (let i = 0; i < name.length; i++) {
      hash = (hash * 31 + name.charCodeAt(i)) | 0;
    }
    const palette = AVATAR_PALETTE[Math.abs(hash) % AVATAR_PALETTE.length];
    const parts = name.split(/[-_\s.]+/).filter(Boolean);
    let initials = name.slice(0, 2);
    if (parts.length >= 2) {
      initials = parts[0][0] + parts[1][0];
    }
    return { initials: initials.toUpperCase(), ...palette };
  }

  const isMac =
    typeof navigator !== "undefined" &&
    /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);

  let projectMenuOpen = $state(false);
  let branchPopupOpen = $state(false);
  let branchBtnEl: HTMLButtonElement | undefined = $state();
  let branchPopupLeft = $state(180);
  let activeAvatar = $derived(ide.workspace ? projectAvatar(ide.workspace.name) : null);
</script>

<header class="titlebar" class:is-mac={isMac}>
  <div class="left">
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
            <kbd>⌘O</kbd>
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
              <button
                type="button"
                class="pm-item"
                role="menuitem"
                onclick={() => {
                  projectMenuOpen = false;
                  void ide.openFolder(r.root);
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
            {/each}
          {/if}
        </div>
      {/if}
    </div>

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
        <svg
          viewBox="0 0 16 16"
          width="13"
          height="13"
          fill="none"
          stroke="currentColor"
          stroke-width="1.4"
        >
          <circle cx="4.5" cy="3.5" r="1.6" />
          <circle cx="4.5" cy="12.5" r="1.6" />
          <circle cx="11.5" cy="6.5" r="1.6" />
          <path d="M4.5 5.1v5.8M4.5 5.5c0 2 7 0 7 2.5" />
        </svg>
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

      <div class="git-icons" use:reorderable={{ bar: "titleGitBar", axis: "x" }}>
        <button
          data-rid="back"
          type="button"
          class="icon-btn"
          disabled={!ide.canNavigateBack}
          onclick={() => void ide.navigateBack()}
          title="Navigate Back (⌘[)"
        >
          <svg
            viewBox="0 0 16 16"
            width="14"
            height="14"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
          >
            <path d="M10.5 3.5 6 8l4.5 4.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <button
          data-rid="forward"
          type="button"
          class="icon-btn"
          disabled={!ide.canNavigateForward}
          onclick={() => void ide.navigateForward()}
          title="Navigate Forward (⌘])"
        >
          <svg
            viewBox="0 0 16 16"
            width="14"
            height="14"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
          >
            <path d="M5.5 3.5 10 8l-4.5 4.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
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
          title="Commit... (⌘K)"
        >
          <svg
            viewBox="0 0 16 16"
            width="14"
            height="14"
            fill="none"
            stroke="currentColor"
            stroke-width="1.45"
          >
            <circle cx="8" cy="8" r="2.75" />
            <path d="M1.5 8h3.75M10.75 8h3.75" stroke-linecap="round" />
          </svg>
        </button>
        <button
          data-rid="fetch"
          type="button"
          class="icon-btn"
          disabled={ide.gitBusy}
          onclick={() => void ide.fetchRepo()}
          title="Fetch All Remotes (download remote changes without modifying local branch)"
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
              d="M13 8a5 5 0 1 1-1.35-3.42M13 3v2.7h-2.7"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </button>
        <button
          data-rid="update"
          type="button"
          class="icon-btn"
          disabled={ide.gitBusy}
          onclick={() => void ide.updateBranch("")}
          title={`Update Project — Fetch + ${ide.settings.gitUpdateStrategy === "merge" ? "Merge" : "Rebase"} (⌘T)`}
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
              d="M8 2.5v9M4.75 8.5 8 11.75 11.25 8.5M3 13.5h10"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </button>
        <button
          data-rid="push"
          type="button"
          class="icon-btn"
          disabled={ide.gitBusy}
          onclick={() => void ide.openPushDialog()}
          title="Push Commits... (⇧⌘K)"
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
              d="M8 12.5v-9M4.75 6.5 8 3.25 11.25 6.5M3 13.5h10"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </button>
      </div>
    {:else if ide.workspace}
      <div class="git-icons">
        <button
          type="button"
          class="icon-btn"
          disabled={!ide.canNavigateBack}
          onclick={() => void ide.navigateBack()}
          title="Navigate Back (⌘[)"
        >
          <svg
            viewBox="0 0 16 16"
            width="14"
            height="14"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
          >
            <path d="M10.5 3.5 6 8l4.5 4.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <button
          type="button"
          class="icon-btn"
          disabled={!ide.canNavigateForward}
          onclick={() => void ide.navigateForward()}
          title="Navigate Forward (⌘])"
        >
          <svg
            viewBox="0 0 16 16"
            width="14"
            height="14"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
          >
            <path d="M5.5 3.5 10 8l-4.5 4.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
      </div>
    {/if}
  </div>

  <div class="center">
    <button
      type="button"
      class="search-trigger"
      disabled={!ide.workspace}
      onclick={() => ide.openQuickOpen()}
      title="Quick Open File (Cmd+P)"
    >
      <svg
        viewBox="0 0 16 16"
        width="12"
        height="12"
        fill="none"
        stroke="currentColor"
        stroke-width="1.5"
      >
        <circle cx="7" cy="7" r="4.5" />
        <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
      </svg>
      <span class="search-label">
        {ide.workspace ? `${ide.workspace.name} — Jump to file...` : "Open a project..."}
      </span>
      <kbd>⌘P</kbd>
    </button>
  </div>

  <div class="right" use:reorderable={{ bar: "titleRightBar", axis: "x" }}>
    {#if ide.workspace && !ide.activeProject?.remoteHost}
      <div data-rid="run" class="run-widget">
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
        {#if ide.runConfigs.length > 0}
          <select
            class="run-select"
            value={ide.selectedRunConfigId}
            onchange={(e) =>
              (ide.selectedRunConfigId = (e.currentTarget as HTMLSelectElement).value)}
            title="Run Configuration"
          >
            {#each ide.runConfigs as c (c.id)}
              <option value={c.id}>{c.name}</option>
            {/each}
          </select>
        {/if}
        <button
          type="button"
          class="icon-btn run-btn"
          onclick={() => void ide.runConfiguration()}
          title={ide.runConfigs.length > 0 ? "Run (⌃R)" : "Add Run Configuration..."}
        >
          <svg viewBox="0 0 16 16" width="13" height="13" fill="currentColor">
            <path
              d="M4.5 2.8v10.4a.6.6 0 0 0 .92.5l8.1-5.2a.6.6 0 0 0 0-1L5.42 2.3a.6.6 0 0 0-.92.5Z"
            />
          </svg>
        </button>
        <button
          type="button"
          class="icon-btn"
          onclick={() => (ide.runConfigModalOpen = true)}
          title="Edit Run Configurations..."
        >
          <svg
            viewBox="0 0 16 16"
            width="13"
            height="13"
            fill="none"
            stroke="currentColor"
            stroke-width="1.4"
          >
            <path d="M3 4h10M3 8h6M3 12h8" stroke-linecap="round" />
          </svg>
        </button>
        <span class="tb-sep" aria-hidden="true"></span>
      </div>
    {/if}
    <button
      data-rid="sidebar"
      type="button"
      class="icon-btn"
      class:active={ide.sidebarVisible}
      onclick={() => (ide.sidebarVisible = !ide.sidebarVisible)}
      title="Toggle Sidebar (Cmd+B)"
    >
      <svg
        viewBox="0 0 16 16"
        width="13"
        height="13"
        fill="none"
        stroke="currentColor"
        stroke-width="1.4"
      >
        <rect x="1.75" y="2.5" width="12.5" height="11" rx="1" />
        <line x1="5.75" y1="2.5" x2="5.75" y2="13.5" />
      </svg>
    </button>
    <button
      data-rid="bottom"
      type="button"
      class="icon-btn"
      class:active={ide.bottomVisible}
      onclick={() => (ide.bottomVisible = !ide.bottomVisible)}
      title="Toggle Bottom Panel (Cmd+J)"
    >
      <svg
        viewBox="0 0 16 16"
        width="13"
        height="13"
        fill="none"
        stroke="currentColor"
        stroke-width="1.4"
      >
        <rect x="1.75" y="2.5" width="12.5" height="11" rx="1" />
        <line x1="1.75" y1="9.75" x2="14.25" y2="9.75" />
      </svg>
    </button>
    <button
      data-rid="notifications"
      type="button"
      class="icon-btn notif-btn"
      class:active={ide.notificationsDrawerOpen}
      onclick={() => ide.toggleNotificationsDrawer()}
      title="Notifications"
    >
      <svg
        viewBox="0 0 16 16"
        width="13"
        height="13"
        fill="none"
        stroke="currentColor"
        stroke-width="1.35"
      >
        <path
          d="M8 2.2a3.6 3.6 0 0 0-3.6 3.6v2.3c0 .8-.3 1.5-.9 2.1l-.3.3h9.6l-.3-.3c-.6-.6-.9-1.3-.9-2.1V5.8A3.6 3.6 0 0 0 8 2.2Z"
          stroke-linejoin="round"
        />
        <path d="M6.4 12.2a1.7 1.7 0 0 0 3.2 0" stroke-linecap="round" />
      </svg>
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
      <svg
        viewBox="0 0 24 24"
        width="14"
        height="14"
        fill="none"
        stroke="currentColor"
        stroke-width="1.9"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path
          d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2Z"
        />
        <circle cx="12" cy="12" r="3" />
      </svg>
    </button>
  </div>
</header>

<style>
  .titlebar {
    height: var(--titlebar-h);
    display: grid;
    grid-template-columns: 1fr minmax(180px, 340px) 1fr;
    align-items: center;
    padding: 0 10px 0 10px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-subtle);
    --wails-draggable: drag;
    flex-shrink: 0;
  }

  .titlebar.is-mac {
    padding-left: 76px;
  }

  .left,
  .center,
  .right {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }

  .center {
    justify-content: center;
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

  .search-trigger {
    --wails-draggable: no-drag;
    width: 100%;
    height: 22px;
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 0 8px;
    border-radius: 5px;
    background: color-mix(in srgb, var(--bg-editor) 65%, transparent);
    border: 1px solid var(--border-strong);
    color: var(--text-muted);
    font-size: 11.5px;
  }

  .search-trigger:not(:disabled):hover {
    border-color: var(--border-strong);
    color: var(--text-secondary);
  }

  .search-trigger:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .search-label {
    flex: 1;
    text-align: left;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .search-trigger kbd {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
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

  .restricted {
    --wails-draggable: no-drag;
    height: 22px;
    padding: 0 8px;
    border-radius: 11px;
    border: 1px solid color-mix(in srgb, var(--yellow) 45%, transparent);
    background: color-mix(in srgb, var(--yellow) 12%, transparent);
    color: var(--yellow);
    font-size: 11px;
    cursor: pointer;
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
