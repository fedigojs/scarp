<script lang="ts">
  import { ide, type ProjectSession } from "../state/ide.svelte";
  import { projectAvatar } from "../ui/projectAvatar";
  import { worktreeColor, worktreeName } from "../git/worktreeView";

  /** Which working tree of its repository a project is, when the repository has several. */
  function treeOf(project: ProjectSession) {
    const list = project.gitWorktrees;
    if (project.remoteHost || list.length < 2) return null;
    const wt = list.find((w) => w.isCurrent);
    if (!wt) return null;
    const main = list.find((w) => w.isMain);
    return {
      color: worktreeColor(list, wt),
      isMain: wt.isMain,
      mainName: main ? worktreeName(main.path) : "",
      branch: wt.branch,
    };
  }

  function tabTitle(project: ProjectSession): string {
    const activeFile = project.tabs.find((t) => t.id === project.activeTabId);
    if (activeFile) {
      return `${project.info.name} – ${activeFile.name}`;
    }
    return project.info.name;
  }
</script>

{#if ide.projects.length > 1}
  <!-- With a single project the bar only repeats the title bar; it appears once a second project opens. -->
  <div class="project-bar" role="tablist" aria-label="Open Projects">
    <div class="project-tabs">
      {#each ide.projects as project, idx (project.info.root)}
        {@const active = project.info.root === ide.activeProjectRoot}
        {@const dirty = ide.hasDirtyTabs(project.info.root)}
        {@const av = projectAvatar(project.info.name)}
        {@const tree = treeOf(project)}
        {@const prevActive = idx > 0 && ide.projects[idx - 1]?.info.root === ide.activeProjectRoot}
        {#if idx > 0 && !active && !prevActive}
          <span class="tab-sep" aria-hidden="true"></span>
        {/if}

        <div
          class="project-tab"
          class:active
          class:worktree={!!tree}
          style:--pc={av.fg}
          style:--wtc={tree?.color}
          role="tab"
          aria-selected={active}
          tabindex="0"
          title={tree
            ? `${project.info.root}\n${tree.isMain ? "Main working tree" : `Worktree of ${tree.mainName}`}${tree.branch ? ` · ${tree.branch}` : ""}`
            : project.info.root}
          onclick={() => void ide.switchProject(project.info.root)}
          onauxclick={(e) => {
            if (e.button === 1) {
              e.preventDefault();
              void ide.closeProject(project.info.root);
            }
          }}
          onkeydown={(e) => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              void ide.switchProject(project.info.root);
            }
          }}
        >
          <button
            type="button"
            class="close-btn"
            title="Close Project Tab (Cmd+Shift+W)"
            onclick={(e) => {
              e.stopPropagation();
              void ide.closeProject(project.info.root);
            }}
          >
            ×
          </button>

          <span class="tab-center">
            <span class="avatar" style:background={av.bg} style:color={av.fg} aria-hidden="true">
              {av.initials}
            </span>
            {#if project.remoteHost}
              <span
                class="ssh-badge"
                title={`SSH Remote Project (${project.remoteHost}:${project.remoteRoot})`}
              >
                SSH:{project.remoteHost}
              </span>
            {/if}
            {#if tree}
              <span class="wt-sq" aria-hidden="true"></span>
            {/if}
            <span class="title">{tabTitle(project)}</span>
            {#if dirty}
              <span class="dirty-dot" title="Unsaved files"></span>
            {/if}
          </span>

          <span class="right-balance" aria-hidden="true"></span>
        </div>
      {/each}
    </div>

    <button
      type="button"
      class="add-btn"
      title="Open Project in New Tab (Cmd+O)"
      onclick={() => void ide.openFolderDialog()}
    >
      +
    </button>
  </div>
{/if}

<style>
  /* Native macOS window-tab strip */
  .project-bar {
    height: 33px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-strong);
    display: flex;
    align-items: center;
    padding: 0 7px;
    gap: 5px;
    flex-shrink: 0;
  }

  .project-tabs {
    display: flex;
    align-items: center;
    flex: 1;
    min-width: 0;
    height: 100%;
    overflow-x: auto;
    scrollbar-width: none;
    gap: 3px;
  }

  .project-tabs::-webkit-scrollbar {
    display: none;
  }

  /* A worktree tab carries its tree's color (same as the title bar chip and the log labels). */
  .project-tab.worktree {
    box-shadow: inset 0 -2px 0 color-mix(in srgb, var(--wtc) 80%, transparent);
  }
  .wt-sq {
    width: 8px;
    height: 8px;
    border-radius: 2px;
    background: var(--wtc);
    flex-shrink: 0;
  }

  .tab-sep {
    width: 1px;
    height: 14px;
    background: var(--bg-active);
    flex-shrink: 0;
  }

  .project-tab {
    flex: 1 1 0;
    min-width: 130px;
    height: 25px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 8px;
    border-radius: 6px;
    border: 1px solid transparent;
    color: var(--text-secondary);
    font-size: 12.5px;
    cursor: pointer;
    transition:
      background 0.1s,
      color 0.1s,
      border-color 0.1s;
  }

  .project-tab:hover:not(.active) {
    background: color-mix(in srgb, var(--text-primary) 5%, transparent);
    color: var(--text-primary);
  }

  /* The open project stands out in its own color (the badge color): a tinted
     fill, a colored border and a colored bold title. Inactive tabs are muted.
     The title mixes in the theme's text color so it stays readable in light themes. */
  .project-tab {
    color: var(--text-muted);
  }

  .project-tab.active {
    background: color-mix(in srgb, var(--pc) 16%, transparent);
    border-color: color-mix(in srgb, var(--pc) 50%, transparent);
    color: color-mix(in srgb, var(--pc) 55%, var(--text-primary));
  }

  .project-tab.active .title {
    font-weight: 600;
  }

  .avatar {
    width: 16px;
    height: 16px;
    border-radius: 4px;
    font-size: 8.5px;
    font-weight: 700;
    letter-spacing: 0.02em;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .project-tab:not(.active) .avatar {
    filter: grayscale(0.7);
    opacity: 0.55;
  }

  .tab-center {
    flex: 1;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 0 6px;
  }

  .title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
  }

  .dirty-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--dirty);
    flex-shrink: 0;
  }

  .close-btn,
  .right-balance {
    width: 16px;
    height: 16px;
    flex-shrink: 0;
  }

  .close-btn {
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 13px;
    color: var(--text-muted);
    opacity: 0;
    transition:
      opacity 0.1s,
      background 0.1s,
      color 0.1s;
  }

  .project-tab:hover .close-btn,
  .project-tab.active .close-btn {
    opacity: 0.75;
  }

  .close-btn:hover {
    opacity: 1 !important;
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
    color: var(--text-primary);
  }

  .add-btn {
    width: 24px;
    height: 22px;
    border-radius: 5px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 15px;
    flex-shrink: 0;
    transition:
      background 0.1s,
      color 0.1s;
  }

  .add-btn:hover {
    background: color-mix(in srgb, var(--text-primary) 7%, transparent);
    color: var(--text-primary);
  }

  .ssh-badge {
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 600;
    padding: 0 5px;
    height: 15px;
    line-height: 15px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--green) 18%, transparent);
    border: 1px solid color-mix(in srgb, var(--green) 42%, transparent);
    color: var(--green);
    flex-shrink: 0;
  }
</style>
