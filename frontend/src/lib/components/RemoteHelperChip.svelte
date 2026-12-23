<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { anchored } from "../actions/anchored";

  interface Props {
    host: string;
    remoteRoot?: string;
    mode?: "chip" | "banner";
  }

  let { host, remoteRoot = "", mode = "chip" }: Props = $props();

  let menuOpen = $state(false);
  let chipEl = $state<HTMLElement>();

  const st = $derived(ide.helperStatuses[host] ?? null);
  const policy = $derived(st?.policy || ide.helperPolicyByHost[host] || "ask");
  const stateKind = $derived(st?.state || "not_installed");
  const toolsKey = $derived(remoteRoot ? `ssh://${host}${remoteRoot}` : "");
  const remoteTools = $derived(toolsKey ? (ide.remoteToolsByRoot[toolsKey] ?? null) : null);

  const showBanner = $derived(
    mode === "banner" &&
      policy === "ask" &&
      !ide.helperPromptDismissed[host] &&
      (stateKind === "not_installed" || stateKind === "outdated"),
  );

  function fmtBytes(b: number): string {
    if (!b || b <= 0) return "0 MB";
    const mb = b / (1024 * 1024);
    return mb >= 1024 ? `${(mb / 1024).toFixed(1)} GB` : `${mb.toFixed(1)} MB`;
  }

  function fmtUptime(secs: number): string {
    if (!secs || secs < 60) return `${secs || 0}s`;
    if (secs < 3600) return `${Math.floor(secs / 60)}m`;
    return `${Math.floor(secs / 3600)}h ${Math.floor((secs % 3600) / 60)}m`;
  }

  function onChipClick() {
    if (stateKind === "not_installed" || stateKind === "outdated") {
      void ide.installRemoteHelper(host);
      return;
    }
    menuOpen = !menuOpen;
    if (menuOpen && stateKind === "running") {
      void ide.refreshHelperStatus(host);
      if (remoteRoot) void ide.detectRemoteTools(host, remoteRoot);
    }
  }

  // Capture: a focused terminal or editor would otherwise take Escape first.
  function onKeydown(e: KeyboardEvent) {
    if (menuOpen && e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      menuOpen = false;
    }
  }
</script>

<svelte:window onkeydowncapture={onKeydown} />

