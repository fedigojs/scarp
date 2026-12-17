<script lang="ts">
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { ci } from "../ci/ci.svelte";

  let url = $state("");
  let token = $state("");
  let saving = $state(false);
  let error = $state("");
  let done = $state("");

  onMount(() => void ci.loadServers());

  async function add() {
    saving = true;
    error = "";
    done = "";
    try {
      const srv = await ci.saveServer(url, token);
      done = `Connected to ${srv.url} as ${srv.login}.`;
      url = "";
      token = "";
    } catch (err) {
      error = ide.cleanErr(err);
    } finally {
      saving = false;
    }
  }
</script>

<div class="sec-title sub">CI Tool Window</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Allow Actions</div>
    <div class="r-desc">
      Show Approve, Decline, Cancel, Restart and Deploy on pipelines. Off, the tool window only
      shows what runs; Scarp sends nothing that changes a pipeline.
    </div>
  </div>
  <input
    type="checkbox"
    class="ctrl-check"
    checked={ide.settings.ciAllowActions}
    onchange={(e) =>
      void ide.saveSettings({ ciAllowActions: (e.currentTarget as HTMLInputElement).checked })}
  />
</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Run Workflows</div>
    <div class="r-desc">
      Show Run Workflow in the tool window for GitHub Actions workflows that have a
      <code>workflow_dispatch</code> trigger: pick the branch and fill in the inputs the workflow file
      declares. Needs Allow Actions, and a GitHub account in Settings → Git whose token may write Actions
      (fine-grained: Actions → Read and write; classic: repo and workflow).
    </div>
  </div>
  <input
    type="checkbox"
    class="ctrl-check"
    disabled={!ide.settings.ciAllowActions}
    checked={ide.settings.ciRunWorkflows}
    onchange={(e) =>
      void ide.saveSettings({ ciRunWorkflows: (e.currentTarget as HTMLInputElement).checked })}
  />
</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Notify About Failures</div>
    <div class="r-desc">
      Check your own pipelines every minute, also with the tool window closed, and tell when one
      fails or passes again; the CI button counts the failures you have not looked at.
    </div>
  </div>
  <input
    type="checkbox"
    class="ctrl-check"
    checked={ide.settings.ciNotifyFailures}
    onchange={(e) =>
      void ide.saveSettings({ ciNotifyFailures: (e.currentTarget as HTMLInputElement).checked })}
  />
</div>

<div class="row">
  <div class="r-info">
    <div class="r-lbl">Show in Status Bar</div>
    <div class="r-desc">
      The state of the current branch's latest pipeline next to the branch; click it to open the
      pipeline in the CI tool window.
    </div>
  </div>
  <input
    type="checkbox"
    class="ctrl-check"
    checked={ide.settings.ciStatusBar}
    onchange={(e) =>
      void ide.saveSettings({ ciStatusBar: (e.currentTarget as HTMLInputElement).checked })}
  />
</div>

<div class="sec-title sub">CI Servers</div>
<p class="desc">
  Woodpecker servers whose pipelines the CI tool window shows. Scarp asks each server for the
  project's <code>origin</code> repository and uses the one that builds it. Create the token in Woodpecker:
  your avatar → User settings → Personal access token. It is kept in the system keychain and sent only
  to its own server.
</p>

{#each ci.servers as srv (srv.url)}
  <div class="row">
    <div class="r-info">
      <div class="r-lbl">{srv.url}</div>
      <div class="r-desc">{srv.login ? `Signed in as ${srv.login}` : "Token saved"}</div>
    </div>
    <button type="button" class="btn" onclick={() => void ci.removeServer(srv.url)}>Remove</button>
  </div>
{/each}

<div class="add">
  <input class="field" placeholder="https://ci.example.org" bind:value={url} spellcheck="false" />
  <input
    class="field"
    type="password"
    placeholder="Personal access token"
    bind:value={token}
    autocomplete="off"
  />
  <button
    type="button"
    class="btn primary"
    disabled={saving || !url.trim() || !token.trim()}
    onclick={() => void add()}
  >
    {saving ? "Checking…" : "Add Server"}
  </button>
</div>
{#if error}<p class="msg err">{error}</p>{/if}
{#if done}<p class="msg">{done}</p>{/if}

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
  .ctrl-check {
    width: 15px;
    height: 15px;
    accent-color: var(--accent);
    flex-shrink: 0;
    cursor: var(--cursor-action);
  }
  .add {
    display: flex;
    gap: 6px;
    margin-top: 6px;
  }
  .field {
    flex: 1;
    min-width: 0;
    height: 24px;
    padding: 0 8px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
    font-size: 12px;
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
  .btn.primary {
    background: var(--accent-fill);
    border-color: var(--accent-fill);
    color: var(--on-accent);
  }
  .btn:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }
  .msg {
    margin: 6px 0;
    font-size: 11px;
    color: var(--text-secondary);
  }
  .msg.err {
    color: var(--red);
  }
</style>
