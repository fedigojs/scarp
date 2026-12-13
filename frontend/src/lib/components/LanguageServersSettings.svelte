<script lang="ts">
  import * as LSPService from "../../../bindings/scarp/internal/lsp/service";
  import type {
    ServerConfig,
    ServerInfo,
    ServerList,
  } from "../../../bindings/scarp/internal/lsp/models";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import { syntaxModeOptions } from "../editor/languages";
  import PathInput from "../ui/PathInput.svelte";

  const syntaxOptions = syntaxModeOptions();

  let list = $state<ServerList | null>(null);
  let loadError = $state("");
  let busy = $state<Record<string, boolean>>({});

  // Add / edit form. editingId "" = new server.
  let formOpen = $state(false);
  let editingId = $state("");
  let editingBuiltIn = $state(false);
  let saving = $state(false);
  let formError = $state("");
  let commandPath = $state("");
  let f = $state(emptyForm());

  let root = $derived(ide.activeProject?.remoteHost ? "" : (ide.activeProject?.info.root ?? ""));
  let projectName = $derived(ide.activeProject?.info.name ?? "");

  function emptyForm() {
    return {
      id: "",
      name: "",
      languages: "",
      extensions: "",
      command: "",
      args: "",
      env: "",
      initOptions: "",
      settings: "",
      syntax: "",
      rootMarkers: "",
    };
  }

  async function reload() {
    try {
      list = await LSPService.ListServers(root);
      loadError = "";
    } catch (err) {
      loadError = clean(err);
    }
  }

  $effect(() => {
    void ide.lspConfigVersion;
    void root;
    void reload();
  });

  // Where the command resolves, shown under the field while typing.
  $effect(() => {
    const cmd = f.command.trim();
    if (!formOpen || !cmd) {
      commandPath = "";
      return;
    }
    const t = setTimeout(() => {
      LSPService.CheckCommand(root, cmd)
        .then((p) => {
          if (f.command.trim() === cmd) commandPath = p || "-";
        })
        .catch(() => {});
    }, 250);
    return () => clearTimeout(t);
  });

  function clean(err: unknown): string {
    return String(err).replace(/^Error:\s*/, "");
  }

  function json(v: unknown): string {
    return v === undefined || v === null ? "" : JSON.stringify(v, null, 2);
  }

  function slug(name: string): string {
    return name
      .toLowerCase()
      .replace(/[^a-z0-9._-]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .slice(0, 64);
  }

  function openNew() {
    f = emptyForm();
    editingId = "";
    editingBuiltIn = false;
    formError = "";
    formOpen = true;
  }

  async function openEdit(srv: ServerInfo) {
    // Edit the global definition: built-in plus the global entry, without the project layer.
    let cfg: ServerConfig = srv.config;
    try {
      const global = await LSPService.ListServers("");
      cfg = global?.servers?.find((x) => x.config.id === srv.config.id)?.config ?? cfg;
    } catch {
      /* fall back to the merged view */
    }
    f = {
      id: cfg.id,
      name: cfg.name ?? "",
      languages: (cfg.languages ?? []).join(", "),
      extensions: (cfg.extensions ?? []).join(", "),
      command: cfg.command ?? "",
      args: (cfg.args ?? []).join("\n"),
      env: Object.entries(cfg.env ?? {})
        .map(([k, v]) => `${k}=${v ?? ""}`)
        .join("\n"),
      initOptions: json(cfg.initializationOptions),
      settings: json(cfg.settings),
      syntax: cfg.syntax ?? "",
      rootMarkers: (cfg.rootMarkers ?? []).join(", "),
    };
    editingId = cfg.id;
    editingBuiltIn = srv.builtIn;
    formError = "";
    formOpen = true;
  }

  function splitList(text: string): string[] {
    return text
      .split(/[\s,]+/)
      .map((x) => x.trim())
      .filter(Boolean);
  }

  function parseJSONField(text: string, label: string): unknown {
    if (!text.trim()) return undefined;
    try {
      return JSON.parse(text);
    } catch (err) {
      throw new Error(`${label} is not valid JSON: ${clean(err)}`, { cause: err });
    }
  }

  function buildConfig(): ServerConfig {
    const env: Record<string, string> = {};
    for (const line of f.env.split("\n")) {
      const t = line.trim();
      if (!t || t.startsWith("#")) continue;
      const eq = t.indexOf("=");
      if (eq <= 0) throw new Error(`Environment line "${t}" must look like NAME=value`);
      env[t.slice(0, eq).trim()] = t.slice(eq + 1);
    }
    const id = editingId || slug(f.id || f.name);
    if (!id) throw new Error("Enter a name");
    return {
      id,
      name: f.name.trim(),
      languages: splitList(f.languages.toLowerCase()),
      extensions: splitList(f.extensions),
      command: f.command.trim(),
      args: f.args
        .split("\n")
        .map((a) => a.trim())
        .filter(Boolean),
      env: Object.keys(env).length ? env : null,
      initializationOptions: parseJSONField(f.initOptions, "Initialization options"),
      settings: parseJSONField(f.settings, "Settings"),
      syntax: f.syntax,
      rootMarkers: splitList(f.rootMarkers),
    };
  }

  async function save() {
    formError = "";
    let cfg: ServerConfig;
    try {
      cfg = buildConfig();
    } catch (err) {
      formError = clean(err);
      return;
    }
    saving = true;
    try {
      await LSPService.SaveServer(cfg, !editingId);
      ide.notify(editingId ? `Saved ${cfg.name || cfg.id}` : `Added ${cfg.name || cfg.id}`);
      formOpen = false;
      await reload();
    } catch (err) {
      formError = clean(err);
    } finally {
      saving = false;
    }
  }

  async function remove(srv: ServerInfo) {
    const name = srv.config.name || srv.config.id;
    const ok = srv.builtIn
      ? await confirmDelete({
          title: "Reset Language Server",
          message:
            "Discard your changes to this built-in server? Its command, arguments, environment and options go back to the defaults.",
          items: [name],
          confirmLabel: "Reset",
        })
      : await confirmDelete({
          title: "Delete Language Server",
          message: "Delete this language server? It stops in every project that uses it.",
          items: [name],
          confirmLabel: "Delete",
        });
    if (!ok) return;
    try {
      await LSPService.DeleteServer(srv.config.id);
      ide.notify(srv.builtIn ? `Reset ${name}` : `Deleted ${name}`);
      await reload();
    } catch (err) {
      ide.notify(`Could not change ${name}: ${clean(err)}`);
    }
  }

  async function toggle(srv: ServerInfo, enabled: boolean) {
    busy = { ...busy, [srv.config.id]: true };
    try {
      await LSPService.SetServerEnabled(srv.config.id, enabled);
      await reload();
    } catch (err) {
      ide.notify(`Could not change ${srv.config.name}: ${clean(err)}`);
    } finally {
      busy = { ...busy, [srv.config.id]: false };
    }
  }

  async function restart(srv: ServerInfo) {
    if (!root) return;
    await LSPService.RestartServer(root, srv.config.id);
    await reload();
  }

  async function openProjectConfig() {
    if (!root) return;
    try {
      const path = await LSPService.CreateProjectConfig(root);
      ide.closeSettings();
      await ide.openFile(path);
    } catch (err) {
      ide.notify(`Could not open the project config: ${clean(err)}`);
    }
  }

  function sourceLabel(srv: ServerInfo): string {
    if (srv.source === "project") return "project";
    if (srv.builtIn) return srv.hasGlobal ? "built-in, changed" : "built-in";
    return "custom";
  }

  function runningWhere(roots: string[] | null | undefined): string {
    const subs = (roots ?? [])
      .filter((r) => r !== root && r.startsWith(root + "/"))
      .map((r) => r.slice(root.length + 1));
    return subs.length ? subs.join(", ") : projectName;
  }

  // A global entry that only turns a built-in server off or on is not an edit to reset.
  function hasEdits(srv: ServerInfo): boolean {
    const g = srv.global;
    if (!g) return false;
    if (!srv.builtIn) return true;
    return Object.entries(g).some(
      ([k, v]) => k !== "id" && k !== "enabled" && v !== undefined && v !== null && v !== "",
    );
  }

  let canAdd = $derived(!formOpen);
</script>

<div class="sec-title sub">Language Servers</div>
<p class="desc">
  Scarp starts a language server when you open a file of one of its languages, for completion,
  hover, Go to Definition and diagnostics. Add any server that speaks the Language Server Protocol
  over stdio, or change how a built-in one starts. A project can add or override servers in
  <code>.scarp/lsp.json</code> (same fields as below, in a <code>servers</code> list); it is used only
  in trusted projects.
</p>

{#if root}
  <div class="row">
    <div class="r-info">
      <div class="r-lbl">Project config for {projectName}</div>
      <div class="r-desc">
        {#if list?.projectError}
          <span class="bad">.scarp/lsp.json: {list.projectError}</span>
        {:else if list?.projectConfigured && !list.projectTrusted}
          <span class="warn">
            .scarp/lsp.json is ignored: this project is not trusted, and the file can run commands.
          </span>
        {:else if list?.projectConfigured}
          Using .scarp/lsp.json.
        {:else}
          None. Create one to share server settings with everyone working on this project.
        {/if}
      </div>
    </div>
    <button type="button" class="dlg-btn small" onclick={() => void openProjectConfig()}>
      {list?.projectConfigured ? "Open" : "Create"} .scarp/lsp.json
    </button>
  </div>
{/if}

{#if loadError}<div class="dlg-error">{loadError}</div>{/if}
{#if list?.globalError}
  <div class="dlg-error">
    {list.globalConfigPath}: {list.globalError}. Fix or remove the file; changes cannot be saved
    until then.
  </div>
{/if}

<div class="srv-list">
  {#each list?.servers ?? [] as srv (srv.config.id)}
    {@const rt = srv.runtime}
    <div class="srv" class:off={!srv.enabled}>
      <div class="srv-head">
        <input
          type="checkbox"
          class="ctrl-check"
          checked={srv.enabled}
          disabled={busy[srv.config.id] || srv.source === "project"}
          title={srv.source === "project"
            ? "Defined in .scarp/lsp.json"
            : srv.enabled
              ? "Turn off"
              : "Turn on"}
          onchange={(e) => void toggle(srv, (e.currentTarget as HTMLInputElement).checked)}
        />
        <div class="srv-info">
          <div class="srv-title">
            {srv.config.name || srv.config.id}
            <span class="badge">{sourceLabel(srv)}</span>
            {#each srv.config.languages ?? [] as l (l)}
              <span class="badge lang">{l}</span>
            {/each}
          </div>
          <div class="srv-sub mono">
            {[srv.config.command, ...(srv.config.args ?? [])].join(" ")}
            {#if srv.config.extensions?.length}
              <span class="exts">· {srv.config.extensions.join(" ")}</span>
            {/if}
          </div>
        </div>
        <div class="srv-actions">
          {#if root && (rt.running || rt.lastError)}
            <button
              type="button"
              class="dlg-btn small"
              title="Stop the server and start it again for open files"
              onclick={() => void restart(srv)}
            >
              Restart
            </button>
          {/if}
          {#if srv.source !== "project"}
            <button type="button" class="dlg-btn small" onclick={() => void openEdit(srv)}>
              Edit
            </button>
          {/if}
          {#if hasEdits(srv)}
            <button type="button" class="dlg-btn small danger" onclick={() => void remove(srv)}>
              {srv.builtIn ? "Reset" : "Delete"}
            </button>
          {/if}
        </div>
      </div>
      <div class="srv-status">
        {#if !srv.enabled}
          <span class="muted">Off</span>
        {:else if srv.shadowedBy}
          <span class="warn">Not used: {srv.shadowedBy} handles the same language here.</span>
        {:else if rt.running}
          <span class="ok">Running in {runningWhere(rt.roots)}</span>
          <span class="muted mono">{rt.resolvedCommand}</span>
        {:else if rt.lastError}
          <span class="bad">
            {rt.crashed ? "Crashed repeatedly; press Restart to try again." : "Stopped:"}
          </span>
          <pre class="err">{rt.lastError}</pre>
        {:else if rt.resolvedCommand}
          <span class="muted">
            Found at <span class="mono">{rt.resolvedCommand}</span>; starts when you open a matching
            file.
          </span>
        {:else}
          <span class="bad">{srv.config.command} not found.</span>
          {#if srv.config.installHint}
            <span class="muted">Install: <code>{srv.config.installHint}</code></span>
          {/if}
        {/if}
      </div>
    </div>
  {/each}
</div>

{#if formOpen}
  <div class="form-box">
    <div class="form-title">
      {editingId ? `Edit ${f.name || f.id}` : "Add Language Server"}
      {#if editingBuiltIn}
        <span class="muted">· changes apply on top of the built-in settings</span>
      {/if}
    </div>
    <div class="dlg-form">
      <span class="dlg-label">Name</span>
      <div class="dlg-field">
        <input class="dlg-input" bind:value={f.name} placeholder="e.g. Zig" />
        {#if !editingId}
          <span class="dlg-hint">Id: {slug(f.name) || "-"}</span>
        {/if}
      </div>

      <span class="dlg-label">Languages</span>
      <div class="dlg-field">
        <input
          class="dlg-input mono"
          bind:value={f.languages}
          placeholder="zig"
          spellcheck="false"
        />
        <span class="dlg-hint">
          Language ids, comma-separated. The first one is given to files with the extensions below.
        </span>
      </div>

      <span class="dlg-label">File extensions</span>
      <div class="dlg-field">
        <input
          class="dlg-input mono"
          bind:value={f.extensions}
          placeholder=".zig, .zon"
          spellcheck="false"
        />
        <span class="dlg-hint">
          Only for files Scarp does not recognize already (shown as Plain Text).
        </span>
      </div>

      <span class="dlg-label">Command</span>
      <div class="dlg-field">
        <PathInput
          bind:value={f.command}
          kind="file"
          home
          class="dlg-input mono"
          title="Choose the language server binary"
          placeholder="zls, or a path to the binary"
        />
        <span class="dlg-hint">
          {#if !f.command.trim()}
            A name found on PATH (and in Homebrew, Cargo, Go and npm folders), or a full path.
          {:else if commandPath === "-"}
            <span class="bad">Not found.</span>
          {:else if commandPath}
            Found at <span class="mono">{commandPath}</span>
          {/if}
        </span>
      </div>

      <span class="dlg-label">Sub-project markers</span>
      <div class="dlg-field">
        <input
          class="dlg-input mono"
          bind:value={f.rootMarkers}
          placeholder="build.zig"
          spellcheck="false"
        />
        <span class="dlg-hint">
          For monorepos: files that mark a sub-project, comma-separated. The server then runs once
          per nearest folder holding one. Empty = one server for the whole project.
        </span>
      </div>

      <span class="dlg-label">Arguments</span>
      <div class="dlg-field">
        <textarea
          class="dlg-textarea mono"
          rows="2"
          bind:value={f.args}
          placeholder="--stdio"
          spellcheck="false"></textarea>
        <span class="dlg-hint">One argument per line.</span>
      </div>

      <span class="dlg-label">Environment</span>
      <div class="dlg-field">
        <textarea
          class="dlg-textarea mono"
          rows="2"
          bind:value={f.env}
          placeholder="NAME=value"
          spellcheck="false"></textarea>
        <span class="dlg-hint">One NAME=value per line; $VAR uses the current value.</span>
      </div>

      <span class="dlg-label">Initialization options</span>
      <div class="dlg-field">
        <textarea
          class="dlg-textarea mono"
          rows="3"
          bind:value={f.initOptions}
          placeholder={'{ "option": true }'}
          spellcheck="false"></textarea>
        <span class="dlg-hint">JSON sent with the initialize request.</span>
      </div>

      <span class="dlg-label">Settings</span>
      <div class="dlg-field">
        <textarea
          class="dlg-textarea mono"
          rows="3"
          bind:value={f.settings}
          placeholder={'{ "section": { "option": true } }'}
          spellcheck="false"></textarea>
        <span class="dlg-hint">JSON the server reads as its workspace configuration.</span>
      </div>

      <span class="dlg-label">Highlighting</span>
      <div class="dlg-field">
        <select class="dlg-select" bind:value={f.syntax}>
          <option value="">Automatic</option>
          {#each syntaxOptions as o (o.id)}
            <option value={o.id}>{o.label}</option>
          {/each}
        </select>
        <span class="dlg-hint">
          Syntax colors for a language Scarp does not know. Automatic uses the mode with the same id
          as the language, if there is one.
        </span>
      </div>
    </div>
    {#if formError}<div class="dlg-error">{formError}</div>{/if}
    <div class="form-actions">
      <button type="button" class="dlg-btn" onclick={() => (formOpen = false)}>Cancel</button>
      <button type="button" class="dlg-btn primary" disabled={saving} onclick={() => void save()}>
        {editingId ? "Save" : "Add server"}
      </button>
    </div>
  </div>
{:else if canAdd}
  <div class="add-row">
    <button type="button" class="dlg-btn" onclick={openNew}>Add Server…</button>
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

  .desc code,
  .srv-status code {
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

  .srv-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 6px;
  }

  .srv {
    padding: 8px 10px;
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    background: var(--bg-bar);
  }

  .srv.off .srv-info {
    opacity: 0.6;
  }

  .srv-head {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .srv-info {
    flex: 1;
    min-width: 0;
  }

  .srv-title {
    font-size: 12.5px;
    color: var(--text-primary);
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }

  .srv-sub {
    margin-top: 2px;
    font-size: 11px;
    color: var(--text-muted);
    overflow-wrap: anywhere;
  }

  .mono {
    font-family: var(--font-mono);
    font-size: 10.5px;
  }

  .exts {
    margin-left: 4px;
  }

  .badge {
    font-size: 10px;
    padding: 0 5px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
  }

  .badge.lang {
    color: var(--text-muted);
    font-family: var(--font-mono);
  }

  .srv-actions {
    display: flex;
    gap: 4px;
    flex-shrink: 0;
  }

  .srv-status {
    margin: 6px 0 0 24px;
    font-size: 11px;
    display: flex;
    flex-wrap: wrap;
    gap: 4px 8px;
    align-items: baseline;
    -webkit-user-select: text;
    user-select: text;
  }

  .ok {
    color: var(--success, #3fb950);
  }

  .bad {
    color: var(--error, #f85149);
  }

  .warn {
    color: var(--warning, #d29922);
  }

  .muted {
    color: var(--text-muted);
  }

  pre.err {
    flex-basis: 100%;
    margin: 2px 0 0;
    padding: 6px 8px;
    max-height: 140px;
    overflow: auto;
    border-radius: 4px;
    background: var(--bg-editor, rgba(0, 0, 0, 0.2));
    font-family: var(--font-mono);
    font-size: 10.5px;
    line-height: 1.45;
    color: var(--text-secondary);
    white-space: pre-wrap;
  }

  .form-box {
    margin-top: 8px;
    padding: 12px;
    border: 1px solid var(--border-strong);
    border-radius: 6px;
  }

  .form-title {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
    margin-bottom: 10px;
  }

  .form-title .muted {
    font-weight: 400;
    font-size: 11px;
  }

  .form-actions,
  .add-row {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    margin-top: 10px;
  }
</style>
