<script lang="ts">
  import { draggable } from "../actions/draggable";
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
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

  function removeDraft(i: number) {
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
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="modal-backdrop" onclick={close}>
    <div
      use:draggable
      class="modal-card"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") close();
        if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void save();
      }}
      role="dialog"
      tabindex="-1"
      aria-label="Run Configurations"
    >
      <div class="modal-hdr">
        <span class="title">Run Configurations</span>
        <span class="hint">
          saved to <code>.scarp/run.json</code> — commit it to share with your team
        </span>
        <button type="button" class="hdr-btn" onclick={close}>✕</button>
      </div>

      <div class="body">
        <div class="list">
          {#each drafts as d, i (i)}
            <button
              type="button"
              class="item"
              class:active={i === selected}
              onclick={() => (selected = i)}
            >
              <span class="play">▶</span>
              <span class="nm">{d.name || "Unnamed"}</span>
            </button>
          {/each}
          <div class="list-acts">
            <button type="button" class="mini" title="Add" onclick={addDraft}>＋</button>
            <button
              type="button"
              class="mini"
              title="Duplicate"
              disabled={!cur}
              onclick={() => duplicateDraft(selected)}
            >
              ⧉
            </button>
            <button
              type="button"
              class="mini"
              title="Remove"
              disabled={!cur}
              onclick={() => removeDraft(selected)}
            >
              −
            </button>
          </div>
        </div>

        {#if cur}
          <div class="form">
            <label>
              <span>Name</span>
              <input bind:value={cur.name} placeholder="API server" />
            </label>
            <label>
              <span>Command</span>
              <textarea
                bind:value={cur.command}
                rows="3"
                spellcheck="false"
                placeholder={"npm run dev\n# or: go run ./cmd/api, python manage.py runserver, docker compose up"}
              ></textarea>
              <small>
                Runs in your login shell, so aliases, nvm/pyenv and <code>&amp;&amp;</code> chains work.
              </small>
            </label>
            <div class="two">
              <label>
                <span>Working directory</span>
                <input bind:value={cur.cwd} placeholder="(project root)" spellcheck="false" />
              </label>
              <label>
                <span>.env file</span>
                <input bind:value={cur.envFile} placeholder=".env" spellcheck="false" />
              </label>
            </div>
            <label>
              <span>Environment variables</span>
              <textarea
                bind:value={cur.envText}
                rows="4"
                spellcheck="false"
                placeholder={"PORT=8080\nDEBUG=1"}></textarea>
              <small>
                One <code>KEY=value</code> per line. Overrides values from the .env file.
              </small>
            </label>
          </div>
        {/if}
      </div>

      {#if error}
        <div class="err">{error}</div>
      {/if}
      <div class="acts">
        <button type="button" class="btn" onclick={close}>Cancel</button>
        <button type="button" class="btn" disabled={saving} onclick={() => void save(false)}>
          Save
        </button>
        <button
          type="button"
          class="btn primary"
          disabled={saving || !cur}
          onclick={() => void save(true)}
        >
          Save &amp; Run
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  .modal-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.58);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 900;
  }
  .modal-card {
    width: min(820px, 94vw);
    max-height: 86vh;
    display: flex;
    flex-direction: column;
    background: var(--bg-panel);
    border: 1px solid var(--border);
    border-radius: 8px;
    box-shadow: 0 22px 54px rgba(0, 0, 0, 0.55);
    overflow: hidden;
  }
  .modal-hdr {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px 14px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border);
  }
  .title {
    font-weight: 600;
    font-size: 13px;
    color: var(--text-primary);
  }
  .hint {
    flex: 1;
    font-size: 11px;
    color: var(--text-muted);
  }
  .hdr-btn {
    width: 24px;
    height: 24px;
    border-radius: 4px;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .hdr-btn:hover {
    background: var(--bg-hover);
  }
  .body {
    display: flex;
    min-height: 340px;
    overflow: hidden;
  }
  .list {
    width: 220px;
    flex-shrink: 0;
    border-right: 1px solid var(--border);
    padding: 6px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    overflow-y: auto;
  }
  .item {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 8px;
    border: none;
    border-radius: 4px;
    background: transparent;
    color: var(--text-secondary);
    font-size: 12px;
    text-align: left;
    cursor: pointer;
  }
  .item:hover {
    background: var(--bg-hover);
  }
  .item.active {
    background: var(--bg-selected);
    color: var(--text-primary);
  }
  .play {
    color: var(--green);
    font-size: 10px;
  }
  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .list-acts {
    margin-top: auto;
    display: flex;
    gap: 4px;
    padding-top: 6px;
  }
  .mini {
    width: 26px;
    height: 24px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text-primary);
    cursor: pointer;
  }
  .mini:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .form {
    flex: 1;
    padding: 12px 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    overflow-y: auto;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 11px;
    color: var(--text-muted);
  }
  label > span {
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.4px;
  }
  input,
  textarea {
    padding: 6px 8px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 12px;
    resize: vertical;
  }
  input:focus,
  textarea:focus {
    outline: none;
    border-color: var(--accent);
  }
  small {
    font-size: 11px;
    color: var(--text-muted);
  }
  .two {
    display: flex;
    gap: 12px;
  }
  .two label {
    flex: 1;
  }
  .err {
    padding: 6px 16px;
    font-size: 12px;
    color: var(--red);
  }
  .acts {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 14px;
    border-top: 1px solid var(--border);
  }
  .btn {
    height: 28px;
    padding: 0 12px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text-primary);
    font-size: 12px;
    cursor: pointer;
  }
  .btn:hover {
    background: var(--bg-hover);
  }
  .btn:disabled {
    opacity: 0.5;
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--on-accent);
  }
</style>
