<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { sshAuthPrompts } from "../state/sshAuth.svelte";
  import * as RemoteService from "../../../bindings/scarp/internal/remote/service";

  let answer = $state("");
  let remember = $state(true);
  let input: HTMLInputElement | undefined = $state();
  let shownId = "";

  $effect(() => {
    const p = sshAuthPrompts.current;
    if (p && p.id !== shownId) {
      shownId = p.id;
      answer = "";
      remember = p.remember;
      queueMicrotask(() => input?.focus());
    }
  });

  function reply(value: string, cancelled: boolean) {
    const p = sshAuthPrompts.current;
    if (!p) return;
    sshAuthPrompts.remove(p.id);
    answer = "";
    // An expired prompt has already been given up by the backend; nothing else to do.
    void RemoteService.AnswerAuthPrompt(p.id, value, p.canRemember && remember, cancelled).catch(
      () => {},
    );
  }

  function title(kind: string): string {
    if (kind === "confirm") return "Trust SSH Host?";
    if (kind === "password") return "SSH Password";
    return "SSH Sign-in";
  }
</script>

{#if sshAuthPrompts.current}
  {@const p = sshAuthPrompts.current}
  <Dialog
    title={title(p.kind)}
    subtitle={p.alias}
    width={440}
    layer={990}
    closeOnBackdrop={false}
    onclose={() => reply("", true)}
  >
    {#if p.retry}
      <p class="warn">The server rejected the saved password. Enter the current one.</p>
    {/if}
    <p class="prompt">{p.prompt.trim()}</p>
    {#if p.kind !== "confirm"}
      <form
        onsubmit={(e) => {
          e.preventDefault();
          reply(answer, false);
        }}
      >
        <input
          class="dlg-input"
          type="password"
          bind:this={input}
          bind:value={answer}
          autocomplete="off"
          spellcheck="false"
        />
      </form>
      {#if p.canRemember}
        <label class="remember">
          <input type="checkbox" bind:checked={remember} />
          <span>Save password in Keychain</span>
        </label>
      {/if}
    {/if}

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => reply("", true)}>Cancel</button>
      {#if p.kind === "confirm"}
        <button type="button" class="dlg-btn primary" onclick={() => reply("yes", false)}>
          Trust and Connect
        </button>
      {:else}
        <button type="button" class="dlg-btn primary" onclick={() => reply(answer, false)}>
          Connect
        </button>
      {/if}
    {/snippet}
  </Dialog>
{/if}

<style>
  .prompt {
    margin: 0 0 10px;
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-family: var(--font-mono, monospace);
    font-size: 12px;
  }

  .warn {
    margin: 0 0 10px;
    color: var(--yellow);
  }

  form {
    margin: 0;
  }

  form input {
    width: 100%;
    box-sizing: border-box;
  }

  .remember {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-top: 10px;
  }
</style>
