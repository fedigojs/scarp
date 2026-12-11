<script lang="ts">
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";

  let rightTab = $state<"variables" | "console">("variables");
  let evalExpr = $state("");
  let evalOutput = $state("");

  let bpEntries = $derived.by(() => {
    const out: Array<{ file: string; name: string; line: number }> = [];
    for (const [file, lines] of Object.entries(ide.breakpointsByFile)) {
      const name = file.split("/").pop() || file;
      for (const line of lines) {
        out.push({ file, name, line });
      }
    }
    return out;
  });

  onMount(() => {
    void ide.refreshDebugAdapters();
  });

  async function runEval() {
    if (!evalExpr.trim()) return;
    evalOutput = await ide.evaluateDebugExpression(evalExpr.trim());
  }
</script>

<div class="dbg-shell">
  <div class="dbg-toolbar">
    <div class="tb-left">
      {#if ide.debugState === "idle"}
        <button type="button" class="tb-btn start" onclick={() => void ide.startDebug()}>
          ▶ Debug Active File
        </button>
      {:else}
        <button
          type="button"
          class="tb-btn start"
          disabled={ide.debugState !== "paused"}
          title="Resume / Continue (F9)"
          onclick={() => void ide.debugContinue()}
        >
          ▶ Continue
        </button>
        <button
          type="button"
          class="tb-btn"
          disabled={ide.debugState !== "paused"}
          title="Step Over (F8)"
          onclick={() => void ide.debugStepOver()}
        >
          ↷ Over
        </button>
        <button
          type="button"
          class="tb-btn"
          disabled={ide.debugState !== "paused"}
          title="Step Into (F7)"
          onclick={() => void ide.debugStepInto()}
        >
          ↓ Into
        </button>
        <button
          type="button"
          class="tb-btn"
          disabled={ide.debugState !== "paused"}
          title="Step Out (⇧F8)"
          onclick={() => void ide.debugStepOut()}
        >
          ↑ Out
        </button>
        {#if ide.debugState === "running"}
          <button type="button" class="tb-btn" title="Pause" onclick={() => void ide.debugPause()}>
            ⏸ Pause
          </button>
        {/if}
        <button type="button" class="tb-btn danger" title="Stop Debugger (⌘F2)" onclick={() => void ide.debugStop()}>
          ■ Stop
        </button>
      {/if}

      <span class="sep"></span>

      <span class="state-badge" class:paused={ide.debugState === "paused"} class:running={ide.debugState === "running"}>
        {#if ide.debugState === "paused" && ide.debugPausedLoc}
          Paused at {ide.debugPausedLoc.file.split("/").pop()}:{ide.debugPausedLoc.line}
        {:else if ide.debugState === "running"}
          Running ({ide.debugSession?.adapter || "DAP"})
        {:else}
          Idle · {bpEntries.length} breakpoint{bpEntries.length === 1 ? "" : "s"}
        {/if}
      </span>
    </div>

    <div class="tb-right">
      <button
        type="button"
        class="tab-pill"
        class:active={rightTab === "variables"}
        onclick={() => (rightTab = "variables")}
      >
        Variables ({ide.debugVariables.length})
      </button>
      <button
        type="button"
        class="tab-pill"
        class:active={rightTab === "console"}
        onclick={() => (rightTab = "console")}
      >
        Console ({ide.debugConsoleLines.length})
      </button>
      <button
        type="button"
        class="tb-btn"
        title="Install Go (dlv) or Python (debugpy) debugger"
        onclick={() => ide.openSettings("tools")}
      >
        Adapters…
      </button>
    </div>
  </div>

  <div class="dbg-split">
    <!-- Left Column: Call Stack (Frames) + Breakpoints -->
    <div class="dbg-left">
      <div class="sec-hdr">Frames (Call Stack)</div>
      {#if ide.debugFrames.length === 0}
        <div class="dim-note">
          {#if ide.debugState === "running"}
            Waiting for breakpoint...
          {:else}
            Click the editor gutter left of line numbers to set red breakpoints, then press <strong>Debug Active File</strong>.
          {/if}
        </div>
      {:else}
        {#each ide.debugFrames as f (f.id)}
          <button
            type="button"
            class="frame-row"
            class:active={f.id === ide.debugSelectedFrameId}
            onclick={() => void ide.selectDebugFrame(f)}
          >
            <span class="fr-fn">{f.name}</span>
            <span class="fr-loc">{f.file ? `${f.file.split("/").pop()}:${f.line}` : `:${f.line}`}</span>
          </button>
        {/each}
      {/if}

      <div class="sec-hdr bp-hdr">
        <span>Breakpoints ({bpEntries.length})</span>
        {#if bpEntries.length > 0}
          <button type="button" class="clr-btn" onclick={() => void ide.clearAllBreakpoints()}>
            Clear All
          </button>
        {/if}
      </div>
      {#if bpEntries.length === 0}
        <div class="dim-note">No breakpoints set.</div>
      {:else}
        {#each bpEntries as bp (bp.file + ":" + bp.line)}
          <div class="bp-row">
            <span class="bp-dot"></span>
            <button
              type="button"
              class="bp-jump"
              onclick={() => void ide.openFileAt(bp.file, bp.line, 1)}
            >
              {bp.name}:{bp.line}
            </button>
            <button
              type="button"
              class="bp-del"
              title="Remove breakpoint"
              onclick={() => void ide.toggleBreakpoint(bp.file, bp.line)}
            >
              ×
            </button>
          </div>
        {/each}
      {/if}
    </div>

    <!-- Right Column: Variables + Evaluate OR Debug Console -->
    <div class="dbg-right">
      {#if rightTab === "variables"}
        <div class="eval-bar">
          <input
            class="eval-inp"
            bind:value={evalExpr}
            placeholder={ide.debugState === "paused" ? "Evaluate expression in current frame (Enter)..." : "Pause at a breakpoint to evaluate expressions..."}
            disabled={ide.debugState !== "paused"}
            onkeydown={(e) => {
              if (e.key === "Enter") void runEval();
            }}
          />
          <button
            type="button"
            class="tb-btn"
            disabled={ide.debugState !== "paused" || !evalExpr.trim()}
            onclick={() => void runEval()}
          >
            Eval
          </button>
        </div>
        {#if evalOutput}
          <div class="eval-res">= {evalOutput}</div>
        {/if}

        <div class="var-list">
          {#if ide.debugVariables.length === 0}
            <div class="dim-note">
              {ide.debugState === "paused" ? "No local variables in this frame." : "Variables will appear here when paused at a breakpoint."}
            </div>
          {:else}
            {#each ide.debugVariables as v (v.name + ":" + v.variablesReference)}
              <div class="var-row">
                {#if v.variablesReference > 0}
                  <button
                    type="button"
                    class="var-exp"
                    onclick={() => void ide.expandDebugVariable(v.variablesReference)}
                  >
                    {ide.debugChildVars[v.variablesReference] ? "▾" : "▸"}
                  </button>
                {:else}
                  <span class="var-pad"></span>
                {/if}
                <span class="var-name">{v.name}</span>
                {#if v.type}<span class="var-type">{v.type}</span>{/if}
                <span class="var-eq">=</span>
                <span class="var-val" title={v.value}>{v.value}</span>
              </div>
              {#if v.variablesReference > 0 && ide.debugChildVars[v.variablesReference]}
                {#each ide.debugChildVars[v.variablesReference] as ch (ch.name + ":" + ch.variablesReference)}
                  <div class="var-row child">
                    <span class="var-pad"></span>
                    <span class="var-name">{ch.name}</span>
                    {#if ch.type}<span class="var-type">{ch.type}</span>{/if}
                    <span class="var-eq">=</span>
                    <span class="var-val" title={ch.value}>{ch.value}</span>
                  </div>
                {/each}
              {/if}
            {/each}
          {/if}
        </div>
      {:else}
        <pre class="dbg-console">{ide.debugConsoleLines.join("\n") || "Debugger output will appear here."}</pre>
      {/if}
    </div>
  </div>
</div>

<style>
  .dbg-shell {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-panel);
  }

  .dbg-toolbar {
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
    gap: 5px;
  }

  .sep {
    width: 1px;
    height: 14px;
    background: #303542;
    margin: 0 2px;
  }

  .tb-btn,
  .tab-pill {
    height: 21px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: #272b35;
    border: 1px solid #394050;
    color: var(--text-secondary);
  }

  .tb-btn:hover:not(:disabled),
  .tab-pill:hover {
    background: #323846;
    color: var(--text-primary);
  }

  .tb-btn:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .tb-btn.start {
    background: rgba(89, 179, 113, 0.2);
    border-color: rgba(89, 179, 113, 0.55);
    color: #82e09b;
    font-weight: 500;
  }

  .tb-btn.danger {
    background: rgba(229, 83, 98, 0.2);
    border-color: rgba(229, 83, 98, 0.55);
    color: #f48c96;
  }

  .tab-pill.active {
    background: rgba(78, 142, 247, 0.2);
    border-color: rgba(78, 142, 247, 0.55);
    color: #93bdff;
  }

  .state-badge {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .state-badge.paused {
    color: #f2cd6d;
    font-weight: 600;
  }

  .state-badge.running {
    color: #82e09b;
  }

  .dbg-split {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: minmax(220px, 34%) 1fr;
    overflow: hidden;
  }

  .dbg-left {
    border-right: 1px solid var(--border-subtle);
    overflow: auto;
    padding: 4px 6px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .sec-hdr {
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    padding: 4px 4px 2px;
  }

  .bp-hdr {
    margin-top: 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .clr-btn {
    font-size: 10px;
    color: var(--text-muted);
    padding: 0 4px;
    border-radius: 2px;
  }

  .clr-btn:hover {
    color: #f48c96;
  }

  .frame-row {
    width: 100%;
    height: 23px;
    padding: 0 6px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    text-align: left;
  }

  .frame-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .frame-row.active {
    background: rgba(235, 190, 72, 0.16);
    color: #f6d984;
  }

  .fr-fn {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .fr-loc {
    color: var(--text-muted);
    font-size: 10.5px;
    flex-shrink: 0;
  }

  .bp-row {
    height: 22px;
    padding: 0 6px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .bp-row:hover {
    background: var(--bg-hover);
  }

  .bp-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: #e55362;
    flex-shrink: 0;
  }

  .bp-jump {
    flex: 1;
    text-align: left;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .bp-del {
    color: var(--text-muted);
    font-size: 13px;
    padding: 0 4px;
  }

  .bp-del:hover {
    color: #f48c96;
  }

  .dbg-right {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }

  .eval-bar {
    padding: 5px 8px;
    display: flex;
    gap: 6px;
    border-bottom: 1px solid #252932;
    background: #181a20;
    flex-shrink: 0;
  }

  .eval-inp {
    flex: 1;
    height: 22px;
    padding: 0 8px;
    border-radius: 3px;
    background: #121419;
    border: 1px solid #303542;
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .eval-res {
    padding: 4px 10px;
    font-family: var(--font-mono);
    font-size: 11px;
    color: #82e09b;
    background: rgba(89, 179, 113, 0.08);
    border-bottom: 1px solid #252932;
    user-select: text;
  }

  .var-list {
    flex: 1;
    overflow: auto;
    padding: 6px 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .var-row {
    display: flex;
    align-items: baseline;
    gap: 6px;
    font-family: var(--font-mono);
    font-size: 11.5px;
    padding: 2px 4px;
    border-radius: 3px;
  }

  .var-row:hover {
    background: rgba(255, 255, 255, 0.04);
  }

  .var-row.child {
    padding-left: 20px;
  }

  .var-exp {
    width: 14px;
    color: var(--text-muted);
    font-size: 10px;
    flex-shrink: 0;
  }

  .var-pad {
    width: 14px;
    display: inline-block;
    flex-shrink: 0;
  }

  .var-name {
    color: #c792ea;
    font-weight: 500;
  }

  .var-type {
    color: var(--text-muted);
    font-size: 10.5px;
  }

  .var-eq {
    color: var(--text-muted);
  }

  .var-val {
    color: #c3e88d;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    user-select: text;
  }

  .dbg-console {
    flex: 1;
    margin: 0;
    padding: 8px 10px;
    overflow: auto;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.5;
    color: var(--text-primary);
    user-select: text;
    white-space: pre-wrap;
  }

  .dim-note {
    padding: 8px 6px;
    font-size: 11px;
    color: var(--text-muted);
    line-height: 1.45;
  }
</style>
