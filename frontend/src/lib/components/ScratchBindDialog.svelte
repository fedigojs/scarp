<script lang="ts">
  // Which subfolder of the scratch folder belongs to the project in front. Kept in Scarp's
  // settings; nothing in the scratch folder changes.
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  let info = $derived(ide.scratches.info);
  let choice = $state("");

  $effect(() => {
    if (ide.scratches.binding) {
      const i = ide.scratches.info;
      choice = i?.bound && i.projectPath ? i.projectFolder : "";
    }
  });

  function close() {
    ide.scratches.binding = false;
  }

  async function save() {
    close();
    await ide.scratches.bind(choice);
  }
</script>

{#if ide.scratches.binding && info}
  <Dialog
    title="Scratch Folder of This Project"
    width={440}
    onclose={close}
    onsubmit={() => void save()}
  >
    <div class="dlg-form">
      <label class="dlg-label" for="scratch-bind">Folder</label>
      <div class="dlg-field">
        <select id="scratch-bind" class="dlg-select" bind:value={choice}>
          <option value="">Match by project name</option>
          {#each info.folders as f (f)}
            <option value={f}>{f}</option>
          {/each}
        </select>
      </div>
    </div>
    <p class="note">
      Its files are shown under This Project instead of Shared. No files are moved or renamed.
    </p>

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close}>Cancel</button>
      <button type="button" class="dlg-btn primary" onclick={() => void save()}>Save</button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .note {
    margin: 12px 0 0;
    font-size: 11.5px;
    line-height: 1.45;
    color: var(--text-muted);
  }
</style>
