<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import PathInput from "../ui/PathInput.svelte";
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import type { RunConfig } from "../../../bindings/scarp/internal/runconfig/models";

  interface Draft {
    id: string;
    name: string;
    command: string;
    cwd: string;
    envFile: string;
    envText: string; // KEY=VALUE per line
  }

  let drafts = $state<Draft[]>([]);
  let selected = $state(0);
  let error = $state("");
  let saving = $state(false);
  // Paths are stored relative to the project; the native picker only sees local projects.
  const projectRoot = $derived(ide.activeProject?.info.root ?? "");
  const canPick = $derived(!!projectRoot && !ide.activeProject?.remoteHost);

  function toDraft(c: RunConfig): Draft {
    const env = c.env ?? {};
    return {
      id: c.id,
      name: c.name,
      command: c.command,
      cwd: c.cwd,
      envFile: c.envFile,
      envText: Object.entries(env)
        .map(([k, v]) => `${k}=${v}`)
        .join("\n"),
    };
  }

  function parseEnv(text: string): { [_: string]: string } {
    const env: { [_: string]: string } = {};
    for (const raw of text.split("\n")) {
      const line = raw.trim();
      if (!line || line.startsWith("#")) continue;
      const i = line.indexOf("=");
      if (i <= 0) continue;
      env[line.slice(0, i).trim()] = line.slice(i + 1);
    }
    return env;
  }

  // Load a fresh copy each time the dialog opens.
  $effect(() => {
    if (!ide.runConfigModalOpen) return;
    untrack(() => {
      drafts = ide.runConfigs.map(toDraft);
      const idx = drafts.findIndex((d) => d.id === ide.selectedRunConfigId);
      selected = idx >= 0 ? idx : 0;
      error = "";
      if (drafts.length === 0) addDraft();
    });
  });

  function addDraft() {
    drafts = [
      ...drafts,
      {
        id: "",
        name: `Configuration ${drafts.length + 1}`,
        command: "",
        cwd: "",
        envFile: "",
        envText: "",
      },
    ];
    selected = drafts.length - 1;
  }

  async function removeDraft(i: number) {
    const d = drafts[i];
    if (!d) return;
    const ok = await confirmDelete({
      title: "Remove Run Configuration",
      message: "Remove this run configuration? The change is saved when you click Save.",
      items: [d.name || "Unnamed"],
      confirmLabel: "Remove",
    });
    if (!ok) return;
    drafts = drafts.filter((_, j) => j !== i);
    selected = Math.max(0, Math.min(selected, drafts.length - 1));
  }

  function duplicateDraft(i: number) {
    const d = drafts[i];
    drafts = [...drafts, { ...d, id: "", name: `${d.name} (copy)` }];
    selected = drafts.length - 1;
  }

  function close() {
    ide.runConfigModalOpen = false;
  }

  async function save(runAfter = false) {
    error = "";
    for (const d of drafts) {
      if (!d.name.trim() || !d.command.trim()) {
        error = "Every configuration needs a name and a command.";
        return;
      }
    }
    saving = true;
    const name = drafts[selected]?.name.trim();
    const ok = await ide.saveRunConfigs(
      drafts.map((d) => ({
        id: d.id,
        name: d.name.trim(),
        command: d.command.trim(),
        cwd: d.cwd.trim(),
        envFile: d.envFile.trim(),
        env: parseEnv(d.envText),
      })),
    );
    saving = false;
    if (!ok) return;
    const sel = ide.runConfigs.find((c) => c.name === name);
    if (sel) ide.selectedRunConfigId = sel.id;
    close();
    if (runAfter && sel) void ide.runConfiguration(sel.id);
  }

  let cur = $derived(drafts[selected]);
</script>

