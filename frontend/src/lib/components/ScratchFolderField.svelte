<script lang="ts">
  // The scratch folder: typed or picked, then taken into use with a button. A folder that does
  // not exist is only created when the user presses Create.
  import PathInput from "../ui/PathInput.svelte";
  import { ide } from "../state/ide.svelte";

  interface Props {
    inputClass?: string;
  }

  let { inputClass = "" }: Props = $props();

  let info = $derived(ide.scratches.info);
  let current = $derived(ide.settings.scratchesFolder);
  let suggested = $derived(info?.suggested || "~/Scratches");
  let value = $state("");
  let error = $state("");
  let busy = $state(false);

  $effect(() => {
    value = current || suggested;
    error = "";
  });

  let changed = $derived(value.trim() !== "" && value.trim() !== current);
  let missing = $derived(/does not exist/.test(error || (changed ? "" : (info?.error ?? ""))));

  async function use(create: boolean) {
    if (busy || !value.trim()) return;
    busy = true;
    error = await ide.scratches.setFolder(value.trim(), create);
    busy = false;
  }
</script>

<div class="field">
  <PathInput
    class={inputClass}
    bind:value
    kind="dir"
    home
    title="Choose Scratch Folder"
    placeholder="~/Scratches"
    oninput={() => (error = "")}
    onpick={() => void use(false)}
    onerror={(m) => (error = m)}
  />
  {#if error || (info?.status === "missing" && !changed)}
    <p class="err">{error || info?.error}</p>
  {/if}
  <div class="btns">
    {#if changed}
      <button type="button" class="dlg-btn" disabled={busy} onclick={() => void use(false)}>
        Use This Folder
      </button>
    {:else if info?.status === "missing"}
      <button type="button" class="dlg-btn" onclick={() => void ide.scratches.load()}>
        Try Again
      </button>
    {/if}
    {#if missing}
      <button type="button" class="dlg-btn" disabled={busy} onclick={() => void use(true)}>
        Create Folder
      </button>
    {/if}
  </div>
</div>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 6px;
    width: 100%;
    min-width: 0;
  }
  .btns {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .btns:empty {
    display: none;
  }
  .err {
    margin: 0;
    font-size: 11px;
    line-height: 1.45;
    color: var(--red);
    overflow-wrap: anywhere;
  }
</style>
