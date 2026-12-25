<script lang="ts">
  import { onDestroy } from "svelte";
  import * as MCPService from "../../../bindings/scarp/internal/mcpserver/service";
  import type { Status } from "../../../bindings/scarp/internal/mcpserver/models";
  import { ide } from "../state/ide.svelte";

  let status = $state<Status | null>(null);
  let error = $state("");

  async function load() {
    try {
      status = await MCPService.Status();
      error = "";
    } catch (err) {
      error = ide.cleanErr(err);
    }
  }

  // Also when another window changes the setting.
  $effect(() => {
    void ide.settings.mcpServer;
    void load();
  });

  async function toggle(on: boolean) {
    await ide.saveSettings({ mcpServer: on });
    await load();
  }

  // Said on the button itself: this dialog covers the status bar and its messages.
  let copied = $state<"" | "command" | "config">("");
  let copiedTimer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(copiedTimer));

  async function copy(text: string, what: "command" | "config") {
    try {
      await navigator.clipboard.writeText(text);
      error = "";
      copied = what;
      clearTimeout(copiedTimer);
      copiedTimer = setTimeout(() => (copied = ""), 2000);
    } catch (err) {
      error = ide.cleanErr(err);
    }
  }

  const config = $derived(
    status
      ? JSON.stringify(
          { mcpServers: { scarp: { command: status.executable, args: status.args ?? [] } } },
          null,
          2,
        )
      : "",
  );
</script>

<div class="sec-title sub">AI Assistants (MCP)</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Let AI Clients Read From Scarp</div>
    <div class="r-desc">
      An AI client you connect on this computer can read the CI pipelines and step logs of the
      projects open in Scarp. It cannot change anything and never gets your CI tokens. What it reads
      goes to that client's AI service; passwords and keys in logs are masked where Scarp recognizes
      them. Off by default.
    </div>
  </div>
  <input
    type="checkbox"
    class="ctrl-check"
    checked={ide.settings.mcpServer}
    onchange={(e) => void toggle((e.currentTarget as HTMLInputElement).checked)}
  />
</div>

{#if ide.settings.mcpServer && status}
  {#if status.error}
    <p class="msg err">Could not start: {status.error}</p>
  {/if}
  <div class="row">
    <div class="r-info">
      <div class="r-lbl">Connect Claude Code</div>
      <div class="r-desc">Run once in a terminal: <code>{status.claudeCommand}</code></div>
    </div>
    <button
      type="button"
      class="btn copy"
      class:done={copied === "command"}
      onclick={() => void copy(status?.claudeCommand ?? "", "command")}
    >
      {copied === "command" ? "✓ Copied" : "Copy Command"}
    </button>
  </div>
  <div class="row">
    <div class="r-info">
      <div class="r-lbl">Connect Another Client</div>
      <div class="r-desc">
        The <code>mcpServers</code> entry most clients with local (stdio) servers accept.
      </div>
    </div>
    <button
      type="button"
      class="btn copy"
      class:done={copied === "config"}
      onclick={() => void copy(config, "config")}
    >
      {copied === "config" ? "✓ Copied" : "Copy Configuration"}
    </button>
  </div>
{/if}
{#if error}<p class="msg err">{error}</p>{/if}

<style>
  .sec-title.sub {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
    padding: 14px 0 6px;
    border-bottom: 1px solid var(--border-strong);
    margin-bottom: 2px;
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
  .r-desc code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
    user-select: text;
  }
  .ctrl-check {
    width: 15px;
    height: 15px;
    accent-color: var(--accent);
    flex-shrink: 0;
    cursor: var(--cursor-action);
  }
  .btn {
    height: 24px;
    padding: 0 10px;
    border-radius: 3px;
    font-size: 11px;
    border: 1px solid var(--border-strong);
    background: transparent;
    color: var(--text-primary);
    cursor: var(--cursor-action);
    white-space: nowrap;
  }
  /* One width for both labels, so the button does not jump. */
  .btn.copy {
    min-width: 124px;
    flex-shrink: 0;
  }
  .btn.done {
    border-color: var(--green);
    color: var(--green);
  }
  .msg.err {
    margin: 6px 0;
    font-size: 11px;
    color: var(--red);
  }
</style>
