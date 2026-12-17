<script lang="ts">
  import { keys } from "../ui/keys";
  import { onDestroy } from "svelte";
  import { ide } from "../state/ide.svelte";
  import * as HttpClientService from "../../../bindings/scarp/internal/httpclient/service";
  import type {
    Request as HttpRequest,
    Response as HttpResponse,
  } from "../../../bindings/scarp/internal/httpclient/models";

  interface Props {
    workspaceRoot: string;
    filePath: string;
    tabId: string;
    source: string;
  }

  let { workspaceRoot, filePath, tabId, source }: Props = $props();

  type ResultTab = "body" | "headers" | "request";
  interface RunResult {
    response: HttpResponse | null;
    error: string;
    at: string;
  }

  let requests = $state<HttpRequest[]>([]);
  let envs = $state<string[]>([]);
  let env = $state("");
  let selected = $state(0);
  let running = $state<string | null>(null); // request id while in flight
  let results = $state<Record<string, RunResult>>({}); // keyed by request name/index
  let resultTab = $state<ResultTab>("body");
  let rawBody = $state(false);

  const ENV_KEY = "scarp.httpClient.env";

  // Parse the (possibly unsaved) editor content, debounced while typing.
  let parseTimer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    const text = source;
    clearTimeout(parseTimer);
    parseTimer = setTimeout(async () => {
      try {
        const parsed = await HttpClientService.ParseRequests(text);
        requests = parsed?.requests ?? [];
        if (selected >= requests.length) selected = Math.max(0, requests.length - 1);
      } catch {
        requests = [];
      }
    }, 200);
  });

  $effect(() => {
    const root = workspaceRoot;
    const file = filePath;
    void (async () => {
      try {
        envs = (await HttpClientService.ListEnvironments(root, file)) ?? [];
      } catch {
        envs = [];
      }
      const saved = localStorage.getItem(`${ENV_KEY}:${root}`) ?? "";
      env = envs.includes(saved) ? saved : (envs[0] ?? "");
    })();
  });

  function setEnv(next: string) {
    env = next;
    localStorage.setItem(`${ENV_KEY}:${workspaceRoot}`, next);
  }

  // Gutter ▶ / ⌘↵ in the editor.
  let lastNonce = 0;
  $effect(() => {
    const req = ide.httpSendRequest;
    if (!req || req.nonce === lastNonce || req.tabId !== tabId) return;
    lastNonce = req.nonce;
    // Ignore a stale send request seen when the panel is (re)mounted later.
    if (Date.now() - req.nonce > 2000) return;
    void (async () => {
      // Make sure we parse the latest text before resolving the line.
      const parsed = await HttpClientService.ParseRequests(source);
      requests = parsed?.requests ?? [];
      const idx = requests.findIndex((r) => req.line >= r.startLine && req.line <= r.endLine);
      if (idx >= 0) void send(idx);
    })();
  });

  function keyFor(i: number): string {
    const r = requests[i];
    return r?.name ? `n:${r.name}` : `i:${i}`;
  }

  async function send(i: number) {
    if (running) return;
    selected = i;
    const id = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    running = id;
    const key = keyFor(i);
    try {
      const response = await HttpClientService.Execute(id, {
        workspaceRoot,
        filePath,
        content: source,
        index: i,
        env,
        timeoutSec: 0,
      });
      results = { ...results, [key]: { response, error: "", at: new Date().toLocaleTimeString() } };
    } catch (err) {
      results = {
        ...results,
        [key]: { response: null, error: errText(err), at: new Date().toLocaleTimeString() },
      };
    } finally {
      running = null;
    }
  }

  function cancel() {
    if (running) void HttpClientService.Cancel(running);
  }

  function errText(err: unknown): string {
    const s = String((err as { message?: string })?.message ?? err);
    return s.replace(/^Error:\s*/, "");
  }

  const current = $derived(results[keyFor(selected)] ?? null);
  const resp = $derived(current?.response ?? null);

  function statusClass(code: number): string {
    if (code >= 500) return "s5";
    if (code >= 400) return "s4";
    if (code >= 300) return "s3";
    return "s2";
  }

  function fmtSize(n: number): string {
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / 1024 / 1024).toFixed(2)} MB`;
  }

  const SAFE_IMAGE = /^image\/(png|jpe?g|gif|webp|avif|bmp|x-icon)\b/i;

  const prettyBody = $derived.by(() => {
    if (!resp || resp.bodyEncoding !== "text") return "";
    if (rawBody) return resp.body;
    if (/json/i.test(resp.contentType) || /^\s*[[{]/.test(resp.body)) {
      try {
        return JSON.stringify(JSON.parse(resp.body), null, 2);
      } catch {
        return resp.body;
      }
    }
    return resp.body;
  });

  // Minimal JSON tokenizer for coloring (rendered as text nodes, never as HTML).
  type Tok = { t: string; c: string };
  const bodyTokens = $derived.by<Tok[]>(() => {
    const text = prettyBody;
    if (!text || text.length > 400_000 || rawBody || !/^\s*[[{]/.test(text))
      return [{ t: text, c: "" }];
    const out: Tok[] = [];
    const re =
      /("(?:[^"\\]|\\.)*")(\s*:)?|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)|\b(true|false|null)\b/g;
    let last = 0;
    for (let m = re.exec(text); m; m = re.exec(text)) {
      if (m.index > last) out.push({ t: text.slice(last, m.index), c: "" });
      if (m[1]) {
        out.push({ t: m[1], c: m[2] ? "j-key" : "j-str" });
        if (m[2]) out.push({ t: m[2], c: "" });
      } else if (m[3]) out.push({ t: m[3], c: "j-num" });
      else out.push({ t: m[4], c: "j-atom" });
      last = re.lastIndex;
    }
    if (last < text.length) out.push({ t: text.slice(last), c: "" });
    return out;
  });

  function shellQuote(s: string): string {
    return `'${s.replace(/'/g, `'\\''`)}'`;
  }

  function curlFor(r: HttpResponse): string {
    const parts = [`curl -X ${r.request.method} ${shellQuote(r.request.url)}`];
    for (const h of r.request.headers ?? [])
      parts.push(`-H ${shellQuote(`${h.name}: ${h.value}`)}`);
    if (r.request.body && !r.request.body.startsWith("< "))
      parts.push(`--data-raw ${shellQuote(r.request.body)}`);
    return parts.join(" \\\n  ");
  }

  async function copy(text: string, what: string) {
    try {
      await navigator.clipboard.writeText(text);
      ide.notify(`${what} copied`);
    } catch {
      ide.notify("Clipboard is not available");
    }
  }

  onDestroy(() => {
    clearTimeout(parseTimer);
    cancel();
  });
