<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  let message = $state("");
  let includeUntracked = $state(true);
  let keepIndex = $state(false);
  let patchText = $state("");

  function close() {
    ide.stashPatchModalOpen = false;
  }

  async function submitStash() {
    await ide.stashSaveWithOptions(message, includeUntracked, keepIndex, ide.stashPatchPaths);
    message = "";
  }

  async function loadCurrentPatch(staged: boolean) {
    const p = await ide.createAndCopyPatch(ide.stashPatchPaths, staged);
    if (p) patchText = p;
  }

  function handlePatchFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      patchText = String(reader.result ?? "");
    };
    reader.readAsText(file);
  }
</script>

{#if ide.stashPatchModalOpen}
  <Dialog
    title={ide.stashPatchMode === "stash" ? "Stash Changes" : "Patch"}
    width={620}
    closeOnBackdrop={false}
    onclose={close}
    onsubmit={() => {
      if (ide.stashPatchMode === "stash") void submitStash();
    }}
  >
    {#snippet titlebarExtra()}
      <div class="dlg-segmented" role="tablist">
        <button
          type="button"
          role="tab"
          aria-selected={ide.stashPatchMode === "stash"}
          class:active={ide.stashPatchMode === "stash"}
          onclick={() => (ide.stashPatchMode = "stash")}
        >
          Stash
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={ide.stashPatchMode === "patch"}
          class:active={ide.stashPatchMode === "patch"}
          onclick={() => (ide.stashPatchMode = "patch")}
        >
          Patch
        </button>
      </div>
    {/snippet}

    {#if ide.stashPatchMode === "stash"}
      <div class="dlg-form">
        {#if ide.stashPatchPaths.length > 0}
          <span class="dlg-label">Files</span>
          <div class="dlg-field">
            <div class="scope" title={ide.stashPatchPaths.join("\n")}>
              {ide.stashPatchPaths.length} selected: {ide.stashPatchPaths.join(", ")}
            </div>
          </div>
        {/if}

        <label class="dlg-label" for="stash-msg">Message</label>
        <div class="dlg-field">
          <input
            id="stash-msg"
            class="dlg-input"
            type="text"
            bind:value={message}
            placeholder="Optional"
            onkeydown={(e) => {
              if (e.key === "Enter") void submitStash();
            }}
          />
        </div>

        <span class="dlg-label">Options</span>
        <div class="dlg-field opts">
          <label class="dlg-check">
            <input type="checkbox" bind:checked={includeUntracked} />
            Include untracked files <code>-u</code>
          </label>
          <label class="dlg-check">
            <input type="checkbox" bind:checked={keepIndex} />
            Keep staged changes in the index <code>--keep-index</code>
          </label>
        </div>
      </div>
    {:else}
      <div class="dlg-toolbar patch-tools">
        <button type="button" class="dlg-btn small" onclick={() => void loadCurrentPatch(false)}>
          Export Working Diff
        </button>
        <button type="button" class="dlg-btn small" onclick={() => void loadCurrentPatch(true)}>
          Export Staged Diff
        </button>
        <label class="dlg-btn small file-lbl">
          Open Patch File…
          <input type="file" accept=".patch,.diff,.txt" onchange={handlePatchFile} />
        </label>
      </div>
      <textarea
        class="dlg-textarea mono patch-area"
        bind:value={patchText}
        placeholder="Paste a unified diff"
        spellcheck="false"></textarea>
    {/if}

    {#snippet footer()}
      {#if ide.stashPatchMode === "stash"}
        <button type="button" class="dlg-btn" onclick={close}>Cancel</button>
        <button type="button" class="dlg-btn primary" onclick={() => void submitStash()}>
          Stash
        </button>
      {:else}
        <button type="button" class="dlg-btn" onclick={close}>Close</button>
        <button
          type="button"
          class="dlg-btn"
          disabled={!patchText.trim()}
          onclick={() => void ide.applyPatch(patchText, true)}
        >
          Check
        </button>
        <button
          type="button"
          class="dlg-btn primary"
          disabled={!patchText.trim()}
          onclick={() => void ide.applyPatch(patchText, false)}
        >
          Apply Patch
        </button>
      {/if}
    {/snippet}
  </Dialog>
{/if}

<style>
  .scope {
    padding-top: 5px;
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .opts {
    padding-top: 4px;
    gap: 8px;
  }

  code {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
  }

  .patch-tools {
    margin-bottom: 8px;
  }

  .file-lbl {
    position: relative;
    overflow: hidden;
    cursor: pointer;
  }

  .file-lbl input {
    position: absolute;
    inset: 0;
    opacity: 0;
    cursor: pointer;
  }

  .patch-area {
    height: 280px;
    white-space: pre;
  }
</style>
