<script lang="ts">
  import { tick } from "svelte";
  import { ide, type SidebarTool } from "../state/ide.svelte";
  import FileTreeNode from "./FileTreeNode.svelte";
  import GitCommitPanel from "./GitCommitPanel.svelte";
  import SearchPanel from "./SearchPanel.svelte";
  import RemoteSSHPanel from "./RemoteSSHPanel.svelte";

  interface Props {
    /** The tool window this side pane shows. */
    tool: SidebarTool;
  }

  let { tool }: Props = $props();

  let rootEntries = $derived(ide.workspace ? (ide.treeMap[ide.workspace.root] ?? []) : []);

  let showRootInlineCreate = $derived(
    !!ide.workspace && ide.inlineCreate?.parentDir === ide.workspace.root,
  );

  let createValue = $state("");
  let createInputEl: HTMLInputElement | undefined = $state();

  $effect(() => {
    if (showRootInlineCreate) {
      createValue = "";
      tick().then(() => createInputEl?.focus());
    }
  });
</script>

<aside class="sidebar">
  {#if tool === "files"}
    <div class="sidebar-header">
      <span class="title-wrap" title={ide.workspace?.root ?? ""}>
        {#if ide.activeProject?.remoteHost}
          <span class="ssh-tag">SSH</span>
        {/if}
        <span class="title">
          {ide.workspace ? ide.workspace.name : "Project"}
        </span>
      </span>
      {#if ide.workspace}
        <div class="tools">
          {#if ide.activeProject?.remoteHost && ide.activeProject.remoteRoot}
            <button
              type="button"
              class="tool-btn"
              title="Change Remote Folder on Server..."
              onclick={() =>
                ide.openRemoteFolderPicker(
                  ide.activeProject!.remoteHost!,
                  ide.activeProject!.remoteRoot!,
                  ide.activeProject!.info.root,
                )}
            >
              <svg
                viewBox="0 0 16 16"
                width="12"
                height="12"
                fill="none"
                stroke="currentColor"
                stroke-width="1.4"
              >
                <path
                  d="M1.75 4.25A1 1 0 0 1 2.75 3.25h2.7l1.25 1.4h6.55a1 1 0 0 1 1 1v6.1a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1v-7.5Z"
                />
                <path
                  d="M9.5 8.5 11.5 6.5m0 0H9.5m2 0v2"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
            </button>
          {/if}
          <button
            type="button"
            class="tool-btn"
            title="New File (Cmd+N)"
            onclick={() => ide.startInlineCreate("file")}
          >
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              stroke="currentColor"
              stroke-width="1.4"
            >
              <path d="M4 2h5.2L12.5 5.3V14H4V2Z" />
              <path d="M8 7v4M6 9h4" stroke-linecap="round" />
            </svg>
          </button>
          <button
            type="button"
            class="tool-btn"
            title="New Folder"
            onclick={() => ide.startInlineCreate("dir")}
          >
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              stroke="currentColor"
              stroke-width="1.4"
            >
              <path
                d="M1.75 4.25A1 1 0 0 1 2.75 3.25h2.7l1.25 1.4h6.55a1 1 0 0 1 1 1v6.1a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1v-7.5Z"
              />
              <path d="M8 6.75v3.5M6.25 8.5h3.5" stroke-linecap="round" />
            </svg>
          </button>
          <button
            type="button"
            class="tool-btn"
            title="Refresh Tree"
            onclick={() => ide.refreshTree()}
          >
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              stroke="currentColor"
              stroke-width="1.4"
            >
              <path
                d="M13 8a5 5 0 1 1-1.35-3.42M13 3v2.5h-2.5"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
          </button>
          <button
            type="button"
            class="tool-btn"
            title="Collapse All"
            onclick={() => ide.collapseAll()}
          >
            <svg
              viewBox="0 0 16 16"
              width="12"
              height="12"
              fill="none"
              stroke="currentColor"
              stroke-width="1.4"
            >
              <path
                d="M4.5 5.5 8 2.75 11.5 5.5M4.5 10.5 8 13.25l3.5-2.75"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
          </button>
        </div>
      {/if}
    </div>

    {#if !ide.workspace}
      <div class="empty-state">
        <p>No workspace opened.</p>
        <button type="button" class="open-btn" onclick={() => ide.openFolderDialog()}>
          Open Project...
        </button>
      </div>
    {:else if ide.activeProject?.remoteHost && !ide.activeProject.remoteRoot}
      {@const rp = ide.activeProject}
      {@const rInfo = ide.sshConnectedInfo[rp.remoteHost!]}
      <div class="empty-state">
        {#if rp.remoteStatus === "connecting"}
          <p class="remote-state-title">Connecting to <strong>{rp.remoteHost}</strong>...</p>
          <p class="remote-state-sub">Establishing OpenSSH ControlMaster tunnel</p>
        {:else if rp.remoteStatus === "error"}
          <p class="remote-state-title err-txt">Connection failed</p>
          <p class="remote-state-err">{rp.remoteError || "Could not connect over SSH"}</p>
          <button
            type="button"
            class="open-btn"
            onclick={() => void ide.connectRemoteTab(rp.remoteHost!)}
          >
            Retry Connect
          </button>
        {:else}
          <p class="remote-state-title ok-txt">Connected to {rp.remoteHost}</p>
          {#if rInfo}
            <p class="remote-state-sub">{rInfo.osInfo} · {rInfo.latencyMs}ms</p>
          {/if}
          <button
            type="button"
            class="open-btn"
            onclick={() =>
              ide.openRemoteFolderPicker(rp.remoteHost!, rInfo?.homeDir || "~", rp.info.root)}
          >
            Choose Folder...
          </button>
        {/if}
      </div>
    {:else}
      <div class="tree-scroll" role="tree">
        {#if showRootInlineCreate}
          <div class="root-inline">
            <input
              bind:this={createInputEl}
              bind:value={createValue}
              class="inline-input"
              placeholder={ide.inlineCreate?.kind === "dir" ? "Folder name..." : "File name..."}
              onblur={() => void ide.commitInlineCreate(createValue)}
              onkeydown={(e) => {
                if (e.key === "Enter") void ide.commitInlineCreate(createValue);
                if (e.key === "Escape") ide.inlineCreate = null;
              }}
            />
          </div>
        {/if}

        {#each rootEntries as entry (entry.path)}
          <FileTreeNode {entry} depth={0} />
        {/each}
      </div>
    {/if}
  {:else if tool === "search"}
    <SearchPanel />
  {:else if tool === "remote"}
    <RemoteSSHPanel />
  {:else}
    <GitCommitPanel />
  {/if}
</aside>

<style>
  .sidebar {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    overflow: hidden;
  }

  .sidebar-header {
    height: 31px;
    padding: 0 6px 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title {
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .title-wrap {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
  }

  .ssh-tag {
    font-family: var(--font-mono);
    font-size: 9px;
    font-weight: 700;
    padding: 0 4px;
    height: 14px;
    line-height: 14px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--green) 18%, transparent);
    border: 1px solid color-mix(in srgb, var(--green) 45%, transparent);
    color: var(--green);
    flex-shrink: 0;
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .tool-btn {
    width: 21px;
    height: 21px;
    border-radius: 2px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
  }

  .tool-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .tree-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 4px 0 16px;
  }

  .root-inline {
    padding: 2px 8px 5px;
  }

  .inline-input {
    width: 100%;
    height: 22px;
    padding: 0 6px;
    border-radius: 2px;
    border: 1px solid var(--accent);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }

  .empty-state {
    padding: 20px 14px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    color: var(--text-muted);
    font-size: 12px;
  }

  .empty-state p {
    margin: 0;
  }

  .open-btn {
    padding: 5px 10px;
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-size: 11.5px;
  }

  .remote-state-title {
    margin: 0;
    font-size: 12px;
    color: var(--text-primary);
  }

  .remote-state-title.ok-txt {
    color: var(--green);
    font-weight: 600;
  }

  .remote-state-title.err-txt {
    color: var(--red);
    font-weight: 600;
  }

  .remote-state-sub {
    margin: 0;
    font-size: 11px;
    font-family: var(--font-mono);
    color: var(--text-muted);
  }

  .remote-state-err {
    margin: 0;
    font-size: 11px;
    font-family: var(--font-mono);
    color: var(--red);
    word-break: break-word;
  }

  .open-btn:hover {
    background: var(--bg-hover);
  }
</style>
