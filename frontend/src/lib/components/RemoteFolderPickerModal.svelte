<script lang="ts">
  import { draggable } from "../actions/draggable";
  import { untrack } from "svelte";
  import * as RemoteService from "../../../bindings/scarp/internal/remote/service";
  import type { RemoteFileEntry } from "../../../bindings/scarp/internal/remote/models";
  import { ide } from "../state/ide.svelte";
  import FileIcon from "./FileIcon.svelte";

  let currentPath = $state("~");
  let pathInput = $state("~");
  let entries = $state<RemoteFileEntry[]>([]);
  let showHidden = $state(false);
  let loading = $state(false);
  let errorMsg = $state("");
  let loadSeq = 0;

  let picker = $derived(ide.remoteFolderPicker);
  let savedFolders = $derived(picker ? (ide.remoteRecentByHost[picker.alias] ?? []) : []);
  let visibleEntries = $derived(
    showHidden ? entries : entries.filter((e) => !e.name.startsWith(".")),
  );
  let dirsOnly = $derived(
    [...visibleEntries.filter((e) => e.isDir)].sort((a, b) => {
      const aDot = a.name.startsWith(".");
      const bDot = b.name.startsWith(".");
      if (aDot !== bDot) return aDot ? 1 : -1;
      return a.name.localeCompare(b.name);
    }),
  );
  let filesOnly = $derived(visibleEntries.filter((e) => !e.isDir));

  async function loadDir(alias: string, targetPath: string) {
    const seq = ++loadSeq;
    loading = true;
    errorMsg = "";
    try {
      const listing = await RemoteService.ListRemoteDir(alias, targetPath || "~");
      if (seq !== loadSeq) return;
      if (listing) {
        currentPath = listing.path || targetPath;
        pathInput = currentPath;
        entries = listing.entries ?? [];
      }
    } catch (err) {
      if (seq !== loadSeq) return;
      errorMsg = String(err ?? "Failed to list directory").replace(/^Error:\s*/i, "");
      entries = [];
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  $effect(() => {
    const p = ide.remoteFolderPicker;
    if (!p) return;
    const alias = p.alias;
    const initPath = p.initialPath || "~";
    untrack(() => {
      currentPath = initPath;
      pathInput = initPath;
      entries = [];
      errorMsg = "";
      void loadDir(alias, initPath);
    });
  });

  function goParent() {
    if (!picker) return;
    const clean = (currentPath || "/").replace(/\/+$/, "");
    if (!clean || clean === "/") {
      void loadDir(picker.alias, "/");
      return;
    }
    const idx = clean.lastIndexOf("/");
    const parent = idx <= 0 ? "/" : clean.slice(0, idx);
    void loadDir(picker.alias, parent);
  }

  function submitPath() {
    if (!picker) return;
    void loadDir(picker.alias, pathInput.trim() || "~");
  }

  function confirmOpen(targetPath: string) {
    if (!picker) return;
    const alias = picker.alias;
    const replaceRoot = picker.replaceRoot;
    ide.closeRemoteFolderPicker();
    void ide.openRemoteProject(alias, targetPath, replaceRoot);
  }
</script>

{#if picker}
  <div class="backdrop" role="presentation" onclick={() => ide.closeRemoteFolderPicker()}>
    <div
      use:draggable
      class="modal"
      role="dialog"
      aria-label="Open Remote Folder"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") ide.closeRemoteFolderPicker();
      }}
    >
      <div class="header">
        <div class="title-wrap">
          <span class="ssh-badge">SSH</span>
          <h3>Open Remote Folder — {picker.alias}</h3>
        </div>
        <button type="button" class="close-btn" onclick={() => ide.closeRemoteFolderPicker()}>
          ×
        </button>
      </div>

      {#if savedFolders.length > 0}
        <div class="recent-sec">
          <div class="sec-lbl">Saved Folders on {picker.alias}</div>
          <div class="recent-list">
            {#each savedFolders as folder (folder)}
              <div class="recent-chip">
                <button
                  type="button"
                  class="recent-open"
                  title={`Open ${folder} in project tab`}
                  onclick={() => confirmOpen(folder)}
                >
                  <FileIcon name={folder} isDir={true} size={13} />
                  <span>{folder}</span>
                </button>
                <button
                  type="button"
                  class="recent-del"
                  title="Forget saved folder"
                  onclick={() => void ide.removeRememberedRemoteFolder(picker.alias, folder)}
                >
                  ×
                </button>
              </div>
            {/each}
          </div>
        </div>
      {/if}

      <div class="path-bar">
        <button type="button" class="nav-btn" title="Parent Directory" onclick={goParent}>↑</button>
        <button
          type="button"
          class="nav-btn"
          title="Home (~)"
          onclick={() => void loadDir(picker.alias, "~")}
        >
          ~
        </button>
        <button
          type="button"
          class="nav-btn"
          title="Root (/)"
          onclick={() => void loadDir(picker.alias, "/")}
        >
          /
        </button>
        <input
          class="path-input"
          bind:value={pathInput}
          placeholder="/srv/app or /var/www"
          onkeydown={(e) => {
            if (e.key === "Enter") submitPath();
          }}
        />
        <button type="button" class="nav-btn primary-sm" onclick={submitPath}>Go</button>
        <button
          type="button"
          class="nav-btn"
          class:primary-sm={showHidden}
          title="Toggle hidden dotfiles/folders"
          onclick={() => (showHidden = !showHidden)}
        >
          .*
        </button>
      </div>

      <div class="browser-body">
        {#if loading}
          <div class="state-msg">Loading {pathInput} on {picker.alias}...</div>
        {:else if errorMsg}
          <div class="state-msg err">{errorMsg}</div>
        {:else if entries.length === 0}
          <div class="state-msg">
            Empty directory ({currentPath}). You can still open this folder.
          </div>
        {:else}
          {#each dirsOnly as entry (entry.path)}
            <div class="dir-row">
              <button
                type="button"
                class="dir-main"
                onclick={() => void loadDir(picker.alias, entry.path)}
              >
                <FileIcon name={entry.name} isDir={true} size={15} />
                <span class="entry-name">{entry.name}</span>
              </button>
              <button
                type="button"
                class="open-this-btn"
                title={`Open ${entry.path} as project`}
                onclick={() => confirmOpen(entry.path)}
              >
                Open
              </button>
            </div>
          {/each}
          {#each filesOnly as entry (entry.path)}
            <div class="file-row">
              <FileIcon name={entry.name} isDir={false} size={14} />
              <span class="entry-name">{entry.name}</span>
            </div>
          {/each}
        {/if}
      </div>

      <div class="footer">
        <span class="cur-path" title={currentPath}>Selected: <code>{currentPath}</code></span>
        <div class="footer-acts">
          <button type="button" class="btn" onclick={() => ide.closeRemoteFolderPicker()}>
            Cancel
          </button>
          <button
            type="button"
            class="btn primary"
            disabled={loading || !currentPath}
            onclick={() => confirmOpen(currentPath)}
          >
            Open Folder &amp; Remember
          </button>
        </div>
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: var(--backdrop);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 210;
  }

  .modal {
    width: min(620px, 90vw);
    height: min(520px, 82vh);
    display: flex;
    flex-direction: column;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 24px 64px var(--shadow-color);
    overflow: hidden;
  }

  .header {
    height: 36px;
    padding: 0 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-hover);
    border-bottom: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .title-wrap {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }

  .ssh-badge {
    font-family: var(--font-mono);
    font-size: 9.5px;
    font-weight: 700;
    padding: 0 5px;
    height: 16px;
    line-height: 16px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--green) 18%, transparent);
    border: 1px solid color-mix(in srgb, var(--green) 45%, transparent);
    color: var(--green);
  }

  h3 {
    margin: 0;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .close-btn {
    width: 22px;
    height: 22px;
    border-radius: 3px;
    font-size: 16px;
    color: var(--text-muted);
  }

  .close-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .recent-sec {
    padding: 8px 12px;
    border-bottom: 1px solid var(--border-strong);
    background: var(--bg-surface);
    display: flex;
    flex-direction: column;
    gap: 5px;
    flex-shrink: 0;
  }

  .sec-lbl {
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-muted);
  }

  .recent-list {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .recent-chip {
    display: inline-flex;
    align-items: center;
    border-radius: 4px;
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
    overflow: hidden;
  }

  .recent-open {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 22px;
    padding: 0 7px;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-primary);
  }

  .recent-open:hover {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
  }

  .recent-del {
    width: 19px;
    height: 22px;
    font-size: 12px;
    color: var(--text-muted);
    border-left: 1px solid var(--border-strong);
  }

  .recent-del:hover {
    background: color-mix(in srgb, var(--red) 22%, transparent);
    color: var(--red);
  }

  .path-bar {
    padding: 8px 12px;
    display: flex;
    align-items: center;
    gap: 5px;
    background: var(--bg-hover);
    border-bottom: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .nav-btn {
    height: 26px;
    min-width: 26px;
    padding: 0 7px;
    border-radius: 4px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    font-family: var(--font-mono);
    font-size: 11.5px;
  }

  .nav-btn:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .nav-btn.primary-sm {
    font-family: var(--font-ui);
    color: var(--accent-text);
    border-color: color-mix(in srgb, var(--accent) 45%, transparent);
  }

  .path-input {
    flex: 1;
    min-width: 0;
    height: 26px;
    padding: 0 8px;
    border-radius: 4px;
    border: 1px solid var(--border-strong);
    background: var(--bg-bar);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 12px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .path-input:focus {
    border-color: var(--accent);
  }

  .browser-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 6px;
    background: var(--bg-surface);
  }

  .state-msg {
    padding: 18px 12px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .state-msg.err {
    color: var(--red);
    font-family: var(--font-mono);
    font-size: 11.5px;
  }

  .dir-row {
    height: 28px;
    padding: 0 6px;
    border-radius: 4px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .dir-row:hover {
    background: color-mix(in srgb, var(--text-primary) 6%, transparent);
  }

  .dir-main {
    flex: 1;
    min-width: 0;
    height: 100%;
    display: flex;
    align-items: center;
    gap: 7px;
    text-align: left;
    color: var(--text-primary);
    font-size: 12.5px;
  }

  .open-this-btn {
    height: 20px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 10.5px;
    background: color-mix(in srgb, var(--accent) 16%, transparent);
    border: 1px solid color-mix(in srgb, var(--accent) 42%, transparent);
    color: var(--accent-text);
    opacity: 0;
  }

  .dir-row:hover .open-this-btn {
    opacity: 1;
  }

  .open-this-btn:hover {
    background: var(--accent-fill);
    color: var(--on-accent);
    border-color: transparent;
  }

  .file-row {
    height: 24px;
    padding: 0 6px;
    display: flex;
    align-items: center;
    gap: 7px;
    color: var(--text-muted);
    font-size: 12px;
    opacity: 0.65;
  }

  .entry-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .footer {
    height: 44px;
    padding: 0 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    background: var(--bg-hover);
    border-top: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .cur-path {
    font-size: 11px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .cur-path code {
    font-family: var(--font-mono);
    color: var(--text-primary);
  }

  .footer-acts {
    display: flex;
    gap: 6px;
    flex-shrink: 0;
  }

  .btn {
    height: 27px;
    padding: 0 12px;
    border-radius: 4px;
    font-size: 12px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .btn:hover {
    background: var(--border-strong);
  }

  .btn.primary {
    background: var(--accent-fill);
    border-color: transparent;
    color: var(--on-accent);
    font-weight: 500;
  }

  .btn.primary:hover:not(:disabled) {
    background: var(--accent-fill);
  }

  .btn.primary:disabled {
    opacity: 0.6;
  }
</style>
