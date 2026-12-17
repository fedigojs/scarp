<script lang="ts">
  // Initialize Git: git init with a starter .gitignore, the commit author (only when git has
  // none), a remote and the first commit, in one step.
  import Dialog from "../ui/Dialog.svelte";
  import PathInput from "../ui/PathInput.svelte";
  import { ide } from "../state/ide.svelte";
  import type { InitPreview } from "../../../bindings/scarp/internal/git/models";

  let dir = $state("");
  let preview = $state<InitPreview | null>(null);
  let branch = $state("main");
  let createGitignore = $state(true);
  let gitignore = $state("");
  let showGitignore = $state(false);
  let userName = $state("");
  let userEmail = $state("");
  let identityGlobal = $state(true);
  let remoteURL = $state("");
  let remoteMode = $state<"none" | "url" | "host">("none");
  let commit = $state(true);
  let message = $state("Initial commit");
  let allowNested = $state(false);
  let busy = $state(false);
  let openedFor: string | null = null;
  let previewSeq = 0;

  let open = $derived(ide.gitInitDialog !== null);
  let needsIdentity = $derived(!!preview && (!preview.userName || !preview.userEmail));
  let identityOk = $derived(!needsIdentity || (!!userName.trim() && !!userEmail.trim()));
  let blocked = $derived(
    !preview ||
      preview.alreadyRepo ||
      (!!preview.outerRepo && !allowNested) ||
      !branch.trim() ||
      (remoteMode === "url" && !remoteURL.trim()),
  );

  function apply(p: InitPreview) {
    preview = p;
    gitignore = p.gitignore;
    createGitignore = !p.hasGitignore;
    if (!userName) userName = p.userName;
    if (!userEmail) userEmail = p.userEmail;
    allowNested = false;
  }

  $effect(() => {
    const d = ide.gitInitDialog;
    const key = d ? `${d.projectRoot}\n${d.dir}` : null;
    if (d && openedFor !== key) {
      openedFor = key;
      dir = d.dir;
      branch = d.preview.defaultBranch || "main";
      userName = "";
      userEmail = "";
      identityGlobal = true;
      remoteURL = "";
      remoteMode = "none";
      commit = true;
      message = "Initial commit";
      showGitignore = false;
      busy = false;
      apply(d.preview);
    }
    if (!d) openedFor = null;
  });

  async function changeDir(next: string) {
    dir = next;
    const seq = ++previewSeq;
    const p = await ide.previewInitGit(next.trim());
    if (seq === previewSeq && p) apply(p);
  }

  function close() {
    if (!busy) ide.gitInitDialog = null;
  }

  async function submit() {
    if (blocked || busy || !identityOk || !ide.gitInitDialog) return;
    // The folder field may point elsewhere than the dialog was opened for.
    ide.gitInitDialog = { ...ide.gitInitDialog, dir: dir.trim() };
    busy = true;
    await ide.initGitRepository(
      {
        branch: branch.trim(),
        gitignore: createGitignore ? gitignore : "",
        userName: needsIdentity ? userName.trim() : "",
        userEmail: needsIdentity ? userEmail.trim() : "",
        identityGlobal,
        remoteName: "origin",
        remoteURL: remoteMode === "url" ? remoteURL.trim() : "",
        allowNested,
      },
      commit,
      message.trim() || "Initial commit",
      remoteMode === "host",
    );
    busy = false;
  }
</script>

