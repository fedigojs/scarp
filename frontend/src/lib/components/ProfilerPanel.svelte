<script lang="ts">
  import { ide } from "../state/ide.svelte";

  let viewMode = $state<"hotspots" | "raw">("hotspots");
  let sortBy = $state<"self" | "total">("self");
  let userCodeOnly = $state(false);
  let filter = $state("");

  let report = $derived(ide.profileReport);

  let visibleHotspots = $derived.by(() => {
    if (!report?.hotspots) return [];
    const q = filter.trim().toLowerCase();
    let list = report.hotspots.filter((h) => {
      if (userCodeOnly && !h.isUserCode) return false;
      if (q && !h.function.toLowerCase().includes(q) && !h.displayFile.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
    list = [...list].sort((a, b) =>
      sortBy === "self" ? b.selfValue - a.selfValue : b.totalValue - a.totalValue,
    );
    return list;
  });

  function jumpToHotspot(filePath: string, line: number) {
    if (!filePath || filePath.startsWith("<")) return;
    void ide.openFileAt(filePath, Math.max(1, line), 1);
  }
</script>

<div class="pf-shell">
  <div class="pf-toolbar">
    <div class="tb-left">
      <div class="mode-seg">
        <button
          type="button"
          class="seg-btn"
          class:active={ide.profileMode === "cpu"}
          onclick={() => (ide.profileMode = "cpu")}
        >
          CPU
        </button>
        <button
          type="button"
          class="seg-btn"
          class:active={ide.profileMode === "memory"}
          onclick={() => (ide.profileMode = "memory")}
        >
          Memory
        </button>
      </div>

      {#if ide.profileRunning}
        <button type="button" class="tb-btn danger" onclick={() => void ide.stopProfile()}>
          ■ Stop
        </button>
      {:else}
        <button
          type="button"
          class="tb-btn primary"
          onclick={() => void ide.runProfile(ide.profileMode)}
        >
          ▶ Profile Active File ({ide.profileMode.toUpperCase()})
        </button>
      {/if}

      <span class="sep"></span>

      <input
        class="flt-inp"
        bind:value={filter}
        placeholder="Filter function or file..."
        spellcheck="false"
      />
      <label class="chk" title="Hide stdlib / runtime frames and show only project code">
        <input type="checkbox" bind:checked={userCodeOnly} />
        <span>My Code</span>
      </label>
    </div>

    <div class="tb-right">
      {#if report}
        <span class="meta-pill">{report.tool}</span>
        <span class="meta-pill hi">Total: {report.totalLabel}</span>
        <span class="meta-dim">{report.durationMs}ms</span>
      {/if}
      <button
        type="button"
        class="tab-btn"
        class:active={viewMode === "hotspots"}
        onclick={() => (viewMode = "hotspots")}
      >
        Hotspots
      </button>
      <button
        type="button"
        class="tab-btn"
        class:active={viewMode === "raw"}
        onclick={() => (viewMode = "raw")}
      >
        Raw Log
      </button>
    </div>
  </div>

  {#if ide.profileRunning}
    <div class="empty">
      Profiling <code>{ide.activeTab?.name || "active file"}</code>
      ({ide.profileMode.toUpperCase()})...
    </div>
  {:else if !report}
    <div class="empty">
      Open a <strong>Go</strong> (<code>pprof</code>), <strong>Python</strong> (<code>
        cProfile
      </code>
      / <code>tracemalloc</code>), or <strong>TypeScript / JS</strong> (<code>V8 --cpu-prof</code> /
      <code>--heap-prof</code>) file, choose <strong>CPU</strong> or <strong>Memory</strong>, and
      click <strong>Profile Active File</strong>.
    </div>
  {:else if viewMode === "raw"}
    <div class="raw-wrap">
      <div class="cmd-bar">$ {report.command}</div>
      <pre class="raw-pre">{report.rawOutput || "(no raw output)"}</pre>
    </div>
  {:else}
    <div class="tbl-wrap">
      <table class="pf-table">
        <thead>
          <tr>
            <th class="col-fn">Function</th>
            <th class="col-val">
              <button
                type="button"
                class="sort-btn"
                class:active={sortBy === "self"}
                onclick={() => (sortBy = "self")}
              >
                Self {sortBy === "self" ? "▾" : ""}
              </button>
            </th>
            <th class="col-val">
              <button
                type="button"
                class="sort-btn"
                class:active={sortBy === "total"}
                onclick={() => (sortBy = "total")}
              >
                Total {sortBy === "total" ? "▾" : ""}
              </button>
            </th>
            <th class="col-calls">Calls / Hits</th>
            <th class="col-loc">Location</th>
          </tr>
        </thead>
        <tbody>
          {#if visibleHotspots.length === 0}
            <tr>
              <td colspan="5" class="no-rows">
                No hotspots match the current filter{userCodeOnly
                  ? " (try unchecking My Code)"
                  : ""}.
              </td>
            </tr>
          {:else}
            {#each visibleHotspots as h, idx (h.function + ":" + h.filePath + ":" + h.line + ":" + idx)}
              <tr
                class="hs-row"
                class:user-code={h.isUserCode}
                class:clickable={!!h.filePath && !h.filePath.startsWith("<")}
                onclick={() => jumpToHotspot(h.filePath, h.line)}
              >
                <td class="col-fn">
                  <span class="fn-name" title={h.function}>{h.function}</span>
                  {#if h.isUserCode}
                    <span class="usr-tag">src</span>
                  {/if}
                </td>
                <td class="col-val">
                  <div class="bar-cell">
                    <div
                      class="bar-bg self-bar"
                      style:width={`${Math.min(100, Math.max(2, h.selfPercent))}%`}
                    ></div>
                    <span class="val-txt">{h.selfLabel}</span>
                    <span class="pct-txt">{h.selfPercent.toFixed(1)}%</span>
                  </div>
                </td>
                <td class="col-val">
                  <div class="bar-cell">
                    <div
                      class="bar-bg tot-bar"
                      style:width={`${Math.min(100, Math.max(2, h.totalPercent))}%`}
                    ></div>
                    <span class="val-txt">{h.totalLabel}</span>
                    <span class="pct-txt">{h.totalPercent.toFixed(1)}%</span>
                  </div>
                </td>
                <td class="col-calls">{h.calls > 0 ? h.calls.toLocaleString() : "—"}</td>
                <td class="col-loc" title={h.filePath}>
                  {#if h.displayFile}
                    {h.displayFile}{#if h.line > 0}:{h.line}{/if}
                  {:else}
                    —
                  {/if}
                </td>
              </tr>
            {/each}
          {/if}
        </tbody>
      </table>
    </div>
  {/if}
</div>

<style>
  .pf-shell {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-panel);
  }

  .pf-toolbar {
    height: 30px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: #1d1f25;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .tb-left,
  .tb-right {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .mode-seg {
    display: inline-flex;
    border: 1px solid #394050;
    border-radius: 3px;
    overflow: hidden;
  }

  .seg-btn {
    height: 20px;
    padding: 0 8px;
    font-size: 10.5px;
    font-weight: 500;
    background: #232730;
    color: var(--text-muted);
  }

  .seg-btn.active {
    background: #3574f0;
    color: #ffffff;
  }

  .tb-btn,
  .tab-btn {
    height: 21px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: #272b35;
    border: 1px solid #394050;
    color: var(--text-secondary);
  }

  .tb-btn.primary {
    background: rgba(167, 126, 242, 0.2);
    border-color: rgba(167, 126, 242, 0.55);
    color: #d2baff;
    font-weight: 500;
  }

  .tb-btn.primary:hover {
    background: rgba(167, 126, 242, 0.34);
    color: #ffffff;
  }

  .tb-btn.danger {
    background: rgba(229, 83, 98, 0.2);
    border-color: rgba(229, 83, 98, 0.55);
    color: #f48c96;
  }

  .tab-btn.active {
    background: rgba(78, 142, 247, 0.2);
    border-color: rgba(78, 142, 247, 0.55);
    color: #93bdff;
  }

  .sep {
    width: 1px;
    height: 14px;
    background: #303542;
  }

  .flt-inp {
    height: 21px;
    width: 170px;
    padding: 0 7px;
    border-radius: 3px;
    background: #14161b;
    border: 1px solid #303542;
    color: var(--text-primary);
    font-size: 11px;
  }

  .chk {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 11px;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    user-select: none;
  }

  .meta-pill {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 1px 6px;
    border-radius: 3px;
    background: #252932;
    color: var(--text-secondary);
  }

  .meta-pill.hi {
    background: rgba(167, 126, 242, 0.16);
    color: #cfaeff;
    font-weight: 600;
  }

  .meta-dim {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .empty {
    padding: 20px 14px;
    font-size: 12px;
    color: var(--text-muted);
    line-height: 1.5;
  }

  .empty code {
    font-family: var(--font-mono);
    color: #93bdff;
  }

  .tbl-wrap {
    flex: 1;
    overflow: auto;
  }

  .pf-table {
    width: 100%;
    border-collapse: collapse;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .pf-table thead th {
    position: sticky;
    top: 0;
    z-index: 2;
    background: #1a1d23;
    border-bottom: 1px solid #2b2f3a;
    padding: 5px 8px;
    text-align: left;
    font-family: var(--font-ui);
    font-size: 10.5px;
    font-weight: 600;
    color: var(--text-muted);
  }

  .sort-btn {
    color: var(--text-muted);
    font-size: 10.5px;
    font-weight: 600;
  }

  .sort-btn.active {
    color: #8ab4f8;
  }

  .hs-row td {
    padding: 4px 8px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.035);
    color: var(--text-secondary);
  }

  .hs-row.clickable {
    cursor: var(--cursor-action);
  }

  .hs-row:hover td {
    background: rgba(255, 255, 255, 0.04);
  }

  .hs-row.user-code .fn-name {
    color: var(--text-primary);
    font-weight: 500;
  }

  .col-fn {
    max-width: 340px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .usr-tag {
    margin-left: 6px;
    font-size: 9px;
    padding: 0 4px;
    border-radius: 2px;
    background: rgba(89, 179, 113, 0.16);
    color: #79d28f;
  }

  .col-val {
    width: 165px;
  }

  .bar-cell {
    position: relative;
    height: 18px;
    padding: 0 6px;
    border-radius: 2px;
    background: #14161b;
    display: flex;
    align-items: center;
    justify-content: space-between;
    overflow: hidden;
  }

  .bar-bg {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    opacity: 0.34;
    pointer-events: none;
  }

  .self-bar {
    background: #e55362;
  }

  .tot-bar {
    background: #4e8ef7;
  }

  .val-txt,
  .pct-txt {
    position: relative;
    z-index: 1;
    font-size: 10.5px;
  }

  .val-txt {
    color: var(--text-primary);
  }

  .pct-txt {
    color: var(--text-muted);
  }

  .col-calls {
    width: 86px;
    text-align: right;
    color: var(--text-muted);
  }

  .col-loc {
    max-width: 240px;
    color: #8ab4f8;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .no-rows {
    padding: 18px;
    text-align: center;
    color: var(--text-muted);
    font-family: var(--font-ui);
  }

  .raw-wrap {
    flex: 1;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .cmd-bar {
    padding: 4px 10px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: #8ab4f8;
    background: #17191f;
    border-bottom: 1px solid #242832;
  }

  .raw-pre {
    flex: 1;
    margin: 0;
    padding: 8px 10px;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 11px;
    line-height: 1.45;
    color: var(--text-primary);
    user-select: text;
    white-space: pre-wrap;
  }
</style>
