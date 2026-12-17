<script lang="ts">
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";
  import FileIcon from "./FileIcon.svelte";
  import PathInput from "../ui/PathInput.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import type { SSHHost } from "../../../bindings/scarp/internal/remote/models";

  let filterText = $state("");
  let formOpen = $state(false);
  let editingAlias = $state("");
  let fAlias = $state("");
  let fHostName = $state("");
  let fUser = $state("root");
  let fPort = $state(22);
  let fIdentityFile = $state("");
  let fProxyJump = $state("");
  let fForwardAgent = $state(false);
  let fHelperPolicy = $state<"ask" | "auto" | "never">("ask");
  let fAuth = $state<"key" | "password">("key");
  let fPassword = $state("");
  let fSavePassword = $state(true);
  let fHasSavedPassword = $state(false);
  let savingHost = $state(false);

  let ctxMenu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  let pathInput = $state("~");
  let creatingKind = $state<"file" | "dir" | null>(null);
  let createName = $state("");
  let renamingPath = $state<string | null>(null);
  let renameValue = $state("");

  let filteredHosts = $derived.by(() => {
    const q = filterText.trim().toLowerCase();
    if (!q) return ide.sshHosts;
    return ide.sshHosts.filter(
      (h) =>
        h.alias.toLowerCase().includes(q) ||
        h.hostName.toLowerCase().includes(q) ||
        h.user.toLowerCase().includes(q),
    );
  });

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
    fHelperPolicy = "ask";
    fAuth = "key";
    fPassword = "";
    fSavePassword = true;
    fHasSavedPassword = false;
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
    const pol = ide.helperPolicyByHost[h.alias];
    fHelperPolicy = pol === "auto" || pol === "never" ? pol : "ask";
    fAuth = "key";
    fPassword = "";
    fSavePassword = true;
    fHasSavedPassword = false;
    formOpen = true;
    void ide.getSSHHostAuth(h.alias).then((a) => {
      if (!a || editingAlias !== h.alias) return;
      fAuth = a.mode === "password" ? "password" : "key";
      fSavePassword = a.mode === "password" ? a.savePassword : true;
      fHasSavedPassword = a.hasSavedPassword;
    });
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
          // A new password host gets no key line; an edited one keeps it for switching back.
          identityFile: fAuth === "password" && !editingAlias ? "" : fIdentityFile.trim(),
          proxyJump: fProxyJump.trim(),
          forwardAgent: fForwardAgent,
          connected: false,
        },
        editingAlias,
      );
      await ide.setSSHHostAuth(fAlias.trim(), editingAlias, fAuth, fSavePassword, fPassword);
      fPassword = "";
      await ide.setRemoteHelperPolicy(fAlias.trim(), fHelperPolicy);
      formOpen = false;
    } finally {
      savingHost = false;
    }
  }

  function openHostMenu(e: MouseEvent, h: SSHHost) {
    e.preventDefault();
    const items: ContextMenuItem[] = [
      {
        label: "Connect in New Project Tab",
        action: () => void ide.connectRemoteTab(h.alias),
      },
      {
        label: "Choose Folder...",
        action: () => ide.openRemoteFolderPicker(h.alias),
      },
      {
        label: "Open SSH Terminal",
        action: () => void ide.openSSHTerminal(h.alias),
      },
      {
        label: "Open Docker Services",
        action: () => ide.openDockerPanel(h.alias),
      },
      {
        label: "Quick Browse Files in Sidebar",
        action: () => void ide.connectSSHHost(h.alias),
      },
      { divider: true },
      {
        label:
          ide.helperStatuses[h.alias]?.state === "running"
            ? "Helper: Restart"
            : ide.helperStatuses[h.alias]?.state === "outdated"
              ? "Helper: Update…"
              : "Helper: Install now",
        action: () =>
          ide.helperStatuses[h.alias]?.state === "running"
            ? void ide.restartRemoteHelper(h.alias)
            : void ide.installRemoteHelper(h.alias),
      },
      {
        label: "Helper: Remove from server…",
        danger: true,
        action: () => void ide.removeRemoteHelper(h.alias),
      },
      { divider: true },
      ...(h.connected
        ? [
            {
              label: "Disconnect Session",
              action: () => void ide.disconnectSSHHost(h.alias),
            },
          ]
        : []),
      {
        label: "Edit Host...",
        action: () => startEditHost(h),
      },
      {
        label: "Remove from ~/.ssh/config",
        danger: true,
        action: () => void ide.deleteSSHHost(h.alias),
      },
    ];
    ctxMenu = { x: e.clientX, y: e.clientY, items };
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
      <button type="button" class="icon-btn" title="Add SSH Host" onclick={startAddHost}>
        <svg
          viewBox="0 0 16 16"
          width="12"
          height="12"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
        >
          <path d="M8 3.2v9.6M3.2 8h9.6" stroke-linecap="round" />
        </svg>
      </button>
      <button
        type="button"
        class="icon-btn"
        title="Edit ~/.ssh/config"
        onclick={() => void ide.openSSHConfigFile()}
      >
        <svg
          viewBox="0 0 16 16"
          width="12"
          height="12"
          fill="none"
          stroke="currentColor"
          stroke-width="1.35"
        >
          <path d="M4 2h5.2L12.5 5.3V14H4V2Z" />
          <path d="M6.2 8h3.6M6.2 10.6h2.6" stroke-linecap="round" />
        </svg>
      </button>
      <button
        type="button"
        class="icon-btn"
        title="Reload ~/.ssh/config"
        onclick={() => void ide.refreshSSHHosts()}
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
    </div>
  </div>

  {#if ide.sshHosts.length > 5 && !formOpen}
    <div class="filter-wrap">
      <input class="filter-input" bind:value={filterText} placeholder="Filter servers..." />
    </div>
  {/if}

  {#if formOpen}
    <div class="host-form">
      <div class="form-title">{editingAlias ? `Edit Host: ${editingAlias}` : "New SSH Host"}</div>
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
        <span>HostName</span>
        <input bind:value={fHostName} placeholder="10.0.1.42 or host.example.com" />
      </label>
      <label class="field">
        <span>User</span>
        <input bind:value={fUser} placeholder="ubuntu / root" />
      </label>
      <label class="field">
        <span>Authentication</span>
        <select bind:value={fAuth}>
          <option value="key">SSH key</option>
          <option value="password">Password</option>
        </select>
      </label>
      {#if fAuth === "key"}
        <label class="field">
          <span>IdentityFile (optional)</span>
          <PathInput
            bind:value={fIdentityFile}
            title="Choose SSH Private Key"
            startDir="~/.ssh"
            home
            placeholder="~/.ssh/id_ed25519"
          />
        </label>
      {:else}
        <label class="chk-row">
          <input type="checkbox" bind:checked={fSavePassword} />
          <span>Save password in Keychain</span>
        </label>
        {#if fSavePassword}
          <label class="field">
            <span>Password</span>
            <input
              type="password"
              bind:value={fPassword}
              autocomplete="off"
              placeholder={fHasSavedPassword
                ? "Saved in Keychain (type to replace)"
                : "Asked on first connect if empty"}
            />
          </label>
        {:else}
          <div class="field-hint">Scarp will ask for the password on each connect.</div>
        {/if}
      {/if}
      <label class="field">
        <span>ProxyJump (optional)</span>
        <input bind:value={fProxyJump} placeholder="bastion" />
      </label>
      <label class="field">
        <span>Scarp Helper (<code>~/.scarp-server</code>)</span>
        <select bind:value={fHelperPolicy}>
          <option value="ask">Ask on first connection</option>
          <option value="auto">Install automatically</option>
          <option value="never">Don't install (plain SSH)</option>
        </select>
      </label>
      <label class="chk-row">
        <input type="checkbox" bind:checked={fForwardAgent} />
        <span>ForwardAgent</span>
      </label>
      <div class="form-actions">
        <button type="button" class="btn-secondary" onclick={() => (formOpen = false)}>
          Cancel
        </button>
        <button
          type="button"
          class="btn-primary"
          disabled={savingHost || !fAlias.trim() || !fHostName.trim()}
          onclick={() => void submitHost()}
        >
          {savingHost ? "Saving..." : "Save"}
        </button>
      </div>
    </div>
  {/if}

  <div class="hosts-section" class:split={!!ide.activeRemoteHost}>
    {#if ide.sshHosts.length === 0}
      <div class="empty">
        No hosts in <code>~/.ssh/config</code>. Click <strong>+</strong> to add a server.
      </div>
    {:else if filteredHosts.length === 0}
      <div class="empty">No matching servers.</div>
    {:else}
      {#each filteredHosts as h (h.alias)}
        {@const info = ide.sshConnectedInfo[h.alias]}
        {@const isOpenTab = ide.projects.some((p) => p.remoteHost === h.alias)}
        {@const savedDirs = ide.remoteRecentByHost[h.alias] ?? []}
        <div class="host-group" class:connected={h.connected || isOpenTab}>
          <div
            class="host-row"
            class:active={ide.activeProject?.remoteHost === h.alias}
            role="button"
            tabindex="0"
            title={`Click to connect · Right-click for options\n${h.user ? `${h.user}@` : ""}${h.hostName}${h.port && h.port !== 22 ? `:${h.port}` : ""}`}
            onclick={() => void ide.connectRemoteTab(h.alias)}
            oncontextmenu={(e) => openHostMenu(e, h)}
            onkeydown={(e) => {
              if (e.key === "Enter") void ide.connectRemoteTab(h.alias);
            }}
          >
            <span class="dot" class:online={h.connected}></span>
            <div class="host-text">
              <div class="host-line1">
                <span class="host-alias">{h.alias}</span>
                {#if info?.latencyMs}
                  <span class="latency">{info.latencyMs}ms</span>
                {/if}
              </div>
              <div class="host-sub">
                {h.user ? `${h.user}@` : ""}{h.hostName}{h.port && h.port !== 22
                  ? `:${h.port}`
                  : ""}
              </div>
            </div>

            <div class="hover-acts">
              <button
                type="button"
                class="hact"
                title="Open SSH Terminal"
                onclick={(e) => {
                  e.stopPropagation();
                  void ide.openSSHTerminal(h.alias);
                }}
              >
                <svg
                  viewBox="0 0 16 16"
                  width="12"
                  height="12"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.45"
                >
                  <path
                    d="M2.5 4.5 6.2 8 2.5 11.5M7.5 11.5h6"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
              <button
                type="button"
                class="hact"
                title="Open Docker Services"
                onclick={(e) => {
                  e.stopPropagation();
                  ide.openDockerPanel(h.alias);
                }}
              >
                <svg
                  viewBox="0 0 16 16"
                  width="12"
                  height="12"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.3"
                >
                  <rect x="2.4" y="6.8" width="2.4" height="2.3" rx="0.2" />
                  <rect x="5.5" y="6.8" width="2.4" height="2.3" rx="0.2" />
                  <rect x="8.6" y="6.8" width="2.4" height="2.3" rx="0.2" />
                  <rect x="5.5" y="3.9" width="2.4" height="2.3" rx="0.2" />
                  <path d="M1.8 10.2h11.2c.4 1.8-1 3.3-4.1 3.3H5.2c-2.1 0-3.4-1.2-3.4-3.3Z" />
                </svg>
              </button>
              <button
                type="button"
                class="hact"
                title="More Actions..."
                onclick={(e) => {
                  e.stopPropagation();
                  openHostMenu(e, h);
                }}
              >
                ⋯
              </button>
            </div>
          </div>

          {#if savedDirs.length > 0}
            <div class="saved-dirs">
              {#each savedDirs as dir (dir)}
                <div class="saved-dir-row">
                  <button
                    type="button"
                    class="saved-dir-btn"
                    title={`Open ${h.alias}:${dir}`}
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
          <button type="button" class="mini-btn accent" onclick={() => void submitCreate()}>
            Add
          </button>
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
                <button type="button" class="mini-btn accent" onclick={() => void submitRename()}>
                  OK
                </button>
              </div>
            {:else}
              <div class="file-row">
                <button
                  type="button"
                  class="file-main"
                  title={entry.path}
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
                      title="Open folder as Remote Project Tab"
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
                    title="Delete"
                    onclick={() => void ide.deleteRemoteEntry(ide.activeRemoteHost!, entry.path)}
                  >
                    ×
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

{#if ctxMenu}
  <ContextMenu x={ctxMenu.x} y={ctxMenu.y} items={ctxMenu.items} onClose={() => (ctxMenu = null)} />
{/if}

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
    height: 31px;
    padding: 0 6px 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title,
  .exp-title {
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.05em;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 2px;
  }

  .icon-btn {
    width: 21px;
    height: 21px;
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

  .filter-wrap {
    padding: 5px 6px 3px;
    flex-shrink: 0;
  }

  .filter-input {
    width: 100%;
    height: 22px;
    padding: 0 7px;
    border-radius: 3px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 11px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .filter-input:focus {
    border-color: var(--accent);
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

  .field :global(input) {
    height: 23px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 11.5px;
    font-family: var(--font-mono);
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .field :global(input:focus) {
    border-color: var(--accent);
  }

  .chk-row {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .field-hint {
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .form-actions {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    margin-top: 2px;
  }

  .btn-primary,
  .btn-secondary {
    height: 22px;
    padding: 0 9px;
    border-radius: 3px;
    font-size: 11px;
  }

  .btn-primary {
    background: var(--accent-fill);
    color: var(--on-accent);
    font-weight: 600;
  }

  .btn-primary:disabled {
    opacity: 0.6;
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
    padding: 4px 4px 12px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .hosts-section.split {
    flex: 0 1 44%;
    max-height: 44%;
    flex-shrink: 0;
  }

  .host-group {
    display: flex;
    flex-direction: column;
  }

  .host-row {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 4px 6px 4px 8px;
    border-radius: 4px;
    cursor: var(--cursor-action);
    position: relative;
  }

  .host-row:hover {
    background: var(--bg-hover);
  }

  .host-row.active {
    background: var(--bg-active);
  }

  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--border-strong);
    flex-shrink: 0;
  }

  .dot.online {
    background: var(--green);
    box-shadow: 0 0 5px color-mix(in srgb, var(--green) 55%, transparent);
  }

  .host-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .host-line1 {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
  }

  .host-alias {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .latency {
    font-size: 9.5px;
    font-family: var(--font-mono);
    color: var(--green);
    flex-shrink: 0;
  }

  .host-sub {
    font-size: 10px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .hover-acts {
    display: none;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
  }

  .host-row:hover .hover-acts {
    display: inline-flex;
  }

  .hact {
    width: 20px;
    height: 20px;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    font-size: 12px;
  }

  .hact:hover {
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
    color: var(--text-primary);
  }

  .saved-dirs {
    display: flex;
    flex-direction: column;
    padding: 0 4px 2px 21px;
  }

  .saved-dir-row {
    display: flex;
    align-items: center;
    gap: 2px;
    height: 20px;
    border-radius: 3px;
  }

  .saved-dir-row:hover {
    background: color-mix(in srgb, var(--text-primary) 5%, transparent);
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
    color: var(--text-muted);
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
    color: var(--red);
    background: color-mix(in srgb, var(--red) 18%, transparent);
  }

  .explorer-section {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border-top: 1px solid var(--border-strong);
    overflow: hidden;
  }

  .open-proj-bar {
    padding: 6px 6px 2px;
    background: var(--bg-bar);
  }

  .open-proj-btn {
    width: 100%;
    height: 23px;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 600;
    background: var(--accent-fill);
    color: var(--on-accent);
  }

  .open-proj-btn:hover:not(:disabled) {
    background: var(--accent-fill);
  }

  .path-bar {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 5px 6px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .up-btn,
  .go-btn,
  .mini-btn {
    height: 21px;
    padding: 0 6px;
    border-radius: 3px;
    font-size: 10.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .up-btn:hover,
  .go-btn:hover,
  .mini-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .mini-btn.accent {
    background: color-mix(in srgb, var(--accent) 16%, transparent);
    border-color: color-mix(in srgb, var(--accent) 40%, transparent);
    color: var(--accent-text);
  }

  .path-input {
    flex: 1;
    min-width: 0;
    height: 21px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 11px;
    outline: none;
    -webkit-user-select: text;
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
    -webkit-user-select: text;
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
    height: 23px;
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
    background: color-mix(in srgb, var(--text-primary) 10%, transparent);
    color: var(--text-primary);
  }

  .row-btn.danger:hover {
    color: var(--red);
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
