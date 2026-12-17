<script lang="ts">
  import { ide, type ProjectSession } from "../state/ide.svelte";
  import { projectAvatar } from "../ui/projectAvatar";
  import { worktreeColor, worktreeName } from "../git/worktreeView";
  import { sortableTabs } from "../actions/sortableTabs";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import { busyTooltip } from "../state/projectActivity";

  let tabCtx = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);
  let projects = $derived(ide.orderedProjects);
  // Elapsed times in the tooltip are read when the pointer comes in (no ticking timer).
  let hoverNow = $state(Date.now());

  function openTabMenu(e: MouseEvent, root: string) {
    e.preventDefault();
    const pinned = ide.isProjectPinned(root);
    const others = projects.filter((p) => p.info.root !== root);
    tabCtx = {
      x: e.clientX,
      y: e.clientY,
      items: [
        {
          label: pinned ? "Unpin Project" : "Pin Project",
          action: () => ide.togglePinProject(root),
        },
        { divider: true },
        {
          label: "Close Project",
          shortcut: pinned ? undefined : "⌘⇧W",
          action: () => void ide.closeProject(root),
        },
        {
          label: "Close Other Projects",
          disabled: !others.some((p) => !ide.isProjectPinned(p.info.root)),
          action: () => void ide.closeUnpinnedProjects(root),
        },
        {
          label: "Close Unpinned Projects",
          disabled: !projects.some((p) => !ide.isProjectPinned(p.info.root)),
          action: () => void ide.closeUnpinnedProjects(),
        },
      ],
    };
  }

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
    <div
      class="project-tabs"
      use:sortableTabs={{
        isPinned: (root) => ide.isProjectPinned(root),
        onMove: (root, slot) => ide.moveProjectTab(root, slot),
      }}
    >
      {#each projects as project, idx (project.info.root)}
        {@const active = project.info.root === ide.activeProjectRoot}
        {@const dirty = ide.hasDirtyTabs(project.info.root)}
        {@const av = projectAvatar(project.info.name)}
        {@const tree = treeOf(project)}
        {@const pinned = ide.isProjectPinned(project.info.root)}
        {@const busy = ide.projectBusy(project.info.root)}
        {@const mark = active ? null : (ide.projectMarks[project.info.root] ?? null)}
        {@const activity = busyTooltip(busy, mark, hoverNow)}
        {@const prevActive = idx > 0 && projects[idx - 1]?.info.root === ide.activeProjectRoot}
        {#if idx > 0 && !active && !prevActive}
          <span class="tab-sep" aria-hidden="true"></span>
        {/if}

        <div
          class="project-tab"
          class:active
          class:worktree={!!tree}
          class:pinned
          data-sort-id={project.info.root}
          style:--pc={av.fg}
          style:--wtc={tree?.color}
          role="tab"
          aria-selected={active}
          tabindex="0"
          title={(tree
            ? `${project.info.root}\n${tree.isMain ? "Main working tree" : `Worktree of ${tree.mainName}`}${tree.branch ? ` · ${tree.branch}` : ""}`
            : project.info.root) + (activity.length ? `\n\n${activity.join("\n")}` : "")}
          onmouseenter={() => (hoverNow = Date.now())}
          onclick={() => void ide.switchProject(project.info.root)}
          oncontextmenu={(e) => openTabMenu(e, project.info.root)}
          onauxclick={(e) => {
            // Middle click closes, except a pinned project (closed only from its menu).
            if (e.button === 1) {
              e.preventDefault();
              if (!pinned) void ide.closeProject(project.info.root);
            }
          }}
          onkeydown={(e) => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              void ide.switchProject(project.info.root);
            }
          }}
        >
          {#if pinned}
            <button
              type="button"
              class="pin-btn"
              title="Unpin Project"
              onclick={(e) => {
                e.stopPropagation();
                ide.togglePinProject(project.info.root);
              }}
            >
              <svg
                viewBox="0 0 16 16"
                width="11"
                height="11"
                fill="currentColor"
                aria-hidden="true"
              >
                <path
                  d="M9.8 1.6a.6.6 0 0 1 .85 0l3.75 3.75a.6.6 0 0 1 0 .85l-.5.5a1.6 1.6 0 0 1-1.6.4l-2 2.3.3 2.4a.6.6 0 0 1-.17.5l-.6.6a.6.6 0 0 1-.85 0L6.5 10.4l-3.4 3.4a.5.5 0 0 1-.7-.7l3.4-3.4-2.5-2.5a.6.6 0 0 1 0-.85l.6-.6a.6.6 0 0 1 .5-.17l2.4.3 2.3-2a1.6 1.6 0 0 1 .4-1.6l.5-.5Z"
                />
              </svg>
            </button>
          {:else}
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
          {/if}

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
            {#if busy.runs.length > 0}
              <span class="act-run" aria-label="Run configuration running">
                <span class="act-dot"></span>{#if busy.runs.length > 1}<span class="act-n">
                    {busy.runs.length}
                  </span>{/if}
              </span>
            {/if}
            {#if busy.commands.length > 0}
              <svg
                class="act-term"
                viewBox="0 0 16 16"
                width="12"
                height="12"
                fill="none"
                stroke="currentColor"
                stroke-width="1.5"
                aria-label="Command running in a terminal"
              >
                <path
                  d="M3 4.5 6.5 8 3 11.5M8 11.5h5"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
            {/if}
            {#if mark}
              <span class="act-mark" class:failed={!mark.ok}>{mark.ok ? "✓" : "✗"}</span>
            {/if}
            {#if dirty}
              <span class="dirty-dot" title="Unsaved files"></span>
            {/if}
          </span>
          {#if busy.progress}
            <span
              class="act-progress"
              class:error={busy.progress.state === 2}
              class:paused={busy.progress.state === 4}
              class:indeterminate={busy.progress.value === null}
              style:--p={`${busy.progress.value ?? 100}%`}
              aria-hidden="true"
            ></span>
          {/if}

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

{#if tabCtx}
  <ContextMenu x={tabCtx.x} y={tabCtx.y} items={tabCtx.items} onClose={() => (tabCtx = null)} />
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
    cursor: var(--cursor-action);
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

  .act-run {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
  }
  .act-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--green);
  }
  .act-n {
    font-size: 10px;
    font-weight: 600;
    color: var(--green);
  }
  .act-term {
    flex-shrink: 0;
    color: var(--text-muted);
  }
  .act-mark {
    flex-shrink: 0;
    font-size: 11px;
    font-weight: 700;
    color: var(--green);
  }
  .act-mark.failed {
    color: var(--red);
  }
  .act-progress {
    position: absolute;
    left: 6px;
    right: 6px;
    bottom: 1px;
    height: 2px;
    border-radius: 1px;
    pointer-events: none;
    background: linear-gradient(
      to right,
      var(--accent) var(--p),
      color-mix(in srgb, var(--text-muted) 25%, transparent) var(--p)
    );
  }
  .act-progress.error {
    background: linear-gradient(
      to right,
      var(--red) var(--p),
      color-mix(in srgb, var(--text-muted) 25%, transparent) var(--p)
    );
  }
  .act-progress.paused {
    opacity: 0.5;
  }
  .act-progress.indeterminate {
    opacity: 0.6;
    animation: act-pulse 1.6s ease-in-out infinite;
  }
  @keyframes act-pulse {
    50% {
      opacity: 0.2;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .act-progress.indeterminate {
      animation: none;
    }
  }

  .dirty-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--dirty);
    flex-shrink: 0;
  }

  /* Drag to reorder: the dragged tab fades, a bar shows where it lands. */
  .project-tab {
    position: relative;
    user-select: none;
  }
  /* The tab being dragged leaves an empty dashed slot behind; its copy follows the pointer. */
  .project-tab:global(.sort-dragging) {
    opacity: 0.35;
    outline: 1px dashed var(--text-muted);
    outline-offset: -2px;
  }
  .project-tab:global(.sort-dragging) > * {
    visibility: hidden;
  }
  .project-tab:global(.drop-before)::before,
  .project-tab:global(.drop-after)::after {
    content: "";
    position: absolute;
    top: 3px;
    bottom: 3px;
    width: 3px;
    border-radius: 2px;
    background: var(--accent-fill);
    box-shadow: 0 0 6px var(--accent-fill);
  }
  .project-tab:global(.drop-before)::before {
    left: -3px;
  }
  .project-tab:global(.drop-after)::after {
    right: -3px;
  }
  .project-tabs:global(.sorting) {
    cursor: grabbing;
  }

  /* A pinned project keeps its pin in place of the close button, always visible. */
  .pin-btn {
    width: 16px;
    height: 16px;
    flex-shrink: 0;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
  }
  .project-tab.active .pin-btn {
    color: inherit;
  }
  .pin-btn:hover {
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
    color: var(--text-primary);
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
