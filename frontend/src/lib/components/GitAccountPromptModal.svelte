<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { GIT_ACCOUNT_ADD, ide } from "../state/ide.svelte";

  let picked = $state("");

  $effect(() => {
    const p = ide.gitAccountPrompt;
    if (p) picked = p.candidates[0]?.id ?? "system";
  });

  function answer(binding: string | null) {
    ide.gitAccountPrompt?.resolve(binding);
  }
</script>

{#if ide.gitAccountPrompt}
  {@const p = ide.gitAccountPrompt}
  {#if p.candidates.length === 0}
    <Dialog
      title="No Git account"
      width={460}
      layer={950}
      onclose={() => answer(null)}
      onsubmit={() => answer(GIT_ACCOUNT_ADD)}
    >
      <p class="lead">
        Scarp commits and pushes only as an account you choose. Add your Git account (token, author
        name and e-mail) to continue with <b>{p.projectName}</b>.
      </p>
      <p class="dlg-hint">
        Or use System Git for this project: your SSH keys, Git credential helper and global author,
        outside Scarp's control.
      </p>

      {#snippet footer()}
        <button type="button" class="dlg-btn" onclick={() => answer(null)}>Cancel</button>
        <button type="button" class="dlg-btn" onclick={() => answer("system")}>
          Use System Git
        </button>
        <button type="button" class="dlg-btn primary" onclick={() => answer(GIT_ACCOUNT_ADD)}>
          Add Account...
        </button>
      {/snippet}
    </Dialog>
  {:else}
    <Dialog
      title="Which Git account?"
      width={480}
      layer={950}
      onclose={() => answer(null)}
      onsubmit={() => answer(picked)}
    >
      <p class="lead">
        Choose who commits and pushes in <b>{p.projectName}</b>{#if p.remoteHost}
          (remote on <code>{p.remoteHost}</code>){/if}. Scarp remembers the choice for this project.
      </p>
      <div class="list" role="radiogroup" aria-label="Git account">
        {#each p.candidates as acc (acc.id)}
          <label class="opt" class:active={picked === acc.id}>
            <input type="radio" name="git-account" value={acc.id} bind:group={picked} />
            <span class="opt-main">
              <span class="opt-title">{acc.label}</span>
              <span class="opt-sub">
                {acc.host}{#if acc.name || acc.email}
                  · commits as {acc.name}{#if acc.email}
                    &lt;{acc.email}&gt;{/if}{/if}{#if !acc.hasToken}
                  · no token{/if}
              </span>
            </span>
          </label>
        {/each}
        <label class="opt" class:active={picked === "system"}>
          <input type="radio" name="git-account" value="system" bind:group={picked} />
          <span class="opt-main">
            <span class="opt-title">System Git</span>
            <span class="opt-sub">
              Your SSH keys, credential helper and global author, outside Scarp's control
            </span>
          </span>
        </label>
      </div>
      <p class="dlg-hint">Change it later in Settings, Git &amp; Version Control.</p>

      {#snippet footer()}
        <button type="button" class="dlg-btn" onclick={() => answer(GIT_ACCOUNT_ADD)}>
          Add Account...
        </button>
        <button type="button" class="dlg-btn" onclick={() => answer(null)}>Cancel</button>
        <button type="button" class="dlg-btn primary" onclick={() => answer(picked)}>
          Continue
        </button>
      {/snippet}
    </Dialog>
  {/if}
{/if}

<style>
  .lead {
    margin: 0 0 10px;
    line-height: 1.5;
    color: var(--text-primary);
  }

  .lead code {
    font-family: var(--font-mono);
    font-size: 11.5px;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 10px;
  }

  .opt {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 6px 8px;
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    cursor: var(--cursor-action);
  }

  .opt.active {
    border-color: var(--accent);
  }

  .opt input {
    margin-top: 2px;
    accent-color: var(--accent);
  }

  .opt-main {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }

  .opt-title {
    font-size: 12.5px;
    color: var(--text-primary);
  }

  .opt-sub {
    font-size: 11px;
    color: var(--text-muted);
    overflow-wrap: anywhere;
  }

  p.dlg-hint {
    margin: 0;
  }
</style>
