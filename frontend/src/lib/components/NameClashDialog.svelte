<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  // Two branches added one file under names that differ only in letter case. This disk holds a
  // single file for them, so Git sees a change that staging cannot settle.
  let dlg = $derived(ide.nameClashDialog);
  // Starts from the name the branch being rebased onto already uses.
  let picked = $state<Record<string, string>>({});
  let choices = $derived(
    (dlg?.clashes ?? []).map((c) => {
      const names = c.names ?? [];
      const key = names.map((n) => n.path).join("\0");
      return { key, names, keep: picked[key] ?? (names.find((n) => n.inHead) ?? names[0])?.path };
    }),
  );

  function close() {
    picked = {};
    ide.nameClashDialog = null;
  }
</script>

{#if dlg}
  <Dialog title="Same File, Different Letter Case" width={520} onclose={close}>
    <p class="lead">
      Git tracks {dlg.clashes.length === 1 ? "this file" : "these files"} under names that differ only
      in letter case. This disk can hold only one of them, so the {dlg.op.toLowerCase()} cannot continue.
      Choose the name to keep; its version of the file is kept too.
    </p>
    {#each choices as c, i (c.key)}
      <div class="group" role="radiogroup" aria-label="Name to keep">
        {#each c.names as n (n.path)}
          <label class="row">
            <input
              type="radio"
              name={`clash-${i}`}
              checked={c.keep === n.path}
              onchange={() => (picked[c.key] = n.path)}
            />
            <span class="text">
              <code>{n.path}</code>
              <span class="hint">
                {n.inHead ? "Already on the target branch" : "Added by the commit being applied"}
              </span>
            </span>
          </label>
        {/each}
      </div>
    {/each}
    <p class="note">
      If you edited the file after the {dlg.op.toLowerCase()} stopped, your edits are kept.
    </p>

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close}>Cancel</button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={ide.gitBusy}
        onclick={() => void ide.settleNameClashes(choices.map((c) => c.keep))}
      >
        Keep Selected and Continue
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .lead {
    margin: 0;
    line-height: 1.5;
  }

  .group {
    margin-top: 12px;
    padding: 6px 10px;
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    background: var(--bg-input);
  }

  .row {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    padding: 4px 0;
  }

  .text {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .hint {
    display: block;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .note {
    margin: 10px 0 0;
    font-size: 11.5px;
    color: var(--text-muted);
  }
</style>
