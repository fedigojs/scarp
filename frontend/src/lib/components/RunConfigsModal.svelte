<script lang="ts">
  import { keys } from "../ui/keys";
  import Dialog from "../ui/Dialog.svelte";
  import PathInput from "../ui/PathInput.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import * as RunConfigService from "../../../bindings/scarp/internal/runconfig/service";
  import type { RunConfig } from "../../../bindings/scarp/internal/runconfig/models";
  import type { Interpreter } from "../../../bindings/scarp/internal/pyenv/models";

  type PyMode = "script" | "module" | "django" | "fastapi";

  interface PyDraft {
    interpreter: string; // "" = automatic
    mode: PyMode;
    script: string;
    module: string;
    args: string;
  }

  interface Draft {
    id: string;
    name: string;
    type: "shell" | "python";
    command: string;
    py: PyDraft;
    cwd: string;
    envFile: string;
    envText: string; // KEY=VALUE per line
    shared: boolean; // kept in the project's .scarp/run.json for the team
  }

  const PY_MODES: [PyMode, string][] = [
    ["script", "Script"],
    ["module", "Module"],
    ["django", "Django"],
    ["fastapi", "FastAPI"],
  ];

  let drafts = $state<Draft[]>([]);
  let selected = $state(0);
  let error = $state("");
  let saving = $state(false);
  let addMenu = $state<{ x: number; y: number } | null>(null);
  // Paths are stored relative to the project; the native picker only sees local projects.
  // The project whose .scarp/run.json the dialog edits, fixed when it opens.
  let projectRoot = $state("");
  let projectName = $state("");
  const canPick = $derived(!!projectRoot && !ide.activeProject?.remoteHost);

  function emptyPy(): PyDraft {
    return { interpreter: "", mode: "script", script: "", module: "", args: "" };
  }

  function toDraft(c: RunConfig): Draft {
    const env = c.env ?? {};
    const py = c.python;
    return {
      id: c.id,
      name: c.name,
      type: c.type === "python" ? "python" : "shell",
      command: c.command,
      py: py
        ? {
            interpreter: py.interpreter ?? "",
            mode: (PY_MODES.some(([m]) => m === py.mode) ? py.mode : "script") as PyMode,
            script: py.script ?? "",
            module: py.module ?? "",
            args: py.args ?? "",
          }
        : emptyPy(),
      cwd: c.cwd,
      envFile: c.envFile,
      envText: Object.entries(env)
        .map(([k, v]) => `${k}=${v}`)
        .join("\n"),
      shared: !!c.shared,
    };
  }

  function toConfig(d: Draft): RunConfig {
    const base = {
      id: d.id,
      name: d.name.trim(),
      cwd: d.cwd.trim(),
      envFile: d.envFile.trim(),
      env: parseEnv(d.envText),
      shared: d.shared,
    };
    if (d.type === "python") {
      return {
        ...base,
        type: "python",
        command: "",
        python: {
          interpreter: d.py.interpreter.trim(),
          mode: d.py.mode,
          script: d.py.mode === "script" || d.py.mode === "django" ? d.py.script.trim() : "",
          module: d.py.mode === "module" || d.py.mode === "fastapi" ? d.py.module.trim() : "",
          args: d.py.args.trim(),
        },
      };
    }
    return { ...base, command: d.command.trim() };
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

  // Saving is off until the project's list is read (and stays off if it can't be read).
  let loading = $state(false);
  let loadFailed = $state(false);

  // Load a fresh copy each time the dialog opens. The list is read from disk first: drafts
  // made from a list that is not loaded yet would replace the file with nothing but them.
  $effect(() => {
    if (!ide.runConfigModalOpen) return;
    untrack(
      () => void openFor(ide.activeProject?.info.root ?? "", ide.activeProject?.info.name ?? ""),
    );
  });

  async function openFor(root: string, name: string) {
    projectRoot = root;
    projectName = name;
    drafts = [];
    loadFailed = false;
    loading = true;
    await ide.loadRunConfigs(root);
    loading = false;
    if (!ide.runConfigModalOpen || projectRoot !== root) return;
    if (!(root in ide.runConfigsByRoot)) {
      loadFailed = true;
      error = "Could not read .scarp/run.json of this project.";
      return;
    }
    {
      drafts = (ide.runConfigsByRoot[root] ?? []).map(toDraft);
      const idx = drafts.findIndex((d) => d.id === ide.selectedRunConfigId);
      selected = idx >= 0 ? idx : 0;
      error = "";
      addMenu = null;
      // A configuration prepared elsewhere (converted from a failed run) replaces its saved copy.
      const pending = ide.runConfigDraft;
      ide.runConfigDraft = null;
      if (pending) {
        const at = drafts.findIndex((d) => d.id === pending.id);
        if (at >= 0) {
          drafts[at] = toDraft(pending);
          selected = at;
        } else {
          drafts = [...drafts, toDraft(pending)];
          selected = drafts.length - 1;
        }
      }
      if (drafts.length === 0) addShell();
    }
  }

  function uniqueName(base: string): string {
    const names = new Set(drafts.map((d) => d.name));
    if (!names.has(base)) return base;
    for (let i = 2; ; i++) if (!names.has(`${base} ${i}`)) return `${base} ${i}`;
  }

  function push(d: Draft) {
    drafts = [...drafts, d];
    selected = drafts.length - 1;
  }

  function addShell() {
    push({
      id: "",
      name: uniqueName(`Configuration ${drafts.length + 1}`),
      type: "shell",
      command: "",
      py: emptyPy(),
      cwd: "",
      envFile: "",
      envText: "",
      shared: false,
    });
  }

  async function addPython() {
    let d: Draft;
    try {
      d = toDraft(await RunConfigService.NewPython(projectRoot));
    } catch {
      d = { ...toDraft({ id: "", name: "Python", command: "", cwd: "", env: {}, envFile: "" }) };
      d.type = "python";
    }
    d.id = "";
    d.name = uniqueName(d.name || "Python");
    push(d);
  }

  function openAddMenu(e: MouseEvent) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    addMenu = { x: r.left, y: r.bottom + 4 };
  }

  const addItems: ContextMenuItem[] = [
    { label: "Python", action: () => void addPython() },
    { label: "Shell Command", action: addShell },
  ];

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
    push({ ...d, py: { ...d.py }, id: "", name: uniqueName(`${d.name} (copy)`) });
  }

  function close() {
    ide.runConfigModalOpen = false;
  }

  function draftProblem(d: Draft): string {
    if (!d.name.trim()) return "Every configuration needs a name.";
    if (d.type === "shell" && !d.command.trim()) return `"${d.name}" needs a command.`;
    if (d.type === "python") {
      const m = d.py.mode;
      if (m === "script" && !d.py.script.trim()) return `"${d.name}": choose the script to run.`;
      if (m === "django" && !d.py.script.trim()) return `"${d.name}": choose manage.py.`;
      if (m === "module" && !d.py.module.trim()) return `"${d.name}": enter the module to run.`;
      if (m === "fastapi" && !d.py.module.trim())
        return `"${d.name}": enter the app, e.g. main:app.`;
    }
    return "";
  }

  async function save(runAfter = false) {
    error = "";
    for (const [i, d] of drafts.entries()) {
      const problem = draftProblem(d);
      if (problem) {
        selected = i;
        error = problem;
        return;
      }
    }
    saving = true;
    const name = drafts[selected]?.name.trim();
    const root = projectRoot;
    const ok = await ide.saveRunConfigs(drafts.map(toConfig), root);
    saving = false;
    if (!ok) return;
    const sel = (ide.runConfigsByRoot[root] ?? []).find((c) => c.name === name);
    if (sel && ide.activeProject?.info.root === root) ide.selectedRunConfigId = sel.id;
    close();
    if (runAfter && sel) void ide.runConfiguration(sel.id, root);
  }

  let cur = $derived(drafts[selected]);

  // ---- Python: interpreters and the "Will run" preview, refreshed as the form changes ----

  let interpreters = $state<Interpreter[]>([]);
  let preview = $state<{ command: string; interpreter: string; error: string } | null>(null);
  let customInterpreter = $state(false);

  /** A path shown relative to the project when it is inside it. */
  function shortPath(p: string): string {
    const root = projectRoot.replace(/\/+$/, "");
    if (root && p.startsWith(root + "/")) return p.slice(root.length + 1);
    return p;
  }

  function interpreterLabel(it: Interpreter): string {
    const kind =
      it.kind === "venv"
        ? "virtualenv"
        : it.kind === "poetry"
          ? "Poetry"
          : it.kind === "pyenv"
            ? "pyenv"
            : "system";
    return `${shortPath(it.path)}  (${kind}${it.version ? " " + it.version : ""})`;
  }

  const autoLabel = $derived.by(() => {
    if (!preview?.interpreter) return "Auto";
    const p = preview.interpreter;
    return p.includes("/") ? `Auto: ${shortPath(p)}` : `Auto: ${p} on PATH`;
  });

  // The interpreter stored for a pick: relative inside the project, absolute outside.
  function storedPath(p: string): string {
    return shortPath(p);
  }

  const interpreterChoice = $derived.by(() => {
    if (!cur || cur.type !== "python") return "";
    if (customInterpreter) return "__custom";
    const v = cur.py.interpreter;
    if (!v) return "";
    return interpreters.some((it) => storedPath(it.path) === v) ? v : "__custom";
  });

  function chooseInterpreter(v: string) {
    if (!cur) return;
    if (v === "__custom") {
      customInterpreter = true;
      return;
    }
    customInterpreter = false;
    cur.py.interpreter = v;
  }

  // Selecting another configuration resets the custom-path mode.
  $effect(() => {
    void selected;
    customInterpreter = false;
  });

  let interpTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    if (!cur || cur.type !== "python" || !canPick) {
      interpreters = [];
      return;
    }
    const cwd = cur.cwd;
    const root = projectRoot;
    clearTimeout(interpTimer);
    interpTimer = setTimeout(async () => {
      try {
        interpreters = (await RunConfigService.PythonInterpreters(root, cwd)) ?? [];
      } catch {
        interpreters = [];
      }
    }, 200);
    return () => clearTimeout(interpTimer);
  });

  let previewTimer: ReturnType<typeof setTimeout> | undefined;
  let previewSeq = 0;
  $effect(() => {
    if (!cur || cur.type !== "python" || !canPick) {
      preview = null;
      return;
    }
    const cfg = toConfig(cur);
    const root = projectRoot;
    const seq = ++previewSeq;
    clearTimeout(previewTimer);
    previewTimer = setTimeout(async () => {
      try {
        const p = await RunConfigService.Preview(root, cfg);
        if (seq === previewSeq) preview = p;
      } catch (err) {
        if (seq === previewSeq) preview = { command: "", interpreter: "", error: String(err) };
      }
    }, 250);
    return () => clearTimeout(previewTimer);
  });
