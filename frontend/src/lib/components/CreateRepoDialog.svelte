<script lang="ts">
  // Create Repository: makes an empty repository on GitHub (or Gitea/Forgejo) with one of the
  // user's Git accounts, adds it as the project's remote and binds the project to that account.
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";
  import * as GitAccountsService from "../../../bindings/scarp/internal/gitaccounts/service";
  import type { Account } from "../../../bindings/scarp/internal/gitaccounts/models";

  let accounts = $state<Account[]>([]);
  let accountId = $state("");
  let owners = $state<string[]>([]);
  let owner = $state("");
  let ownersError = $state("");
  let name = $state("");
  let description = $state("");
  let isPrivate = $state(true);
  let push = $state(true);
  let busy = $state(false);
  let loaded = $state(false);
  let openedFor: string | null = null;
  let ownersSeq = 0;

  let open = $derived(ide.createRepoDialog !== null);
  let nameOk = $derived(
    /^[A-Za-z0-9._-]{1,100}$/.test(name.trim()) && !/^\.\.?$/.test(name.trim()),
  );
  let account = $derived(accounts.find((a) => a.id === accountId));

  $effect(() => {
    const d = ide.createRepoDialog;
    const key = d ? `${d.projectRoot}\n${d.repoRoot}` : null;
    if (d && openedFor !== key) {
      openedFor = key;
      name = d.name;
      description = "";
      isPrivate = true;
      push = true;
      busy = false;
      loaded = false;
      void load();
    }
    if (!d) openedFor = null;
  });

  async function load() {
    try {
      const all = (await GitAccountsService.ListAccounts()) ?? [];
      accounts = all.filter(
        (a) => (a.provider === "github" || a.provider === "gitea") && a.hasToken,
      );
    } catch {
      accounts = [];
    }
    // The project's own account first, if it can create repositories.
    let preferred = "";
    try {
      const pa = await GitAccountsService.GetProjectAccount(ide.createRepoDialog?.repoRoot ?? "");
      preferred = pa?.account?.id ?? "";
    } catch {
      /* no binding */
    }
    accountId = accounts.some((a) => a.id === preferred) ? preferred : (accounts[0]?.id ?? "");
    loaded = true;
    await loadOwners();
  }

  async function loadOwners() {
    const id = accountId;
    const seq = ++ownersSeq;
    owners = [];
    owner = "";
    ownersError = "";
    if (!id) return;
    try {
      const o = await GitAccountsService.ListRepoOwners(id);
      if (seq !== ownersSeq || !o) return;
      owners = [o.login, ...(o.orgs ?? [])].filter(Boolean);
      owner = o.login;
    } catch (err) {
      if (seq === ownersSeq) ownersError = ide.cleanErr(err);
    }
  }

  function close() {
    if (!busy) ide.createRepoDialog = null;
  }

  function addAccount() {
    ide.createRepoDialog = null;
    ide.openSettings("git");
    ide.gitAccountAddRequest++;
  }

  async function submit() {
    if (!accountId || !nameOk || busy || !owner) return;
    busy = true;
    await ide.createRemoteRepo(
      {
        accountId,
        owner,
        name: name.trim(),
        description: description.trim(),
        private: isPrivate,
      },
      push,
    );
    busy = false;
  }
</script>

{#if open}
  <Dialog
    title="Create Repository on Git Host"
    width={520}
    onclose={close}
    onsubmit={() => void submit()}
  >
    {#if loaded && accounts.length === 0}
      <p class="lead">
        Creating a repository needs a GitHub or Gitea/Forgejo account with a token. Add one in
        Settings → Git, then come back here.
      </p>
    {:else}
      <p class="lead">
        Creates an empty repository{account ? ` on ${account.host}` : ""}, adds it as this project's
        remote and uses the account for its pushes.
      </p>
      {#if ownersError}<div class="dlg-error">{ownersError}</div>{/if}
      <div class="dlg-form">
        <span class="dlg-label">Account</span>
        <select
          class="dlg-select dlg-field"
          bind:value={accountId}
          onchange={() => void loadOwners()}
        >
          {#each accounts as a (a.id)}
            <option value={a.id}>{a.label || a.login || a.username} ({a.host})</option>
          {/each}
        </select>

        <span class="dlg-label">Owner</span>
        <select class="dlg-select dlg-field" bind:value={owner} disabled={owners.length === 0}>
          {#each owners as o (o)}
            <option value={o}>{o}</option>
          {/each}
        </select>

        <span class="dlg-label">Name</span>
        <div class="dlg-field">
          <input
            class="dlg-input mono"
            bind:value={name}
            spellcheck="false"
            autocomplete="off"
            placeholder="my-project"
          />
          {#if name && !nameOk}
            <div class="hint bad">Use letters, digits, “.”, “-” and “_”.</div>
          {/if}
        </div>

        <span class="dlg-label">Description</span>
        <input class="dlg-input dlg-field" bind:value={description} placeholder="Optional" />

        <span class="dlg-label">Visibility</span>
        <div class="dlg-field opts">
          <label><input type="radio" bind:group={isPrivate} value={true} /> Private</label>
          <label><input type="radio" bind:group={isPrivate} value={false} /> Public</label>
        </div>

        <span class="dlg-label"></span>
        <div class="dlg-field">
          <label class="check">
            <input type="checkbox" bind:checked={push} /> Push this repository's commits afterwards
          </label>
        </div>
      </div>
    {/if}

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close} disabled={busy}>Cancel</button>
      {#if loaded && accounts.length === 0}
        <button type="button" class="dlg-btn primary" onclick={addAccount}>Add Account…</button>
      {:else}
        <button
          type="button"
          class="dlg-btn primary"
          disabled={!accountId || !owner || !nameOk || busy}
          onclick={() => void submit()}
        >
          {busy ? "Creating…" : "Create Repository"}
        </button>
      {/if}
    {/snippet}
  </Dialog>
{/if}

<style>
  .lead {
    margin: 0 0 12px;
    font-size: 12px;
    color: var(--text-secondary);
    line-height: 1.45;
  }
  .opts {
    display: flex;
    flex-direction: row;
    align-items: center;
    gap: 18px;
    font-size: 12px;
  }
  .opts label,
  .check {
    display: inline-flex;
    width: auto;
    white-space: nowrap;
    align-items: center;
    gap: 6px;
    font-size: 12px;
  }
  .hint {
    font-size: 11px;
    margin-top: 4px;
    color: var(--text-secondary);
  }
  .hint.bad {
    color: var(--red);
  }
</style>
