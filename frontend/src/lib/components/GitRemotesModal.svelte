<script lang="ts">
  import { draggable } from "../actions/draggable";
  import { ide } from "../state/ide.svelte";

  let newName = $state("");
  let newURL = $state("");
  let editingName = $state<string | null>(null);
  let editURL = $state("");
  let editNewName = $state("");

  function close() {
    editingName = null;
    ide.remotesModalOpen = false;
  }

  async function submitAdd() {
    if (!newName.trim() || !newURL.trim()) return;
    await ide.addRemote(newName.trim(), newURL.trim());
    newName = "";
    newURL = "";
  }

  function startEdit(name: string, url: string) {
    editingName = name;
    editNewName = name;
    editURL = url;
  }

  async function saveEdit(origName: string) {
    if (!editNewName.trim() || !editURL.trim()) return;
    const targetName = editNewName.trim();
    if (targetName !== origName) {
      await ide.renameRemote(origName, targetName);
    }
    await ide.setRemoteURL(targetName, editURL.trim());
    editingName = null;
  }
</script>

{#if ide.remotesModalOpen}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="modal-backdrop" onclick={close}>
    <div
      use:draggable
      class="modal-card"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") close();
      }}
      role="dialog"
      tabindex="-1"
      aria-label="Manage Git Remotes"
    >
      <div class="modal-hdr">
        <div class="hdr-title">
          <span>Manage Git Remotes</span>
          <span class="hdr-cnt">{ide.gitRemotes.length}</span>
        </div>
        <div class="hdr-acts">
          <button
            type="button"
            class="btn"
            onclick={() => void ide.fetchPruneRepo()}
            title="Fetch all remotes and prune deleted branches"
          >
            Fetch &amp; Prune
          </button>
          <button type="button" class="hdr-btn" onclick={close}>✕</button>
        </div>
      </div>

      <div class="body">
        {#if ide.gitRemotes.length === 0}
          <div class="empty">
            No remotes configured yet. Add one below (e.g. <code>origin</code>).
          </div>
        {:else}
          <div class="remote-list">
            {#each ide.gitRemotes as r (r.name)}
              <div class="remote-row">
                {#if editingName === r.name}
                  <input class="in-name" bind:value={editNewName} placeholder="origin" />
                  <input
                    class="in-url"
                    bind:value={editURL}
                    placeholder="git@github.com:user/repo.git"
                  />
                  <button type="button" class="btn primary" onclick={() => void saveEdit(r.name)}>
                    Save
                  </button>
                  <button type="button" class="btn" onclick={() => (editingName = null)}>
                    Cancel
                  </button>
                {:else}
                  <span class="r-name">{r.name}</span>
                  <span class="r-url" title={r.fetchUrl}>{r.fetchUrl}</span>
                  <div class="r-acts">
                    <button type="button" class="btn" onclick={() => startEdit(r.name, r.fetchUrl)}>
                      Edit
                    </button>
                    <button
                      type="button"
                      class="btn danger"
                      onclick={() => void ide.removeRemote(r.name)}
                    >
                      Remove
                    </button>
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        {/if}

        <div class="add-box">
          <div class="add-title">Add Remote</div>
          <div class="add-row">
            <input
              class="in-name"
              bind:value={newName}
              placeholder="upstream"
              onkeydown={(e) => {
                if (e.key === "Enter") void submitAdd();
              }}
            />
            <input
              class="in-url"
              bind:value={newURL}
              placeholder="https://github.com/owner/repo.git or git@github.com:owner/repo.git"
              onkeydown={(e) => {
                if (e.key === "Enter") void submitAdd();
              }}
            />
            <button
              type="button"
              class="btn primary"
              disabled={!newName.trim() || !newURL.trim()}
              onclick={() => void submitAdd()}
            >
              Add
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
{/if}

<style>
  .modal-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.58);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 900;
  }
  .modal-card {
    width: min(680px, 92vw);
    background: var(--bg-panel);
    border: 1px solid var(--border);
    border-radius: 8px;
    box-shadow: 0 22px 54px rgba(0, 0, 0, 0.55);
    overflow: hidden;
  }
  .modal-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 14px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
  }
  .hdr-title {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 600;
    font-size: 13px;
    color: var(--text-primary);
  }
  .hdr-cnt {
    font-size: 11px;
    padding: 0 6px;
    border-radius: 9px;
    background: var(--bg-elevated);
    color: var(--text-muted);
    font-family: var(--font-mono);
  }
  .hdr-acts {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .hdr-btn {
    width: 24px;
    height: 24px;
    border-radius: 4px;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .hdr-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .body {
    padding: 12px 14px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .empty {
    padding: 18px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12px;
  }
  .remote-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .remote-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 10px;
    border-radius: 5px;
    background: var(--bg-editor);
    border: 1px solid var(--border);
  }
  .r-name {
    font-family: var(--font-mono);
    font-size: 12px;
    font-weight: 600;
    color: var(--accent-text);
    min-width: 84px;
  }
  .r-url {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
  }
  .r-acts {
    display: flex;
    gap: 5px;
  }
  .add-box {
    border-top: 1px solid var(--border);
    padding-top: 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .add-title {
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.4px;
    color: var(--text-muted);
  }
  .add-row {
    display: flex;
    gap: 8px;
  }
  .in-name {
    width: 110px;
    height: 28px;
    padding: 0 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .in-url {
    flex: 1;
    height: 28px;
    padding: 0 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .btn {
    height: 26px;
    padding: 0 10px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 12px;
    cursor: pointer;
  }
  .btn:hover:not(:disabled) {
    background: var(--bg-elevated);
  }
  .btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
  .btn.danger {
    color: #eb5c66;
    border-color: rgba(235, 92, 102, 0.35);
  }
</style>
