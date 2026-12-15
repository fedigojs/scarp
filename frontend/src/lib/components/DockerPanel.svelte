<script lang="ts">
  import { onDestroy, onMount, untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import type { DockerContainer } from "../../../bindings/scarp/internal/remote/models";

  type Selection = { kind: "container"; name: string } | { kind: "images" } | { kind: "volumes" };

  type DetailTab = "logs" | "inspect" | "mounts" | "env";

  let filterText = $state("");
  let detailFilter = $state("");
  let collapsedStacks = $state<Record<string, boolean>>({});
  let selection = $state<Selection>({ kind: "images" });
  let detailTab = $state<DetailTab>("logs");
  let logEl: HTMLDivElement | undefined = $state();
  let leftWidth = $state(275);
  let lastSyncedProjectRoot = "";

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
        c.composeProject.toLowerCase().includes(q),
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

  let selectedContainer = $derived.by(() => {
    const sel = selection;
    if (sel.kind !== "container") return null;
    return containers.find((c) => c.name === sel.name) ?? null;
  });

  let filteredImages = $derived.by(() => {
    const q = detailFilter.trim().toLowerCase();
    if (!q) return images;
    return images.filter(
      (im) =>
        im.repository.toLowerCase().includes(q) ||
        im.tag.toLowerCase().includes(q) ||
        im.id.toLowerCase().includes(q),
    );
  });

  let filteredVolumes = $derived.by(() => {
    const q = detailFilter.trim().toLowerCase();
    if (!q) return volumes;
    return volumes.filter(
      (v) => v.name.toLowerCase().includes(q) || v.driver.toLowerCase().includes(q),
    );
  });

  let filteredLogLines = $derived.by(() => {
    const lines = ide.dockerLogStream?.lines ?? [];
    const q = detailFilter.trim().toLowerCase();
    if (!q) return lines;
    return lines.filter((l) => l.toLowerCase().includes(q));
  });

  let filteredEnv = $derived.by(() => {
    const env = ide.dockerInspect?.env ?? [];
    const q = detailFilter.trim().toLowerCase();
    if (!q) return env;
    return env.filter((e) => e.toLowerCase().includes(q));
  });

  onMount(() => {
    void ide.refreshSSHHosts();
  });

  onDestroy(() => {
    void ide.stopDockerLogs();
  });

  // Follow the active project's host automatically (SSH server Docker on Remote SSH tabs, Local Docker on local projects).
  $effect(() => {
    const projRoot = ide.activeProjectRoot ?? "";
    const host = ide.activeProject?.remoteHost ?? "";
    untrack(() => {
      if (
        projRoot === lastSyncedProjectRoot &&
        ide.dockerResources &&
        ide.dockerResources.host === ide.dockerTargetHost
      ) {
        return;
      }
      lastSyncedProjectRoot = projRoot;
      if (
        ide.dockerTargetHost !== host ||
        !ide.dockerResources ||
        ide.dockerResources.host !== host
      ) {
        void ide.refreshDocker(host);
      }
    });
  });

  // "Show Container" from the Ports tool window: select it once the list has it.
  let focusedSeq = 0;
  $effect(() => {
    const focus = ide.dockerFocus;
    const list = containers;
    if (!focus || focus.seq === focusedSeq) return;
    untrack(() => {
      if (!list.some((c) => c.name === focus.name)) return;
      focusedSeq = focus.seq;
      filterText = "";
      selectContainer(focus.name);
    });
  });

  // Auto-select first running container when resources load and nothing valid is selected.
  $effect(() => {
    const list = containers;
    untrack(() => {
      if (list.length === 0) return;
      const sel = selection;
      if (sel.kind === "container" && list.some((c) => c.name === sel.name)) return;
      if (sel.kind === "images" && list.length > 0 && ide.dockerLogStream === null) {
        const firstRunning = list.find((c) => c.state.toLowerCase() === "running") ?? list[0];
        if (firstRunning) {
          selectContainer(firstRunning.name);
        }
      }
    });
  });

  // Auto-scroll live logs
  $effect(() => {
    const count = filteredLogLines.length;
    if (count > 0 && detailTab === "logs" && logEl && !ide.dockerLogStream?.paused) {
      logEl.scrollTop = logEl.scrollHeight;
    }
  });

  function selectContainer(name: string) {
    selection = { kind: "container", name };
    detailFilter = "";
    if (detailTab === "logs") {
      void ide.streamDockerLogsInline(name, 250);
    } else {
      void ide.inspectDockerContainer(name);
    }
  }

  function switchDetailTab(tab: DetailTab) {
    detailTab = tab;
    detailFilter = "";
    if (selection.kind !== "container") return;
    if (tab === "logs") {
      if (
        !ide.dockerLogStream ||
        ide.dockerLogStream.container !== selection.name ||
        ide.dockerLogStream.host !== ide.dockerTargetHost ||
        ide.dockerLogStream.closed
      ) {
        void ide.streamDockerLogsInline(selection.name, 250);
      }
    } else {
      if (!ide.dockerInspect || ide.dockerInspect.name !== selection.name) {
        void ide.inspectDockerContainer(selection.name);
      }
    }
  }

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

  function startColResize(e: MouseEvent) {
    e.preventDefault();
    const startX = e.clientX;
    const startW = leftWidth;
    const onMove = (ev: MouseEvent) => {
      leftWidth = Math.max(200, Math.min(480, startW + (ev.clientX - startX)));
    };
    const onUp = () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
  }
</script>

<div class="docker-services">
  <!-- LEFT COLUMN: Compact Services Tree -->
  <div class="left-tree" style:width={`${leftWidth}px`}>
    <div class="tree-top">
      <div class="host-row">
        {#if ide.dockerTargetHost}
          <span class="ssh-tag">SSH</span>
        {/if}
        <select
          class="host-select"
          value={ide.dockerTargetHost}
          onchange={(e) => {
            const val = (e.currentTarget as HTMLSelectElement).value;
            void ide.stopDockerLogs();
            ide.dockerInspect = null;
            selection = { kind: "images" };
            void ide.refreshDocker(val);
          }}
        >
          <option value="">Local Docker</option>
          {#each ide.sshHosts as h (h.alias)}
            <option value={h.alias}>{h.alias} ({h.hostName})</option>
          {/each}
        </select>
        <button
          type="button"
          class="icon-btn"
          title="Refresh Docker"
          disabled={ide.dockerBusy}
          onclick={() => void ide.refreshDocker()}
        >
          ↻
        </button>
      </div>
      <input class="tree-filter" bind:value={filterText} placeholder="Filter containers..." />
    </div>

    <div class="tree-scroll">
      {#if ide.dockerBusy && !ide.dockerResources}
        <div class="tree-empty">Connecting to Docker daemon...</div>
      {:else if ide.dockerResources && !ide.dockerResources.available}
        <div class="err-box">
          <div class="err-title">Docker unavailable ({ide.dockerTargetHost || "Local"})</div>
          <div class="err-msg">{ide.dockerResources.error || "Check Docker daemon."}</div>
          <button type="button" class="mini-btn" onclick={() => void ide.refreshDocker()}>
            Retry
          </button>
        </div>
      {:else}
        <!-- Containers grouped by Compose stack -->
        <div class="sec-hdr">CONTAINERS <span class="cnt">{containers.length}</span></div>
        {#if groupedContainers.length === 0}
          <div class="tree-empty">No matching containers.</div>
        {:else}
          {#each groupedContainers as grp (grp.project || "__standalone__")}
            {@const stackKey = grp.project || "__standalone__"}
            <div class="stack-row">
              <button type="button" class="stack-toggle" onclick={() => toggleStack(stackKey)}>
                <span class="chev">{collapsedStacks[stackKey] ? "▸" : "▾"}</span>
                <span class="stack-name">{grp.project || "Standalone"}</span>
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

            {#if !collapsedStacks[stackKey]}
              {#each grp.items as c (c.id)}
                {@const st = stateClass(c.state)}
                {@const isSel = selection.kind === "container" && selection.name === c.name}
                <button
                  type="button"
                  class="tree-item"
                  class:selected={isSel}
                  title={`${c.name} — ${c.image} (${c.status})`}
                  onclick={() => selectContainer(c.name)}
                >
                  <span class="dot {st}"></span>
                  <span class="cname">{c.name}</span>
                  <span class="cstate">{c.state}</span>
                </button>
              {/each}
            {/if}
          {/each}
        {/if}

        <div class="sec-divider"></div>

        <button
          type="button"
          class="tree-item root-item"
          class:selected={selection.kind === "images"}
          onclick={() => {
            selection = { kind: "images" };
            detailFilter = "";
          }}
        >
          <span class="res-ico">◫</span>
          <span class="cname">Images</span>
          <span class="cnt">{images.length}</span>
        </button>

        <button
          type="button"
          class="tree-item root-item"
          class:selected={selection.kind === "volumes"}
          onclick={() => {
            selection = { kind: "volumes" };
            detailFilter = "";
          }}
        >
          <span class="res-ico">⛁</span>
          <span class="cname">Volumes</span>
          <span class="cnt">{volumes.length}</span>
        </button>
      {/if}
    </div>
  </div>

  <button
    type="button"
    class="v-resizer"
    aria-label="Resize Docker tree"
    onmousedown={startColResize}
  ></button>

  <!-- RIGHT COLUMN: Wide Detail Workspace (Logs / Inspect / Mounts / Env / Tables) -->
  <div class="right-detail">
    {#if selection.kind === "container" && selectedContainer}
      {@const c = selectedContainer}
      {@const st = stateClass(c.state)}
      <div class="detail-hdr">
        <div class="detail-id">
          <span class="dot {st}"></span>
          <span class="detail-name">{c.name}</span>
          <span class="detail-img">{c.image}</span>
          <span class="detail-status">{c.status}</span>
        </div>

        <div class="detail-acts">
          {#if st === "running"}
            <button
              type="button"
              class="mini-btn"
              onclick={() => void ide.dockerContainerAction(c.name, "stop")}
            >
              ■ Stop
            </button>
            <button
              type="button"
              class="mini-btn"
              onclick={() => void ide.dockerContainerAction(c.name, "restart")}
            >
              ↻ Restart
            </button>
            <button
              type="button"
              class="mini-btn accent"
              title="Open interactive bash/sh inside container"
              onclick={() => ide.openDockerExecTerminal(ide.dockerTargetHost, c.name)}
            >
              &gt;_ Exec
            </button>
          {:else}
            <button
              type="button"
              class="mini-btn ok"
              onclick={() => void ide.dockerContainerAction(c.name, "start")}
            >
              ▶ Start
            </button>
          {/if}
          <button
            type="button"
            class="mini-btn danger"
            onclick={() => void ide.dockerContainerAction(c.name, "rm")}
          >
            Remove
          </button>
        </div>
      </div>

      <div class="detail-subbar">
        <div class="dtabs">
          <button
            type="button"
            class="dtab"
            class:active={detailTab === "logs"}
            onclick={() => switchDetailTab("logs")}
          >
            Log
            {#if ide.dockerLogStream && ide.dockerLogStream.container === c.name && !ide.dockerLogStream.closed}
              <span class="live-dot"></span>
            {/if}
          </button>
          <button
            type="button"
            class="dtab"
            class:active={detailTab === "inspect"}
            onclick={() => switchDetailTab("inspect")}
          >
            Properties &amp; Ports
          </button>
          <button
            type="button"
            class="dtab"
            class:active={detailTab === "mounts"}
            onclick={() => switchDetailTab("mounts")}
          >
            Mounts
            {#if ide.dockerInspect?.name === c.name && (ide.dockerInspect.mounts ?? []).length > 0}
              <span class="cnt">{(ide.dockerInspect.mounts ?? []).length}</span>
            {/if}
          </button>
          <button
            type="button"
            class="dtab"
            class:active={detailTab === "env"}
            onclick={() => switchDetailTab("env")}
          >
            Env
            {#if ide.dockerInspect?.name === c.name && (ide.dockerInspect.env ?? []).length > 0}
              <span class="cnt">{(ide.dockerInspect.env ?? []).length}</span>
            {/if}
          </button>
        </div>

        <div class="dtools">
          {#if detailTab === "logs" || detailTab === "env"}
            <input
              class="dfilter"
              bind:value={detailFilter}
              placeholder={detailTab === "logs" ? "Filter logs..." : "Filter env..."}
            />
          {/if}
          {#if detailTab === "logs" && ide.dockerLogStream && ide.dockerLogStream.container === c.name}
            <button type="button" class="mini-btn" onclick={() => ide.toggleDockerLogsPause()}>
              {ide.dockerLogStream.paused ? "Resume" : "Pause"}
            </button>
            <button type="button" class="mini-btn" onclick={() => ide.clearDockerLogs()}>
              Clear
            </button>
            {#if ide.dockerLogStream.closed}
              <button
                type="button"
                class="mini-btn accent"
                onclick={() => void ide.streamDockerLogsInline(c.name, 250)}
              >
                Reconnect
              </button>
            {:else}
              <button type="button" class="mini-btn" onclick={() => void ide.stopDockerLogs()}>
                Stop
              </button>
            {/if}
          {/if}
        </div>
      </div>

      <div class="detail-body">
        {#if detailTab === "logs"}
          <div class="log-scroll" bind:this={logEl}>
            {#if filteredLogLines.length === 0}
              <div class="detail-empty">
                {ide.dockerLogStream?.container === c.name
                  ? "Waiting for container logs..."
                  : "Click Log to stream output."}
              </div>
            {:else}
              {#each filteredLogLines as line, idx (idx)}
                <div class="log-line">{line}</div>
              {/each}
            {/if}
          </div>
        {:else if !ide.dockerInspect || ide.dockerInspect.name !== c.name}
          <div class="detail-empty">Inspecting {c.name}...</div>
        {:else if detailTab === "inspect"}
          {@const info = ide.dockerInspect}
          <div class="inspect-scroll">
            <div class="kv-grid">
              <span class="k">Container ID</span><code class="v">{info.id}</code>
              <span class="k">Image</span><code class="v">{info.image}</code>
              <span class="k">State</span><code class="v">
                {info.state} (restarts: {info.restartCount})
              </code>
              <span class="k">Started At</span><code class="v">{info.startedAt || "—"}</code>
              <span class="k">Restart Policy</span><code class="v">
                {info.restartPolicy || "no"}
              </code>
              <span class="k">Command</span><code class="v">{info.command || "—"}</code>
              <span class="k">Ports</span>
              <div class="v-list">
                {#if (info.ports ?? []).length === 0}
                  <span class="muted">—</span>
                {:else}
                  {#each info.ports ?? [] as p (p)}
                    <code class="pill-code">{p}</code>
                  {/each}
                {/if}
              </div>
              <span class="k">Networks</span>
              <div class="v-list">
                {#if (info.networks ?? []).length === 0}
                  <span class="muted">—</span>
                {:else}
                  {#each info.networks ?? [] as n (n)}
                    <code class="pill-code">{n}</code>
                  {/each}
                {/if}
              </div>
            </div>
          </div>
        {:else if detailTab === "mounts"}
          {@const mounts = ide.dockerInspect.mounts ?? []}
          <div class="inspect-scroll">
            {#if mounts.length === 0}
              <div class="detail-empty">No mounts configured.</div>
            {:else}
              {#each mounts as m (m)}
                <div class="mono-row">{m}</div>
              {/each}
            {/if}
          </div>
        {:else}
          <div class="inspect-scroll">
            {#if filteredEnv.length === 0}
              <div class="detail-empty">No matching environment variables.</div>
            {:else}
              {#each filteredEnv as e (e)}
                <div class="mono-row">{e}</div>
              {/each}
            {/if}
          </div>
        {/if}
      </div>
    {:else if selection.kind === "images"}
      <div class="detail-hdr">
        <span class="detail-name">Docker Images ({filteredImages.length} / {images.length})</span>
        <input
          class="dfilter wide"
          bind:value={detailFilter}
          placeholder="Filter images by repository, tag or ID..."
        />
      </div>
      <div class="table-scroll">
        {#if filteredImages.length === 0}
          <div class="detail-empty">No images found.</div>
        {:else}
          <table class="res-table">
            <thead>
              <tr>
                <th>Repository</th>
                <th>Tag</th>
                <th>ID</th>
                <th>Size</th>
                <th>Created</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {#each filteredImages as im (`${im.id}:${im.repository}:${im.tag}`)}
                <tr>
                  <td class="mono">{im.repository}</td>
                  <td class="mono tag">{im.tag}</td>
                  <td class="mono muted">{im.id}</td>
                  <td class="mono">{im.size}</td>
                  <td class="muted">{im.created}</td>
                  <td class="act-col">
                    <button
                      type="button"
                      class="mini-btn danger"
                      onclick={() =>
                        void ide.removeDockerImage(im.id, false, `${im.repository}:${im.tag}`)}
                    >
                      Remove
                    </button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        {/if}
      </div>
    {:else if selection.kind === "volumes"}
      <div class="detail-hdr">
        <span class="detail-name">
          Docker Volumes ({filteredVolumes.length} / {volumes.length})
        </span>
        <input class="dfilter wide" bind:value={detailFilter} placeholder="Filter volumes..." />
      </div>
      <div class="table-scroll">
        {#if filteredVolumes.length === 0}
          <div class="detail-empty">No volumes found.</div>
        {:else}
          <table class="res-table">
            <thead>
              <tr>
                <th>Volume Name</th>
                <th>Driver</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {#each filteredVolumes as v (v.name)}
                <tr>
                  <td class="mono">{v.name}</td>
                  <td class="muted">{v.driver}</td>
                  <td class="act-col">
                    <button
                      type="button"
                      class="mini-btn danger"
                      onclick={() => void ide.removeDockerVolume(v.name)}
                    >
                      Remove
                    </button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        {/if}
      </div>
    {:else}
      <div class="detail-empty">
        Select a container, Images, or Volumes from the list on the left.
      </div>
    {/if}
  </div>
</div>

<style>
  .docker-services {
    width: 100%;
    height: 100%;
    display: flex;
    overflow: hidden;
    background: var(--bg-editor);
  }

  .left-tree {
    flex-shrink: 0;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    overflow: hidden;
  }

  .tree-top {
    padding: 6px;
    border-bottom: 1px solid var(--border-subtle);
    display: flex;
    flex-direction: column;
    gap: 5px;
    flex-shrink: 0;
  }

  .host-row {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .ssh-tag {
    font-family: var(--font-mono);
    font-size: 9px;
    font-weight: 700;
    padding: 0 4px;
    height: 16px;
    line-height: 16px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--green) 18%, transparent);
    border: 1px solid color-mix(in srgb, var(--green) 45%, transparent);
    color: var(--green);
    flex-shrink: 0;
  }

  .host-select {
    flex: 1;
    min-width: 0;
    height: 22px;
    padding: 0 20px 0 5px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    background-color: var(--bg-editor);
    color: var(--text-primary);
    font-size: 11px;
    outline: none;
  }

  .icon-btn {
    width: 22px;
    height: 22px;
    border-radius: 3px;
    font-size: 12px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .icon-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .tree-filter {
    width: 100%;
    height: 21px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 11px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .tree-filter:focus,
  .dfilter:focus {
    border-color: var(--accent);
  }

  .tree-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 4px 4px 10px;
  }

  .sec-hdr {
    padding: 4px 6px 2px;
    font-size: 9.5px;
    font-weight: 700;
    letter-spacing: 0.06em;
    color: var(--text-muted);
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .sec-divider {
    height: 1px;
    margin: 6px 4px;
    background: var(--border-subtle);
  }

  .stack-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 22px;
    padding: 0 4px;
    border-radius: 3px;
  }

  .stack-row:hover {
    background: color-mix(in srgb, var(--text-primary) 4%, transparent);
  }

  .stack-toggle {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 4px;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-secondary);
    text-align: left;
  }

  .chev {
    font-size: 10px;
    color: var(--text-muted);
  }

  .stack-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .stack-acts {
    display: none;
    gap: 2px;
  }

  .stack-row:hover .stack-acts {
    display: inline-flex;
  }

  .sact {
    width: 17px;
    height: 17px;
    border-radius: 2px;
    font-size: 9px;
    color: var(--text-muted);
  }

  .sact:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .tree-item {
    width: 100%;
    height: 23px;
    padding: 0 6px 0 18px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    gap: 6px;
    text-align: left;
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .tree-item.root-item {
    padding-left: 8px;
    font-weight: 500;
  }

  .tree-item:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .tree-item.selected {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .res-ico {
    font-size: 11px;
    color: var(--text-muted);
    width: 12px;
    text-align: center;
  }

  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex-shrink: 0;
  }

  .dot.running {
    background: var(--green);
    box-shadow: 0 0 4px color-mix(in srgb, var(--green) 50%, transparent);
  }

  .dot.paused {
    background: var(--yellow);
  }

  .dot.stopped {
    background: var(--border-strong);
  }

  .cname {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cstate {
    font-family: var(--font-mono);
    font-size: 9.5px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .cnt {
    font-family: var(--font-mono);
    font-size: 9.5px;
    padding: 0 4px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--text-primary) 6%, transparent);
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .v-resizer {
    flex: 0 0 3px;
    background: var(--border-subtle);
    cursor: col-resize;
  }

  .v-resizer:hover {
    background: var(--accent-fill);
  }

  .right-detail {
    flex: 1;
    min-width: 0;
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .detail-hdr {
    height: 30px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .detail-id {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .detail-name {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-primary);
    white-space: nowrap;
  }

  .detail-img {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .detail-status {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    white-space: nowrap;
  }

  .detail-acts {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
  }

  .detail-subbar {
    height: 26px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .dtabs {
    display: flex;
    align-items: stretch;
    height: 100%;
    gap: 2px;
  }

  .dtab {
    height: 100%;
    padding: 0 9px;
    font-size: 11px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    gap: 5px;
    position: relative;
  }

  .dtab:hover {
    color: var(--text-secondary);
  }

  .dtab.active {
    color: var(--text-primary);
  }

  .dtab.active::after {
    content: "";
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 2px;
    background: var(--accent-fill);
  }

  .live-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--green);
  }

  .dtools {
    display: flex;
    align-items: center;
    gap: 5px;
  }

  .dfilter {
    height: 19px;
    width: 170px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid var(--border-strong);
    background: var(--bg-editor);
    color: var(--text-primary);
    font-size: 11px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .dfilter.wide {
    width: 260px;
  }

  .mini-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 10.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .mini-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .mini-btn.accent {
    background: color-mix(in srgb, var(--accent) 16%, transparent);
    border-color: color-mix(in srgb, var(--accent) 45%, transparent);
    color: var(--accent-text);
  }

  .mini-btn.ok {
    background: color-mix(in srgb, var(--green) 16%, transparent);
    border-color: color-mix(in srgb, var(--green) 45%, transparent);
    color: var(--green);
  }

  .mini-btn.danger:hover {
    background: color-mix(in srgb, var(--red) 20%, transparent);
    border-color: color-mix(in srgb, var(--red) 50%, transparent);
    color: var(--red);
  }

  .detail-body {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .log-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 6px 10px;
    background: var(--bg-editor);
    font-family: var(--font-mono);
    font-size: 11px;
    -webkit-user-select: text;
    user-select: text;
  }

  .log-line {
    white-space: pre-wrap;
    word-break: break-word;
    line-height: 1.45;
    color: var(--text-secondary);
  }

  .inspect-scroll,
  .table-scroll {
    flex: 1;
    overflow: auto;
    padding: 10px 12px;
    -webkit-user-select: text;
    user-select: text;
  }

  .kv-grid {
    display: grid;
    grid-template-columns: 120px 1fr;
    gap: 6px 12px;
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

  .v-list {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .pill-code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    padding: 1px 6px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--accent) 12%, transparent);
    border: 1px solid color-mix(in srgb, var(--accent) 25%, transparent);
    color: var(--accent-text);
  }

  .mono-row {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    padding: 3px 0;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 3%, transparent);
    word-break: break-all;
  }

  .res-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 11.5px;
  }

  .res-table th {
    text-align: left;
    font-size: 10px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-muted);
    padding: 5px 8px;
    border-bottom: 1px solid var(--border-subtle);
    position: sticky;
    top: 0;
    background: var(--bg-editor);
  }

  .res-table td {
    padding: 5px 8px;
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 3%, transparent);
    color: var(--text-primary);
  }

  .res-table tr:hover td {
    background: color-mix(in srgb, var(--text-primary) 3%, transparent);
  }

  .mono {
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .tag {
    color: var(--accent-text);
  }

  .muted {
    color: var(--text-muted);
  }

  .act-col {
    text-align: right;
    width: 72px;
  }

  .tree-empty,
  .detail-empty {
    padding: 14px 12px;
    font-size: 12px;
    color: var(--text-muted);
  }

  .err-box {
    margin: 6px;
    padding: 8px;
    border-radius: 4px;
    border: 1px solid color-mix(in srgb, var(--red) 35%, transparent);
    background: color-mix(in srgb, var(--red) 8%, transparent);
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .err-title {
    font-size: 11px;
    font-weight: 600;
    color: var(--red);
  }

  .err-msg {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-secondary);
    word-break: break-word;
  }

  /* Narrow tool window (left/right dock, small float): containers above, details below. */
  @container toolwin (max-width: 640px) {
    .docker-services {
      flex-direction: column;
    }

    .left-tree {
      width: 100% !important;
      height: 40%;
      min-height: 90px;
      max-height: 80%;
      flex: none;
      resize: vertical;
      border-bottom: 1px solid var(--border-subtle);
    }

    .v-resizer {
      display: none;
    }

    .right-detail {
      flex: 1;
      height: auto;
      min-height: 0;
    }
  }
</style>
