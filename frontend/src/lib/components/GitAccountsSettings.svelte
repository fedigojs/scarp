<script lang="ts">
  import * as GitAccountsService from "../../../bindings/scarp/internal/gitaccounts/service";
  import type {
    Account,
    CheckResult,
    ProjectAccount,
  } from "../../../bindings/scarp/internal/gitaccounts/models";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";

  const PROVIDERS = [
    { value: "github", label: "GitHub" },
    { value: "gitlab", label: "GitLab" },
    { value: "bitbucket", label: "Bitbucket" },
    { value: "gitea", label: "Gitea / Forgejo" },
    { value: "other", label: "Other Git server" },
  ];
  const DEFAULT_HOSTS: Record<string, string> = {
    github: "github.com",
    gitlab: "gitlab.com",
    bitbucket: "bitbucket.org",
  };

  let accounts = $state<Account[]>([]);
  let project = $state<ProjectAccount | null>(null);
  let checks = $state<Record<string, CheckResult | "running">>({});

  // Add / edit form. formOpen with an empty id means "new account".
  let formOpen = $state(false);
  let saving = $state(false);
  let formError = $state("");
  let f = $state({
    id: "",
    provider: "github",
    host: "",
    token: "",
    name: "",
    email: "",
    label: "",
    username: "",
  });

  let root = $derived(ide.activeProject?.info.root ?? "");
  let projectName = $derived(ide.activeProject?.info.name ?? "");

  async function reload() {
    try {
      accounts = (await GitAccountsService.ListAccounts()) ?? [];
      project = root ? await GitAccountsService.GetProjectAccount(root) : null;
    } catch (err) {
      ide.notify(`Could not load Git accounts: ${String(err)}`);
    }
  }

  $effect(() => {
    void ide.gitAccountsVersion;
    void root;
    void reload();
  });

  // "Add Account..." in the account prompt opens Settings with the form.
  let lastAddRequest = 0;
  $effect(() => {
    const req = ide.gitAccountAddRequest;
    if (req > lastAddRequest) {
      lastAddRequest = req;
      openNew();
    }
  });

  function providerLabel(p: string) {
    return PROVIDERS.find((x) => x.value === p)?.label ?? p;
  }

  function tokenURL(provider: string, host: string): string {
    const h = host || DEFAULT_HOSTS[provider] || "";
    switch (provider) {
      case "github":
        return h === "github.com" || !h
          ? "https://github.com/settings/tokens/new?description=Scarp&scopes=repo,workflow,read:org,user:email"
          : `https://${h}/settings/tokens/new?description=Scarp&scopes=repo,workflow,read:org,user:email`;
      case "gitlab":
        return `https://${h}/-/user_settings/personal_access_tokens?name=Scarp&scopes=api,read_user,write_repository`;
      case "bitbucket":
        return "https://id.atlassian.com/manage-profile/security/api-tokens";
      case "gitea":
        return h ? `https://${h}/user/settings/applications` : "";
    }
    return "";
  }

  function tokenHint(provider: string): string {
    switch (provider) {
      case "github":
        return "Classic token with repo and workflow scopes (read:org and user:email are optional). Fine-grained tokens need Contents and Pull requests: read and write.";
      case "gitlab":
        return "Personal access token with api (or read_api + write_repository) and read_user.";
      case "bitbucket":
        return "Atlassian API token with repository read/write scopes. Enter your Atlassian e-mail below.";
      case "gitea":
        return "Access token with repository read/write and user read permissions.";
    }
    return "Password or token for HTTPS. Leave it empty if this server uses SSH keys.";
  }

  function openNew() {
    f = {
      id: "",
      provider: "github",
      host: "",
      token: "",
      name: "",
      email: "",
      label: "",
      username: "",
    };
    formError = "";
    formOpen = true;
  }

  function openEdit(a: Account) {
    f = {
      id: a.id,
      provider: a.provider,
      host: a.host,
      token: "",
      name: a.name,
      email: a.email,
      label: a.label,
      username: a.username,
    };
    formError = "";
    formOpen = true;
  }

  async function save() {
    saving = true;
    formError = "";
    try {
      const acc = await GitAccountsService.SaveAccount({ ...f });
      formOpen = false;
      f.token = "";
      ide.notify(f.id ? `Saved ${acc.label}` : `Added Git account ${acc.label}`);
      ide.gitAccountsVersion++;
    } catch (err) {
      formError = String(err).replace(/^Error:\s*/, "");
    } finally {
      saving = false;
    }
  }

  async function remove(a: Account) {
    const ok = await confirmDelete({
      title: "Remove Git Account",
      message:
        "Remove this account? Its token is deleted from the Keychain, and projects that use it will ask for an account again.",
      items: [a.label],
      confirmLabel: "Remove",
    });
    if (!ok) return;
    try {
      await GitAccountsService.RemoveAccount(a.id);
      ide.notify(`Removed ${a.label}`);
      ide.gitAccountsVersion++;
    } catch (err) {
      ide.notify(`Could not remove the account: ${String(err)}`);
    }
  }

  async function check(a: Account) {
    checks = { ...checks, [a.id]: "running" };
    try {
      const res = await GitAccountsService.CheckAccess(a.id, root);
      checks = { ...checks, [a.id]: res };
    } catch (err) {
      checks = {
        ...checks,
        [a.id]: { tokenError: String(err) } as CheckResult,
      };
    }
  }

  async function bindProject(binding: string) {
    if (!root) return;
    try {
      await GitAccountsService.SetProjectAccount(root, binding);
      ide.gitAccountsVersion++;
    } catch (err) {
      ide.notify(`Could not set the project account: ${String(err)}`);
    }
  }

  function accessLabel(a: string) {
    return a === "admin" ? "admin (push)" : a === "push" ? "push" : a === "read" ? "read only" : a;
  }
