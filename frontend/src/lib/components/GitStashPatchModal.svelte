<script lang="ts">
  import { draggable } from "../actions/draggable";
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
      aria-label="Stash and Patch"
    >
      <div class="modal-hdr">
        <div class="tabs">
          <button
            type="button"
            class="tab-btn"
            class:active={ide.stashPatchMode === "stash"}
            onclick={() => (ide.stashPatchMode = "stash")}
          >
            Stash Changes
          </button>
          <button
            type="button"
            class="tab-btn"
            class:active={ide.stashPatchMode === "patch"}
            onclick={() => (ide.stashPatchMode = "patch")}
          >
            Create / Apply Patch
          </button>
        </div>
        <button type="button" class="hdr-btn" onclick={close}>✕</button>
      </div>

      {#if ide.stashPatchMode === "stash"}
        <div class="body">
          {#if ide.stashPatchPaths.length > 0}
            <div class="scope-box">
              Stashing {ide.stashPatchPaths.length} selected file(s):
              <div class="scope-paths">{ide.stashPatchPaths.join(", ")}</div>
            </div>
          {/if}

          <label class="field">
            <span>Stash Message (optional)</span>
            <input
              type="text"
              bind:value={message}
              placeholder="WIP: work in progress..."
              onkeydown={(e) => {
                if (e.key === "Enter") void submitStash();
              }}
            />
          </label>

          <label class="chk">
            <input type="checkbox" bind:checked={includeUntracked} />
            <span>Include untracked files (<code>-u</code>)</span>
          </label>

          <label class="chk">
            <input type="checkbox" bind:checked={keepIndex} />
            <span>Keep staged changes in index (<code>--keep-index</code>)</span>
          </label>

          <div class="footer">
            <button type="button" class="btn" onclick={close}>Cancel</button>
            <button type="button" class="btn primary" onclick={() => void submitStash()}>
              Create Stash
            </button>
          </div>
        </div>
      {:else}
        <div class="body">
          <div class="patch-toolbar">
            <button type="button" class="btn" onclick={() => void loadCurrentPatch(false)}>
              Export Working Diff
            </button>
            <button type="button" class="btn" onclick={() => void loadCurrentPatch(true)}>
              Export Staged Diff
            </button>
            <label class="btn file-lbl">
              Load .patch File
              <input type="file" accept=".patch,.diff,.txt" onchange={handlePatchFile} />
            </label>
          </div>

          <textarea
            class="patch-area"
            bind:value={patchText}
            placeholder="Paste a unified git diff / .patch here, or click Export / Load .patch File..."
            spellcheck="false"></textarea>

          <div class="footer">
            <button type="button" class="btn" onclick={close}>Close</button>
            <button
              type="button"
              class="btn"
              disabled={!patchText.trim()}
              onclick={() => void ide.applyPatch(patchText, true)}
            >
              Dry-Run Check
            </button>
            <button
              type="button"
              class="btn primary"
              disabled={!patchText.trim()}
              onclick={() => void ide.applyPatch(patchText, false)}
            >
              Apply Patch
            </button>
          </div>
        </div>
      {/if}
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
    width: min(620px, 92vw);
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
    padding: 0 10px 0 12px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
  }
  .tabs {
    display: flex;
    gap: 4px;
  }
  .tab-btn {
    height: 36px;
    padding: 0 10px;
    border: none;
    border-bottom: 2px solid transparent;
    background: transparent;
    color: var(--text-secondary);
    font-size: 12px;
    cursor: pointer;
  }
  .tab-btn.active {
    color: var(--text-primary);
    border-bottom-color: var(--accent);
    font-weight: 600;
  }
  .hdr-btn {
    width: 24px;
    height: 24px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .hdr-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .body {
    padding: 14px;
    display: flex;
    flex-direction: column;
    gap: 11px;
  }
  .scope-box {
    padding: 7px 10px;
    border-radius: 5px;
    background: color-mix(in srgb, var(--accent) 12%, var(--bg-editor));
    border: 1px solid color-mix(in srgb, var(--accent) 30%, transparent);
    font-size: 11px;
    color: var(--text-primary);
  }
  .scope-paths {
    margin-top: 3px;
    font-family: var(--font-mono);
    color: var(--text-secondary);
    word-break: break-all;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 5px;
    font-size: 12px;
    color: var(--text-secondary);
  }
  .field input {
    height: 30px;
    padding: 0 9px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 12px;
  }
  .chk {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    color: var(--text-primary);
    cursor: pointer;
  }
  .patch-toolbar {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .file-lbl {
    display: inline-flex;
    align-items: center;
  }
  .file-lbl input {
    display: none;
  }
  .patch-area {
    width: 100%;
    height: 240px;
    padding: 9px;
    border-radius: 5px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 11px;
    line-height: 1.45;
    resize: vertical;
  }
  .footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding-top: 4px;
  }
  .btn {
    height: 28px;
    padding: 0 12px;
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
    opacity: 0.45;
    cursor: default;
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
</style>
