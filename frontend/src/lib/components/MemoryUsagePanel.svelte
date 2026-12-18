<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import type { MemoryHint, MemorySample } from "../../../bindings/scarp/internal/diag/models";

  let livePoll = $state(true);

  const u = $derived(ide.resourceUsage);

  $effect(() => {
    void ide.refreshResourceUsage();
    if (!livePoll) return;
    const timer = setInterval(() => {
      void ide.refreshResourceUsage(true);
    }, 3000);
    return () => clearInterval(timer);
  });

  const CHART_W = 600;
  const CHART_H = 110;

  const HINT_ACTION_LABELS: Record<string, string> = {
    gc: "Run GC",
    "drop-index": "Drop index",
    "drop-inactive-indexes": "Drop all",
    "raise-limit": "Raise limit",
  };

  const WEBKIT_HINTS: Record<string, string> = {
    WebContent: "Runs the UI: DOM, JavaScript, editor tabs, terminal scrollback.",
    GPU: "Compositing and drawing of the UI.",
    Networking: "Loads the UI's resources.",
  };

  const history = $derived<MemorySample[]>(u?.history ?? []);
  const historyMinutes = $derived(
    history.length > 1
      ? Math.max(
          1,
          Math.round((history[history.length - 1].atUnixMs - history[0].atUnixMs) / 60000),
        )
      : 0,
  );
  const chartMax = $derived(
    Math.max(
      1,
      ...history.map((s) => Math.max(s.totalBytes, s.coreBytes, s.webViewBytes, s.goHeapBytes)),
    ),
  );

  // The Go soft memory limit; none (MaxInt64) or unknown is 0.
  const goLimit = $derived.by(() => {
    const l = u?.goMemory?.limitBytes ?? 0;
    return l > 0 && l < 1e15 ? l : 0;
  });
  const limitY = $derived(
    goLimit > 0 && goLimit <= chartMax * 1.08
      ? CHART_H - (goLimit / (chartMax * 1.08)) * CHART_H
      : null,
  );

  function points(pick: (s: MemorySample) => number): [number, number][] {
    const n = history.length;
    return history.map((s, i) => [
      (i / Math.max(1, n - 1)) * CHART_W,
      CHART_H - (pick(s) / (chartMax * 1.08)) * CHART_H,
    ]);
  }

  function linePath(pick: (s: MemorySample) => number): string {
    return points(pick)
      .map(([x, y], i) => `${i === 0 ? "M" : "L"}${x.toFixed(1)},${y.toFixed(1)}`)
      .join(" ");
  }

  function areaPath(pick: (s: MemorySample) => number): string {
    const line = linePath(pick);
    return line ? `${line} L${CHART_W},${CHART_H} L0,${CHART_H} Z` : "";
  }

  const heapRows = $derived.by(() => {
    const b = u?.goBreakdown;
    if (!b) return [];
    return [
      {
        key: "index",
        label: "Symbol indexes",
        bytes: b.symbolIndexBytes,
        cls: "seg-lsp",
        hint: "In-memory indexes for Cmd+Click and Search Everywhere, one per open project.",
      },
      {
        key: "live",
        label: "Other live data",
        bytes: b.otherLiveBytes,
        cls: "seg-core",
        hint: "Git, file tree, terminals, caches and garbage not collected yet.",
      },
      {
        key: "free",
        label: "Freed, not returned",
        bytes: b.freeHeldBytes,
        cls: "seg-free",
        hint: "Freed by Go but still mapped; returned to macOS over a few minutes or by Run GC.",
      },
      {
        key: "stacks",
        label: "Goroutine stacks",
        bytes: b.stackBytes,
        cls: "seg-term",
        hint: "Stacks of running goroutines.",
      },
      {
        key: "runtime",
        label: "Runtime metadata",
        bytes: b.runtimeBytes,
        cls: "seg-heap",
        hint: "GC bitmaps, span tables and other Go runtime structures.",
      },
    ];
  });
  const heapTotal = $derived(Math.max(1, ...heapRows.map((r) => r.bytes)));

  function runHint(h: MemoryHint) {
    if (h.action === "gc") void ide.runMemoryGC();
    else if (h.action === "drop-index") {
      const name = u?.projects?.find((p) => p.root === h.target)?.name ?? h.target;
      void ide.clearProjectIndexCache(h.target, name);
    } else if (h.action === "drop-inactive-indexes") void ide.dropInactiveIndexes();
    else if (h.action === "raise-limit") void ide.raiseMemoryLimit(Number(h.target));
  }

  function formatBytes(bytes: number): string {
    if (!bytes || bytes <= 0) return "0 B";
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  }

  function pct(part: number, total: number): number {
    if (!total || total <= 0 || !part || part <= 0) return 0;
    return Math.min(100, Math.max(1.5, (part / total) * 100));
  }
