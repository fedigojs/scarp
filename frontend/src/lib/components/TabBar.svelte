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
        {@const active = !ide.activeDiff && tab.id === ide.activeTabId}
        <div
          class="tab"
          class:active
          role="tab"
          aria-selected={active}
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
        </div>
      {/each}
    </div>

    {#if ide.activeTab && !ide.activeDiff}
      <div class="breadcrumbs">
        {#each breadcrumbs as part, i}
          {#if i > 0}
            <span class="crumb-sep">/</span>
          {/if}
          <span class="crumb" class:leaf={i === breadcrumbs.length - 1}>{part}</span>
        {/each}
        {#if ide.activeTab.dirty}
          <button type="button" class="save-chip" onclick={() => ide.saveActiveTab()}>
            Save ⌘S
          </button>
        {/if}
      </div>

      {#if ide.activeTab.externalChange}
        <div class="external-banner">
          <span>File changed on disk while you had unsaved edits.</span>
          <div class="banner-actions">
            <button type="button" onclick={() => ide.reloadTab(ide.activeTab!.id)}>Reload</button>
            <button type="button" class="primary" onclick={() => ide.saveActiveTab()}>Overwrite</button>
          </div>
        </div>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .tabbar-wrap {
    flex-shrink: 0;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
  }

  .tabs {
    height: 31px;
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
    gap: 6px;
    padding: 0 8px 0 10px;
    min-width: 90px;
    max-width: 200px;
    border-right: 1px solid var(--border-subtle);
    color: var(--text-muted);
    font-size: 12px;
    cursor: pointer;
    position: relative;
    flex-shrink: 0;
  }

  .tab:hover {
    background: var(--bg-surface);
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
    width: 6px;
    height: 6px;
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
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--dirty);
    flex-shrink: 0;
  }

  .close {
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

  .tab:hover .close,
  .tab.active .close {
    opacity: 1;
  }

  .close:hover {
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-primary);
  }

  .breadcrumbs {
    height: 22px;
    padding: 0 12px;
    display: flex;
    align-items: center;
    gap: 5px;
    background: var(--bg-editor);
    border-top: 1px solid var(--border-subtle);
    font-size: 11px;
    font-family: var(--font-mono);
    color: var(--text-muted);
  }

  .crumb-sep {
    opacity: 0.4;
  }

  .crumb.leaf {
    color: var(--text-secondary);
  }

  .save-chip {
    margin-left: auto;
    font-family: var(--font-ui);
    font-size: 10.5px;
    padding: 0 6px;
    height: 17px;
    border-radius: 2px;
    background: var(--accent-soft);
    color: var(--accent);
  }

  .external-banner {
    padding: 5px 12px;
    background: rgba(216, 154, 74, 0.12);
    border-top: 1px solid rgba(216, 154, 74, 0.35);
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
    background: var(--accent);
    color: #0b0e14;
    border-color: transparent;
    font-weight: 500;
  }
</style>