{#if ide.runConfigModalOpen}
  <Dialog
    title="Run Configurations"
    width={760}
    height={460}
    flush
    closeOnBackdrop={false}
    onclose={close}
    onsubmit={() => void save()}
  >
    {#snippet subtitleSnippet()}
      Stored in <code>.scarp/run.json</code>, commit it to share with the team
    {/snippet}

    <div class="split">
      <div class="side">
        <div class="dlg-list">
          <div class="dlg-list-items">
            {#each drafts as d, i (i)}
              <button
                type="button"
                class="dlg-list-item"
                class:selected={i === selected}
                onclick={() => (selected = i)}
              >
                <svg class="run-ico" width="9" height="10" viewBox="0 0 9 10" aria-hidden="true">
                  <path d="M1 1l7 4-7 4z" fill="currentColor" />
                </svg>
                <span class="nm">{d.name || "Unnamed"}</span>
              </button>
            {/each}
          </div>
          <div class="dlg-list-tools">
            <button
              type="button"
              class="dlg-list-tool"
              title="Add configuration"
              onclick={addDraft}
            >
              <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
                <path
                  d="M5 1v8M1 5h8"
                  stroke="currentColor"
                  stroke-width="1.3"
                  stroke-linecap="round"
                />
              </svg>
            </button>
            <button
              type="button"
              class="dlg-list-tool"
              title="Remove configuration"
              disabled={!cur}
              onclick={() => void removeDraft(selected)}
            >
              <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
                <path d="M1 5h8" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
              </svg>
            </button>
            <button
              type="button"
              class="dlg-list-tool"
              title="Duplicate configuration"
              disabled={!cur}
              onclick={() => duplicateDraft(selected)}
            >
              <svg width="11" height="11" viewBox="0 0 11 11" aria-hidden="true">
                <rect
                  x="3.5"
                  y="3.5"
                  width="6.5"
                  height="6.5"
                  rx="1"
                  fill="none"
                  stroke="currentColor"
                />
                <path d="M7.5 1.5h-5a1 1 0 0 0-1 1v5" fill="none" stroke="currentColor" />
              </svg>
            </button>
          </div>
        </div>
      </div>

      {#if cur}
        <div class="main">
          <div class="dlg-form">
            <label class="dlg-label" for="rc-name">Name</label>
            <div class="dlg-field">
              <input
                id="rc-name"
                class="dlg-input"
                bind:value={cur.name}
                placeholder="API server"
              />
            </div>

            <label class="dlg-label" for="rc-cmd">Command</label>
            <div class="dlg-field">
              <textarea
                id="rc-cmd"
                class="dlg-textarea mono"
                bind:value={cur.command}
                rows="3"
                spellcheck="false"
                placeholder="npm run dev"></textarea>
              <span class="dlg-hint">
                What you would type in a terminal to start the app, e.g. <code>npm run dev</code>,
                <code>go run ./cmd/api</code> or <code>docker compose up</code>. It runs in your
                login shell, so aliases, nvm/pyenv and <code>&amp;&amp;</code> work.
              </span>
            </div>

            <label class="dlg-label" for="rc-cwd">Working directory</label>
            <div class="dlg-field">
              <PathInput
                id="rc-cwd"
                class="dlg-input mono"
                bind:value={cur.cwd}
                kind="dir"
                title="Choose Working Directory"
                root={projectRoot}
                rootAsEmpty
                pickable={canPick}
                placeholder="Project root"
                onerror={(m) => (error = m)}
              />
              <span class="dlg-hint">Folder the command starts in, relative to the project.</span>
            </div>

            <label class="dlg-label" for="rc-envfile">Env file</label>
            <div class="dlg-field">
              <PathInput
                id="rc-envfile"
                class="dlg-input mono"
                bind:value={cur.envFile}
                kind="file"
                title="Choose Env File"
                root={projectRoot}
                pickable={canPick}
                placeholder="Optional, e.g. .env"
                onerror={(m) => (error = m)}
              />
              <span class="dlg-hint">A file with KEY=value lines loaded before the command.</span>
            </div>

            <label class="dlg-label" for="rc-env">Environment</label>
            <div class="dlg-field">
              <textarea
                id="rc-env"
                class="dlg-textarea mono"
                bind:value={cur.envText}
                rows="4"
                spellcheck="false"
                placeholder="KEY=value"></textarea>
              <span class="dlg-hint">
                One <code>KEY=value</code> per line. Overrides values from the env file.
              </span>
            </div>
          </div>
        </div>
      {/if}
    </div>

    {#snippet footerStart()}
      {#if error}
        <span class="dlg-error">{error}</span>
      {:else}
        <span class="dlg-kbd">⌘↵</span> Save
      {/if}
    {/snippet}

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close}>Cancel</button>
      <button type="button" class="dlg-btn" disabled={saving} onclick={() => void save(false)}>
        Save
      </button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={saving || !cur}
        onclick={() => void save(true)}
      >
        Save and Run
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .split {
    display: flex;
    height: 100%;
    min-height: 0;
  }

  .side {
    width: 220px;
    flex-shrink: 0;
    display: flex;
    flex-direction: column;
    padding: 12px;
    border-right: 1px solid var(--border-subtle);
  }

  .side .dlg-list {
    flex: 1;
  }

  .run-ico {
    color: var(--green);
    flex-shrink: 0;
  }

  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .main {
    flex: 1;
    min-width: 0;
    padding: 14px 20px;
    overflow-y: auto;
  }
</style>