</script>

<div class="usage-hdr">
  <div class="sec-title" style="margin-bottom:0">Memory &amp; Storage Diagnostics</div>
  <div class="usage-tools">
    <label class="live-chk">
      <input type="checkbox" bind:checked={livePoll} />
      <span>Live (3s)</span>
    </label>
    <button
      type="button"
      class="copy-btn"
      disabled={ide.usageLoading}
      onclick={() => void ide.runMemoryGC()}
    >
      Run GC
    </button>
    <button
      type="button"
      class="copy-btn"
      disabled={ide.usageLoading}
      onclick={() => void ide.refreshResourceUsage()}
    >
      {ide.usageLoading ? "..." : "↻ Refresh"}
    </button>
  </div>
</div>

{#if !u}
  <div class="usage-loading">Measuring memory and disk cache...</div>
{:else}
  {@const mem = u.memory}
  {@const localRows = (u.projects ?? []).map((p) => {
    const ui = ide.estimateProjectUIBufferBytes(p.root);
    return {
      ...p,
      remoteHost: "",
      uiTabs: ui.tabsCount,
      uiBytes: ui.bytes,
      combinedRam: p.totalRamBytes + ui.bytes,
    };
  })}
  {@const remoteRows = ide.projects
    .filter((rp) => !!rp.remoteHost)
    .map((rp) => {
      const ui = ide.estimateProjectUIBufferBytes(rp.info.root);
      return {
        root: rp.info.root,
        name: rp.info.name,
        active: rp.info.root === ide.activeProjectRoot,
        remoteHost: rp.remoteHost ?? "",
        indexFiles: 0,
        indexSymbols: 0,
        indexRamBytes: 0,
        lspServers: [],
        lspRamBytes: 0,
        totalRamBytes: 0,
        historyDiskBytes: 0,
        historySnapshots: 0,
        uiTabs: ui.tabsCount,
        uiBytes: ui.bytes,
        combinedRam: ui.bytes,
      };
    })}
  {@const projRows = [...localRows, ...remoteRows]}
  {@const maxProjRam = Math.max(1, ...projRows.map((r) => r.combinedRam))}

  <div class="kpi-grid">
    <div class="kpi-card">
      <div class="kpi-lbl">
        Total ({mem.metric === "footprint" ? "footprint" : "RSS"})
      </div>
      <div class="kpi-val">{formatBytes(mem.totalAppBytes)}</div>
      <div class="kpi-sub">
        Peak {formatBytes(u.peaks?.totalBytes ?? 0)} · PID {mem.mainPid} · {mem.goroutines} goroutines
      </div>
    </div>
    <div class="kpi-card">
      <div class="kpi-lbl">Scarp Core (Go)</div>
      <div class="kpi-val">{formatBytes(mem.mainProcessBytes)}</div>
      <div class="kpi-sub">
        Peak {formatBytes(u.peaks?.coreBytes ?? 0)} · heap {formatBytes(mem.goHeapAllocBytes)}
      </div>
      <div
        class="kpi-sub"
        class:kpi-warn={u.goMemory?.pressure}
        title="Share of Scarp's processor time the Go garbage collector took over the last minute, and the memory limit it works under"
      >
        GC {Math.round(u.goMemory?.gcPercent ?? 0)}% of CPU · limit {goLimit
          ? formatBytes(goLimit)
          : "none"}
      </div>
    </div>
    <div class="kpi-card">
      <div class="kpi-lbl">WebView (UI)</div>
      <div class="kpi-val">{formatBytes(mem.webViewBytes)}</div>
      <div class="kpi-sub">
        Peak {formatBytes(u.peaks?.webViewBytes ?? 0)} · {(mem.webViewProcesses ?? []).length} processes
      </div>
    </div>
  </div>

  <div class="chart-box">
    <div class="chart-hdr">
      <span class="chart-title">Last {historyMinutes} min</span>
      <span class="chart-legend">
        <span><i class="lg-dot seg-total"></i>Core + WebView</span>
        <span><i class="lg-dot seg-core"></i>Core</span>
        <span><i class="lg-dot seg-web"></i>WebView</span>
        <span><i class="lg-dot seg-heap"></i>Go heap</span>
        {#if limitY !== null}<span><i class="lg-dash"></i>Go limit</span>{/if}
      </span>
      <span class="chart-max">max {formatBytes(chartMax)}</span>
    </div>
    {#if history.length < 2}
      <div class="usage-empty">Collecting samples (one every 5 seconds)...</div>
    {:else}
      <svg
        class="chart"
        viewBox="0 0 {CHART_W} {CHART_H}"
        preserveAspectRatio="none"
        role="img"
        aria-label="Memory over time"
      >
        {#each [0.25, 0.5, 0.75] as g (g)}
          <line class="grid" x1="0" x2={CHART_W} y1={CHART_H * g} y2={CHART_H * g} />
        {/each}
        <path class="area-total" d={areaPath((s) => s.totalBytes)} />
        <path class="line line-total" d={linePath((s) => s.totalBytes)} />
        <path class="line line-core" d={linePath((s) => s.coreBytes)} />
        <path class="line line-web" d={linePath((s) => s.webViewBytes)} />
        <path class="line line-heap" d={linePath((s) => s.goHeapBytes)} />
        {#if limitY !== null}
          <line class="limit" x1="0" x2={CHART_W} y1={limitY} y2={limitY} />
        {/if}
      </svg>
    {/if}
  </div>

  <div class="ram-bar-box">
    <div class="ram-bar" title="Total memory: core, WebView, language servers and terminals">
      {#if mem.mainProcessBytes > 0}
        <div
          class="seg seg-core"
          style:width={`${pct(mem.mainProcessBytes, mem.totalAppBytes)}%`}
        ></div>
      {/if}
      {#if mem.webViewBytes > 0}
        <div class="seg seg-web" style:width={`${pct(mem.webViewBytes, mem.totalAppBytes)}%`}></div>
      {/if}
      {#if mem.lspServersBytes > 0}
        <div
          class="seg seg-lsp"
          style:width={`${pct(mem.lspServersBytes, mem.totalAppBytes)}%`}
        ></div>
      {/if}
      {#if mem.terminalsBytes > 0}
        <div
          class="seg seg-term"
          style:width={`${pct(mem.terminalsBytes, mem.totalAppBytes)}%`}
        ></div>
      {/if}
    </div>
    <div class="ram-legend">
      <span>
        <i class="lg-dot seg-core"></i>Scarp Core:
        <strong>{formatBytes(mem.mainProcessBytes)}</strong>
      </span>
      <span
        title={(mem.webViewProcesses ?? [])
          .map((p) => `${p.name} (PID ${p.pid}): ${formatBytes(p.bytes)}`)
          .join("\n")}
      >
        <i class="lg-dot seg-web"></i>WebView:
        <strong>{formatBytes(mem.webViewBytes)}</strong>
      </span>
      <span>
        <i class="lg-dot seg-lsp"></i>LSP Servers:
        <strong>{formatBytes(mem.lspServersBytes)}</strong>
      </span>
      <span title="Shells, dev servers, workers and other programs started in Scarp terminals">
        <i class="lg-dot seg-term"></i>Terminals:
        <strong>{formatBytes(mem.terminalsBytes)}</strong>
      </span>
    </div>
  </div>

  <div class="split">
    <div class="panel">
      <div class="panel-title">
        Go heap breakdown
        <span class="pm-dim">
          held from OS {formatBytes(mem.goRetainedBytes)}{#if mem.goMemoryLimitBytes > 0}
            · limit {formatBytes(mem.goMemoryLimitBytes)}{/if}
        </span>
      </div>
      {#each heapRows as r (r.key)}
        <div class="brk-row" title={r.hint}>
          <span class="brk-k"><i class="lg-dot {r.cls}"></i>{r.label}</span>
          <span class="brk-bar">
            <span class="brk-fill {r.cls}" style:width={`${pct(r.bytes, heapTotal)}%`}></span>
          </span>
          <span class="brk-v">{formatBytes(r.bytes)}</span>
        </div>
      {/each}
    </div>
    <div class="panel">
      <div class="panel-title">
        WebView processes
        <span class="pm-dim">run by macOS WebKit for the UI</span>
      </div>
      {#if (mem.webViewProcesses ?? []).length === 0}
        <div class="usage-empty">No separate UI processes found.</div>
      {:else}
        {#each mem.webViewProcesses ?? [] as wp (wp.pid)}
          <div class="brk-row" title={WEBKIT_HINTS[wp.name] ?? ""}>
            <span class="brk-k">
              <i class="lg-dot seg-web"></i>{wp.name} <span class="pm-dim">PID {wp.pid}</span>
            </span>
            <span class="brk-bar">
              <span class="brk-fill seg-web" style:width={`${pct(wp.bytes, mem.webViewBytes)}%`}
              ></span>
            </span>
            <span class="brk-v">{formatBytes(wp.bytes)}</span>
          </div>
        {/each}
      {/if}
    </div>
  </div>

  <div class="sub-hdr">What can be freed</div>
  {#if (u.hints ?? []).length === 0}
    <div class="usage-empty">Nothing worth freeing right now.</div>
  {:else}
    <div class="hint-list">
      {#each u.hints ?? [] as h (h.id)}
        <div class="hint" class:warn={h.severity === "warn"}>
          <div class="hint-info">
            <div class="hint-title">{h.title}</div>
            {#if h.detail}<div class="hint-detail">{h.detail}</div>{/if}
          </div>
          <span class="hint-bytes">{formatBytes(h.bytes)}</span>
          {#if h.action}
            <button
              type="button"
              class="copy-btn"
              disabled={ide.usageLoading}
              onclick={() => runHint(h)}
            >
              {HINT_ACTION_LABELS[h.action] ?? "Free"}
            </button>
          {/if}
        </div>
      {/each}
    </div>
  {/if}

  <div class="sub-hdr">Open Projects ({projRows.length})</div>
  {#if projRows.length === 0}
    <div class="usage-empty">No open projects.</div>
  {:else}
    <div class="proj-list">
      {#each projRows as p (p.root)}
        <div class="proj-card" class:active={p.active}>
          <div class="proj-top">
            <div class="proj-id">
              <span class="proj-name">{p.name}</span>
              {#if p.active}
                <span class="active-pill">Active</span>
              {/if}
              <span class="proj-path" title={p.root}>{p.root}</span>
            </div>
            <div class="proj-total">{formatBytes(p.combinedRam)} RAM</div>
          </div>

          <div class="proj-meter">
            <div class="proj-meter-fill" style:width={`${pct(p.combinedRam, maxProjRam)}%`}></div>
          </div>

          <div class="proj-metrics">
            <div class="pm-item">
              <span class="pm-k">LSP Servers</span>
              <span class="pm-v">
                {formatBytes(p.lspRamBytes)}
                {#if (p.lspServers ?? []).length > 0}
                  <span class="pm-dim">
                    ({(p.lspServers ?? [])
                      .map((s) => `${s.serverName} ${formatBytes(s.rssBytes)}`)
                      .join(", ")})
                  </span>
                {:else}
                  <span class="pm-dim">(none running)</span>
                {/if}
              </span>
            </div>

            <div class="pm-item">
              <span class="pm-k">Symbol Index</span>
              <span class="pm-v">
                {formatBytes(p.indexRamBytes)}
                <span class="pm-dim">
                  ({p.indexFiles} files · {p.indexSymbols} symbols)
                </span>
                {#if p.indexRamBytes > 0}
                  <button
                    type="button"
                    class="inline-act"
                    onclick={() => void ide.clearProjectIndexCache(p.root, p.name)}
                  >
                    Drop Index
                  </button>
                {/if}
              </span>
            </div>

            <div class="pm-item">
              <span class="pm-k">Editor Buffers</span>
              <span class="pm-v">
                {formatBytes(p.uiBytes)}
                <span class="pm-dim">
                  ({p.uiTabs} open {p.uiTabs === 1 ? "tab" : "tabs"} + tree/git state)
                </span>
              </span>
            </div>

            <div class="pm-item">
              <span class="pm-k">Disk (Local History)</span>
              <span class="pm-v">
                {formatBytes(p.historyDiskBytes)}
                <span class="pm-dim">({p.historySnapshots} snapshots)</span>
                {#if p.historyDiskBytes > 0}
                  <button
                    type="button"
                    class="inline-act danger"
                    onclick={() => void ide.clearProjectHistoryCache(p.root, p.name)}
                  >
                    Clear
                  </button>
                {/if}
              </span>
            </div>
          </div>
        </div>
      {/each}
    </div>
  {/if}

  <div class="sub-hdr">Application Cache &amp; Storage</div>
  <div class="cache-list">
    {#each u.caches ?? [] as c (c.key)}
      <div class="cache-row">
        <div class="cache-info">
          <div class="cache-lbl">
            {c.label}
            <span class="pm-dim">
              ({c.fileCount}
              {c.key === "local-history" ? "snapshots" : "files"})
            </span>
            {#if c.key === "local-history" && u.closedHistoryBytes > 0}
              <span class="pm-dim">
                · closed projects: {formatBytes(u.closedHistoryBytes)}
              </span>
            {/if}
          </div>
          <div class="cache-path" title={c.path}>{c.path || "—"}</div>
        </div>
        <div class="cache-right">
          <span class="cache-size">{formatBytes(c.bytes)}</span>
          {#if c.clearable && c.bytes > 0}
            <button
              type="button"
              class="copy-btn danger-btn"
              onclick={() => {
                if (c.key === "local-history") void ide.clearAllHistoryCache();
                if (c.key === "language-tools") void ide.clearManagedToolsDiskCache();
                if (c.key === "webkit-cache") void ide.clearWebKitDiskCache();
              }}
            >
              Clear
            </button>
          {/if}
        </div>
      </div>
    {/each}
  </div>

  {#if (u.terminals ?? []).length > 0}
    <div class="sub-hdr">
      Active Terminals &amp; SSH Sessions ({(u.terminals ?? []).length})
    </div>
    <div class="cache-list">
      {#each u.terminals ?? [] as t (t.id)}
        <div class="cache-row">
          <div class="cache-info">
            <div class="cache-lbl">
              {t.shell} <span class="pm-dim">PID {t.pid}</span>
            </div>
            <div class="cache-path">{t.cwd}</div>
            {#if (t.topProcesses ?? []).length > 1}
              <div class="term-procs">
                {#each t.topProcesses ?? [] as p (p.pid)}
                  <span title={`PID ${p.pid}`}>{p.name} <b>{formatBytes(p.bytes)}</b></span>
                {/each}
              </div>
            {/if}
          </div>
          <span class="cache-size">{formatBytes(t.rssBytes)}</span>
        </div>
      {/each}
    </div>
  {/if}
{/if}

<style>
  .usage-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-bottom: 12px;
  }

  .usage-tools {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .usage-loading,
  .usage-empty {
    font-size: 12px;
    color: var(--text-muted);
    padding: 10px 0;
  }

  .sec-title {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--text-primary);
    padding-bottom: 6px;
    border-bottom: 1px solid var(--border-strong);
    margin-bottom: 2px;
  }

  .sub-hdr {
    margin: 6px 0 6px;
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
  }

  .copy-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 10.5px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .copy-btn:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .seg-total {
    background: var(--text-secondary);
  }

  .seg-heap {
    background: var(--yellow);
  }

  .seg-free {
    background: var(--text-muted);
  }

  .chart-box,
  .panel {
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    margin-bottom: 12px;
  }

  .chart-hdr {
    display: flex;
    align-items: center;
    gap: 12px;
    font-size: 11px;
    color: var(--text-secondary);
    margin-bottom: 6px;
  }

  .chart-title {
    font-weight: 600;
    color: var(--text-primary);
  }

  .chart-legend {
    display: flex;
    gap: 10px;
    flex: 1;
  }

  .chart-max {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .chart {
    width: 100%;
    height: 110px;
    display: block;
  }

  .chart .grid {
    stroke: var(--border-strong);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
  }

  .chart .line {
    fill: none;
    stroke-width: 1.6;
    vector-effect: non-scaling-stroke;
  }

  .chart .area-total {
    fill: color-mix(in srgb, var(--text-secondary) 10%, transparent);
  }

  .line-total {
    stroke: var(--text-secondary);
  }

  .line-core {
    stroke: var(--accent-fill);
  }

  .line-web {
    stroke: var(--cyan);
  }

  .line-heap {
    stroke: var(--yellow);
  }

  .chart .limit {
    stroke: var(--yellow);
    stroke-width: 1;
    stroke-dasharray: 4 3;
    opacity: 0.8;
    vector-effect: non-scaling-stroke;
  }

  .lg-dash {
    display: inline-block;
    width: 10px;
    height: 0;
    margin-right: 4px;
    vertical-align: middle;
    border-top: 1px dashed var(--yellow);
  }

  .kpi-sub.kpi-warn {
    color: var(--yellow);
  }

  .split {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
  }

  .panel-title {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-primary);
    margin-bottom: 6px;
  }

  .brk-row {
    display: grid;
    grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr) 64px;
    align-items: center;
    gap: 8px;
    padding: 2px 0;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .brk-k {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .brk-bar {
    height: 5px;
    border-radius: 3px;
    background: var(--bg-active);
    overflow: hidden;
  }

  .brk-fill {
    display: block;
    height: 100%;
  }

  .brk-v {
    font-family: var(--font-mono);
    font-size: 10.5px;
    text-align: right;
    color: var(--text-primary);
  }

  .hint-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 12px;
  }

  .hint {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 7px 10px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-left: 3px solid var(--accent-fill);
  }

  .hint.warn {
    border-left-color: var(--yellow);
  }

  .hint-info {
    flex: 1;
    min-width: 0;
  }

  .hint-title {
    font-size: 12px;
    color: var(--text-primary);
  }

  .hint-detail {
    font-size: 11px;
    color: var(--text-muted);
    margin-top: 2px;
    line-height: 1.4;
  }

  .hint-bytes {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-primary);
  }

  .live-chk {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--text-muted);
    margin-right: 4px;
  }

  .kpi-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
    margin-bottom: 10px;
  }

  .kpi-card {
    padding: 9px 11px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .kpi-lbl {
    font-size: 10.5px;
    color: var(--text-muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .kpi-val {
    font-family: var(--font-mono);
    font-size: 17px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .kpi-sub {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ram-bar-box {
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    margin-bottom: 12px;
  }

  .ram-bar {
    height: 8px;
    border-radius: 4px;
    background: var(--bg-active);
    overflow: hidden;
    display: flex;
    margin-bottom: 7px;
  }

  .seg {
    height: 100%;
  }

  .seg-core {
    background: var(--accent-fill);
  }

  .seg-web {
    background: var(--cyan);
  }

  .seg-lsp {
    background: var(--purple);
  }

  .seg-term {
    background: var(--green);
  }

  .term-procs {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 12px;
    margin-top: 3px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .term-procs b {
    font-weight: 500;
    color: var(--text-secondary);
  }

  .ram-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .ram-legend strong {
    font-family: var(--font-mono);
    font-weight: 600;
    color: var(--text-primary);
  }

  .lg-dot {
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    margin-right: 5px;
  }

  .proj-list,
  .cache-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 12px;
  }

  .proj-card {
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .proj-card.active {
    border-color: color-mix(in srgb, var(--accent) 45%, transparent);
  }

  .proj-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .proj-id {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .proj-name {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
    flex-shrink: 0;
  }

  .active-pill {
    font-size: 9.5px;
    padding: 0 5px;
    height: 15px;
    line-height: 15px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .proj-path {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .proj-total {
    font-family: var(--font-mono);
    font-size: 12px;
    font-weight: 600;
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .proj-meter {
    height: 4px;
    border-radius: 2px;
    background: var(--bg-active);
    overflow: hidden;
  }

  .proj-meter-fill {
    height: 100%;
    border-radius: 2px;
    background: linear-gradient(90deg, var(--accent), var(--purple));
  }

  .proj-metrics {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 4px 12px;
    font-size: 11px;
  }

  .pm-item {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 0;
  }

  .pm-k {
    font-size: 10px;
    color: var(--text-muted);
  }

  .pm-v {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-primary);
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
  }

  .pm-dim {
    color: var(--text-muted);
    font-size: 10px;
  }

  .inline-act {
    height: 16px;
    padding: 0 5px;
    border-radius: 2px;
    font-family: var(--font-ui);
    font-size: 9.5px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
  }

  .inline-act:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .inline-act.danger:hover,
  .danger-btn:hover {
    background: color-mix(in srgb, var(--red) 22%, transparent);
    border-color: color-mix(in srgb, var(--red) 55%, transparent);
    color: var(--red);
  }

  .cache-row {
    padding: 7px 10px;
    border-radius: 4px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }

  .cache-info {
    min-width: 0;
    flex: 1;
  }

  .cache-lbl {
    font-size: 12px;
    color: var(--text-primary);
  }

  .cache-path {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cache-right {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-shrink: 0;
  }

  .cache-size {
    font-family: var(--font-mono);
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-primary);
  }
</style>
