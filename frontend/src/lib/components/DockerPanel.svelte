<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import type { DockerContainer } from "../../../bindings/scarp/internal/remote/models";

  type SubTab = "containers" | "images" | "volumes";

  let subTab = $state<SubTab>("containers");
  let filterText = $state("");
  let collapsedStacks = $state<Record<string, boolean>>({});
  let confirmRemove = $state<string | null>(null);

  let containers = $derived(ide.dockerResources?.containers ?? []);
  let images = $derived(ide.dockerResources?.images ?? []);
  let volumes = $derived(ide.dockerResources?.volumes ?? []);

  let filteredContainers = $derived.by(() => {
    const q = filterText.trim().toLowerCase();
    if (!q) return containers;
    return containers.filter(
      (c) =>
        c.name.toLowerCase().includes(q) ||
        c.image.toLowerCase().includes(q) ||
        c.composeProject.toLowerCase().includes(q)
    );
  });

  let groupedContainers = $derived.by(() => {
    const groups = new Map<string, DockerContainer[]>();
    for (const c of filteredContainers) {
      const key = c.composeProject || "";
      const arr = groups.get(key) ?? [];
      arr.push(c);
      groups.set(key, arr);
    }
    const ordered: Array<{ project: string; items: DockerContainer[] }> = [];
    for (const [project, items] of groups.entries()) {
      if (project !== "") ordered.push({ project, items });
    }
    ordered.sort((a, b) => a.project.localeCompare(b.project));
    const standalone = groups.get("");
    if (standalone && standalone.length > 0) {
      ordered.push({ project: "", items: standalone });
    }
    return ordered;
  });

  let filteredImages = $derived.by(() => {
    const q = filterText.trim().toLowerCase();
    if (!q) return images;
    return images.filter(
      (im) =>
        im.repository.toLowerCase().includes(q) ||
        im.tag.toLowerCase().includes(q) ||
        im.id.toLowerCase().includes(q)
    );
  });

  let filteredVolumes = $derived.by(() => {
    const q = filterText.trim().toLowerCase();
    if (!q) return volumes;
    return volumes.filter((v) => v.name.toLowerCase().includes(q));
  });

  let lastSyncedProjectRoot = "";

  onMount(() => {
    void ide.refreshSSHHosts();
  });

  // Automatically follow the active project's host: SSH server Docker when in a Remote SSH project, Local Docker otherwise.
  $effect(() => {
    const projRoot = ide.activeProjectRoot ?? "";
    const host = ide.activeProject?.remoteHost ?? "";
    untrack(() => {
      if (projRoot === lastSyncedProjectRoot && ide.dockerResources && ide.dockerResources.host === ide.dockerTargetHost) {
        return;
      }
      lastSyncedProjectRoot = projRoot;
      if (ide.dockerTargetHost !== host || !ide.dockerResources || ide.dockerResources.host !== host) {
        void ide.refreshDocker(host);
      }
    });
  });

  function toggleStack(project: string) {
    collapsedStacks = {
      ...collapsedStacks,
      [project]: !collapsedStacks[project],
    };
  }

  function stateClass(state: string): string {
    const s = state.toLowerCase();
    if (s === "running") return "running";
    if (s === "paused" || s === "restarting") return "paused";
    return "stopped";
  }

  function handleConfirmRemove(key: string, fn: () => void) {
    if (confirmRemove === key) {
      confirmRemove = null;
      fn();
    } else {
      confirmRemove = key;
    }
  }
</script>

