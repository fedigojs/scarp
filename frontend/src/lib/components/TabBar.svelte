<script lang="ts">
  import { keys } from "../ui/keys";
  import { ide } from "../state/ide.svelte";
  import FileIcon from "./FileIcon.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import { sortableTabs } from "../actions/sortableTabs";

  let breadcrumbs = $derived(ide.activeTab ? ide.activeTab.relPath.split("/") : []);
  let showingEditor = $derived(!!ide.activeTab && !ide.activeDiff && !ide.activeConflict);
  let tabCtx = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  function openTabMenu(
    e: MouseEvent,
    tabId: string,
    relPath: string,
    pinned: boolean,
    isDiff: boolean,
  ) {
    e.preventDefault();
    tabCtx = {
      x: e.clientX,
      y: e.clientY,
      items: [
        ...(isDiff
          ? [
              {
                label: "Edit File in New Tab",
                action: () => void ide.openRelFile(relPath),
              },
              { divider: true } as ContextMenuItem,
            ]
          : []),
        {
          label: pinned ? "Unpin Tab" : "Pin Tab",
          action: () => ide.togglePinTab(tabId),
        },
        { divider: true },
        {
          label: isDiff ? "Open File to Edit" : "Split Right",
          shortcut: isDiff ? undefined : "⌘\\",
          action: () => ide.splitTabRight(tabId),
        },
        { divider: true },
        {
          label: "Local History (Show & Revert)...",
          action: () => void ide.openFileHistory(relPath, "local"),
        },
        {
          label: "Git File History",
          disabled: !ide.gitStatus?.isRepo,
          action: () => void ide.openFileHistory(relPath, "git"),
        },
        { divider: true },
        {
          label: "Close Tab",
          shortcut: pinned ? undefined : "⌘W",
          action: () => ide.closeTab(tabId),
        },
        {
          label: "Close Other Tabs",
          action: () => ide.closeUnpinnedTabs(tabId),
        },
        {
          label: "Close All Unpinned Tabs",
          disabled: !ide.tabs.some((t) => !t.pinned),
          action: () => ide.closeUnpinnedTabs(),
        },
      ],
    };
  }
</script>

