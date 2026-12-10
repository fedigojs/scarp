<script lang="ts">
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";
  import FileIcon from "./FileIcon.svelte";
  import type { SSHHost } from "../../../bindings/scarp/internal/remote/models";

  let formOpen = $state(false);
  let editingAlias = $state("");
  let fAlias = $state("");
  let fHostName = $state("");
  let fUser = $state("root");
  let fPort = $state(22);
  let fIdentityFile = $state("");
  let fProxyJump = $state("");
  let fForwardAgent = $state(false);
  let savingHost = $state(false);

  let confirmDeleteHost = $state<string | null>(null);
  let confirmDeleteFile = $state<string | null>(null);

  let pathInput = $state("~");
  let creatingKind = $state<"file" | "dir" | null>(null);
  let createName = $state("");
  let renamingPath = $state<string | null>(null);
  let renameValue = $state("");

  $effect(() => {
    pathInput = ide.remoteDirPath || "~";
  });

  onMount(() => {
    void ide.refreshSSHHosts();
  });

  function startAddHost() {
    editingAlias = "";
    fAlias = "";
    fHostName = "";
    fUser = "root";
    fPort = 22;
    fIdentityFile = "~/.ssh/id_ed25519";
    fProxyJump = "";
    fForwardAgent = false;
    formOpen = true;
  }

  function startEditHost(h: SSHHost) {
    editingAlias = h.alias;
    fAlias = h.alias;
    fHostName = h.hostName;
    fUser = h.user || "";
    fPort = h.port || 22;
    fIdentityFile = h.identityFile || "";
    fProxyJump = h.proxyJump || "";
    fForwardAgent = !!h.forwardAgent;
    formOpen = true;
  }

  async function submitHost() {
    if (!fAlias.trim() || !fHostName.trim()) return;
    savingHost = true;
    try {
      await ide.saveSSHHost(
        {
          alias: fAlias.trim(),
          hostName: fHostName.trim(),
          user: fUser.trim(),
          port: Number(fPort) || 22,
          identityFile: fIdentityFile.trim(),
          proxyJump: fProxyJump.trim(),
          forwardAgent: fForwardAgent,
          connected: false,
        },
        editingAlias
      );
      formOpen = false;
    } finally {
      savingHost = false;
    }
  }

  function handleDeleteHost(alias: string) {
    if (confirmDeleteHost === alias) {
      confirmDeleteHost = null;
      void ide.deleteSSHHost(alias);
    } else {
      confirmDeleteHost = alias;
    }
  }

  function goParentDir() {
    if (!ide.activeRemoteHost) return;
    const cur = (ide.remoteDirPath || "/").replace(/\/+$/, "");
    if (!cur || cur === "/") {
      void ide.browseRemoteDir(ide.activeRemoteHost, "/");
      return;
    }
    const idx = cur.lastIndexOf("/");
    const parent = idx <= 0 ? "/" : cur.slice(0, idx);
    void ide.browseRemoteDir(ide.activeRemoteHost, parent);
  }

  function submitPath() {
    if (!ide.activeRemoteHost) return;
    const target = pathInput.trim() || "~";
    void ide.browseRemoteDir(ide.activeRemoteHost, target);
  }

  async function submitCreate() {
    if (!ide.activeRemoteHost || !creatingKind) return;
    const name = createName.trim();
    const isDir = creatingKind === "dir";
    creatingKind = null;
    createName = "";
    if (!name) return;
    await ide.createRemoteEntry(ide.activeRemoteHost, ide.remoteDirPath, name, isDir);
  }

  async function submitRename() {
    if (!ide.activeRemoteHost || !renamingPath) return;
    const target = renamingPath;
    const next = renameValue.trim();
    renamingPath = null;
    renameValue = "";
    if (!next) return;
    await ide.renameRemoteEntry(ide.activeRemoteHost, target, next);
  }

  function formatSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} K`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} M`;
  }
</script>

