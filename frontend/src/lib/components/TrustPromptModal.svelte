<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  function answer(ok: boolean) {
    ide.trustPrompt?.resolve(ok);
  }
</script>

{#if ide.trustPrompt}
  <Dialog title="Trust this project?" width={500} layer={950} onclose={() => answer(false)}>
    <p class="lead">
      Scarp needs to <b>{ide.trustPrompt.action}</b>. This runs code from the project folder:
    </p>
    <code class="path">{ide.trustPrompt.root}</code>
    <p class="dlg-hint">
      Trust only projects whose authors you trust. A trusted project may also use language servers
      and formatters from its own <code>node_modules/.bin</code> and <code>.venv/bin</code>. You can
      revoke trust in Settings, Privacy &amp; Security.
    </p>

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => answer(false)}>
        Stay in Restricted Mode
      </button>
      <button type="button" class="dlg-btn primary" onclick={() => answer(true)}>
        Trust and Continue
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .lead {
    margin: 0 0 8px;
    line-height: 1.5;
    color: var(--text-primary);
  }

  .path {
    display: block;
    margin: 0 0 10px;
    padding: 6px 8px;
    border-radius: 4px;
    background: var(--bg-input);
    border: 1px solid var(--border-strong);
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--text-primary);
    word-break: break-all;
    -webkit-user-select: text;
    user-select: text;
  }

  p.dlg-hint {
    margin: 0;
  }
</style>
