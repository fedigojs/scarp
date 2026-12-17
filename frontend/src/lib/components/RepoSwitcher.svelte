<script lang="ts">
  // Picks which repository of a monorepo the Git tools work on, when its sub-projects have their
  // own. Shown only when the project has more than one repository (or only sub-project ones).
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import { ide } from "../state/ide.svelte";

  interface Props {
    /** Smaller look for the status bar. */
    compact?: boolean;
  }
  let { compact = false }: Props = $props();

  let menu = $state<{ x: number; y: number } | null>(null);
  let repos = $derived(ide.activeGitRepos);
  let current = $derived(ide.activeRepoOf(ide.activeProject));
  let visible = $derived(
    !ide.activeProject?.remoteHost &&
      (repos.length > 1 || (repos.length === 1 && repos[0].rel !== "")),
  );

  let items = $derived.by<ContextMenuItem[]>(() => {
    const list: ContextMenuItem[] = repos.map((r) => ({
      label: `${r.root === current?.root ? "✓ " : "   "}${r.name}${r.rel === "" ? " (project folder)" : ""}`,
      action: () => void ide.setActiveGitRepo(r.root),
    }));
    list.push({ divider: true });
    list.push({
      label: "Initialize Git in a Folder…",
      action: () => void ide.openInitGit(),
    });
    list.push({
      label: "Find Repositories Again",
      action: () => {
        const p = ide.activeProject;
        if (p) void ide.loadGitRepos(p).then(() => ide.refreshGit());
      },
    });
    return list;
  });

  function open(e: MouseEvent) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    menu = { x: r.left, y: compact ? r.top - 4 : r.bottom + 2 };
  }
</script>

{#snippet btn()}
  <button
    type="button"
    class="repo-switch"
    class:compact
    title="Repository the Git tools work on (this project has several)"
    onclick={open}
  >
    <svg
      viewBox="0 0 16 16"
      width="11"
      height="11"
      fill="none"
      stroke="currentColor"
      stroke-width="1.4"
    >
      <rect x="2.5" y="2.5" width="11" height="11" rx="2" />
      <path d="M5.5 6h5M5.5 9h3" />
    </svg>
    <span class="nm">{current?.name ?? "No repository"}</span>
    <span class="caret">▾</span>
  </button>
{/snippet}

{#if visible}
  {#if compact}
    {@render btn()}
  {:else}
    <div class="repo-row"><span class="lbl">Repository</span>{@render btn()}</div>
  {/if}
{/if}
{#if menu}
  <ContextMenu x={menu.x} y={menu.y} {items} onClose={() => (menu = null)} />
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
  .repo-switch:hover {
    background: var(--bg-hover);
  }
  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
  }
  .caret {
    font-size: 9px;
    opacity: 0.7;
  }
</style>
