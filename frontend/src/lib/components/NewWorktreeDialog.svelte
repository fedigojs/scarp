<script lang="ts">
  // Creates a working tree: a second folder of the same repository on its own branch, to work
  // on something else in parallel (yourself or an agent) without touching this tree's files.
  import Dialog from "../ui/Dialog.svelte";
  import PathInput from "../ui/PathInput.svelte";
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";

  let kind = $state<"new" | "existing">("new");
  let newName = $state("");
  let base = $state("");
  let existing = $state("");
  let folder = $state("");
  let folderTouched = $state(false);
  let busy = $state(false);
  let error = $state("");
  let openedFor: string | null = null;

  let open = $derived(ide.newWorktreeFrom !== null);
  let locals = $derived(ide.gitBranches.filter((b) => !b.isRemote));
  /** Branches no tree has checked out: only those can go into a new tree. */
  let free = $derived(
    locals.filter((b) => !ide.gitWorktrees.some((w) => w.branch === b.name)).map((b) => b.name),
  );
  let branch = $derived(kind === "new" ? newName.trim() : existing);

  $effect(() => {
    const from = ide.newWorktreeFrom;
    if (from !== null && openedFor !== from) {
      openedFor = from;
      kind = "new";
      newName = "";
      base = from || ide.gitStatus?.branch || "";
      existing = free[0] ?? "";
      folder = "";
      folderTouched = false;
      error = "";
    }
    if (from === null) openedFor = null;
  });

  // Suggest a folder next to the main tree until the user types their own.
  $effect(() => {
    const b = branch;
    const root = ide.activeProject?.info.root;
    if (!open || folderTouched || !b || !root) return;
    void GitService.SuggestWorktreePath(root, b)
      .then((p) => {
        if (!folderTouched && branch === b) folder = p;
      })
      .catch(() => {});
  });

  function close() {
    if (!busy) ide.newWorktreeFrom = null;
  }

  async function create() {
    if (!branch || !folder.trim() || busy) return;
    busy = true;
    error = "";
    const ok = await ide.createWorktree(
      folder.trim(),
      branch,
      kind === "new",
      kind === "new" ? base : "",
    );
    busy = false;
    if (ok) ide.newWorktreeFrom = null;
    else error = "Could not create the worktree; see the notification for details.";
  }
</script>

{#if open}
  <Dialog title="New Worktree" width={540} onclose={close} onsubmit={() => void create()}>
    <p class="lead">
      A second folder of this repository on its own branch. Work there in parallel (yourself or an
      agent); this tree's files are not touched. Bring the work back later with “Bring into This
      Tree”.
    </p>
    {#if error}<div class="dlg-error">{error}</div>{/if}
    <div class="dlg-form">
      <span class="dlg-label">Branch</span>
      <div class="dlg-field opts">
        <label><input type="radio" bind:group={kind} value="new" /> New branch</label>
        <label class:dis={free.length === 0}>
          <input type="radio" bind:group={kind} value="existing" disabled={free.length === 0} />
          Existing branch
        </label>
      </div>

      {#if kind === "new"}
        <span class="dlg-label">Name</span>
        <input
          class="dlg-input mono dlg-field"
          placeholder="feat/my-idea"
          bind:value={newName}
          spellcheck="false"
          autocomplete="off"
        />
        <span class="dlg-label">From</span>
        <select class="dlg-select dlg-field" bind:value={base}>
          {#each locals as b (b.name)}
            <option value={b.name}>{b.name}</option>
          {/each}
        </select>
      {:else}
        <span class="dlg-label">Branch</span>
        <select class="dlg-select dlg-field" bind:value={existing}>
          {#each free as b (b)}
            <option value={b}>{b}</option>
          {/each}
        </select>
      {/if}

      <span class="dlg-label">Folder</span>
      <div class="dlg-field">
        <PathInput
          bind:value={folder}
          kind="dir"
          title="Folder for the new worktree"
          class="dlg-input mono"
          placeholder="/path/to/new/folder"
          oninput={() => (folderTouched = true)}
          onpick={() => (folderTouched = true)}
        />
      </div>
    </div>

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close} disabled={busy}>Cancel</button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={!branch || !folder.trim() || busy}
        onclick={() => void create()}
      >
        {busy ? "Creating…" : "Create & Open"}
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .lead {
    margin: 0 0 12px;
    font-size: 12px;
    color: var(--text-secondary);
    line-height: 1.45;
  }
  .opts {
    display: flex;
    flex-direction: row;
    justify-content: flex-start;
    gap: 18px;
    font-size: 12px;
    align-items: center;
  }
  .opts label {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    width: auto;
    white-space: nowrap;
  }
  .dis {
    opacity: 0.5;
  }
</style>