{#if mode === "banner"}
  {#if showBanner}
    <div class="helper-banner">
      <div class="hb-title">
        {stateKind === "outdated"
          ? `Update the Scarp helper on ${host}?`
          : `Install the Scarp helper on ${host}?`}
      </div>
      <div class="hb-desc">
        Makes search and Go to File faster, shows file changes live and enables code navigation.
        Stored in <code>~/.scarp-server</code>, runs only while connected, no root needed.
      </div>
      <div class="hb-btns">
        <button
          type="button"
          class="hb-btn primary"
          onclick={() => void ide.installRemoteHelper(host)}
        >
          {stateKind === "outdated" ? "Update" : "Install"}
        </button>
        <button type="button" class="hb-btn" onclick={() => ide.dismissHelperPrompt(host)}>
          Not now
        </button>
        <button
          type="button"
          class="hb-btn"
          onclick={() => void ide.setRemoteHelperPolicy(host, "never")}
        >
          Never for this server
        </button>
      </div>
    </div>
  {/if}
{:else}
  <div class="chip-wrap" bind:this={chipEl}>
    {#if stateKind === "installing"}
      <span class="chip installing" title={st?.progressText || "Installing scarp-server…"}>
        Installing… {st?.progress ? `${st.progress}%` : ""}
      </span>
    {:else if stateKind === "running"}
      <button
        type="button"
        class="chip running"
        title={`scarp-server ${st?.version || ""} running on ${host} — click for details`}
        onclick={onChipClick}
      >
        <span class="dot ok"></span>Helper
      </button>
    {:else if stateKind === "outdated"}
      <button
        type="button"
        class="chip outdated"
        title={`Helper ${st?.installedVersion || ""} is older than Scarp ${st?.expectedVersion || ""} — click to update`}
        onclick={onChipClick}
      >
        <span class="dot warn"></span>Helper (update)
      </button>
    {:else if stateKind === "failed"}
      <button
        type="button"
        class="chip failed"
        title={st?.error || "Helper failed — click to retry or view error"}
        onclick={onChipClick}
      >
        <span class="dot err"></span>Helper
      </button>
    {:else if stateKind === "unsupported"}
      <span
        class="chip unsupported"
        title={st?.error || `Not supported on ${st?.platform || host}; using plain SSH`}
      >
        Plain SSH
      </span>
    {:else}
      <button
        type="button"
        class="chip install"
        title={`Install scarp-server on ${host} for fast search, live file watching & remote LSP`}
        onclick={onChipClick}
      >
        ⬇ Install helper
      </button>
    {/if}

    {#if menuOpen}
      <button
        type="button"
        class="backdrop"
        aria-label="Close helper details"
        onclick={() => (menuOpen = false)}
      ></button>
      <div class="popover" use:anchored={{ anchor: chipEl }}>
        <div class="pop-hdr">
          <b>Scarp Helper · {host}</b>
          <button type="button" class="pop-x" onclick={() => (menuOpen = false)}>×</button>
        </div>

        {#if stateKind === "failed"}
          <div class="pop-err">{st?.error || "Helper stopped unexpectedly."}</div>
          <div class="pop-acts">
            <button
              type="button"
              class="pop-btn primary"
              onclick={() => {
                menuOpen = false;
                void ide.restartRemoteHelper(host);
              }}
            >
              Retry
            </button>
            <button
              type="button"
              class="pop-btn"
              onclick={() => {
                menuOpen = false;
                void ide.setRemoteHelperPolicy(host, "never");
              }}
            >
              Use plain SSH
            </button>
          </div>
        {:else if st}
          <div class="pop-grid">
            <span class="k">Version</span><span>
              {st.version || "—"} ({st.platform || "linux"})
            </span>
            <span class="k">Uptime</span><span>{fmtUptime(st.uptimeSeconds)}</span>
            <span class="k">Memory</span><span>{fmtBytes(st.memoryBytes)}</span>
            <span class="k">Index</span>
            <span>
              {st.indexedFiles} files{st.trigramDropped
                ? " (trigrams paused)"
                : ` · ${st.trigramFiles} trigram`}
            </span>
            <span class="k">Watcher</span>
            <span>
              {st.watchMode || "off"}{st.watchedDirs > 0 ? ` (${st.watchedDirs} dirs)` : ""}
            </span>
            <span class="k">Remote LSPs</span><span>{st.activeLsps} active</span>
          </div>

          {#if st.watchHint}
            <div class="pop-hint">{st.watchHint}</div>
          {/if}

          {#if remoteTools && (remoteTools.subProjects?.length || remoteTools.tools?.length)}
            <div class="pop-sec">
              <div class="pop-sec-title">Server Language Tools</div>
              {#each remoteTools.tools ?? [] as tool (tool.id)}
                <div class="tool-row">
                  <span class="t-dot" class:ok={tool.found}></span>
                  <span class="t-name">{tool.name}</span>
                  <span class="t-st">{tool.found ? "found" : "missing"}</span>
                </div>
                {#if !tool.found && tool.installHint}
                  <div class="t-hint"><code>{tool.installHint}</code></div>
                {/if}
              {/each}
            </div>
          {/if}

          <div class="pop-acts">
            <button
              type="button"
              class="pop-btn"
              onclick={() => {
                menuOpen = false;
                void ide.restartRemoteHelper(host);
              }}
            >
              Restart
            </button>
            {#if remoteRoot}
              <button
                type="button"
                class="pop-btn"
                onclick={() => {
                  menuOpen = false;
                  void ide.reindexRemoteWorkspace(host, remoteRoot);
                }}
              >
                Reindex
              </button>
            {/if}
            <button
              type="button"
              class="pop-btn"
              onclick={() => {
                menuOpen = false;
                void ide.setRemoteHelperPolicy(host, "never");
              }}
            >
              Disable for this server
            </button>
            <button
              type="button"
              class="pop-btn danger"
              onclick={() => {
                menuOpen = false;
                void ide.removeRemoteHelper(host);
              }}
            >
              Remove from server…
            </button>
          </div>
        {/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  .chip-wrap {
    display: inline-flex;
    align-items: center;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 6px;
    border-radius: 3px;
    font-size: 10.5px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-panel);
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    white-space: nowrap;
  }
  .chip:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .chip.installing,
  .chip.unsupported {
    cursor: default;
    color: var(--text-muted);
  }
  .chip.install {
    color: var(--accent-text);
    border-color: color-mix(in srgb, var(--accent) 40%, transparent);
  }
  .chip.outdated {
    color: #e8a33d;
    border-color: rgba(232, 163, 61, 0.4);
  }
  .chip.failed {
    color: #f2777a;
    border-color: rgba(242, 119, 122, 0.45);
  }
  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    flex: none;
  }
  .dot.ok {
    background: #61c97c;
  }
  .dot.warn {
    background: #e8a33d;
  }
  .dot.err {
    background: #f2777a;
  }
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 999;
    background: transparent;
    border: none;
    cursor: default;
  }
  .popover {
    position: fixed;
    width: 268px;
    max-width: calc(100vw - 12px);
    background: var(--bg-panel);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 10px 26px var(--shadow-color);
    z-index: 1000;
    padding: 8px 10px;
    font-size: 11.5px;
    color: var(--text-primary);
  }
  .pop-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 6px;
    padding-bottom: 5px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .pop-x {
    background: transparent;
    border: 0;
    color: var(--text-muted);
    cursor: var(--cursor-action);
    font-size: 14px;
    padding: 0 3px;
  }
  .pop-grid {
    display: grid;
    grid-template-columns: 78px 1fr;
    gap: 3px 8px;
    font-size: 11px;
    margin-bottom: 8px;
  }
  .pop-grid .k {
    color: var(--text-muted);
  }
  .pop-err {
    padding: 6px;
    margin-bottom: 8px;
    border-radius: 4px;
    background: rgba(242, 119, 122, 0.12);
    color: #f2777a;
    font-size: 11px;
    word-break: break-word;
  }
  .pop-hint {
    padding: 5px 6px;
    margin-bottom: 8px;
    border-radius: 4px;
    background: rgba(232, 163, 61, 0.12);
    color: #e8a33d;
    font-size: 10.5px;
    line-height: 1.35;
  }
  .pop-sec {
    margin-bottom: 8px;
    padding-top: 6px;
    border-top: 1px solid var(--border-subtle);
  }
  .pop-sec-title {
    font-size: 10.5px;
    font-weight: 600;
    color: var(--text-muted);
    margin-bottom: 4px;
  }
  .tool-row {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    padding: 1px 0;
  }
  .t-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--text-muted);
    flex: none;
  }
  .t-dot.ok {
    background: #61c97c;
  }
  .t-name {
    flex: 1;
  }
  .t-st {
    color: var(--text-muted);
    font-size: 10px;
  }
  .t-hint {
    margin: 1px 0 4px 12px;
    font-size: 10px;
    color: var(--text-muted);
    overflow-x: auto;
  }
  .pop-acts {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    padding-top: 6px;
    border-top: 1px solid var(--border-subtle);
  }
  .pop-btn {
    padding: 3px 8px;
    font-size: 11px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    color: var(--text-primary);
    cursor: var(--cursor-action);
  }
  .pop-btn:hover {
    background: var(--bg-hover);
  }
  .pop-btn.primary {
    background: var(--accent-blue);
    border-color: var(--accent-blue);
    color: #fff;
  }
  .pop-btn.danger {
    color: #f2777a;
    border-color: rgba(242, 119, 122, 0.4);
  }
  .helper-banner {
    margin: 6px 8px;
    padding: 8px 9px;
    border-radius: 5px;
    border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border-subtle));
    background: color-mix(in srgb, var(--accent) 7%, var(--bg-panel));
    font-size: 11.5px;
  }
  .hb-title {
    font-weight: 600;
    color: var(--text-primary);
    margin-bottom: 3px;
  }
  .hb-desc {
    color: var(--text-secondary);
    font-size: 11px;
    line-height: 1.4;
    margin-bottom: 7px;
  }
  .hb-desc code {
    font-family: var(--font-mono);
    font-size: 10.5px;
  }
  .hb-btns {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }
  .hb-btn {
    padding: 3px 8px;
    font-size: 11px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-panel);
    color: var(--text-primary);
    cursor: var(--cursor-action);
  }
  .hb-btn:hover {
    background: var(--bg-hover);
  }
  .hb-btn.primary {
    background: var(--accent-blue);
    border-color: var(--accent-blue);
    color: #fff;
  }
</style>
