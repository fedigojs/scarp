<script lang="ts">
  import { ide } from "../state/ide.svelte";

  interface Props {
    hasWorkspace: boolean;
  }

  let { hasWorkspace }: Props = $props();
</script>

<div class="welcome">
  <div class="card">
    <div class="logo-row">
      <svg viewBox="0 0 16 16" width="18" height="18" fill="none" aria-hidden="true">
        <path d="M2.5 12.5 8 2.5l5.5 10h-2.4L8 6.8l-3.1 5.7H2.5Z" fill="currentColor" />
      </svg>
      <h1>scarp</h1>
    </div>

    {#if !hasWorkspace}
      <p class="tagline">Go + Svelte code editor with JetBrains-style Git.</p>

      <div class="actions">
        <button type="button" class="btn primary" onclick={() => ide.openFolderDialog()}>
          Open Project...
          <kbd>⌘O</kbd>
        </button>

        {#if ide.defaultFolder}
          <button type="button" class="btn secondary" onclick={() => ide.openFolder(ide.defaultFolder)}>
            Open Current Directory
            <span class="sub">{ide.defaultFolder.split("/").slice(-2).join("/")}</span>
          </button>
        {/if}
      </div>

      {#if ide.recentProjects.length > 0}
        <div class="recent">
          <div class="recent-label">Recent Projects</div>
          {#each ide.recentProjects.slice(0, 5) as proj (proj.root)}
            <button type="button" class="recent-row" onclick={() => ide.openFolder(proj.root)}>
              <span class="r-name">{proj.name}</span>
              <span class="r-path">{proj.root}</span>
            </button>
          {/each}
        </div>
      {/if}
    {:else if ide.activeProject?.remoteHost && !ide.activeProject.remoteRoot}
      {@const rp = ide.activeProject}
      {@const rInfo = ide.sshConnectedInfo[rp.remoteHost!]}
      {#if rp.remoteStatus === "connecting"}
        <p class="tagline">Connecting to <strong>{rp.remoteHost}</strong> via SSH...</p>
      {:else if rp.remoteStatus === "error"}
        <p class="tagline err-line">SSH connection to <strong>{rp.remoteHost}</strong> failed</p>
        <p class="err-detail">{rp.remoteError}</p>
        <div class="actions">
          <button type="button" class="btn primary" onclick={() => void ide.connectRemoteTab(rp.remoteHost!)}>
            <span>Retry Connection</span>
          </button>
        </div>
      {:else}
        <p class="tagline">
          Connected to <strong>{rp.remoteHost}</strong>
          {#if rInfo}
            <span class="branch-inline">{rInfo.latencyMs}ms · {rInfo.osInfo}</span>
          {/if}
        </p>
        <div class="actions">
          <button
            type="button"
            class="btn primary"
            onclick={() =>
              ide.openRemoteFolderPicker(rp.remoteHost!, rInfo?.homeDir || "~", rp.info.root)
            }
          >
            <span>Choose Folder on {rp.remoteHost}...</span>
          </button>
          <button
            type="button"
            class="btn secondary"
            onclick={() => ide.openSSHTerminal(rp.remoteHost!)}
          >
            <span>Open SSH Terminal</span>
            <span class="sub">ssh {rp.remoteHost}</span>
          </button>
        </div>
      {/if}
    {:else}
      <p class="tagline">
        <strong>{ide.workspace?.name}</strong>
        {#if ide.gitStatus?.isRepo}
          <span class="branch-inline">on {ide.gitStatus.branch}</span>
        {/if}
      </p>
    {/if}

    <div class="shortcuts">
      <div class="row"><span>Search Everywhere</span><kbd>Double ⇧</kbd></div>
      <div class="row"><span>Go to File</span><kbd>⌘P</kbd></div>
      <div class="row"><span>Recent Files</span><kbd>⌘E</kbd></div>
      <div class="row"><span>Find Action</span><kbd>⇧⌘A</kbd></div>
      <div class="row"><span>Commit Panel</span><kbd>⌘K</kbd></div>
      <div class="row"><span>Git Log</span><kbd>⌘9</kbd></div>
      <div class="row"><span>Push Commits</span><kbd>⇧⌘K</kbd></div>
      <div class="row"><span>Settings</span><kbd>⌘,</kbd></div>
    </div>
  </div>
</div>

<style>
  .welcome {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--bg-editor);
    padding: 32px;
  }

  .card {
    width: 100%;
    max-width: 410px;
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    gap: 16px;
  }

  .logo-row {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--text-primary);
  }

  .logo-row svg {
    color: var(--accent);
  }

  h1 {
    margin: 0;
    font-size: 22px;
    font-weight: 600;
    letter-spacing: 0.02em;
  }

  .tagline {
    margin: 0;
    color: var(--text-muted);
    font-size: 12.5px;
  }

  .tagline strong {
    color: var(--text-primary);
  }

  .branch-inline {
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--accent);
    margin-left: 6px;
  }

  .err-line {
    color: #f08992;
  }

  .err-detail {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 11px;
    color: #f08992;
    background: rgba(222, 93, 104, 0.1);
    border: 1px solid rgba(222, 93, 104, 0.35);
    border-radius: 4px;
    padding: 8px 10px;
    width: 100%;
    text-align: left;
    word-break: break-word;
  }

  .actions {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .btn {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    border-radius: var(--radius-sm);
    font-size: 12.5px;
    font-weight: 500;
  }

  .btn.primary {
    background: var(--accent);
    color: #0b0e14;
  }

  .btn.primary:hover {
    background: #619bf9;
  }

  .btn.primary kbd {
    background: rgba(0, 0, 0, 0.16);
    color: #0b0e14;
    border: none;
  }

  .btn.secondary {
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-primary);
  }

  .btn.secondary:hover {
    background: var(--bg-hover);
    border-color: var(--border-strong);
  }

  .sub {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
  }

  .recent {
    width: 100%;
    text-align: left;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .recent-label {
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-muted);
    margin-bottom: 2px;
  }

  .recent-row {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 5px 9px;
    border-radius: var(--radius-sm);
    background: var(--bg-surface);
    border: 1px solid var(--border-subtle);
  }

  .recent-row:hover {
    background: var(--bg-hover);
    border-color: var(--border-strong);
  }

  .r-name {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-primary);
    flex-shrink: 0;
  }

  .r-path {
    font-size: 10.5px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .shortcuts {
    width: 100%;
    margin-top: 4px;
    padding-top: 14px;
    border-top: 1px solid var(--border-subtle);
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 7px 16px;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  kbd {
    font-family: var(--font-mono);
    font-size: 10.5px;
    padding: 1px 5px;
    border-radius: 2px;
    background: var(--bg-surface);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }
</style>