<div class="docker-panel">
  <div class="panel-header">
    <span class="title-wrap">
      {#if ide.dockerTargetHost}
        <span class="ssh-tag">SSH</span>
      {/if}
      <span class="title">DOCKER</span>
    </span>
    <div class="tools">
      <button
        type="button"
        class="icon-btn"
        title="Refresh Docker Resources"
        disabled={ide.dockerBusy}
        onclick={() => void ide.refreshDocker()}
      >
        ↻
      </button>
    </div>
  </div>

  <div class="target-bar">
    <select
      class="target-select"
      value={ide.dockerTargetHost}
      onchange={(e) => {
        const val = (e.currentTarget as HTMLSelectElement).value;
        void ide.refreshDocker(val);
      }}
    >
      <option value="">Local Docker</option>
      {#each ide.sshHosts as h (h.alias)}
        <option value={h.alias}>SSH: {h.alias} ({h.hostName})</option>
      {/each}
    </select>
  </div>

  <div class="subtabs">
    <button
      type="button"
      class="stab"
      class:active={subTab === "containers"}
      onclick={() => (subTab = "containers")}
    >
      Containers <span class="cnt">{containers.length}</span>
    </button>
    <button
      type="button"
      class="stab"
      class:active={subTab === "images"}
      onclick={() => (subTab = "images")}
    >
      Images <span class="cnt">{images.length}</span>
    </button>
    <button
      type="button"
      class="stab"
      class:active={subTab === "volumes"}
      onclick={() => (subTab = "volumes")}
    >
      Volumes <span class="cnt">{volumes.length}</span>
    </button>
  </div>

  <div class="filter-bar">
    <input class="filter-input" bind:value={filterText} placeholder="Filter..." />
  </div>

  <div class="list-scroll">
    {#if ide.dockerBusy && !ide.dockerResources}
      <div class="empty">Connecting to Docker daemon...</div>
    {:else if ide.dockerResources && !ide.dockerResources.available}
      <div class="err-box">
        <div class="err-title">Docker unavailable ({ide.dockerTargetHost || "Local"})</div>
        <div class="err-msg">{ide.dockerResources.error || "Check that Docker / OrbStack is running."}</div>
        <button type="button" class="retry-btn" onclick={() => void ide.refreshDocker()}>Retry</button>
      </div>
    {:else if subTab === "containers"}
      {#if groupedContainers.length === 0}
        <div class="empty">No containers found.</div>
      {:else}
        {#each groupedContainers as grp (grp.project || "__standalone__")}
          <div class="stack-group">
            <div class="stack-hdr">
              <button
                type="button"
                class="stack-toggle"
                onclick={() => toggleStack(grp.project || "__standalone__")}
              >
                <span class="chev">{collapsedStacks[grp.project || "__standalone__"] ? "▸" : "▾"}</span>
                <span class="stack-name">{grp.project ? `Compose: ${grp.project}` : "Standalone"}</span>
                <span class="cnt">{grp.items.length}</span>
              </button>
              {#if grp.project}
                <div class="stack-acts">
                  <button
                    type="button"
                    class="sact"
                    title="Start Stack"
                    onclick={() => void ide.dockerComposeAction(grp.project, "start")}
                  >
                    ▶
                  </button>
                  <button
                    type="button"
                    class="sact"
                    title="Restart Stack"
                    onclick={() => void ide.dockerComposeAction(grp.project, "restart")}
                  >
                    ↻
                  </button>
                  <button
                    type="button"
                    class="sact"
                    title="Stop Stack"
                    onclick={() => void ide.dockerComposeAction(grp.project, "stop")}
                  >
                    ■
                  </button>
                </div>
              {/if}
            </div>

            {#if !collapsedStacks[grp.project || "__standalone__"]}
              {#each grp.items as c (c.id)}
                {@const st = stateClass(c.state)}
                <div class="c-card">
                  <div class="c-top">
                    <span class="dot {st}" title={c.state}></span>
                    <span class="c-name" title={c.name}>{c.name}</span>
                  </div>
                  <div class="c-sub" title={`${c.image} · ${c.status}`}>
                    {c.image}
                  </div>
                  <div class="c-status">{c.status}</div>
                  {#if c.ports}
                    <div class="c-ports" title={c.ports}>{c.ports}</div>
                  {/if}
                  <div class="c-acts">
                    {#if st === "running"}
                      <button
                        type="button"
                        class="mini-btn"
                        title="Stop"
                        onclick={() => void ide.dockerContainerAction(c.name, "stop")}
                      >
                        ■ Stop
                      </button>
                      <button
                        type="button"
                        class="mini-btn"
                        title="Restart"
                        onclick={() => void ide.dockerContainerAction(c.name, "restart")}
                      >
                        ↻
                      </button>
                    {:else}
                      <button
                        type="button"
                        class="mini-btn accent"
                        title="Start"
                        onclick={() => void ide.dockerContainerAction(c.name, "start")}
                      >
                        ▶ Start
                      </button>
                    {/if}
                    <button
                      type="button"
                      class="mini-btn"
                      title="Stream Live Logs"
                      onclick={() => void ide.openDockerLogs(c.name)}
                    >
                      Logs
                    </button>
                    {#if st === "running"}
                      <button
                        type="button"
                        class="mini-btn"
                        title="Open Shell (docker exec -it)"
                        onclick={() => ide.openDockerExecTerminal(ide.dockerTargetHost, c.name)}
                      >
                        &gt;_
                      </button>
                    {/if}
                    <button
                      type="button"
                      class="mini-btn"
                      title="Inspect Container"
                      onclick={() => void ide.inspectDockerContainer(c.name)}
                    >
                      Info
                    </button>
                    <button
                      type="button"
                      class="mini-btn danger"
                      title={confirmRemove === `c:${c.id}` ? "Click again to force remove" : "Remove Container"}
                      onclick={() =>
                        handleConfirmRemove(`c:${c.id}`, () => void ide.dockerContainerAction(c.name, "rm"))
                      }
                    >
                      {confirmRemove === `c:${c.id}` ? "Sure?" : "×"}
                    </button>
                  </div>
                </div>
              {/each}
            {/if}
          </div>
        {/each}
      {/if}
    {:else if subTab === "images"}
      {#if filteredImages.length === 0}
        <div class="empty">No images found.</div>
      {:else}
        {#each filteredImages as im (`${im.id}:${im.repository}:${im.tag}`)}
          <div class="res-row">
            <div class="res-meta">
              <div class="res-name" title={`${im.repository}:${im.tag}`}>
                {im.repository}<span class="tag">:{im.tag}</span>
              </div>
              <div class="res-sub">{im.id} · {im.size}</div>
            </div>
            <button
              type="button"
              class="mini-btn danger"
              onclick={() =>
                handleConfirmRemove(`im:${im.id}`, () => void ide.removeDockerImage(im.id, false))
              }
            >
              {confirmRemove === `im:${im.id}` ? "Sure?" : "×"}
            </button>
          </div>
        {/each}
      {/if}
    {:else}
      {#if filteredVolumes.length === 0}
        <div class="empty">No volumes found.</div>
      {:else}
        {#each filteredVolumes as v (v.name)}
          <div class="res-row">
            <div class="res-meta">
              <div class="res-name" title={v.name}>{v.name}</div>
              <div class="res-sub">{v.driver}</div>
            </div>
            <button
              type="button"
              class="mini-btn danger"
              onclick={() =>
                handleConfirmRemove(`vol:${v.name}`, () => void ide.removeDockerVolume(v.name))
              }
            >
              {confirmRemove === `vol:${v.name}` ? "Sure?" : "×"}
            </button>
          </div>
        {/each}
      {/if}
    {/if}
  </div>
</div>

{#if ide.dockerInspect}
  {@const info = ide.dockerInspect}
  <div
    class="modal-backdrop"
    role="presentation"
    onclick={() => (ide.dockerInspect = null)}
  >
    <div
      class="inspect-modal"
      role="dialog"
      aria-label="Container Inspect"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") ide.dockerInspect = null;
      }}
    >
      <div class="modal-hdr">
        <span class="modal-title">Inspect · {info.name} ({ide.dockerTargetHost || "Local"})</span>
        <button type="button" class="close-btn" onclick={() => (ide.dockerInspect = null)}>×</button>
      </div>
      <div class="modal-body">
        <div class="kv-grid">
          <span class="k">ID</span><code class="v">{info.id}</code>
          <span class="k">Image</span><code class="v">{info.image}</code>
          <span class="k">State</span><code class="v">{info.state} (restarts: {info.restartCount})</code>
          <span class="k">Started</span><code class="v">{info.startedAt || "—"}</code>
          <span class="k">Restart Policy</span><code class="v">{info.restartPolicy || "no"}</code>
          <span class="k">Command</span><code class="v">{info.command || "—"}</code>
        </div>

        {#if (info.ports ?? []).length > 0}
          <div class="sec-hdr">Ports</div>
          <div class="code-list">
            {#each info.ports ?? [] as p (p)}
              <div class="code-item">{p}</div>
            {/each}
          </div>
        {/if}

        {#if (info.networks ?? []).length > 0}
          <div class="sec-hdr">Networks</div>
          <div class="code-list">
            {#each info.networks ?? [] as n (n)}
              <div class="code-item">{n}</div>
            {/each}
          </div>
        {/if}

        {#if (info.mounts ?? []).length > 0}
          <div class="sec-hdr">Mounts</div>
          <div class="code-list">
            {#each info.mounts ?? [] as m (m)}
              <div class="code-item">{m}</div>
            {/each}
          </div>
        {/if}

        {#if (info.env ?? []).length > 0}
          <div class="sec-hdr">Environment ({(info.env ?? []).length})</div>
          <div class="code-list env-list">
            {#each info.env ?? [] as e (e)}
              <div class="code-item">{e}</div>
            {/each}
          </div>
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .docker-panel {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-surface);
  }

  .panel-header {
    height: 30px;
    padding: 0 8px 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title {
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.05em;
    color: var(--text-muted);
  }

  .title-wrap {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }

  .ssh-tag {
    font-family: var(--font-mono);
    font-size: 9px;
    font-weight: 700;
    padding: 0 4px;
    height: 14px;
    line-height: 14px;
    border-radius: 2px;
    background: rgba(79, 184, 120, 0.18);
    border: 1px solid rgba(79, 184, 120, 0.45);
    color: #7de0a8;
  }

  .icon-btn {
    width: 22px;
    height: 22px;
    border-radius: 3px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .icon-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .target-bar {
    padding: 6px;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .target-select {
    width: 100%;
    height: 24px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 11.5px;
    outline: none;
  }

  .subtabs {
    display: flex;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-bar);
    flex-shrink: 0;
  }

  .stab {
    flex: 1;
    height: 25px;
    font-size: 10.5px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    position: relative;
  }

  .stab.active {
    color: var(--text-primary);
  }

  .stab.active::after {
    content: "";
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 2px;
    background: var(--accent);
  }

  .cnt {
    font-size: 9.5px;
    font-family: var(--font-mono);
    padding: 0 4px;
    border-radius: 2px;
    background: rgba(255, 255, 255, 0.06);
    color: var(--text-muted);
  }

  .filter-bar {
    padding: 5px 6px;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .filter-input {
    width: 100%;
    height: 22px;
    padding: 0 7px;
    border-radius: 3px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 11px;
    outline: none;
    user-select: text;
  }

  .filter-input:focus {
    border-color: var(--accent);
  }

  .list-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 5px 6px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .stack-group {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .stack-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 22px;
    padding: 0 4px;
    border-radius: 3px;
    background: rgba(255, 255, 255, 0.03);
  }

  .stack-toggle {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 10.5px;
    font-weight: 600;
    color: var(--text-secondary);
    text-align: left;
  }

  .chev {
    color: var(--text-muted);
    font-size: 10px;
  }

  .stack-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .stack-acts {
    display: flex;
    gap: 2px;
  }

  .sact {
    width: 18px;
    height: 18px;
    border-radius: 2px;
    font-size: 9.5px;
    color: var(--text-muted);
  }

  .sact:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .c-card {
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    background: var(--bg-editor);
    padding: 6px 7px;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .c-top {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex-shrink: 0;
  }

  .dot.running {
    background: #4fb878;
    box-shadow: 0 0 5px rgba(79, 184, 120, 0.5);
  }

  .dot.paused {
    background: #d8ad5e;
  }

  .dot.stopped {
    background: #5b6374;
  }

  .c-name {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .c-sub,
  .c-status,
  .c-ports {
    font-size: 10.5px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .c-ports {
    color: #7da6e8;
  }

  .c-acts {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    margin-top: 3px;
  }

  .mini-btn {
    height: 19px;
    padding: 0 6px;
    border-radius: 3px;
    font-size: 10px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .mini-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .mini-btn.accent {
    background: rgba(79, 184, 120, 0.16);
    border-color: rgba(79, 184, 120, 0.45);
    color: #6cd192;
  }

  .mini-btn.danger:hover {
    background: rgba(222, 93, 104, 0.2);
    border-color: rgba(222, 93, 104, 0.5);
    color: #f08992;
  }

  .res-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    padding: 6px 7px;
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    background: var(--bg-editor);
  }

  .res-meta {
    flex: 1;
    min-width: 0;
  }

  .res-name {
    font-size: 11.5px;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tag {
    color: #8ab4f8;
    font-family: var(--font-mono);
  }

  .res-sub {
    font-size: 10px;
    font-family: var(--font-mono);
    color: var(--text-muted);
  }

  .empty {
    padding: 12px 8px;
    font-size: 11.5px;
    color: var(--text-muted);
  }

  .err-box {
    padding: 10px;
    border-radius: 4px;
    border: 1px solid rgba(222, 93, 104, 0.35);
    background: rgba(222, 93, 104, 0.08);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .err-title {
    font-size: 11.5px;
    font-weight: 600;
    color: #f08992;
  }

  .err-msg {
    font-size: 10.5px;
    font-family: var(--font-mono);
    color: var(--text-secondary);
    word-break: break-word;
  }

  .retry-btn {
    align-self: flex-start;
    height: 22px;
    padding: 0 9px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .modal-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.58);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 250;
  }

  .inspect-modal {
    width: 640px;
    max-width: 90vw;
    max-height: 82vh;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    box-shadow: 0 20px 56px rgba(0, 0, 0, 0.65);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .modal-hdr {
    height: 36px;
    padding: 0 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .modal-title {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .close-btn {
    width: 22px;
    height: 22px;
    border-radius: 3px;
    font-size: 15px;
    color: var(--text-muted);
  }

  .close-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .modal-body {
    padding: 12px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 10px;
    user-select: text;
  }

  .kv-grid {
    display: grid;
    grid-template-columns: 110px 1fr;
    gap: 5px 10px;
    font-size: 11.5px;
  }

  .k {
    color: var(--text-muted);
  }

  .v {
    font-family: var(--font-mono);
    color: var(--text-primary);
    word-break: break-all;
  }

  .sec-hdr {
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-muted);
    margin-top: 4px;
  }

  .code-list {
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    padding: 6px 8px;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .env-list {
    max-height: 220px;
    overflow-y: auto;
  }

  .code-item {
    word-break: break-all;
  }
</style>