{#if ide.tabs.length > 0}
  <div class="tabbar-wrap">
    <div
      class="tabs"
      class:multi-row={ide.settings.multiRowTabs !== false}
      role="tablist"
      use:sortableTabs={{
        isPinned: (id) => !!ide.tabs.find((t) => t.id === id)?.pinned,
        onMove: (id, slot) => ide.moveTab(id, slot),
      }}
    >
      {#each ide.tabs as tab (tab.id)}
        {@const active = !ide.activeConflict && tab.id === ide.activeTabId}
        <div
          class="tab"
          class:active
          class:pinned={tab.pinned}
          class:diff-tab={!!tab.diffTab}
          data-sort-id={tab.id}
          role="tab"
          aria-selected={active}
          tabindex="0"
          title={tab.diffTab
            ? `Diff: ${tab.relPath} (${tab.diffTab.diff.oldLabel} → ${tab.diffTab.diff.newLabel})`
            : tab.relPath}
          onclick={() => {
            if (ide.activeTabId !== tab.id) {
              void ide.handleFocusLossAutoSave();
            }
            ide.activeTabId = tab.id;
            if (!tab.diffTab) {
              ide.selectedTreePath = tab.id;
            }
          }}
          oncontextmenu={(e) => openTabMenu(e, tab.id, tab.relPath, !!tab.pinned, !!tab.diffTab)}
          onauxclick={(e) => {
            // Middle click closes, except a pinned tab (closed only from its menu).
            if (e.button === 1) {
              e.preventDefault();
              if (!tab.pinned) ide.closeTab(tab.id);
            }
          }}
          onkeydown={(e) => {
            if (e.key === "Enter") ide.activeTabId = tab.id;
          }}
        >
          {#if tab.diffTab}
            <span class="diff-badge" title="Diff view">⇄</span>
          {/if}
          <FileIcon name={tab.name} size={15} />
          {#if tab.remoteHost && tab.remoteHost !== "__ssh_config__" && ide.activeProject?.remoteHost !== tab.remoteHost}
            <span class="remote-pill" title={`Remote SSH: ${tab.remoteHost}`}>
              {tab.remoteHost}
            </span>
          {/if}
          <span class="label">{tab.name}</span>
          {#if tab.dirty}
            <span class="dirty" title="Unsaved changes"></span>
          {/if}
          {#if tab.pinned}
            <button
              type="button"
              class="pin"
              title="Unpin Tab"
              onclick={(e) => {
                e.stopPropagation();
                ide.togglePinTab(tab.id);
              }}
            >
              <svg
                viewBox="0 0 16 16"
                width="12"
                height="12"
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
              class="close"
              title="Close (Cmd+W)"
              onclick={(e) => {
                e.stopPropagation();
                ide.closeTab(tab.id);
              }}
            >
              ×
            </button>
          {/if}
        </div>
      {/each}
    </div>

    {#if showingEditor && ide.activeTab}
      <div class="breadcrumbs">
        {#each breadcrumbs as part, i}
          {#if i > 0}
            <span class="crumb-sep">/</span>
          {/if}
          {#if i === breadcrumbs.length - 1}
            <FileIcon name={part} size={13} />
          {/if}
          <span class="crumb" class:leaf={i === breadcrumbs.length - 1}>{part}</span>
        {/each}

        <div class="crumb-actions">
          {#if !ide.activeTab.isBinary}
            {#if ide.gitStatus?.isRepo && !ide.activeTab.remoteHost && !ide.activeTab.scratch}
              <button
                type="button"
                class="crumb-btn"
                class:active={ide.blameEnabled}
                title="Toggle Inline Git Blame (Annotate)"
                onclick={() => void ide.toggleBlame()}
              >
                Annotate
              </button>
            {/if}
            <button
              type="button"
              class="crumb-btn"
              class:active={!!ide.splitTab}
              title={keys("Split Editor Right (⌘\\)")}
              onclick={() => ide.splitTabRight(ide.activeTab!.id)}
            >
              Split
            </button>
            {#if !ide.activeTab.remoteHost}
              <button
                type="button"
                class="crumb-btn"
                title="Show Local History & Git File History"
                onclick={() => void ide.openFileHistory(ide.activeTab!.relPath, "local")}
              >
                History
              </button>
            {/if}
          {/if}

          {#if ide.activeTab.dirty}
            <button type="button" class="save-chip" onclick={() => ide.saveActiveTab()}>
              Save {keys("⌘S")}
            </button>
          {/if}
        </div>
      </div>

      {#if ide.activeTab.externalChange}
        <div class="external-banner">
          <span>File changed on disk while you had unsaved edits.</span>
          <div class="banner-actions">
            <button type="button" onclick={() => ide.reloadTab(ide.activeTab!.id)}>Reload</button>
            <button type="button" class="primary" onclick={() => ide.saveActiveTab()}>
              Overwrite
            </button>
          </div>
        </div>
      {/if}
    {/if}
  </div>
{/if}

{#if tabCtx}
  <ContextMenu x={tabCtx.x} y={tabCtx.y} items={tabCtx.items} onClose={() => (tabCtx = null)} />
{/if}

<style>
  .tabbar-wrap {
    flex-shrink: 0;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
  }

  .tabs {
    height: 35px;
    display: flex;
    align-items: stretch;
    overflow-x: auto;
    scrollbar-width: none;
    background: var(--bg-bar);
  }

  .tabs.multi-row {
    height: auto;
    min-height: 33px;
    max-height: 166px;
    flex-wrap: wrap;
    align-content: flex-start;
    overflow-x: hidden;
    overflow-y: auto;
  }

  .tabs::-webkit-scrollbar {
    display: none;
  }

  .tabs.multi-row::-webkit-scrollbar {
    display: block;
    width: 6px;
  }

  .tab {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    height: 33px;
    padding: 0 9px 0 11px;
    min-width: 96px;
    max-width: 220px;
    border-right: 1px solid var(--border-subtle);
    color: var(--text-secondary);
    font-size: 12.5px;
    font-weight: 500;
    cursor: var(--cursor-action);
    position: relative;
    flex-shrink: 0;
    transition:
      background 0.1s,
      color 0.1s;
  }

  .tab {
    user-select: none;
  }

  /* Drag to reorder: the dragged tab fades, a bar shows where it lands. */
  /* The tab being dragged leaves an empty dashed slot behind; its copy follows the pointer. */
  .tab:global(.sort-dragging) {
    opacity: 0.35;
    outline: 1px dashed var(--text-muted);
    outline-offset: -2px;
  }
  .tab:global(.sort-dragging) > * {
    visibility: hidden;
  }

  .tab:global(.drop-before)::before,
  .tab:global(.drop-after)::before {
    content: "";
    position: absolute;
    top: 2px;
    bottom: 2px;
    width: 3px;
    border-radius: 2px;
    background: var(--accent-fill);
    box-shadow: 0 0 6px var(--accent-fill);
    z-index: 1;
  }

  .tab:global(.drop-before)::before {
    left: -2px;
  }

  .tab:global(.drop-after)::before {
    right: -2px;
  }

  .tabs:global(.sorting) {
    cursor: grabbing;
  }

  .tabs.multi-row .tab {
    border-bottom: 1px solid var(--border-subtle);
  }

  .tab:hover {
    background: var(--bg-surface);
    color: var(--text-primary);
  }

  .tab.active {
    background: var(--bg-elevated);
    color: var(--accent-text);
  }

  .tab.active::after {
    content: "";
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 2.5px;
    background: var(--accent-fill);
  }

  .label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
  }

  .dirty {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--dirty);
    flex-shrink: 0;
  }

  .close {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 14px;
    color: var(--text-muted);
    opacity: 0;
  }

  .tab:hover .close,
  .tab.active .close {
    opacity: 0.85;
  }

  .close:hover {
    opacity: 1;
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
    color: var(--text-primary);
  }

  /* A pinned tab shows its pin in place of the close button, always visible;
     clicking it unpins the tab. */
  .pin {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
  }

  .tab.active .pin {
    color: var(--accent-text);
  }

  .pin:hover {
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
    color: var(--text-primary);
  }

  .breadcrumbs {
    height: 26px;
    padding: 0 10px 0 12px;
    display: flex;
    align-items: center;
    gap: 5px;
    background: var(--bg-editor);
    border-top: 1px solid var(--border-subtle);
    font-size: 11.5px;
    font-family: var(--font-mono);
    color: var(--text-muted);
  }

  .crumb-sep {
    opacity: 0.4;
  }

  .crumb.leaf {
    color: var(--text-secondary);
  }

  .crumb-actions {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 5px;
  }

  .crumb-btn {
    font-family: var(--font-ui);
    font-size: 11px;
    padding: 0 7px;
    height: 20px;
    border-radius: 3px;
    color: var(--text-muted);
    border: 1px solid transparent;
  }

  .crumb-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .crumb-btn.active {
    background: var(--accent-soft);
    color: var(--accent-text);
    border-color: color-mix(in srgb, var(--accent) 35%, transparent);
  }

  .save-chip {
    font-family: var(--font-ui);
    font-size: 10.5px;
    padding: 0 6px;
    height: 17px;
    border-radius: 2px;
    background: var(--accent-soft);
    color: var(--accent-text);
  }

  .external-banner {
    padding: 5px 12px;
    background: color-mix(in srgb, var(--orange) 12%, transparent);
    border-top: 1px solid color-mix(in srgb, var(--orange) 35%, transparent);
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11.5px;
    color: var(--text-primary);
  }

  .banner-actions {
    display: flex;
    gap: 6px;
  }

  .banner-actions button {
    padding: 2px 8px;
    border-radius: 2px;
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
  }

  .banner-actions button.primary {
    background: var(--accent-fill);
    color: var(--on-accent);
    border-color: transparent;
    font-weight: 500;
  }

  .remote-pill {
    font-size: 9.5px;
    font-family: var(--font-mono);
    padding: 0 4px;
    height: 15px;
    line-height: 15px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .diff-badge {
    font-size: 10.5px;
    font-weight: 700;
    color: var(--accent-text);
    opacity: 0.85;
    line-height: 1;
    flex-shrink: 0;
  }

  .tab.diff-tab {
    font-style: italic;
  }
</style>
