<script lang="ts">
  import { keys } from "../ui/keys";
  // Add or edit a user-defined test command: a sub-project in a language Scarp has no test
  // adapter for (make test, mix test, dotnet test…). Stored in .scarp/tests.json.
  import { ide } from "../state/ide.svelte";
  import Dialog from "../ui/Dialog.svelte";
  import PathInput from "../ui/PathInput.svelte";

  interface Props {
    initial: { id: string; name: string; dir: string; command: string };
    root: string;
    onclose: () => void;
  }

  let { initial, root, onclose }: Props = $props();

  // svelte-ignore state_referenced_locally
  let name = $state(initial.name);
  // svelte-ignore state_referenced_locally
  let dir = $state(initial.dir);
  // svelte-ignore state_referenced_locally
  let command = $state(initial.command);
  let error = $state("");
  let saving = $state(false);

  async function save() {
    if (saving) return;
    if (!name.trim() || !command.trim()) {
      error = "Enter a name and a command";
      return;
    }
    saving = true;
    error = "";
    const err = await ide.saveTestCommand({ id: initial.id, name, dir, command });
    saving = false;
    if (err) error = err;
    else onclose();
  }
</script>

<Dialog
  title={initial.id ? "Edit Test Command" : "Add Test Command"}
  width={520}
  closeOnBackdrop={false}
  {onclose}
  onsubmit={() => void save()}
>
  {#snippet subtitleSnippet()}
    Stored in <code>.scarp/tests.json</code>, commit it to share with the team
  {/snippet}

  <div class="dlg-form">
    <label class="dlg-label" for="tc-name">Name</label>
    <div class="dlg-field">
      <input id="tc-name" class="dlg-input" bind:value={name} placeholder="Elixir service" />
    </div>

    <label class="dlg-label" for="tc-dir">Folder</label>
    <div class="dlg-field">
      <PathInput
        id="tc-dir"
        class="dlg-input mono"
        bind:value={dir}
        kind="dir"
        title="Choose the Sub-project Folder"
        {root}
        rootAsEmpty
        placeholder="Project root"
        onerror={(m) => (error = m)}
      />
    </div>

    <label class="dlg-label" for="tc-cmd">Command</label>
    <div class="dlg-field">
      <input
        id="tc-cmd"
        class="dlg-input mono"
        bind:value={command}
        spellcheck="false"
        placeholder="make test"
      />
      <span class="dlg-hint">
        Runs in the folder above. Shown as one entry in the test tree; passes when the command exits
        with 0.
      </span>
    </div>
  </div>

  {#snippet footerStart()}
    {#if error}
      <span class="dlg-error">{error}</span>
    {:else}
      <span class="dlg-kbd">{keys("⌘↵")}</span> Save
    {/if}
  {/snippet}

  {#snippet footer()}
    <button type="button" class="dlg-btn" onclick={onclose}>Cancel</button>
    <button type="button" class="dlg-btn primary" disabled={saving} onclick={() => void save()}>
      Save
    </button>
  {/snippet}
</Dialog>
