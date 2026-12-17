<script lang="ts">
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";
  import * as DefaultAppService from "../../../bindings/scarp/internal/defaultapp/service";
  import type { State as DefaultAppState } from "../../../bindings/scarp/internal/defaultapp/models";

  let st = $state<DefaultAppState | null>(null);
  let picked = $state<Record<string, boolean>>({});
  let busy = $state(false);
  let error = $state("");
  let done = $state("");

  async function load() {
    try {
      st = await DefaultAppService.GetState();
    } catch (err) {
      error = ide.cleanErr(err);
    }
  }

  onMount(() => void load());

  const chosen = $derived(
    (st?.kinds ?? []).filter((k) => picked[k.id] && !k.isScarp).map((k) => k.id),
  );

  /** Windows: Scarp can't set defaults; it opens the Default apps page and re-reads after. */
  async function openWindowsSettings() {
    busy = true;
    error = "";
    done = "";
    try {
      st = await DefaultAppService.MakeDefault([]);
      done = "Choose Scarp for the file types you want in Settings, then press Refresh.";
    } catch (err) {
      error = ide.cleanErr(err);
    } finally {
      busy = false;
    }
  }

  async function makeDefault() {
    if (chosen.length === 0) return;
    busy = true;
    error = "";
    done = "";
    try {
      st = await DefaultAppService.MakeDefault(chosen);
      picked = {};
      done = "Done. Finder now opens these files in Scarp.";
    } catch (err) {
      error = ide.cleanErr(err);
      void load();
    } finally {
      busy = false;
    }
  }
</script>

<div class="sec-title sub">Default Editor</div>
<p class="desc">
  {#if st?.viaSystemSettings}
    Open these files in Scarp when you double-click them in Explorer. Windows lets you choose
    default apps only in its own Settings: Scarp is registered there and under Open with for all
    text and source files.
  {:else}
    Open these files in Scarp when you double-click them in Finder. Scarp is also listed under Open
    With for all text and source files.
  {/if}
  A file inside an open or recent project opens in that project; any other file opens in the Files tab.
</p>

{#if st && !st.supported}
  <p class="msg">{st.reason}</p>
{:else if st}
  {#if st.reason}
    <p class="msg err">{st.reason}</p>
  {/if}
  <div class="kinds">
    {#each st.kinds as k (k.id)}
      <label class="kind" class:is-scarp={k.isScarp}>
        {#if st.viaSystemSettings}
          <span></span>
        {:else}
          <input
            type="checkbox"
            class="ctrl-check"
            checked={k.isScarp || !!picked[k.id]}
            disabled={k.isScarp || busy || !!st.reason}
            onchange={(e) => (picked[k.id] = (e.currentTarget as HTMLInputElement).checked)}
          />
        {/if}
        <span class="k-lbl">{k.label}</span>
        <span class="k-exts">{(k.exts ?? []).map((x) => "." + x).join(" ")}</span>
        <span class="k-app">{k.isScarp ? "Scarp" : k.app || "No default app"}</span>
      </label>
    {/each}
  </div>
  <div class="acts">
    {#if st.viaSystemSettings}
      <button
        type="button"
        class="btn primary"
        disabled={busy || !!st.reason}
        onclick={() => void openWindowsSettings()}
      >
        Open Default Apps Settings
      </button>
      <button type="button" class="btn" disabled={busy} onclick={() => void load()}>Refresh</button>
    {:else}
      <button
        type="button"
        class="btn primary"
        disabled={busy || chosen.length === 0 || !!st.reason}
        onclick={() => void makeDefault()}
      >
        {busy ? "Waiting for macOS..." : "Make Scarp the Default"}
      </button>
      <span class="hint">macOS may ask you to confirm each change.</span>
    {/if}
  </div>
{/if}
{#if error}
  <p class="msg err">{error}</p>
{:else if done}
  <p class="msg">{done}</p>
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
  .kinds {
    display: flex;
    flex-direction: column;
    margin: 4px 0;
  }
  .kind {
    display: grid;
    grid-template-columns: 15px 190px 1fr auto;
    align-items: center;
    gap: 8px;
    padding: 3px 0;
    font-size: 12px;
    color: var(--text-primary);
    cursor: var(--cursor-action);
  }
  .k-exts {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .k-app {
    font-size: 11px;
    color: var(--text-secondary);
  }
  .kind.is-scarp .k-app {
    color: var(--accent);
  }
  .ctrl-check {
    width: 15px;
    height: 15px;
    accent-color: var(--accent);
    margin: 0;
  }
  .acts {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-top: 6px;
  }
  .hint {
    font-size: 11px;
    color: var(--text-muted);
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
