<script lang="ts">
  import { ide } from "../state/ide.svelte";

  // Restrained low-saturation architectural palette for project monograms
  const AVATAR_PALETTE = [
    { bg: "#1f2633", fg: "#8ab4f8" },
    { bg: "#212926", fg: "#7cc99a" },
    { bg: "#29232d", fg: "#be9cf2" },
    { bg: "#2a251f", fg: "#d8ad6a" },
    { bg: "#1e292c", fg: "#76c4d1" },
    { bg: "#2c2224", fg: "#e0878f" },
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

  let recentOpen = $state(false);
</script>

{#if ide.projects.length > 0}
  <div class="project-bar" role="tablist" aria-label="Open Projects">
    <div class="project-tabs">
      {#each ide.projects as project (project.info.root)}
        {@const active = project.info.root === ide.activeProjectRoot}
        {@const avatar = projectAvatar(project.info.name)}
        {@const dirty = ide.hasDirtyTabs(project.info.root)}
        {@const changesCount = project.gitStatus?.changes?.length ?? 0}
        <div
          class="project-tab"
          class:active
          role="tab"
          aria-selected={active}
          tabindex="0"
          title={project.info.root}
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
          <span
            class="avatar"
            style:background={avatar.bg}
            style:color={avatar.fg}
          >
            {avatar.initials}
          </span>
          <span class="name">{project.info.name}</span>

          {#if project.gitStatus?.isRepo && project.gitStatus.branch}
            <span class="branch-tag">{project.gitStatus.branch}</span>
          {/if}

          {#if changesCount > 0}
            <span class="chg-count" title={`${changesCount} Git changes`}>{changesCount}</span>
          {/if}

          {#if dirty}
            <span class="dirty-dot" title="Unsaved files"></span>
          {/if}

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
        </div>
      {/each}

      <button
        type="button"
        class="add-btn"
        title="Open Project in New Tab (Cmd+O)"
        onclick={() => void ide.openFolderDialog()}
      >
        +
      </button>

      {#if ide.recentProjects.length > 0}
        <div class="recent-wrap">
          <button
            type="button"
            class="recent-btn"
            class:open={recentOpen}
            title="Reopen Recent Project"
            onclick={() => (recentOpen = !recentOpen)}
          >
            ▾
          </button>

          {#if recentOpen}
            <button
              type="button"
              class="menu-backdrop"
              aria-label="Close recent projects menu"
              onclick={() => (recentOpen = false)}
            ></button>
            <div class="recent-menu" role="menu">
              <div class="recent-title">Recent Projects</div>
              {#each ide.recentProjects as item (item.root)}
                {@const av = projectAvatar(item.name)}
                <button
                  type="button"
                  class="recent-item"
                  role="menuitem"
                  onclick={() => {
                    recentOpen = false;
                    void ide.openFolder(item.root);
                  }}
                >
                  <span class="avatar small" style:background={av.bg} style:color={av.fg}>
                    {av.initials}
                  </span>
                  <div class="recent-meta">
                    <span class="recent-name">{item.name}</span>
                    <span class="recent-path">{item.root}</span>
                  </div>
                </button>
              {/each}
            </div>
          {/if}
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .project-bar {
    height: 28px;
    background: #101216;
    border-bottom: 1px solid var(--border-subtle);
    display: flex;
    align-items: stretch;
    flex-shrink: 0;
  }

  .project-tabs {
    display: flex;
    align-items: stretch;
    flex: 1;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .project-tabs::-webkit-scrollbar {
    display: none;
  }

  .project-tab {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px 0 9px;
    border-right: 1px solid var(--border-subtle);
    color: var(--text-muted);
    font-size: 11.5px;
    cursor: pointer;
    flex-shrink: 0;
    max-width: 240px;
    position: relative;
    transition: background 0.1s, color 0.1s;
  }

  .project-tab:hover {
    background: #171a20;
    color: var(--text-secondary);
  }

  .project-tab.active {
    background: var(--bg-surface);
    color: var(--text-primary);
  }

  .project-tab.active::before {
    content: "";
    position: absolute;
    left: 0;
    right: 0;
    top: 0;
    height: 2px;
    background: var(--accent);
  }

  .avatar {
    width: 15px;
    height: 15px;
    border-radius: 2px;
    font-size: 9px;
    font-weight: 700;
    letter-spacing: 0.02em;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    border: 1px solid rgba(255, 255, 255, 0.06);
  }

  .avatar.small {
    width: 18px;
    height: 18px;
    font-size: 9.5px;
  }

  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
  }

  .branch-tag {
    font-size: 10px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    max-width: 84px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chg-count {
    font-size: 10px;
    font-family: var(--font-mono);
    color: var(--accent);
    background: var(--accent-soft);
    padding: 0 4px;
    border-radius: 2px;
    line-height: 1.45;
  }

  .dirty-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--dirty);
    flex-shrink: 0;
  }

  .close-btn {
    width: 16px;
    height: 16px;
    border-radius: 2px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 13px;
    color: var(--text-muted);
    opacity: 0;
  }

  .project-tab:hover .close-btn,
  .project-tab.active .close-btn {
    opacity: 1;
  }

  .close-btn:hover {
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-primary);
  }

  .add-btn,
  .recent-btn {
    width: 28px;
    height: 100%;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 14px;
    flex-shrink: 0;
    border-right: 1px solid var(--border-subtle);
  }

  .recent-btn {
    font-size: 10px;
    width: 22px;
  }

  .add-btn:hover,
  .recent-btn:hover,
  .recent-btn.open {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .recent-wrap {
    position: relative;
    display: inline-flex;
    align-items: stretch;
  }

  .menu-backdrop {
    position: fixed;
    inset: 0;
    z-index: 40;
    cursor: default;
  }

  .recent-menu {
    position: fixed;
    top: 66px;
    left: 16px;
    min-width: 280px;
    max-width: 380px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    box-shadow: 0 14px 36px rgba(0, 0, 0, 0.6);
    padding: 4px;
    z-index: 50;
  }

  .recent-title {
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-muted);
    padding: 4px 8px 5px;
  }

  .recent-item {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 5px 8px;
    border-radius: var(--radius-sm);
    text-align: left;
  }

  .recent-item:hover {
    background: var(--bg-hover);
  }

  .recent-meta {
    min-width: 0;
    display: flex;
    flex-direction: column;
  }

  .recent-name {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-primary);
  }

  .recent-path {
    font-size: 10.5px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