</script>

<div class="http">
  <div class="toolbar">
    <span class="title">HTTP Client</span>
    <label class="env">
      Env
      <select value={env} onchange={(e) => setEnv((e.currentTarget as HTMLSelectElement).value)}>
        <option value="">No environment</option>
        {#each envs as name (name)}
          <option value={name}>{name}</option>
        {/each}
      </select>
    </label>
    <span class="hint">{keys("▶ in the gutter or ⌘↵ sends the request under the cursor")}</span>
  </div>

  <div class="requests">
    {#if requests.length === 0}
      <div class="empty">
        No requests yet. Write one like <code>GET https://httpbin.org/get</code>, separate requests
        with
        <code>###</code>, define variables with <code>@name = value</code> or in
        <code>http-client.env.json</code>.
      </div>
    {:else}
      {#each requests as r, i (i)}
        {@const res = results[keyFor(i)]}
        <div class="req" class:sel={i === selected}>
          <button type="button" class="req-main" onclick={() => (selected = i)} title={r.url}>
            <span class="method m-{r.method.toLowerCase()}">{r.method}</span>
            <span class="req-name">{r.name || r.url}</span>
            {#if res?.response}
              <span class="mini {statusClass(res.response.status)}">{res.response.status}</span>
            {:else if res?.error}
              <span class="mini s5">ERR</span>
            {/if}
          </button>
          <button
            type="button"
            class="send"
            disabled={!!running}
            onclick={() => void send(i)}
            title="Send request"
          >
            ▶
          </button>
        </div>
      {/each}
    {/if}
  </div>

  <div class="result">
    {#if running}
      <div class="status-line">
        <span class="spinner"></span> Sending…
        <button type="button" class="link-btn" onclick={cancel}>Cancel</button>
      </div>
    {:else if current?.error}
      <div class="status-line">
        <span class="pill s5">Error</span> <span class="muted">{current.at}</span>
      </div>
      <pre class="error">{current.error}</pre>
    {:else if resp}
      <div class="status-line">
        <span class="pill {statusClass(resp.status)}">{resp.status} {resp.statusText}</span>
        <span class="muted">{resp.durationMs} ms</span>
        <span class="muted">{fmtSize(resp.size)}{resp.truncated ? " (truncated)" : ""}</span>
        {#if resp.redirects?.length}
          <span class="muted" title={resp.redirects.join("\n")}>
            {resp.redirects.length} redirect(s)
          </span>
        {/if}
        <span class="muted">{current?.at}</span>
        <span class="spacer"></span>
        <button
          type="button"
          class="link-btn"
          onclick={() => void copy(curlFor(resp), "cURL command")}
        >
          Copy as cURL
        </button>
        {#if resp.bodyEncoding === "text"}
          <button
            type="button"
            class="link-btn"
            onclick={() => void copy(resp.body, "Response body")}
          >
            Copy body
          </button>
        {/if}
      </div>
      <div class="tabs">
        <button
          type="button"
          class:active={resultTab === "body"}
          onclick={() => (resultTab = "body")}
        >
          Body
        </button>
        <button
          type="button"
          class:active={resultTab === "headers"}
          onclick={() => (resultTab = "headers")}
        >
          Headers <span class="muted">{resp.headers?.length ?? 0}</span>
        </button>
        <button
          type="button"
          class:active={resultTab === "request"}
          onclick={() => (resultTab = "request")}
        >
          Request
        </button>
        {#if resultTab === "body" && resp.bodyEncoding === "text"}
          <label class="raw"><input type="checkbox" bind:checked={rawBody} /> Raw</label>
        {/if}
      </div>
      <div class="pane">
        {#if resultTab === "body"}
          {#if resp.bodyEncoding === "none"}
            <div class="empty">Empty body</div>
          {:else if resp.bodyEncoding === "base64" && SAFE_IMAGE.test(resp.contentType)}
            <div class="img-wrap">
              <img
                alt="Response"
                src={`data:${resp.contentType.split(";")[0]};base64,${resp.body}`}
              />
            </div>
          {:else if resp.bodyEncoding === "base64"}
            <div class="empty">
              Binary response ({resp.contentType || "unknown type"}, {fmtSize(resp.size)})
            </div>
          {:else}
            <pre class="body">{#each bodyTokens as tok, ti (ti)}{#if tok.c}<span class={tok.c}
                    >{tok.t}</span
                  >{:else}{tok.t}{/if}{/each}</pre>
          {/if}
        {:else if resultTab === "headers"}
          <table class="hdrs">
            <tbody>
              {#each resp.headers ?? [] as h, hi (hi)}
                <tr><td class="hk">{h.name}</td><td>{h.value}</td></tr>
              {/each}
            </tbody>
          </table>
        {:else}
          <pre class="body"><span class="j-key">{resp.request.method}</span> {resp.request.url}
{#each resp.request.headers ?? [] as h, hi (hi)}<span class="hk">{h.name}</span>: {h.value}
            {/each}{#if resp.request.body}
              {resp.request.body}{/if}</pre>
        {/if}
      </div>
    {:else}
      <div class="empty">Send a request to see the response here.</div>
    {/if}
  </div>
</div>

<style>
  .http {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg-editor);
    color: var(--text-primary);
    font-family: var(--font-ui);
    font-size: 12px;
    min-width: 0;
  }
  .toolbar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 10px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .title {
    font-weight: 600;
    color: var(--text-bright);
  }
  .env {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--text-muted);
  }
  .env select {
    background: var(--bg-surface);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 2px 4px;
  }
  .hint {
    margin-left: auto;
    color: var(--text-muted);
    font-size: 11px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .requests {
    max-height: 32%;
    overflow: auto;
    border-bottom: 1px solid var(--border-subtle);
    padding: 4px 0;
  }
  .req {
    display: flex;
    align-items: center;
    padding: 0 6px 0 4px;
  }
  .req.sel {
    background: var(--bg-active);
  }
  .req:hover:not(.sel) {
    background: var(--bg-hover);
  }
  .req-main {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    padding: 3px 6px;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: var(--cursor-action);
  }
  .req-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
  }
  .method {
    flex: none;
    width: 52px;
    font-family: var(--font-mono);
    font-weight: 700;
    font-size: 10.5px;
  }
  .m-get {
    color: #61c97c;
  }
  .m-post {
    color: #e8a33d;
  }
  .m-put,
  .m-patch {
    color: #5ab0f6;
  }
  .m-delete {
    color: #f2777a;
  }
  .m-head,
  .m-options,
  .m-trace,
  .m-connect {
    color: #b38be0;
  }
  .send {
    flex: none;
    border: none;
    background: transparent;
    color: #61c97c;
    cursor: var(--cursor-action);
    font-size: 12px;
    padding: 2px 6px;
    border-radius: 3px;
  }
  .send:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .send:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .mini {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
  }
  .result {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  .status-line {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 10px;
    flex-wrap: wrap;
  }
  .spacer {
    flex: 1;
  }
  .pill {
    font-family: var(--font-mono);
    font-weight: 600;
    padding: 1px 8px;
    border-radius: 10px;
    border: 1px solid currentColor;
  }
  .s2 {
    color: #61c97c;
  }
  .s3 {
    color: #5ab0f6;
  }
  .s4 {
    color: #e8a33d;
  }
  .s5 {
    color: #f2777a;
  }
  .muted {
    color: var(--text-muted);
  }
  .link-btn {
    border: none;
    background: transparent;
    color: var(--accent-text, var(--accent));
    cursor: var(--cursor-action);
    font: inherit;
    padding: 0;
  }
  .tabs {
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 0 8px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .tabs button {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    padding: 5px 10px;
    cursor: var(--cursor-action);
    border-bottom: 2px solid transparent;
  }
  .tabs button.active {
    color: var(--text-bright);
    border-bottom-color: var(--accent);
  }
  .raw {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 4px;
    color: var(--text-muted);
  }
  .pane {
    flex: 1;
    overflow: auto;
    min-height: 0;
  }
  pre.body,
  pre.error {
    margin: 0;
    padding: 8px 12px;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.5;
    white-space: pre-wrap;
    word-break: break-word;
    user-select: text;
  }
  pre.error {
    color: #f2777a;
  }
  .j-key {
    color: #5ab0f6;
  }
  .j-str {
    color: #98c379;
  }
  .j-num {
    color: #d19a66;
  }
  .j-atom {
    color: #c678dd;
  }
  .hdrs {
    border-collapse: collapse;
    width: 100%;
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .hdrs td {
    padding: 3px 12px;
    border-bottom: 1px solid var(--border-subtle);
    vertical-align: top;
    word-break: break-all;
    user-select: text;
  }
  .hk {
    color: #5ab0f6;
    white-space: nowrap;
  }
  td.hk {
    width: 1%;
  }
  .img-wrap {
    padding: 12px;
  }
  .img-wrap img {
    max-width: 100%;
    background: repeating-conic-gradient(#8883 0% 25%, transparent 0% 50%) 0 0 / 16px 16px;
  }
  .empty {
    padding: 12px;
    color: var(--text-muted);
    line-height: 1.6;
  }
  .empty code {
    font-family: var(--font-mono);
    color: var(--text-secondary);
  }
  .spinner {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    border: 2px solid var(--text-muted);
    border-top-color: transparent;
    animation: spin 0.8s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
