<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  let message = $state("");
  let includeUntracked = $state(true);
  let keepIndex = $state(false);
  let patchText = $state("");
  let check = $state<{ state: "idle" | "checking" | "ok" | "fail"; text: string }>({
    state: "idle",
    text: "",
  });

  let changeCount = $derived((ide.gitStatus?.changes ?? []).filter((c) => !c.conflicted).length);
  let patchFiles = $derived(patchText.split("\n").filter((l) => l.startsWith("+++ ")).length);

  function close() {
    ide.stashPatchModalOpen = false;
  }

  async function submitStash() {
    if (changeCount === 0) return;
    await ide.stashSaveWithOptions(message, includeUntracked, keepIndex, ide.stashPatchPaths);
    message = "";
  }

  // Check the patch as soon as it changes, so Apply is only offered when it will work.
  let checkSeq = 0;
  $effect(() => {
    const text = patchText;
    if (!ide.stashPatchModalOpen || ide.stashPatchMode !== "patch") return;
    if (!text.trim()) {
      check = { state: "idle", text: "" };
      return;
    }
    const seq = ++checkSeq;
    check = { state: "checking", text: "Checking..." };
    const t = setTimeout(async () => {
      const err = await ide.checkPatchQuiet(text);
      if (seq !== checkSeq) return;
      check = err ? { state: "fail", text: err } : { state: "ok", text: "" };
    }, 350);
    return () => clearTimeout(t);
  });

  async function applyPatch() {
    if (check.state !== "ok") return;
    if (await ide.applyPatch(patchText, false)) patchText = "";
  }

  async function pasteFromClipboard() {
    try {
      patchText = await navigator.clipboard.readText();
    } catch {
      // Clipboard access denied: the user can still paste into the text area.
    }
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
    input.value = "";
  }
</script>

{#if ide.stashPatchModalOpen}
  <Dialog
    title={ide.stashPatchMode === "stash" ? "Stash Changes" : "Apply Patch"}
    width={ide.stashPatchMode === "stash" ? 520 : 640}
    closeOnBackdrop={false}
    onclose={close}
    onsubmit={() => {
      if (ide.stashPatchMode === "stash") void submitStash();
      else void applyPatch();
    }}
  >
    {#if ide.stashPatchMode === "stash"}
      <p class="intro">
        Your changes will be put aside and the working tree reset to the last commit. Restore them
        anytime from the <b>Stashes</b> tab of the Commit panel.
      </p>
      <div class="dlg-form">
        {#if ide.stashPatchPaths.length > 0}
          <span class="dlg-label">Files</span>
          <div class="dlg-field">
            <div class="scope" title={ide.stashPatchPaths.join("\n")}>
              {ide.stashPatchPaths.length === 1
                ? ide.stashPatchPaths[0]
                : `${ide.stashPatchPaths.length} files: ${ide.stashPatchPaths.join(", ")}`}
            </div>
          </div>
        {/if}

        <label class="dlg-label" for="stash-msg">Name</label>
        <div class="dlg-field">
          <!-- svelte-ignore a11y_autofocus -->
          <input
            id="stash-msg"
            class="dlg-input"
            type="text"
            bind:value={message}
            placeholder="What were you working on? (optional)"
            autofocus
            onkeydown={(e) => {
              if (e.key === "Enter") void submitStash();
            }}
          />
        </div>

        <span class="dlg-label">Options</span>
        <div class="dlg-field opts">
          <label
            class="dlg-check"
            title="Without this, files Git does not track yet stay in the working tree. Same as git stash -u."
          >
            <input type="checkbox" bind:checked={includeUntracked} />
            <span>
              Include new files
              <span class="hint">Files you created but never added to Git.</span>
            </span>
          </label>
          <label
            class="dlg-check"
            title="Staged changes are stashed too, but they also stay in the working tree, e.g. to test only the staged part. Same as git stash --keep-index."
          >
            <input type="checkbox" bind:checked={keepIndex} />
            <span>
              Keep staged changes in place
              <span class="hint">Staged files stay as they are; the rest is put aside.</span>
            </span>
          </label>
        </div>
      </div>
    {:else}
      <p class="intro">
        Apply changes from a <code>.patch</code> or <code>.diff</code> file to your working tree. Nothing
        is committed; you review the result in the Commit panel.
      </p>
      <div class="dlg-toolbar patch-tools">
        <label class="dlg-btn small file-lbl">
          Open Patch File...
          <input type="file" accept=".patch,.diff,.txt" onchange={handlePatchFile} />
        </label>
        <button type="button" class="dlg-btn small" onclick={() => void pasteFromClipboard()}>
          Paste from Clipboard
        </button>
      </div>
      <textarea
        class="dlg-textarea mono patch-area"
        bind:value={patchText}
        placeholder="Or paste the patch text here"
        spellcheck="false"></textarea>
      <div class="check" class:ok={check.state === "ok"} class:fail={check.state === "fail"}>
        {#if check.state === "ok"}
          ✓ Applies cleanly{patchFiles > 0
            ? ` (${patchFiles} ${patchFiles === 1 ? "file" : "files"})`
            : ""}.
        {:else if check.state === "fail"}
          ✗ Can't apply: {check.text}
        {:else if check.state === "checking"}
          Checking...
        {:else}
          Open a file or paste a patch to check it.
        {/if}
      </div>
    {/if}

    {#snippet footer()}
      {#if ide.stashPatchMode === "stash"}
        <button type="button" class="dlg-btn" onclick={close}>Cancel</button>
        <button
          type="button"
          class="dlg-btn primary"
          disabled={changeCount === 0 || ide.gitBusy}
          title={changeCount === 0 ? "Nothing to stash: the working tree is clean" : ""}
          onclick={() => void submitStash()}
        >
          Stash
        </button>
      {:else}
        <button type="button" class="dlg-btn" onclick={close}>Cancel</button>
        <button
          type="button"
          class="dlg-btn primary"
          disabled={check.state !== "ok" || ide.gitBusy}
          onclick={() => void applyPatch()}
        >
          Apply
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

  .intro {
    margin: 0 0 14px;
    font-size: 12px;
    line-height: 1.5;
    color: var(--text-secondary);
  }

  .opts {
    padding-top: 4px;
    gap: 10px;
  }

  .opts .dlg-check {
    align-items: flex-start;
  }

  .hint {
    display: block;
    margin-top: 1px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .check {
    margin-top: 8px;
    font-size: 12px;
    color: var(--text-muted);
    white-space: pre-wrap;
    max-height: 72px;
    overflow: auto;
  }

  .check.ok {
    color: var(--green);
  }

  .check.fail {
    color: var(--red);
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
    cursor: var(--cursor-action);
  }

  .file-lbl input {
    position: absolute;
    inset: 0;
    opacity: 0;
    cursor: var(--cursor-action);
  }

  .patch-area {
    height: 260px;
    white-space: pre;
  }
</style>
