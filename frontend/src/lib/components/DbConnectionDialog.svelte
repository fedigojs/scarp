<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { onMount, untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import * as DatabaseService from "../../../bindings/scarp/internal/database/service";
  import type {
    Connection,
    Param,
    SaveConnectionInput,
    TestResult,
  } from "../../../bindings/scarp/internal/database/models";
  import { DB_ENVS, envInfo, type DbEnv } from "../database/env";

  type Driver = "postgres" | "mysql" | "sqlite";
  type Tab = "general" | "ssh" | "ssl" | "advanced";

  interface Props {
    /** The saved connection being edited; null for a new one. */
    initial: Connection | null;
    /** Values for a new connection, e.g. found in the project's .env. */
    prefill?: { conn: Partial<Connection>; password?: string } | null;
    groups: string[];
    onclose: () => void;
    onsaved: (c: Connection) => void;
  }

  let { initial, prefill = null, groups, onclose, onsaved }: Props = $props();

  const PG_SSL: [string, string][] = [
    ["disable", "No encryption."],
    ["allow", "Plain first, TLS only if the server insists."],
    ["prefer", "TLS when the server offers it, without checking its certificate."],
    ["require", "Always TLS, without checking the certificate."],
    ["verify-ca", "Always TLS; the certificate must be signed by the CA."],
    ["verify-full", "Always TLS; the CA must sign it and the host name must match. Safest."],
  ];
  const MY_SSL: [string, string][] = [
    ["disabled", "No encryption."],
    ["preferred", "TLS when the server offers it, without checking its certificate."],
    ["required", "Always TLS, without checking the certificate."],
    ["verify-ca", "Always TLS; the certificate must be signed by the CA."],
    ["verify-identity", "Always TLS; the CA must sign it and the host name must match. Safest."],
  ];

  function defaults(driver: Driver): Connection {
    return {
      id: "",
      name: "",
      group: "",
      driver,
      env: "",
      color: "",
      host: "localhost",
      port: driver === "mysql" ? 3306 : driver === "postgres" ? 5432 : 0,
      user: driver === "postgres" ? "postgres" : driver === "mysql" ? "root" : "",
      database: "",
      file: "",
      passwordMode: driver === "sqlite" ? "none" : "save",
      hasPassword: false,
      sslMode: driver === "mysql" ? "preferred" : "prefer",
      sslRootCert: "",
      sslCert: "",
      sslKey: "",
      ssh: {
        enabled: false,
        host: "",
        port: 0,
        user: "",
        auth: "agent",
        keyFile: "",
        hasSecret: false,
      },
      connectTimeout: 0,
      queryTimeout: 0,
      defaultRowLimit: 0,
      defaultSchema: "",
      startupSql: "",
      params: [],
      readOnly: false,
      confirmDestructive: false,
    };
  }

  function fromInitial(): Connection {
    if (initial) {
      return {
        ...defaults(initial.driver as Driver),
        ...structuredClone($state.snapshot(initial)),
        ssh: { ...defaults("postgres").ssh, ...(initial.ssh ?? {}) },
        params: (initial.params ?? []).map((p) => ({ ...p })),
      };
    }
    const d = (prefill?.conn.driver as Driver) ?? "postgres";
    return { ...defaults(d), ...(prefill?.conn ?? {}), id: "" } as Connection;
  }

  let form = $state<Connection>(fromInitial());
  let password = $state(untrack(() => prefill?.password ?? ""));
  let keepPassword = $state(untrack(() => !!initial?.hasPassword));
  let sshSecret = $state("");
  let keepSshSecret = $state(untrack(() => !!initial?.ssh?.hasSecret));
  let tab = $state<Tab>("general");
  let urlText = $state("");
  let urlError = $state("");
  let busy = $state(false);
  let error = $state("");
  let test = $state<TestResult | null>(null);
  let storage = $state("the system keychain");
  let showPassword = $state(false);

  onMount(async () => {
    try {
      storage = await DatabaseService.SecretStorage();
    } catch {
      /* keep the generic name */
    }
  });

  const sslModes = $derived(form.driver === "mysql" ? MY_SSL : PG_SSL);
  const sslHint = $derived(sslModes.find(([m]) => m === form.sslMode)?.[1] ?? "");
  const tabs = $derived<[Tab, string][]>(
    form.driver === "sqlite"
      ? [
          ["general", "General"],
          ["advanced", "Advanced"],
        ]
      : [
          ["general", "General"],
          ["ssh", "SSH"],
          ["ssl", "SSL"],
          ["advanced", "Advanced"],
        ],
  );
  const envColor = $derived(form.color || envInfo(form.env).color);

  function setDriver(d: Driver) {
    if (form.driver === d) return;
    const next = defaults(d);
    form.driver = d;
    form.port = next.port;
    form.sslMode = next.sslMode;
    if (d === "sqlite") {
      form.passwordMode = "none";
      if (tab === "ssh" || tab === "ssl") tab = "general";
    } else if (form.passwordMode === "none" && !initial) form.passwordMode = "save";
    if (!initial) form.user = next.user;
    test = null;
  }

  function setEnv(env: DbEnv) {
    const was = form.env;
    form.env = env;
    // Production defaults to the safe side; the user can still untick both.
    if (env === "production" && was !== "production") {
      form.readOnly = true;
      form.confirmDestructive = true;
    }
  }

  async function applyURL() {
    urlError = "";
    const raw = urlText.trim();
    if (!raw) return;
    try {
      const p = await DatabaseService.ParseConnectionURL(raw);
      if (!p) return;
      const d = p.driver as Driver;
      const base = defaults(d);
      form.driver = d;
      form.host = p.host || base.host;
      form.port = p.port || base.port;
      form.user = p.user;
      form.database = p.database;
      form.file = p.file;
      form.sslMode = p.sslMode || base.sslMode;
      form.sslRootCert = p.sslRootCert;
      form.sslCert = p.sslCert;
      form.sslKey = p.sslKey;
      if (p.defaultSchema) form.defaultSchema = p.defaultSchema;
      if (p.connectTimeout) form.connectTimeout = p.connectTimeout;
      if (p.params?.length) form.params = p.params.map((x) => ({ ...x }));
      if (d === "sqlite") {
        form.passwordMode = "none";
        form.readOnly = p.readOnly;
      } else if (p.password) {
        form.passwordMode = form.passwordMode === "ask" ? "ask" : "save";
        password = p.password;
        keepPassword = false;
      }
      urlText = "";
      test = null;
    } catch (err) {
      urlError = errText(err);
    }
  }

  async function copyURL() {
    try {
      const u = await DatabaseService.BuildConnectionURL(
        $state.snapshot(form) as Connection,
        keepPassword ? "" : password,
      );
      await navigator.clipboard.writeText(u);
      ide.notify(
        keepPassword || !password
          ? "Connection URL copied (without the saved password)"
          : "Connection URL copied",
      );
    } catch (err) {
      error = errText(err);
    }
  }

  async function browse(field: "file" | "sslRootCert" | "sslCert" | "sslKey" | "sshKey") {
    const titles = {
      file: "Choose SQLite Database",
      sslRootCert: "Choose CA Certificate",
      sslCert: "Choose Client Certificate",
      sslKey: "Choose Client Key",
      sshKey: "Choose SSH Private Key",
    };
    try {
      const p = await DatabaseService.PickFile(titles[field], field === "sshKey" ? "~/.ssh" : "");
      if (!p) return;
      if (field === "sshKey") form.ssh.keyFile = p;
      else form[field] = p;
    } catch (err) {
      error = errText(err);
    }
  }

  function addParam() {
    form.params = [...(form.params ?? []), { key: "", value: "" }];
  }

  function removeParam(i: number) {
    form.params = (form.params ?? []).filter((_, j) => j !== i);
  }

  function errText(err: unknown): string {
    return String((err as { message?: string })?.message ?? err).replace(/^Error:\s*/, "");
  }

  function input(): SaveConnectionInput {
    const c = $state.snapshot(form) as Connection;
    return {
      ...c,
      port: Number(c.port) || 0,
      connectTimeout: Number(c.connectTimeout) || 0,
      queryTimeout: Number(c.queryTimeout) || 0,
      defaultRowLimit: Number(c.defaultRowLimit) || 0,
      ssh: { ...c.ssh, port: Number(c.ssh.port) || 0 },
      params: (c.params ?? []).filter((p: Param) => p.key.trim()),
      password,
      keepPassword: keepPassword && !password,
      sshSecret,
      keepSshSecret: keepSshSecret && !sshSecret,
    };
  }

  async function runTest() {
    busy = true;
    error = "";
    test = null;
    try {
      test = await DatabaseService.TestConnection(input());
    } catch (err) {
      error = errText(err);
    } finally {
      busy = false;
    }
  }

  async function save() {
    busy = true;
    error = "";
    try {
      const saved = await DatabaseService.SaveConnection(input());
      if (saved) onsaved(saved);
    } catch (err) {
      error = errText(err);
    } finally {
      busy = false;
    }
  }

  function secretLabel(): string {
    return form.ssh.auth === "password" ? "SSH password" : "Key passphrase";
  }
</script>

<Dialog
  title={initial ? "Edit Connection" : "New Connection"}
  width={620}
  closeOnBackdrop={false}
  {onclose}
  onsubmit={() => void save()}
>
  {#snippet titlebarExtra()}
    <div class="dlg-segmented" role="tablist" aria-label="Database type">
      {#each [["postgres", "PostgreSQL"], ["mysql", "MySQL"], ["sqlite", "SQLite"]] as [d, label] (d)}
        <button
          type="button"
          role="tab"
          aria-selected={form.driver === d}
          class:active={form.driver === d}
          onclick={() => setDriver(d as Driver)}
        >
          {label}
        </button>
      {/each}
    </div>
  {/snippet}

  <div class="tabs" role="tablist" aria-label="Connection settings">
    {#each tabs as [id, label] (id)}
      <button
        type="button"
        role="tab"
        aria-selected={tab === id}
        class:active={tab === id}
        onclick={() => (tab = id)}
      >
        {label}
        {#if id === "ssh" && form.ssh.enabled}<span class="dot on"></span>{/if}
        {#if id === "ssl" && form.sslRootCert}<span class="dot on"></span>{/if}
      </button>
    {/each}
  </div>

  <div class="pane">
    {#if tab === "general"}
      <div class="dlg-form">
        <label class="dlg-label" for="db-url">URL</label>
        <div class="dlg-field">
          <div class="dlg-row tight">
            <input
              id="db-url"
              class="dlg-input mono"
              bind:value={urlText}
              placeholder="Paste a URL: postgres://user:pass@host:5432/db"
              spellcheck="false"
              autocomplete="off"
              onpaste={() => setTimeout(() => void applyURL(), 0)}
              onkeydown={(e) => {
                if (e.key === "Enter" && !e.metaKey && !e.ctrlKey) {
                  e.preventDefault();
                  void applyURL();
                }
              }}
            />
            <button
              type="button"
              class="dlg-btn small"
              disabled={!urlText.trim()}
              onclick={() => void applyURL()}
            >
              Apply
            </button>
            <button
              type="button"
              class="dlg-btn small"
              title="Copy these settings as a connection URL"
              onclick={() => void copyURL()}
            >
              Copy URL
            </button>
          </div>
          {#if urlError}<span class="dlg-hint bad">{urlError}</span>{/if}
        </div>

        <label class="dlg-label" for="db-name">Name</label>
        <div class="dlg-field">
          <div class="dlg-row">
            <input id="db-name" class="dlg-input" bind:value={form.name} placeholder="Optional" />
            <input
              class="dlg-input group"
              bind:value={form.group}
              placeholder="Group (optional)"
              list="db-groups"
              aria-label="Group"
            />
            <datalist id="db-groups">
              {#each groups as g (g)}<option value={g}></option>{/each}
            </datalist>
          </div>
        </div>

        <span class="dlg-label">Environment</span>
        <div class="dlg-field">
          <div class="dlg-row tight env-row">
            <div class="dlg-segmented env" role="radiogroup" aria-label="Environment">
              {#each DB_ENVS as e (e.id)}
                <button
                  type="button"
                  role="radio"
                  aria-checked={form.env === e.id}
                  class:active={form.env === e.id}
                  onclick={() => setEnv(e.id)}
                >
                  {#if e.color}<span class="swatch" style:background={e.color}></span>{/if}
                  {e.label}
                </button>
              {/each}
            </div>
            <label class="color-pick" title="Custom color">
              <input
                type="color"
                value={envColor || "#888888"}
                oninput={(e) => (form.color = (e.currentTarget as HTMLInputElement).value)}
              />
            </label>
            {#if form.color}
              <button type="button" class="link" onclick={() => (form.color = "")}>Reset</button>
            {/if}
          </div>
          <span class="dlg-hint">
            Colors the connection in the list and the console, so production is hard to miss.
          </span>
        </div>

        {#if form.driver === "sqlite"}
          <label class="dlg-label" for="db-file">Database file</label>
          <div class="dlg-field">
            <div class="dlg-row tight">
              <input
                id="db-file"
                class="dlg-input mono"
                bind:value={form.file}
                placeholder="/path/to/app.db"
                spellcheck="false"
              />
              <button
                type="button"
                class="dlg-btn small icon"
                title="Browse…"
                onclick={() => void browse("file")}
              >
                📁
              </button>
            </div>
          </div>
        {:else}
          <label class="dlg-label" for="db-host">Host</label>
          <div class="dlg-field">
            <div class="host-row">
              <input
                id="db-host"
                class="dlg-input mono"
                bind:value={form.host}
                spellcheck="false"
              />
              <span class="port-lbl">Port</span>
              <input
                class="dlg-input mono port"
                type="number"
                bind:value={form.port}
                aria-label="Port"
              />
            </div>
            {#if form.ssh.enabled}
              <span class="dlg-hint">Resolved on the SSH host ({form.ssh.host || "not set"}).</span>
            {/if}
          </div>
          <label class="dlg-label" for="db-user">User</label>
          <div class="dlg-field">
            <input
              id="db-user"
              class="dlg-input"
              bind:value={form.user}
              spellcheck="false"
              autocomplete="off"
            />
          </div>
          <label class="dlg-label" for="db-auth">Password</label>
          <div class="dlg-field">
            <div class="dlg-row tight">
              <select id="db-auth" class="dlg-select auth" bind:value={form.passwordMode}>
                <option value="save">Save in {storage}</option>
                <option value="ask">Ask on first connect</option>
                <option value="none">No password</option>
              </select>
              {#if form.passwordMode !== "none"}
                <input
                  class="dlg-input"
                  type={showPassword ? "text" : "password"}
                  bind:value={password}
                  placeholder={form.passwordMode === "ask"
                    ? "Only to test now"
                    : keepPassword
                      ? "Unchanged"
                      : ""}
                  autocomplete="off"
                  aria-label="Password"
                />
                <button
                  type="button"
                  class="dlg-btn small icon"
                  title={showPassword ? "Hide" : "Show"}
                  onclick={() => (showPassword = !showPassword)}
                >
                  {showPassword ? "◉" : "◎"}
                </button>
              {/if}
            </div>
            {#if form.passwordMode === "ask"}
              <span class="dlg-hint">
                Scarp asks once per session and keeps it in memory only.
              </span>
            {:else if form.passwordMode === "save" && keepPassword && !password}
              <span class="dlg-hint">
                Saved in {storage}.
                <button
                  type="button"
                  class="link"
                  onclick={() => {
                    keepPassword = false;
                  }}
                >
                  Remove
                </button>
              </span>
            {/if}
          </div>
          <label class="dlg-label" for="db-database">Database</label>
          <div class="dlg-field">
            <input
              id="db-database"
              class="dlg-input mono"
              bind:value={form.database}
              spellcheck="false"
              placeholder={form.driver === "mysql" ? "Optional: all databases" : ""}
            />
          </div>
        {/if}

        <span class="dlg-label">Safety</span>
        <div class="dlg-field">
          <label class="dlg-check">
            <input type="checkbox" bind:checked={form.readOnly} /> Read-only
          </label>
          <span class="dlg-hint">Every statement runs in a read-only transaction.</span>
          <label class="dlg-check">
            <input type="checkbox" bind:checked={form.confirmDestructive} /> Confirm destructive statements
          </label>
          <span class="dlg-hint">
            Ask before DROP, TRUNCATE, and UPDATE or DELETE without WHERE.
          </span>
        </div>
      </div>
    {:else if tab === "ssh"}
      <div class="dlg-form">
        <span class="dlg-label"></span>
        <div class="dlg-field">
          <label class="dlg-check">
            <input type="checkbox" bind:checked={form.ssh.enabled} /> Connect through an SSH tunnel
          </label>
          <span class="dlg-hint">
            For databases only reachable from a bastion or the server itself. Host aliases from
            ~/.ssh/config work.
          </span>
        </div>
        {#if form.ssh.enabled}
          <label class="dlg-label" for="ssh-host">SSH host</label>
          <div class="dlg-field">
            <div class="host-row">
              <input
                id="ssh-host"
                class="dlg-input mono"
                bind:value={form.ssh.host}
                placeholder="bastion.example.com"
                spellcheck="false"
              />
              <span class="port-lbl">Port</span>
              <input
                class="dlg-input mono port"
                type="number"
                bind:value={() => form.ssh.port || "", (v) => (form.ssh.port = Number(v) || 0)}
                placeholder="22"
                aria-label="SSH port"
              />
            </div>
          </div>
          <label class="dlg-label" for="ssh-user">SSH user</label>
          <div class="dlg-field">
            <input
              id="ssh-user"
              class="dlg-input"
              bind:value={form.ssh.user}
              placeholder="From ~/.ssh/config or your login name"
              spellcheck="false"
              autocomplete="off"
            />
          </div>
          <label class="dlg-label" for="ssh-auth">Authentication</label>
          <div class="dlg-field">
            <select id="ssh-auth" class="dlg-select" bind:value={form.ssh.auth}>
              <option value="agent">ssh-agent</option>
              <option value="key">Private key file</option>
              <option value="password">Password</option>
            </select>
          </div>
          {#if form.ssh.auth === "key"}
            <label class="dlg-label" for="ssh-key">Private key</label>
            <div class="dlg-field">
              <div class="dlg-row tight">
                <input
                  id="ssh-key"
                  class="dlg-input mono"
                  bind:value={form.ssh.keyFile}
                  placeholder="~/.ssh/id_ed25519 (empty: from ~/.ssh/config)"
                  spellcheck="false"
                />
                <button
                  type="button"
                  class="dlg-btn small icon"
                  title="Browse…"
                  onclick={() => void browse("sshKey")}
                >
                  📁
                </button>
              </div>
            </div>
          {/if}
          {#if form.ssh.auth !== "agent"}
            <label class="dlg-label" for="ssh-secret">{secretLabel()}</label>
            <div class="dlg-field">
              <input
                id="ssh-secret"
                class="dlg-input"
                type="password"
                bind:value={sshSecret}
                placeholder={keepSshSecret
                  ? "Unchanged"
                  : form.ssh.auth === "key"
                    ? "Only if the key is encrypted"
                    : ""}
                autocomplete="off"
              />
              <span class="dlg-hint">Saved in {storage}.</span>
            </div>
          {/if}
          <span class="dlg-label"></span>
          <div class="dlg-field">
            <span class="dlg-hint">
              Host keys are checked against ~/.ssh/known_hosts. A new host is trusted on first
              connect and remembered; a changed key is refused.
            </span>
          </div>
        {/if}
      </div>
    {:else if tab === "ssl"}
      <div class="dlg-form">
        <label class="dlg-label" for="db-ssl">SSL mode</label>
        <div class="dlg-field">
          <select id="db-ssl" class="dlg-select" bind:value={form.sslMode}>
            {#each sslModes as [m] (m)}
              <option value={m}>{m}</option>
            {/each}
          </select>
          <span class="dlg-hint">{sslHint}</span>
        </div>
        {#each [["sslRootCert", "CA certificate", "ca.pem: needed for verify modes with a private CA"], ["sslCert", "Client certificate", "client-cert.pem (optional)"], ["sslKey", "Client key", "client-key.pem (optional)"]] as [field, label, ph] (field)}
          <label class="dlg-label" for="ssl-{field}">{label}</label>
          <div class="dlg-field">
            <div class="dlg-row tight">
              <input
                id="ssl-{field}"
                class="dlg-input mono"
                bind:value={form[field as "sslRootCert" | "sslCert" | "sslKey"]}
                placeholder={ph}
                spellcheck="false"
              />
              <button
                type="button"
                class="dlg-btn small icon"
                title="Browse…"
                onclick={() => void browse(field as "sslRootCert" | "sslCert" | "sslKey")}
              >
                📁
              </button>
            </div>
          </div>
        {/each}
        <span class="dlg-label"></span>
        <div class="dlg-field">
          <span class="dlg-hint">
            Cloud databases (RDS, Cloud SQL, Azure, Supabase) publish their CA certificate: download
            it and use verify-full.
          </span>
        </div>
      </div>
    {:else}
      <div class="dlg-form">
        <label class="dlg-label" for="adv-ct">Connect timeout</label>
        <div class="dlg-field">
          <div class="dlg-row tight short">
            <input
              id="adv-ct"
              class="dlg-input num"
              type="number"
              min="0"
              bind:value={
                () => form.connectTimeout || "", (v) => (form.connectTimeout = Number(v) || 0)
              }
              placeholder="10"
            />
            <span class="unit">seconds</span>
          </div>
        </div>
        <label class="dlg-label" for="adv-qt">Query timeout</label>
        <div class="dlg-field">
          <div class="dlg-row tight short">
            <input
              id="adv-qt"
              class="dlg-input num"
              type="number"
              min="0"
              bind:value={
                () => form.queryTimeout || "", (v) => (form.queryTimeout = Number(v) || 0)
              }
              placeholder="300"
            />
            <span class="unit">seconds</span>
          </div>
        </div>
        <label class="dlg-label" for="adv-rows">Row limit</label>
        <div class="dlg-field">
          <select id="adv-rows" class="dlg-select short-sel" bind:value={form.defaultRowLimit}>
            <option value={0}>Default (500)</option>
            {#each [100, 500, 1000, 5000, 10000] as n (n)}
              <option value={n}>{n}</option>
            {/each}
          </select>
          <span class="dlg-hint">How many rows the console shows for this connection.</span>
        </div>
        {#if form.driver === "postgres"}
          <label class="dlg-label" for="adv-schema">Default schema</label>
          <div class="dlg-field">
            <input
              id="adv-schema"
              class="dlg-input mono"
              bind:value={form.defaultSchema}
              placeholder="public"
              spellcheck="false"
            />
            <span class="dlg-hint">Sets search_path, e.g. "app, public".</span>
          </div>
        {/if}
        <label class="dlg-label" for="adv-sql">Startup SQL</label>
        <div class="dlg-field">
          <textarea
            id="adv-sql"
            class="dlg-textarea mono"
            rows="3"
            bind:value={form.startupSql}
            placeholder={form.driver === "postgres"
              ? "SET statement_timeout = '30s';\nSET TIME ZONE 'UTC';"
              : form.driver === "mysql"
                ? "SET time_zone = '+00:00';"
                : "PRAGMA case_sensitive_like = ON;"}
            spellcheck="false"></textarea>
          <span class="dlg-hint">Runs on every new session.</span>
        </div>
        <span class="dlg-label">Driver options</span>
        <div class="dlg-field">
          <div class="params">
            {#each form.params ?? [] as p, i (i)}
              <div class="dlg-row tight">
                <input
                  class="dlg-input mono"
                  bind:value={p.key}
                  placeholder="name"
                  spellcheck="false"
                  aria-label="Option name"
                />
                <input
                  class="dlg-input mono"
                  bind:value={p.value}
                  placeholder="value"
                  spellcheck="false"
                  aria-label="Option value"
                />
                <button
                  type="button"
                  class="dlg-btn small icon"
                  title="Remove"
                  onclick={() => removeParam(i)}
                >
                  −
                </button>
              </div>
            {/each}
            <button type="button" class="link add" onclick={addParam}>+ Add option</button>
          </div>
          <span class="dlg-hint">
            {form.driver === "postgres"
              ? "Connection parameters, e.g. target_session_attrs = read-write."
              : form.driver === "mysql"
                ? "DSN parameters, e.g. charset = utf8mb4."
                : "URI parameters, e.g. _pragma = journal_mode(WAL)."}
          </span>
        </div>
      </div>
    {/if}
  </div>

  {#if test}
    <div class="test" class:ok={test.ok} class:bad={!test.ok}>
      {#each test.steps ?? [] as st (st.name)}
        <div class="step">
          <span class="mark" class:fail={!st.ok}>{st.ok ? "✓" : "✕"}</span>
          <span class="step-name">{st.name}</span>
          <span class="step-detail">{st.detail}</span>
          <span class="ms">{st.ms} ms</span>
        </div>
      {/each}
      {#if test.ok}
        <div class="facts">
          <span>Round trip <b>{test.latencyMs} ms</b></span>
          {#if test.encryption}
            <span class:warn={test.encryption === "Not encrypted"}>
              {test.encryption === "Not encrypted" ? "⚠ " : "🔒 "}{test.encryption}
            </span>
          {/if}
        </div>
      {:else if test.hint}
        <div class="hint">{test.hint}</div>
      {/if}
    </div>
  {/if}
  {#if error}
    <div class="test bad"><div class="step">{error}</div></div>
  {/if}

  {#snippet footerStart()}
    <button type="button" class="dlg-btn" disabled={busy} onclick={() => void runTest()}>
      {busy && !test ? "Testing…" : "Test Connection"}
    </button>
    {#if form.driver !== "sqlite"}
      <span class="secure-note" title="Passwords never reach the UI.">
        🔒 Secrets in {storage}
      </span>
    {/if}
  {/snippet}
  {#snippet footer()}
    <button type="button" class="dlg-btn" onclick={onclose}>Cancel</button>
    <button type="button" class="dlg-btn primary" disabled={busy} onclick={() => void save()}>
      Save
    </button>
  {/snippet}
</Dialog>

<style>
  .tabs {
    display: flex;
    gap: 2px;
    margin: -4px 0 12px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 6px 12px;
    font-size: 12px;
    color: var(--text-secondary);
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
  }
  .tabs button:hover {
    color: var(--text-primary);
  }
  .tabs button.active {
    color: var(--text-bright);
    border-bottom-color: var(--accent);
  }
  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
  }
  .dot.on {
    background: var(--green);
  }
  .pane {
    min-height: 380px;
  }
  .dlg-row.tight {
    gap: 6px;
  }
  .dlg-row.tight > .dlg-btn,
  .dlg-row.tight > .unit,
  .dlg-row.tight > .link,
  .dlg-row.tight > .color-pick,
  .dlg-row.tight > .env {
    flex: none;
  }
  .dlg-row.short > .dlg-input {
    flex: none;
    width: 90px;
  }
  .short-sel {
    width: 160px;
  }
  .group {
    max-width: 170px;
  }
  .auth {
    flex: none !important;
    width: auto;
  }
  .dlg-btn.icon {
    min-width: 28px;
    padding: 0 6px;
  }
  .unit {
    color: var(--text-muted);
    font-size: 12px;
  }
  .host-row {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .host-row .dlg-input:first-child {
    flex: 1;
  }
  .port-lbl {
    font-size: 12px;
    color: var(--text-secondary);
  }
  .port {
    width: 80px !important;
    flex: none;
  }
  .env-row {
    flex-wrap: wrap;
  }
  .env > button {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 0 9px !important;
  }
  .swatch {
    width: 8px;
    height: 8px;
    border-radius: 50%;
  }
  .color-pick {
    display: inline-flex;
    width: 26px;
    height: 26px;
    border-radius: 4px;
    overflow: hidden;
    border: 1px solid var(--border-strong);
    cursor: pointer;
  }
  .color-pick input {
    width: 40px;
    height: 40px;
    margin: -7px;
    border: none;
    padding: 0;
    background: none;
    cursor: pointer;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font: inherit;
    font-size: 11.5px;
    padding: 0;
  }
  .link.add {
    align-self: flex-start;
  }
  .params {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .bad {
    color: var(--red);
  }
  .test {
    margin-top: 12px;
    padding: 8px 10px;
    border-radius: 5px;
    font-size: 12px;
    border: 1px solid var(--border-subtle);
    display: flex;
    flex-direction: column;
    gap: 4px;
    user-select: text;
  }
  .test.ok {
    border-color: color-mix(in srgb, var(--green) 45%, transparent);
    background: color-mix(in srgb, var(--green) 8%, transparent);
  }
  .test.bad {
    border-color: color-mix(in srgb, var(--red) 45%, transparent);
    background: color-mix(in srgb, var(--red) 8%, transparent);
    color: var(--text-primary);
  }
  .step {
    display: flex;
    gap: 8px;
    align-items: baseline;
    word-break: break-word;
  }
  .mark {
    font-weight: 700;
    width: 12px;
    flex: none;
  }
  .mark {
    color: var(--green);
  }
  .mark.fail {
    color: var(--red);
  }
  .step-name {
    font-weight: 600;
    flex: none;
    min-width: 62px;
  }
  .step-detail {
    flex: 1;
    min-width: 0;
  }
  .ms {
    color: var(--text-muted);
    flex: none;
    font-variant-numeric: tabular-nums;
  }
  .facts {
    display: flex;
    gap: 16px;
    padding-left: 20px;
    color: var(--text-secondary);
  }
  .facts .warn {
    color: var(--orange);
  }
  .hint {
    padding-left: 20px;
    color: var(--text-secondary);
  }
  .secure-note {
    font-size: 11px;
    color: var(--text-muted);
    white-space: nowrap;
  }
</style>