<div class="remote-panel">
  <div class="panel-header">
    <span class="title">REMOTE SSH</span>
    <div class="tools">
      <button type="button" class="tool-btn" title="Add SSH Host" onclick={startAddHost}>
        + Host
      </button>
      <button
        type="button"
        class="tool-btn"
        title="Edit ~/.ssh/config in Editor"
        onclick={() => void ide.openSSHConfigFile()}
      >
        Config
      </button>
      <button
        type="button"
        class="icon-btn"
        title="Reload ~/.ssh/config"
        onclick={() => void ide.refreshSSHHosts()}
      >
        ↻
      </button>
    </div>
  </div>

  {#if formOpen}
    <div class="host-form">
      <div class="form-title">{editingAlias ? `Edit Host: ${editingAlias}` : "New SSH Host (~/.ssh/config)"}</div>
      <div class="field-row">
        <label class="field">
          <span>Alias</span>
          <input bind:value={fAlias} placeholder="prod-api" />
        </label>
        <label class="field port-field">
          <span>Port</span>
          <input type="number" bind:value={fPort} min="1" max="65535" />
        </label>
      </div>
      <label class="field">
        <span>HostName (IP / Domain)</span>
        <input bind:value={fHostName} placeholder="10.0.1.42 or server.example.com" />
      </label>
      <label class="field">
        <span>User</span>
        <input bind:value={fUser} placeholder="ubuntu / root" />
      </label>
      <label class="field">
        <span>IdentityFile (optional)</span>
        <input bind:value={fIdentityFile} placeholder="~/.ssh/id_ed25519" />
      </label>
      <label class="field">
        <span>ProxyJump (optional)</span>
        <input bind:value={fProxyJump} placeholder="bastion" />
      </label>
      <label class="chk-row">
        <input type="checkbox" bind:checked={fForwardAgent} />
        <span>ForwardAgent</span>
      </label>
      <div class="form-actions">
        <button type="button" class="btn-secondary" onclick={() => (formOpen = false)}>Cancel</button>
        <button
          type="button"
          class="btn-primary"
          disabled={savingHost || !fAlias.trim() || !fHostName.trim()}
          onclick={() => void submitHost()}
        >
          {savingHost ? "Saving..." : "Save Host"}
        </button>
      </div>
    </div>
  {/if}

  <div class="hosts-section" class:split={!!ide.activeRemoteHost}>
    {#if ide.sshHosts.length === 0}
      <div class="empty">
        No hosts in <code>~/.ssh/config</code>. Click <strong>+ Host</strong> or open <strong>Config</strong> to add a server.
      </div>
    {:else}
      {#each ide.sshHosts as h (h.alias)}
        {@const info = ide.sshConnectedInfo[h.alias]}
        {@const isActive = ide.activeRemoteHost === h.alias}
        {@const savedDirs = ide.remoteRecentByHost[h.alias] ?? []}
        <div class="host-card" class:active={isActive}>
          <div
            class="host-main"
            role="button"
            tabindex="0"
            onclick={() => ide.openRemoteFolderPicker(h.alias)}
            onkeydown={(e) => {
              if (e.key === "Enter") ide.openRemoteFolderPicker(h.alias);
            }}
          >
            <span class="dot" class:online={h.connected}></span>
            <div class="host-meta">
              <div class="host-name-row">
                <span class="host-alias">{h.alias}</span>
                {#if info?.latencyMs}
                  <span class="latency">{info.latencyMs}ms</span>
                {/if}
                {#if info?.hasDocker}
                  <span class="badge">Docker</span>
                {/if}
              </div>
              <div class="host-sub">
                {h.user ? `${h.user}@` : ""}{h.hostName}{h.port && h.port !== 22 ? `:${h.port}` : ""}
                {#if h.proxyJump}
                  · via {h.proxyJump}
                {/if}
              </div>
            </div>
          </div>

          <div class="host-actions">
            <button
              type="button"
              class="mini-btn accent"
              disabled={ide.remoteBusy}
              title="Choose a remote folder on this server and open as a Project Tab"
              onclick={() => ide.openRemoteFolderPicker(h.alias)}
            >
              Open Folder...
            </button>
            {#if h.connected}
              <button
                type="button"
                class="mini-btn"
                title="Disconnect ControlMaster session"
                onclick={() => void ide.disconnectSSHHost(h.alias)}
              >
                Disconnect
              </button>
            {:else}
              <button
                type="button"
                class="mini-btn"
                disabled={ide.remoteBusy}
                title="Quick Browse in Sidebar"
                onclick={() => void ide.connectSSHHost(h.alias)}
              >
                Browse
              </button>
            {/if}
            <button
              type="button"
              class="mini-btn"
              title="Open Interactive SSH Terminal"
              onclick={() => ide.openSSHTerminal(h.alias)}
            >
              &gt;_
            </button>
            <button
              type="button"
              class="mini-btn"
              title="Manage Docker on this Server"
              onclick={() => {
                ide.sidebarTool = "docker";
                ide.sidebarVisible = true;
                void ide.refreshDocker(h.alias);
              }}
            >
              Docker
            </button>
            <button type="button" class="mini-btn" title="Edit Host" onclick={() => startEditHost(h)}>
              Edit
            </button>
            <button
              type="button"
              class="mini-btn danger"
              title={confirmDeleteHost === h.alias ? "Click again to confirm delete" : "Remove Host from ~/.ssh/config"}
              onclick={() => handleDeleteHost(h.alias)}
            >
              {confirmDeleteHost === h.alias ? "Sure?" : "×"}
            </button>
          </div>

          {#if savedDirs.length > 0}
            <div class="saved-dirs">
              {#each savedDirs as dir (dir)}
                <div class="saved-dir-row">
                  <button
                    type="button"
                    class="saved-dir-btn"
                    title={`Open ${h.alias}:${dir} in Project Tab`}
                    onclick={() => void ide.openRemoteProject(h.alias, dir)}
                  >
                    <FileIcon name={dir} isDir={true} size={12} />
                    <span>{dir}</span>
                  </button>
                  <button
                    type="button"
                    class="saved-dir-del"
                    title="Forget folder"
                    onclick={() => void ide.removeRememberedRemoteFolder(h.alias, dir)}
                  >
                    ×
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        </div>
      {/each}
    {/if}
  </div>

  {#if ide.activeRemoteHost}
    {@const hostInfo = ide.sshConnectedInfo[ide.activeRemoteHost]}
    <div class="explorer-section">
      <div class="explorer-header">
        <span class="exp-title" title={hostInfo?.osInfo || ide.activeRemoteHost}>
          FILES · {ide.activeRemoteHost}
        </span>
        <div class="tools">
          <button
            type="button"
            class="icon-btn"
            title="New Remote File"
            onclick={() => {
              creatingKind = "file";
              createName = "";
            }}
          >
            +F
          </button>
          <button
            type="button"
            class="icon-btn"
            title="New Remote Folder"
            onclick={() => {
              creatingKind = "dir";
              createName = "";
            }}
          >
            +D
          </button>
          <button
            type="button"
            class="icon-btn"
            title="Refresh Remote Directory"
            onclick={() => void ide.browseRemoteDir(ide.activeRemoteHost!, ide.remoteDirPath)}
          >
            ↻
          </button>
          <button
            type="button"
            class="icon-btn"
            title="Close File Browser"
            onclick={() => {
              ide.activeRemoteHost = null;
              ide.remoteDirEntries = [];
            }}
          >
            ×
          </button>
        </div>
      </div>

      <div class="open-proj-bar">
        <button
          type="button"
          class="open-proj-btn"
          disabled={ide.remoteBusy}
          title={`Open ${ide.activeRemoteHost}:${ide.remoteDirPath} in a full Scarp project tab`}
          onclick={() => void ide.openRemoteProject(ide.activeRemoteHost!, ide.remoteDirPath)}
        >
          Open Folder as Project Tab
        </button>
      </div>

      <div class="path-bar">
        <button type="button" class="up-btn" title="Parent Directory" onclick={goParentDir}>
          ↑
        </button>
        <input
          class="path-input"
          bind:value={pathInput}
          placeholder="/etc or ~"
          onkeydown={(e) => {
            if (e.key === "Enter") submitPath();
          }}
        />
        <button type="button" class="go-btn" onclick={submitPath}>Go</button>
      </div>

      {#if creatingKind}
        <div class="inline-row">
          <input
            class="inline-input"
            bind:value={createName}
            placeholder={creatingKind === "dir" ? "New folder name..." : "New file name..."}
            onkeydown={(e) => {
              if (e.key === "Enter") void submitCreate();
              if (e.key === "Escape") creatingKind = null;
            }}
          />
          <button type="button" class="mini-btn accent" onclick={() => void submitCreate()}>Add</button>
          <button type="button" class="mini-btn" onclick={() => (creatingKind = null)}>×</button>
        </div>
      {/if}

      <div class="file-list">
        {#if ide.remoteBusy && ide.remoteDirEntries.length === 0}
          <div class="empty">Loading remote directory...</div>
        {:else if ide.remoteDirEntries.length === 0}
          <div class="empty">Directory is empty.</div>
        {:else}
          {#each ide.remoteDirEntries as entry (entry.path)}
            {#if renamingPath === entry.path}
              <div class="inline-row">
                <input
                  class="inline-input"
                  bind:value={renameValue}
                  onkeydown={(e) => {
                    if (e.key === "Enter") void submitRename();
                    if (e.key === "Escape") renamingPath = null;
                  }}
                />
                <button type="button" class="mini-btn accent" onclick={() => void submitRename()}>OK</button>
              </div>
            {:else}
              <div class="file-row">
                <button
                  type="button"
                  class="file-main"
                  title={`${entry.path} (${entry.mode})`}
                  onclick={() => {
                    if (entry.isDir) {
                      void ide.browseRemoteDir(ide.activeRemoteHost!, entry.path);
                    } else {
                      void ide.openRemoteFile(ide.activeRemoteHost!, entry.path);
                    }
                  }}
                >
                  <FileIcon name={entry.name} isDir={entry.isDir} size={14} />
                  <span class="fname">{entry.name}</span>
                  {#if !entry.isDir}
                    <span class="fsize">{formatSize(entry.size)}</span>
                  {/if}
                </button>
                <div class="row-acts">
                  {#if entry.isDir}
                    <button
                      type="button"
                      class="row-btn"
                      title="Open this folder as a Remote Project Tab"
                      onclick={() => void ide.openRemoteProject(ide.activeRemoteHost!, entry.path)}
                    >
                      ↗
                    </button>
                  {/if}
                  <button
                    type="button"
                    class="row-btn"
                    title="Rename"
                    onclick={() => {
                      renamingPath = entry.path;
                      renameValue = entry.name;
                    }}
                  >
                    ✎
                  </button>
                  <button
                    type="button"
                    class="row-btn danger"
                    title={confirmDeleteFile === entry.path ? "Click again to delete" : "Delete"}
                    onclick={() => {
                      if (confirmDeleteFile === entry.path) {
                        confirmDeleteFile = null;
                        void ide.deleteRemoteEntry(ide.activeRemoteHost!, entry.path);
                      } else {
                        confirmDeleteFile = entry.path;
                      }
                    }}
                  >
                    {confirmDeleteFile === entry.path ? "!" : "×"}
                  </button>
                </div>
              </div>
            {/if}
          {/each}
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .remote-panel {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-surface);
  }

  .panel-header,
  .explorer-header {
    height: 30px;
    padding: 0 8px 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title,
  .exp-title {
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .tool-btn {
    height: 20px;
    padding: 0 6px;
    border-radius: 3px;
    font-size: 10.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .tool-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .icon-btn {
    min-width: 20px;
    height: 20px;
    padding: 0 4px;
    border-radius: 3px;
    font-size: 11px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .icon-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .host-form {
    padding: 8px 10px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    display: flex;
    flex-direction: column;
    gap: 6px;
    flex-shrink: 0;
  }

  .form-title {
    font-size: 11px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .field-row {
    display: flex;
    gap: 6px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 2px;
    flex: 1;
    min-width: 0;
  }

  .port-field {
    flex: 0 0 68px;
  }

  .field span {
    font-size: 10px;
    color: var(--text-muted);
  }

  .field input {
    height: 24px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 11.5px;
    font-family: var(--font-mono);
    outline: none;
    user-select: text;
  }

  .field input:focus {
    border-color: var(--accent);
  }

  .chk-row {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .form-actions {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    margin-top: 2px;
  }

  .btn-primary,
  .btn-secondary {
    height: 23px;
    padding: 0 9px;
    border-radius: 3px;
    font-size: 11px;
  }

  .btn-primary {
    background: var(--accent);
    color: #0b0e14;
    font-weight: 600;
  }

  .btn-primary:disabled {
    opacity: 0.5;
    cursor: default;
  }

  .btn-secondary {
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
  }

  .hosts-section {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 6px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .hosts-section.split {
    flex: 0 1 44%;
    max-height: 44%;
    flex-shrink: 0;
  }

  .host-card {
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    background: var(--bg-editor);
    padding: 6px 7px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .host-card.active {
    border-color: rgba(78, 142, 247, 0.55);
    background: rgba(78, 142, 247, 0.07);
  }

  .host-main {
    display: flex;
    align-items: flex-start;
    gap: 7px;
    cursor: pointer;
  }

  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: #555e70;
    margin-top: 4px;
    flex-shrink: 0;
  }

  .dot.online {
    background: #4fb878;
    box-shadow: 0 0 6px rgba(79, 184, 120, 0.55);
  }

  .host-meta {
    flex: 1;
    min-width: 0;
  }

  .host-name-row {
    display: flex;
    align-items: center;
    gap: 5px;
  }

  .host-alias {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .latency {
    font-size: 9.5px;
    font-family: var(--font-mono);
    color: var(--text-muted);
  }

  .badge {
    font-size: 9.5px;
    padding: 0 4px;
    border-radius: 2px;
    background: rgba(78, 142, 247, 0.18);
    color: #8ab4f8;
  }

  .host-sub {
    font-size: 10.5px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .host-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
  }

  .saved-dirs {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding-top: 4px;
    border-top: 1px solid rgba(255, 255, 255, 0.05);
  }

  .saved-dir-row {
    display: flex;
    align-items: center;
    gap: 3px;
    height: 20px;
    border-radius: 3px;
  }

  .saved-dir-row:hover {
    background: rgba(255, 255, 255, 0.05);
  }

  .saved-dir-btn {
    flex: 1;
    min-width: 0;
    height: 100%;
    padding: 0 4px;
    display: flex;
    align-items: center;
    gap: 5px;
    text-align: left;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-secondary);
  }

  .saved-dir-btn:hover {
    color: var(--text-primary);
  }

  .saved-dir-btn span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .saved-dir-del {
    width: 16px;
    height: 16px;
    border-radius: 2px;
    font-size: 11px;
    color: var(--text-muted);
    opacity: 0;
  }

  .saved-dir-row:hover .saved-dir-del {
    opacity: 1;
  }

  .saved-dir-del:hover {
    color: #f08992;
    background: rgba(222, 93, 104, 0.18);
  }

  .mini-btn {
    height: 19px;
    padding: 0 6px;
    border-radius: 3px;
    font-size: 10px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .mini-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .mini-btn.accent {
    background: rgba(78, 142, 247, 0.16);
    border-color: rgba(78, 142, 247, 0.4);
    color: #8ab4f8;
  }

  .mini-btn.danger:hover {
    background: rgba(222, 93, 104, 0.2);
    border-color: rgba(222, 93, 104, 0.5);
    color: #f08992;
  }

  .explorer-section {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border-top: 1px solid var(--border-strong);
    overflow: hidden;
  }

  .path-bar {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 5px 6px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .open-proj-bar {
    padding: 6px 6px 2px;
    background: var(--bg-bar);
  }

  .open-proj-btn {
    width: 100%;
    height: 24px;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 600;
    background: #366bd6;
    color: #ffffff;
  }

  .open-proj-btn:hover:not(:disabled) {
    background: #4278e6;
  }

  .open-proj-btn:disabled {
    opacity: 0.5;
  }

  .up-btn,
  .go-btn {
    height: 22px;
    padding: 0 6px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .up-btn:hover,
  .go-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .path-input {
    flex: 1;
    min-width: 0;
    height: 22px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 11px;
    outline: none;
    user-select: text;
  }

  .path-input:focus {
    border-color: var(--accent);
  }

  .inline-row {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 6px;
    background: var(--bg-editor);
    border-bottom: 1px solid var(--border-subtle);
  }

  .inline-input {
    flex: 1;
    min-width: 0;
    height: 21px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--accent);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 11px;
    outline: none;
    user-select: text;
  }

  .file-list {
    flex: 1;
    overflow-y: auto;
    padding: 3px 0;
  }

  .file-row {
    display: flex;
    align-items: center;
    height: 24px;
    padding: 0 6px 0 8px;
  }

  .file-row:hover {
    background: var(--bg-hover);
  }

  .file-main {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 6px;
    text-align: left;
    color: var(--text-primary);
    font-size: 12px;
  }

  .fname {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .fsize {
    font-size: 10px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .row-acts {
    display: none;
    align-items: center;
    gap: 2px;
    margin-left: 4px;
  }

  .file-row:hover .row-acts {
    display: inline-flex;
  }

  .row-btn {
    width: 18px;
    height: 18px;
    border-radius: 2px;
    font-size: 11px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .row-btn:hover {
    background: rgba(255, 255, 255, 0.1);
    color: var(--text-primary);
  }

  .row-btn.danger:hover {
    color: #f08992;
  }

  .empty {
    padding: 12px 10px;
    font-size: 11.5px;
    color: var(--text-muted);
    line-height: 1.45;
  }

  .empty code {
    font-family: var(--font-mono);
    color: var(--text-secondary);
  }
</style>
