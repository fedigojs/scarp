<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import ScratchFolderField from "./ScratchFolderField.svelte";
  import { ide } from "../state/ide.svelte";
  import { SCRATCH_TYPES, scratchFileName } from "../state/scratchPaths";

  let draft = $derived(ide.scratches.draft);
  let info = $derived(ide.scratches.info);
  let name = $state("");
  let ext = $state(".txt");
  let where = $state<"project" | "shared">("project");
  let busy = $state(false);
  let error = $state("");
  let nameEl: HTMLInputElement | undefined = $state();

  $effect(() => {
    const d = ide.scratches.draft;
    if (!d) return;
    name = "";
    ext = d.ext;
    where = d.shared ? "shared" : "project";
    error = "";
  });

  $effect(() => {
    nameEl?.focus();
  });

  let ready = $derived(info?.status === "ready");
  let hasProject = $derived(!!info?.projectFolder);
  let shared = $derived(where === "shared" || !hasProject);
  let fileName = $derived(scratchFileName(name, ext));
  let folder = $derived.by(() => {
    if (!draft || !info) return "";
    if (draft.dir) return info.display + draft.dir.slice(info.root.length);
    return shared ? info.display : `${info.display}/${info.projectFolder}`;
  });

  function close() {
    if (!busy) ide.scratches.draft = null;
  }

  async function create() {
    if (!draft || !fileName || busy || !ready) return;
    busy = true;
    error = await ide.scratches.create(fileName, { ...draft, shared });
    busy = false;
    if (!error) ide.scratches.draft = null;
  }
</script>

{#if draft}
  <Dialog
    title={draft.content ? "New Scratch from Selection" : "New Scratch File"}
    width={460}
    onclose={close}
    onsubmit={() => void create()}
  >
    {#if !ready}
      <p class="lead">Choose the folder where scratches are kept.</p>
      <ScratchFolderField inputClass="dlg-input mono" />
    {:else}
      {#if error}<div class="dlg-error">{error}</div>{/if}
      <div class="dlg-form">
        <label class="dlg-label" for="scratch-name">Name</label>
        <input
          id="scratch-name"
          bind:this={nameEl}
          bind:value={name}
          class="dlg-input mono dlg-field"
          placeholder={ext ? "scratch" : "scratch.lua"}
          spellcheck="false"
          autocomplete="off"
          onkeydown={(e) => {
            if (e.key === "Enter" && !e.metaKey && !e.ctrlKey) void create();
          }}
        />
        <label class="dlg-label" for="scratch-type">Type</label>
        <div class="dlg-field">
          <select id="scratch-type" class="dlg-select" bind:value={ext}>
            {#each SCRATCH_TYPES as t (t.label)}
              <option value={t.ext}>{t.label}{t.ext ? ` (${t.ext})` : ""}</option>
            {/each}
          </select>
        </div>
        {#if !draft.dir && hasProject}
          <span class="dlg-label">Where</span>
          <div class="dlg-field opts">
            <label><input type="radio" bind:group={where} value="project" /> This project</label>
            <label><input type="radio" bind:group={where} value="shared" /> Shared</label>
          </div>
        {/if}
      </div>
      <p class="target" title={folder}>
        {fileName ? `${folder}/${fileName}` : "Type a name with an extension"}
      </p>
    {/if}

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close} disabled={busy}>Cancel</button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={!ready || !fileName || busy}
        onclick={() => void create()}
      >
        Create
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .lead {
    margin: 0 0 10px;
    font-size: 12px;
    color: var(--text-secondary);
  }
  .opts {
    display: flex;
    flex-direction: row;
    justify-content: flex-start;
    align-items: center;
    gap: 18px;
    min-height: 26px;
    font-size: 12px;
  }
  .opts label {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    width: auto;
    white-space: nowrap;
  }
  .target {
    margin: 12px 0 0;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
    overflow-wrap: anywhere;
  }
</style>
