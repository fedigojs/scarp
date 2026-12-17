<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  let newName = $state("");
  let newURL = $state("");
  let editingName = $state<string | null>(null);
  let editURL = $state("");
  let editNewName = $state("");

  function close() {
    editingName = null;
    ide.closeRemotesModal();
  }

  // The usual first remote is "origin": prefill it when there is none.
  $effect(() => {
    if (ide.remotesModalOpen && ide.gitRemotes.length === 0 && !newName) newName = "origin";
  });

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
    // A failed rename leaves the remote as it was: don't go on and change its URL.
    if (targetName !== origName && !(await ide.renameRemote(origName, targetName))) return;
    const current = ide.gitRemotes.find((r) => r.name === targetName)?.fetchUrl;
    if (current !== editURL.trim()) await ide.setRemoteURL(targetName, editURL.trim());
    editingName = null;
  }
</script>

{#if ide.remotesModalOpen}
  <Dialog
    title="Git Remotes"
    subtitle={`${ide.gitRemotes.length} configured`}
    width={680}
    flush
    onclose={close}
  >
    {#snippet titlebarExtra()}
      <button
        type="button"
        class="dlg-btn small"
        onclick={() => void ide.fetchPruneRepo()}
        title="Fetch all remotes and prune deleted branches"
      >
        Fetch and Prune
      </button>
    {/snippet}

    {#if ide.remotesModalReason === "push"}
      <div class="reason">
        There is nowhere to push yet. Add a remote (usually <code>origin</code>) with the URL of the
        repository on your Git host; the push continues once it's added.
      </div>
    {/if}
    <div class="table">
      <div class="thead">
        <span>Name</span>
        <span>URL</span>
        <span></span>
      </div>
      {#if ide.gitRemotes.length === 0}
        <div class="dlg-empty">
          No remotes yet. Add one below, usually named <code>origin</code>, or
          <button type="button" class="linkish" onclick={() => ide.openCreateRemoteRepo()}>
            create the repository on GitHub
          </button>.
        </div>
      {:else}
        {#each ide.gitRemotes as r (r.name)}
          <div class="trow" class:editing={editingName === r.name}>
            {#if editingName === r.name}
              <input class="dlg-input" bind:value={editNewName} placeholder="origin" />
              <input
                class="dlg-input mono"
                bind:value={editURL}
                placeholder="git@github.com:owner/repo.git"
              />
              <span class="acts">
                <button
                  type="button"
                  class="dlg-btn small primary"
                  onclick={() => void saveEdit(r.name)}
                >
                  Save
                </button>
                <button type="button" class="dlg-btn small" onclick={() => (editingName = null)}>
                  Cancel
                </button>
              </span>
            {:else}
              <span class="name">{r.name}</span>
              <span class="url-cell">
                <span class="url" title={r.fetchUrl}>{r.fetchUrl}</span>
                {#if ide.remoteTests[r.name]}
                  {@const t = ide.remoteTests[r.name]}
                  {#if t === "testing"}
                    <span class="test">Testing…</span>
                  {:else if t.ok}
                    <span class="test ok">
                      ✓ Reachable{t.empty
                        ? ": empty repository"
                        : ` · ${t.branches} branch${t.branches === 1 ? "" : "es"}`}
                    </span>
                  {:else}
                    <span class="test bad" title={t.error}>✗ {t.error}</span>
                  {/if}
                {/if}
              </span>
              <span class="acts">
                <button
                  type="button"
                  class="dlg-btn small"
                  disabled={ide.remoteTests[r.name] === "testing"}
                  title="Check that this remote can be reached with the project's Git account"
                  onclick={() => void ide.testRemote(r.name)}
                >
                  Test
                </button>
                <button
                  type="button"
                  class="dlg-btn small"
                  onclick={() => startEdit(r.name, r.fetchUrl)}
                >
                  Edit
                </button>
                <button
                  type="button"
                  class="dlg-btn small"
                  onclick={() => void ide.removeRemote(r.name)}
                >
                  Remove
                </button>
              </span>
            {/if}
          </div>
        {/each}
      {/if}
    </div>

    <div class="add">
      <div class="dlg-section">Add remote</div>
      <div class="trow add-row">
        <input
          class="dlg-input"
          bind:value={newName}
          placeholder="Name"
          onkeydown={(e) => {
            if (e.key === "Enter") void submitAdd();
          }}
        />
        <input
          class="dlg-input mono"
          bind:value={newURL}
          placeholder="https://github.com/owner/repo.git"
          onkeydown={(e) => {
            if (e.key === "Enter") void submitAdd();
          }}
        />
        <span class="acts">
          <button
            type="button"
            class="dlg-btn small primary"
            disabled={!newName.trim() || !newURL.trim()}
            onclick={() => void submitAdd()}
          >
            Add
          </button>
        </span>
      </div>
    </div>

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close}>Done</button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .table {
    margin: 12px 16px 0;
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    overflow: hidden;
    background: var(--bg-input);
  }

  .thead,
  .trow {
    display: grid;
    grid-template-columns: 120px minmax(0, 1fr) 190px;
    align-items: center;
    gap: 10px;
    padding: 0 10px;
  }

  .thead {
    height: 24px;
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-strong);
    font-size: 11px;
    font-weight: 600;
    color: var(--text-secondary);
  }

  .trow {
    min-height: 32px;
    border-bottom: 1px solid var(--border-subtle);
  }

  .trow:last-child {
    border-bottom: none;
  }

  .trow:hover:not(.editing) {
    background: var(--bg-hover);
  }

  .name {
    font-weight: 600;
  }

  .url {
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    -webkit-user-select: text;
    user-select: text;
  }

  .url-cell {
    display: flex;
    flex-direction: column;
    min-width: 0;
    padding: 4px 0;
  }

  .test {
    font-size: 11px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .test.ok {
    color: var(--green);
  }

  .test.bad {
    color: var(--red);
  }

  .reason {
    margin: 12px 16px 0;
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--accent-soft);
    font-size: 12px;
    line-height: 1.45;
  }

  .acts {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
  }

  .add {
    padding: 4px 16px 14px;
  }

  .add-row {
    padding: 0;
  }

  .add-row:hover {
    background: none;
  }

  .linkish {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: var(--cursor-action);
    font: inherit;
  }

  code {
    font-family: var(--font-mono);
    font-size: 11px;
  }
</style>
