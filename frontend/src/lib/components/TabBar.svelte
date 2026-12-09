<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { getFileBadgeColor } from "../editor/languages";

  let breadcrumbs = $derived(
    ide.activeTab ? ide.activeTab.relPath.split("/") : []
  );
</script>

{#if ide.tabs.length > 0}
  <div class="tabbar-wrap">
    <div class="tabs" role="tablist">
      {#each ide.tabs as tab (tab.id)}
        <div
          class="tab"
          class:active={tab.id === ide.activeTabId}
          role="tab"
          aria-selected={tab.id === ide.activeTabId}
          tabindex="0"
          title={tab.relPath}
          onclick={() => {
            ide.activeTabId = tab.id;
            ide.selectedTreePath = tab.id;
          }}
          onauxclick={(e) => {
            if (e.button === 1) {
              e.preventDefault();
              ide.closeTab(tab.id);
            }
          }}
          onkeydown={(e) => {
            if (e.key === "Enter") ide.activeTabId = tab.id;
          }}
        >
          <span class="dot" style:background={getFileBadgeColor(tab.name)}></span>
          <span class="label">{tab.name}</span>
          {#if tab.dirty}
            <span class="dirty" title="Unsaved changes"></span>
          {/if}
          <button
            class="close"
            title="Close (Cmd+W)"
            onclick={(e) => {
              e.stopPropagation();
              ide.closeTab(tab.id);
            }}
          >
            ×
          </button>
        </div>
      {/each}
    </div>

    {#if ide.activeTab}
      <div class="breadcrumbs">
        {#each breadcrumbs as part, i}
          {#if i > 0}
            <span class="crumb-sep">/</span>
          {/if}
          <span class="crumb" class:leaf={i === breadcrumbs.length - 1}>{part}</span>
        {/each}
        {#if ide.activeTab.dirty}
          <button class="save-chip" onclick={() => ide.saveActiveTab()}>
            Save ⌘S
          </button>
        {/if}
      </div>

      {#if ide.activeTab.externalChange}
        <div class="external-banner">
          <span>This file changed on disk while you had unsaved edits.</span>
          <div class="banner-actions">
            <button onclick={() => ide.reloadTab(ide.activeTab!.id)}>Reload from Disk</button>
            <button class="primary" onclick={() => ide.saveActiveTab()}>Overwrite with Mine</button>
          </div>
        </div>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .tabbar-wrap {
    flex-shrink: 0;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
  }

  .tabs {
    height: 34px;
    display: flex;
    align-items: stretch;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .tabs::-webkit-scrollbar {
    display: none;
  }

  .tab {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 0 10px 0 12px;
    min-width: 96px;
    max-width: 210px;
    border-right: 1px solid var(--border-subtle);
    color: var(--text-muted);
    font-size: 12.5px;
    cursor: pointer;
    position: relative;
    transition: background 0.1s, color 0.1s;
    flex-shrink: 0;
  }

  .tab:hover {
    background: var(--bg-hover);
    color: var(--text-secondary);
  }

  .tab.active {
    background: var(--bg-editor);
    color: var(--text-primary);
  }

  .tab.active::after {
    content: "";
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 2px;
    background: var(--accent);
  }

  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex-shrink: 0;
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
    background: var(--accent);
    flex-shrink: 0;
  }

  .close {
    width: 18px;
    height: 18px;
    border-radius: 4px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 14px;
    color: var(--text-muted);
    opacity: 0;
    transition: opacity 0.1s, background 0.1s, color 0.1s;
  }

  .tab:hover .close,
  .tab.active .close {
    opacity: 1;
  }

  .close:hover {
    background: rgba(255, 255, 255, 0.1);
    color: var(--text-primary);
  }

  .breadcrumbs {
    height: 24px;
    padding: 0 14px;
    display: flex;
    align-items: center;
    gap: 5px;
    background: var(--bg-editor);
    border-top: 1px solid var(--border-subtle);
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .crumb-sep {
    opacity: 0.45;
  }

  .crumb.leaf {
    color: var(--text-secondary);
  }

  .save-chip {
    margin-left: auto;
    font-size: 11px;
    padding: 1px 7px;
    border-radius: 4px;
    background: var(--accent-soft);
    color: var(--accent);
  }

  .save-chip:hover {
    background: rgba(224, 145, 69, 0.28);
  }

  .external-banner {
    padding: 6px 14px;
    background: rgba(224, 145, 69, 0.12);
    border-top: 1px solid rgba(224, 145, 69, 0.35);
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 12px;
    color: var(--text-primary);
  }

  .banner-actions {
    display: flex;
    gap: 8px;
  }

  .banner-actions button {
    padding: 3px 9px;
    border-radius: 5px;
    font-size: 11.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
  }

  .banner-actions button.primary {
    background: var(--accent);
    color: #111216;
    border-color: transparent;
    font-weight: 500;
  }
</style>
