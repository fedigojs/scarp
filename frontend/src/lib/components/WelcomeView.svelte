<script lang="ts">
  import { keys } from "../ui/keys";
  import { ide } from "../state/ide.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";

  interface Props {
    hasWorkspace: boolean;
  }

  let { hasWorkspace }: Props = $props();

  let recentCtx = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  function openRecentMenu(e: MouseEvent, root: string) {
    e.preventDefault();
    recentCtx = {
      x: e.clientX,
      y: e.clientY,
      items: [
        { label: "Open", action: () => void ide.openRecentProject(root) },
        { divider: true },
        {
          label: "Remove from Recent Projects",
          danger: true,
          action: () => void ide.removeRecentProject(root),
        },
      ],
    };
  }
</script>

<div class="welcome">
  <div class="card">
    <div class="logo-row">
      <img src="/scarp-logo.png" alt="Scarp" class="brand-lockup on-dark" draggable="false" />
      <img src="/scarp-logo-dark.png" alt="Scarp" class="brand-lockup on-light" draggable="false" />
    </div>

    {#if !hasWorkspace}
      <p class="tagline">Fast native Go + Svelte code editor &amp; IDE.</p>

      <div class="actions">
        <button type="button" class="btn primary" onclick={() => ide.openFolderDialog()}>
          Open Project...
          <kbd>{keys("⌘O")}</kbd>
        </button>

        {#if ide.defaultFolder}
          <button
            type="button"
            class="btn secondary"
            onclick={() => ide.openFolder(ide.defaultFolder)}
          >
            Open Current Directory
            <span class="sub">{ide.defaultFolder.split("/").slice(-2).join("/")}</span>
          </button>
        {/if}
      </div>

      {#if ide.recentProjects.length > 0}
        <div class="recent">
          <div class="recent-label">Recent Projects</div>
          {#each ide.recentProjects.slice(0, 5) as proj (proj.root)}
            <div class="recent-item">
              <button
                type="button"
                class="recent-row"
                onclick={() => ide.openRecentProject(proj.root)}
                oncontextmenu={(e) => openRecentMenu(e, proj.root)}
              >
                <span class="r-name">{proj.name}</span>
                <span class="r-path">{proj.root}</span>
              </button>
              <button
                type="button"
                class="r-remove"
                title="Remove from Recent Projects"
                aria-label="Remove {proj.name} from Recent Projects"
                onclick={() => ide.removeRecentProject(proj.root)}
              >
                ×
              </button>
            </div>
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
          <button
            type="button"
            class="btn primary"
            onclick={() => void ide.connectRemoteTab(rp.remoteHost!)}
          >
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
              ide.openRemoteFolderPicker(rp.remoteHost!, rInfo?.homeDir || "~", rp.info.root)}
          >
            <span>Choose Folder on {rp.remoteHost}...</span>
          </button>
          <button
            type="button"
            class="btn secondary"
            onclick={() => void ide.openSSHTerminal(rp.remoteHost!)}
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
      <div class="row"><span>Search Everywhere</span><kbd>{keys("Double ⇧")}</kbd></div>
      <div class="row"><span>Go to File</span><kbd>{keys("⌘P")}</kbd></div>
      <div class="row"><span>Recent Files</span><kbd>{keys("⌘E")}</kbd></div>
      <div class="row"><span>Find Action</span><kbd>{keys("⇧⌘A")}</kbd></div>
      <div class="row"><span>Commit Panel</span><kbd>{keys("⌘K")}</kbd></div>
      <div class="row"><span>Git Log</span><kbd>{keys("⌘9")}</kbd></div>
      <div class="row"><span>Push Commits</span><kbd>{keys("⇧⌘K")}</kbd></div>
      <div class="row"><span>Settings</span><kbd>{keys("⌘,")}</kbd></div>
    </div>
  </div>
</div>

{#if recentCtx}
  <ContextMenu
    x={recentCtx.x}
    y={recentCtx.y}
    items={recentCtx.items}
    onClose={() => (recentCtx = null)}
  />
{/if}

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
    justify-content: center;
    margin-bottom: 2px;
  }

  .brand-lockup {
    height: 44px;
    width: auto;
    display: block;
    -webkit-user-select: none;
    user-select: none;
    pointer-events: none;
    opacity: 0.94;
  }

  /* Light lockup on dark themes, dark lockup on light themes (data-theme is set by lib/theme). */
  .brand-lockup.on-light {
    display: none;
  }

  :global(:root[data-theme="light"]) .brand-lockup.on-dark {
    display: none;
  }

  :global(:root[data-theme="light"]) .brand-lockup.on-light {
    display: block;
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
    color: var(--accent-text);
    margin-left: 6px;
  }

  .err-line {
    color: var(--red);
  }

  .err-detail {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--red);
    background: color-mix(in srgb, var(--red) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--red) 35%, transparent);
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
    background: var(--accent-fill);
    color: var(--on-accent);
  }

  .btn.primary:hover {
    background: var(--accent-fill);
  }

  .btn.primary kbd {
    background: color-mix(in srgb, var(--on-accent) 14%, transparent);
    color: var(--on-accent);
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

  .recent-item {
    position: relative;
  }
  .recent-item .recent-row {
    padding-right: 30px;
  }
  .r-remove {
    position: absolute;
    top: 50%;
    right: 6px;
    transform: translateY(-50%);
    width: 18px;
    height: 18px;
    display: none;
    align-items: center;
    justify-content: center;
    border-radius: 4px;
    font-size: 14px;
    line-height: 1;
    color: var(--text-muted);
  }
  .recent-item:hover .r-remove,
  .r-remove:focus-visible {
    display: flex;
  }
  .r-remove:hover {
    color: var(--text-primary);
    background: var(--bg-active, var(--bg-hover));
  }
  .recent-item:hover .recent-row,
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