{#if open}
  <Dialog
    title="Initialize Git Repository"
    width={600}
    onclose={close}
    onsubmit={() => void submit()}
  >
    <p class="lead">
      Starts tracking this folder with Git. Nothing leaves your computer until you push.
    </p>

    {#if preview?.alreadyRepo}
      <div class="dlg-error">This folder is already a Git repository.</div>
    {:else if preview?.outerRepo}
      <div class="warn">
        This folder is inside the Git repository at <code>{preview.outerRepo}</code>. A new
        repository here is separate: the outer one stops tracking these files' changes.
        <label class="check">
          <input type="checkbox" bind:checked={allowNested} /> Create a separate repository anyway
        </label>
      </div>
    {/if}
    {#if (preview?.nestedRepos ?? []).length > 0}
      <div class="note">
        Sub-folders with their own repositories stay separate:
        {#each preview?.nestedRepos ?? [] as r, i (r)}<code>{r}</code>{i <
          (preview?.nestedRepos?.length ?? 0) - 1
            ? ", "
            : ""}{/each}.
      </div>
    {/if}

    <div class="dlg-form">
      <span class="dlg-label">Folder</span>
      <div class="dlg-field">
        <PathInput
          value={dir}
          kind="dir"
          title="Folder to put under Git"
          class="dlg-input mono"
          oninput={(e: Event) => void changeDir((e.currentTarget as HTMLInputElement).value)}
          onpick={(p: string) => void changeDir(p)}
        />
      </div>

      <span class="dlg-label">Branch</span>
      <input
        class="dlg-input mono dlg-field"
        bind:value={branch}
        spellcheck="false"
        autocomplete="off"
        placeholder="main"
      />

      <span class="dlg-label">.gitignore</span>
      <div class="dlg-field">
        {#if preview?.hasGitignore}
          <span class="muted">The folder already has a .gitignore; it is kept as it is.</span>
        {:else}
          <label class="check">
            <input type="checkbox" bind:checked={createGitignore} />
            Create a .gitignore{(preview?.stacks ?? []).length
              ? ` for ${(preview?.stacks ?? []).join(", ")}`
              : ""}
          </label>
          {#if createGitignore}
            <button type="button" class="link" onclick={() => (showGitignore = !showGitignore)}>
              {showGitignore ? "Hide" : "Review and edit"}
            </button>
            <div class="hint">
              Leaves out local secrets (.env), dependencies and virtual environments.
            </div>
            {#if showGitignore}
              <textarea class="dlg-input mono gi" bind:value={gitignore} spellcheck="false"
              ></textarea>
            {/if}
          {/if}
        {/if}
      </div>

      {#if needsIdentity}
        <span class="dlg-label">Author</span>
        <div class="dlg-field ident">
          <div class="hint">
            Git doesn't know who you are yet. Commits are signed with this name.
          </div>
          <div class="row">
            <input class="dlg-input" placeholder="Your Name" bind:value={userName} />
            <input class="dlg-input" placeholder="you@example.com" bind:value={userEmail} />
          </div>
          <label class="check">
            <input type="checkbox" bind:checked={identityGlobal} /> Use for all repositories
          </label>
        </div>
      {/if}

      <span class="dlg-label">Remote</span>
      <div class="dlg-field">
        <div class="opts">
          <label><input type="radio" bind:group={remoteMode} value="none" /> Later</label>
          <label><input type="radio" bind:group={remoteMode} value="url" /> Existing URL</label>
          <label>
            <input type="radio" bind:group={remoteMode} value="host" /> Create on GitHub
          </label>
        </div>
        {#if remoteMode === "url"}
          <input
            class="dlg-input mono"
            bind:value={remoteURL}
            spellcheck="false"
            autocomplete="off"
            placeholder="https://github.com/owner/repo.git"
          />
          <div class="hint">Added as <code>origin</code>. You can change it in Manage Remotes.</div>
        {:else if remoteMode === "host"}
          <div class="hint">
            After the repository is created here, you pick the account, owner and visibility.
          </div>
        {/if}
      </div>

      <span class="dlg-label">First commit</span>
      <div class="dlg-field">
        <label class="check">
          <input type="checkbox" bind:checked={commit} /> Commit all files that aren't ignored
        </label>
        {#if commit}
          <input class="dlg-input" bind:value={message} placeholder="Initial commit" />
          <div class="hint">
            Stops before committing if a file is over 50 MB or there are too many files.
          </div>
        {/if}
      </div>
    </div>

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close} disabled={busy}>Cancel</button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={blocked || busy || !identityOk}
        onclick={() => void submit()}
      >
        {busy ? "Initializing…" : "Initialize"}
      </button>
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
  .warn,
  .note {
    margin: 0 0 12px;
    padding: 8px 10px;
    border-radius: 6px;
    font-size: 12px;
    line-height: 1.45;
  }
  .warn {
    background: color-mix(in srgb, var(--yellow) 14%, transparent);
  }
  .note {
    background: var(--bg-active);
    color: var(--text-secondary);
  }
  .opts {
    display: flex;
    gap: 14px;
    margin-bottom: 4px;
  }
  .opts label {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 12px;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    margin-top: 4px;
  }
  .hint,
  .muted {
    font-size: 11px;
    color: var(--text-secondary);
    margin-top: 4px;
  }
  .link {
    display: block;
    text-align: left;
    background: none;
    border: none;
    padding: 0;
    margin-top: 4px;
    font-size: 11px;
    color: var(--accent);
    cursor: var(--cursor-action);
  }
  .gi {
    width: 100%;
    min-height: 160px;
    margin-top: 6px;
    resize: vertical;
    font-size: 11px;
  }
  .ident .row {
    display: flex;
    gap: 6px;
    margin-top: 4px;
  }
  .ident .row input {
    flex: 1;
  }
  code {
    font-family: var(--font-mono);
    font-size: 11px;
  }
</style>