</script>

<div class="sec-title sub">Accounts</div>
<p class="desc">
  Accounts are shared by all projects. Each project uses the one you choose: commits get its author
  name and e-mail (also written to the project's <code>.git/config</code>), and push, pull and fetch
  over HTTPS use only its token, never your global Git identity or saved credentials. Tokens are
  kept in the system keychain.
</p>

{#if project?.isRepo}
  <div class="row">
    <div class="r-info">
      <div class="r-lbl">Account for {projectName}</div>
      <div class="r-desc">
        {#if project.account}
          Commits as {project.account.name}
          {#if project.account.email}&lt;{project.account.email}&gt;{/if}
        {:else if project.binding === "system"}
          Uses your SSH keys, Git credential helper and global author.
        {:else}
          Not chosen yet: Scarp asks before the first commit, push, pull or fetch.
        {/if}
      </div>
    </div>
    <select
      class="ctrl-select wide"
      value={project.binding}
      onchange={(e) => void bindProject((e.currentTarget as HTMLSelectElement).value)}
    >
      <option value="">Ask before first commit or push</option>
      <option value="system">System Git</option>
      {#each accounts as a (a.id)}
        <option value={a.id}>{a.label} ({a.host})</option>
      {/each}
    </select>
  </div>
{/if}

<div class="acc-list">
  {#each accounts as a (a.id)}
    {@const res = checks[a.id]}
    <div class="acc">
      <div class="acc-head">
        <div class="acc-info">
          <div class="acc-title">
            {a.label}
            <span class="badge">{providerLabel(a.provider)}</span>
            {#if !a.hasToken}<span class="badge muted">no token</span>{/if}
          </div>
          <div class="acc-sub">
            {a.host}{#if a.login}
              · {a.login}{/if}{#if a.name || a.email}
              · commits as {a.name}{#if a.email}
                &lt;{a.email}&gt;{/if}{/if}
          </div>
        </div>
        <div class="acc-actions">
          <button
            type="button"
            class="dlg-btn small"
            disabled={res === "running"}
            title={root
              ? "Check the token and access to this project's repository"
              : "Check the token"}
            onclick={() => void check(a)}
          >
            {res === "running" ? "Checking..." : "Check access"}
          </button>
          <button type="button" class="dlg-btn small" onclick={() => openEdit(a)}>Edit</button>
          <button type="button" class="dlg-btn small danger" onclick={() => void remove(a)}>
            Remove
          </button>
        </div>
      </div>
      {#if res && res !== "running"}
        <ul class="check">
          {#if res.tokenOk}
            <li class="ok">
              Token works for <b>{res.login}</b>{#if res.scopes?.length}
                · scopes: {res.scopes.join(", ")}{/if}{#if res.expires}
                · expires {res.expires}{/if}
            </li>
          {:else if res.tokenError}
            <li class="bad">Token: {res.tokenError}</li>
          {/if}
          {#if res.repo}
            {#if res.repoAccess}
              <li class={res.repoAccess === "read" ? "warn" : "ok"}>
                {res.repo}: {accessLabel(res.repoAccess)}
              </li>
            {:else if res.repoError}
              <li class="bad">{res.repo}: {res.repoError}</li>
            {/if}
          {/if}
          {#if res.remoteChecked}
            {#if res.remoteOk}
              <li class="ok">git ls-remote {res.remoteName}: connected</li>
            {:else}
              <li class="bad">git ls-remote {res.remoteName}: {res.remoteError}</li>
            {/if}
          {/if}
          {#each res.notes ?? [] as n, i (i)}
            <li class="note">{n}</li>
          {/each}
        </ul>
      {/if}
    </div>
  {:else}
    {#if !formOpen}
      <div class="empty">
        No accounts yet. Add one: Scarp will not commit or push in a project until you choose who
        does.
      </div>
    {/if}
  {/each}
</div>

{#if formOpen}
  <div class="form-box">
    <div class="dlg-form">
      <span class="dlg-label">Provider</span>
      <div class="dlg-field">
        <select class="dlg-select" bind:value={f.provider} disabled={!!f.id}>
          {#each PROVIDERS as p (p.value)}
            <option value={p.value}>{p.label}</option>
          {/each}
        </select>
      </div>

      <span class="dlg-label">Host</span>
      <div class="dlg-field">
        <input
          class="dlg-input"
          bind:value={f.host}
          placeholder={DEFAULT_HOSTS[f.provider] || "git.example.com"}
          spellcheck="false"
        />
      </div>

      <span class="dlg-label">Token</span>
      <div class="dlg-field">
        <input
          class="dlg-input mono"
          type="password"
          bind:value={f.token}
          placeholder={f.id
            ? "Leave empty to keep the saved token"
            : "Paste a personal access token"}
          autocomplete="off"
          spellcheck="false"
        />
        <span class="dlg-hint">
          {tokenHint(f.provider)}
          {#if tokenURL(f.provider, f.host)}
            <button
              type="button"
              class="link"
              onclick={() => void ide.openExternalURL(tokenURL(f.provider, f.host))}
            >
              Create a token
            </button>
          {/if}
        </span>
      </div>

      <span class="dlg-label">Author name</span>
      <div class="dlg-field">
        <input class="dlg-input" bind:value={f.name} placeholder="From the account profile" />
      </div>

      <span class="dlg-label">E-mail</span>
      <div class="dlg-field">
        <input
          class="dlg-input"
          bind:value={f.email}
          placeholder="From the account profile"
          spellcheck="false"
        />
      </div>

      <span class="dlg-label">Label</span>
      <div class="dlg-field">
        <input class="dlg-input" bind:value={f.label} placeholder="e.g. Work, Personal" />
      </div>

      <span class="dlg-label">Git user name</span>
      <div class="dlg-field">
        <input
          class="dlg-input"
          bind:value={f.username}
          placeholder="Optional: user name sent with the token over HTTPS"
          spellcheck="false"
        />
      </div>
    </div>
    {#if formError}<div class="dlg-error">{formError}</div>{/if}
    <div class="form-actions">
      <button type="button" class="dlg-btn" onclick={() => (formOpen = false)}>Cancel</button>
      <button type="button" class="dlg-btn primary" disabled={saving} onclick={() => void save()}>
        {saving ? "Checking token..." : f.id ? "Save" : "Add account"}
      </button>
    </div>
  </div>
{:else}
  <div class="add-row">
    <button type="button" class="dlg-btn small" onclick={openNew}>Add account...</button>
  </div>
{/if}

<style>
  .sec-title.sub {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
    padding: 14px 0 6px;
    border-bottom: 1px solid var(--border-strong);
    margin-bottom: 2px;
  }

  .desc {
    margin: 6px 0;
    font-size: 11px;
    line-height: 1.5;
    color: var(--text-muted);
  }

  .desc code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-secondary);
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 5px 0;
  }

  .r-info {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .r-lbl {
    font-size: 12px;
    color: var(--text-primary);
  }

  .r-desc {
    font-size: 11px;
    color: var(--text-muted);
  }

  .ctrl-select {
    height: 26px;
    min-width: 185px;
    padding: 0 20px 0 8px;
    border-radius: 4px;
    background-color: var(--bg-bar);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
    flex-shrink: 0;
  }

  .acc-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 6px;
  }

  .acc {
    padding: 8px 10px;
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    background: var(--bg-bar);
  }

  .acc-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }

  .acc-info {
    min-width: 0;
  }

  .acc-title {
    font-size: 12.5px;
    color: var(--text-primary);
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .acc-sub {
    margin-top: 2px;
    font-size: 11px;
    color: var(--text-muted);
    overflow-wrap: anywhere;
  }

  .badge {
    font-size: 10px;
    padding: 0 5px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
  }

  .badge.muted {
    color: var(--text-muted);
  }

  .acc-actions {
    display: flex;
    gap: 4px;
    flex-shrink: 0;
  }

  .check {
    margin: 8px 0 0;
    padding: 0 0 0 16px;
    font-size: 11px;
    line-height: 1.6;
    color: var(--text-secondary);
    -webkit-user-select: text;
    user-select: text;
  }

  .check .ok::marker {
    content: "✓  ";
    color: var(--success, #3fb950);
  }

  .check .bad {
    color: var(--error, #f85149);
  }

  .check .bad::marker {
    content: "✕  ";
  }

  .check .warn::marker,
  .check .note::marker {
    content: "!  ";
    color: var(--warning, #d29922);
  }

  .empty {
    font-size: 11.5px;
    color: var(--text-muted);
    padding: 6px 0;
  }

  .form-box {
    margin-top: 8px;
    padding: 12px;
    border: 1px solid var(--border-strong);
    border-radius: 6px;
  }

  .form-actions,
  .add-row {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    margin-top: 10px;
  }

  .link {
    padding: 0;
    border: none;
    background: none;
    color: var(--accent);
    font: inherit;
    cursor: pointer;
  }

  .link:hover {
    text-decoration: underline;
  }
</style>