</script>

{#if ide.runConfigModalOpen}
  <Dialog
    title={projectName ? `Run Configurations: ${projectName}` : "Run Configurations"}
    width={780}
    height={560}
    flush
    closeOnBackdrop={false}
    onclose={close}
    onsubmit={() => void save()}
  >
    {#snippet subtitleSnippet()}
      Kept by Scarp; tick Share to store one in <code>.scarp/run.json</code> for the team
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
                {#if d.type === "python"}
                  <span class="type-badge py" title="Python">Py</span>
                {:else}
                  <svg class="run-ico" width="9" height="10" viewBox="0 0 9 10" aria-hidden="true">
                    <path d="M1 1l7 4-7 4z" fill="currentColor" />
                  </svg>
                {/if}
                <span class="nm">{d.name || "Unnamed"}</span>
              </button>
            {/each}
          </div>
          <div class="dlg-list-tools">
            <button
              type="button"
              class="dlg-list-tool"
              title="Add configuration"
              onclick={openAddMenu}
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

            <span class="dlg-label">Share</span>
            <div class="dlg-field">
              <label class="share-check">
                <input type="checkbox" bind:checked={cur.shared} />
                <span>
                  Store in the project (<code>.scarp/run.json</code>) to commit it for the team
                </span>
              </label>
              {#if !cur.shared}
                <span class="share-hint">Kept by Scarp on this computer, outside the project.</span>
              {/if}
            </div>

            {#if cur.type === "python"}
              <span class="dlg-label">Run</span>
              <div class="dlg-field">
                <div class="dlg-segmented" role="tablist" aria-label="What to run">
                  {#each PY_MODES as [m, label] (m)}
                    <button
                      type="button"
                      role="tab"
                      aria-selected={cur.py.mode === m}
                      class:active={cur.py.mode === m}
                      onclick={() => {
                        if (cur) cur.py.mode = m;
                      }}
                    >
                      {label}
                    </button>
                  {/each}
                </div>
              </div>

              {#if cur.py.mode === "script" || cur.py.mode === "django"}
                <label class="dlg-label" for="rc-script">
                  {cur.py.mode === "django" ? "manage.py" : "Script"}
                </label>
                <div class="dlg-field">
                  <PathInput
                    id="rc-script"
                    class="dlg-input mono"
                    bind:value={cur.py.script}
                    kind="file"
                    title={cur.py.mode === "django" ? "Choose manage.py" : "Choose Script"}
                    root={projectRoot}
                    pickable={canPick}
                    placeholder={cur.py.mode === "django" ? "src/manage.py" : "main.py"}
                    onerror={(m) => (error = m)}
                  />
                </div>
              {:else}
                <label class="dlg-label" for="rc-module">
                  {cur.py.mode === "fastapi" ? "App" : "Module"}
                </label>
                <div class="dlg-field">
                  <input
                    id="rc-module"
                    class="dlg-input mono"
                    bind:value={cur.py.module}
                    spellcheck="false"
                    placeholder={cur.py.mode === "fastapi" ? "main:app" : "package.module"}
                  />
                  {#if cur.py.mode === "fastapi"}
                    <span class="dlg-hint">
                      The module and the FastAPI object, started with uvicorn.
                    </span>
                  {/if}
                </div>
              {/if}

              <label class="dlg-label" for="rc-args">
                {cur.py.mode === "django" ? "Command" : "Parameters"}
              </label>
              <div class="dlg-field">
                <input
                  id="rc-args"
                  class="dlg-input mono"
                  bind:value={cur.py.args}
                  spellcheck="false"
                  placeholder={cur.py.mode === "django"
                    ? "runserver"
                    : cur.py.mode === "fastapi"
                      ? "--reload"
                      : "Optional"}
                />
                {#if cur.py.mode === "django"}
                  <span class="dlg-hint">
                    The manage.py command and its options, e.g. <code>runserver 0.0.0.0:8000</code>.
                  </span>
                {/if}
              </div>

              <label class="dlg-label" for="rc-interp">Interpreter</label>
              <div class="dlg-field">
                <select
                  id="rc-interp"
                  class="dlg-select mono"
                  value={interpreterChoice}
                  onchange={(e) => chooseInterpreter((e.currentTarget as HTMLSelectElement).value)}
                >
                  <option value="">{autoLabel}</option>
                  {#each interpreters as it (it.path)}
                    <option value={storedPath(it.path)}>{interpreterLabel(it)}</option>
                  {/each}
                  <option value="__custom">Other...</option>
                </select>
                {#if interpreterChoice === "__custom"}
                  <PathInput
                    id="rc-interp-path"
                    class="dlg-input mono"
                    bind:value={cur.py.interpreter}
                    kind="file"
                    title="Choose Python Interpreter"
                    root={projectRoot}
                    home
                    pickable={canPick}
                    placeholder="Path to python, e.g. .venv/bin/python"
                    onerror={(m) => (error = m)}
                  />
                {/if}
                <span class="dlg-hint">
                  Auto uses the nearest virtualenv from the working directory up to the project
                  root, so each sub-project runs with its own.
                </span>
              </div>

              {#if preview}
                <span class="dlg-label">Will run</span>
                <div class="dlg-field">
                  {#if preview.error}
                    <span class="preview err">{preview.error}</span>
                  {:else}
                    <code class="preview">{preview.command}</code>
                  {/if}
                </div>
              {/if}
            {:else}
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
                  login shell, so aliases, nvm/pyenv and <code>&amp;&amp;</code> work. For a Python app,
                  add a Python configuration (+) instead: it uses the project's virtualenv.
                </span>
              </div>
            {/if}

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
        <span class="dlg-kbd">{keys("⌘↵")}</span> Save
      {/if}
    {/snippet}

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close}>Cancel</button>
      <button
        type="button"
        class="dlg-btn"
        disabled={saving || loading || loadFailed}
        onclick={() => void save(false)}
      >
        Save
      </button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={saving || loading || loadFailed || !cur}
        onclick={() => void save(true)}
      >
        Save and Run
      </button>
    {/snippet}
  </Dialog>
{/if}

{#if addMenu}
  <!-- Above the dialog (z-index 900); the menu's own layers stack inside this one. -->
  <div class="menu-layer">
    <ContextMenu x={addMenu.x} y={addMenu.y} items={addItems} onClose={() => (addMenu = null)} />
  </div>
{/if}

<style>
  .share-check {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    cursor: var(--cursor-action);
  }
  .share-check code {
    font-size: 11.5px;
  }
  .share-hint {
    display: block;
    margin-top: 3px;
    font-size: 11.5px;
    color: var(--text-muted);
  }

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

  .menu-layer {
    position: relative;
    z-index: 950;
  }

  .type-badge {
    flex-shrink: 0;
    font-size: 8.5px;
    font-weight: 700;
    line-height: 1;
    padding: 2px 3px;
    border-radius: 3px;
    letter-spacing: 0.02em;
  }

  .type-badge.py {
    color: #fff;
    background: #3d7ab8;
  }

  .preview {
    display: block;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.45;
    padding: 6px 8px;
    border-radius: 4px;
    background: var(--bg-surface);
    border: 1px solid var(--border-subtle);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: text;
  }

  .preview.err {
    color: var(--red);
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
