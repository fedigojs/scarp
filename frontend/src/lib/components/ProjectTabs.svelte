<script lang="ts">
  import { ide } from "../state/ide.svelte";

  const AVATAR_PALETTE = [
    { bg: "rgba(224, 145, 69, 0.22)", fg: "#e8a05a" }, // copper
    { bg: "rgba(88, 148, 246, 0.22)", fg: "#78adff" }, // cobalt
    { bg: "rgba(93, 194, 132, 0.22)", fg: "#6ed395" }, // emerald
    { bg: "rgba(186, 128, 245, 0.22)", fg: "#cc9eff" }, // violet
    { bg: "rgba(94, 196, 212, 0.22)", fg: "#75d4e3" }, // teal
    { bg: "rgba(229, 107, 115, 0.22)", fg: "#f0848b" }, // rose
    { bg: "rgba(229, 192, 123, 0.22)", fg: "#ebd08f" }, // gold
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

          {#if project.info.isGitRepo}
            <span class="git-badge" title="Git repository">git</span>
          {/if}

          {#if dirty}
            <span class="dirty-dot" title="Unsaved files in this project"></span>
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
    height: 31px;
    background: #13151b;
    border-bottom: 1px solid var(--border-subtle);
    display: flex;
    align-items: stretch;
    padding: 0 8px;
    flex-shrink: 0;
    position: relative;
  }

  .project-tabs {
    display: flex;
    align-items: center;
    gap: 4px;
    flex: 1;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .project-tabs::-webkit-scrollbar {
    display: none;
  }

  .project-tab {
    height: 25px;
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 0 7px 0 6px;
    border-radius: 6px;
    background: transparent;
    border: 1px solid transparent;
    color: var(--text-muted);
    font-size: 12px;
    cursor: pointer;
    flex-shrink: 0;
    max-width: 220px;
    transition: background 0.12s, color 0.12s, border-color 0.12s;
  }

  .project-tab:hover {
    background: var(--bg-hover);
    color: var(--text-secondary);
  }

  .project-tab.active {
    background: var(--bg-elevated);
    border-color: var(--border-strong);
    color: var(--text-primary);
    box-shadow: inset 0 -1.5px 0 var(--accent);
  }

  .avatar {
    width: 17px;
    height: 17px;
    border-radius: 4px;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.02em;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .avatar.small {
    width: 20px;
    height: 20px;
    font-size: 10px;
  }

  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
  }

  .git-badge {
    font-size: 9.5px;
    font-family: var(--font-mono);
    padding: 0 4px;
    border-radius: 3px;
    background: rgba(255, 255, 255, 0.06);
    color: var(--text-muted);
    line-height: 1.5;
  }

  .project-tab.active .git-badge {
    background: var(--accent-soft);
    color: var(--accent);
  }

  .dirty-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--accent);
    flex-shrink: 0;
  }

  .close-btn {
    width: 16px;
    height: 16px;
    border-radius: 4px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 13px;
    color: var(--text-muted);
    opacity: 0;
    transition: opacity 0.1s, background 0.1s, color 0.1s;
  }

  .project-tab:hover .close-btn,
  .project-tab.active .close-btn {
    opacity: 1;
  }

  .close-btn:hover {
    background: rgba(255, 255, 255, 0.1);
    color: var(--text-primary);
  }

  .add-btn,
  .recent-btn {
    width: 24px;
    height: 24px;
    border-radius: 5px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 15px;
    flex-shrink: 0;
    transition: background 0.12s, color 0.12s;
  }

  .recent-btn {
    font-size: 11px;
    width: 20px;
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
    align-items: center;
  }

  .menu-backdrop {
    position: fixed;
    inset: 0;
    z-index: 40;
    cursor: default;
  }

  .recent-menu {
    position: fixed;
    top: 72px;
    left: 16px;
    min-width: 280px;
    max-width: 380px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.55);
    padding: 6px;
    z-index: 50;
  }

  .recent-title {
    font-size: 10.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    padding: 4px 8px 6px;
  }

  .recent-item {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 9px;
    padding: 6px 8px;
    border-radius: 6px;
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
    font-size: 12.5px;
    font-weight: 500;
    color: var(--text-primary);
  }

  .recent-path {
    font-size: 11px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
