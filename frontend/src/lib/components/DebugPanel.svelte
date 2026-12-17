<script lang="ts">
  import { keys } from "../ui/keys";
  import { onMount } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";

  let rightTab = $state<"variables" | "console">("variables");
  let evalExpr = $state("");
  let evalOutput = $state("");
  let launchMode = $state<"active" | "custom">("active");
  let customTarget = $state("");
  let customArgs = $state("");
  let installingAdapter = $state(false);

  let activeLang = $derived.by(() => {
    const lang = ide.activeTab?.language ?? "";
    if (lang === "tsx" || lang === "javascript" || lang === "jsx") return "typescript";
    return lang;
  });

  let missingAdapter = $derived.by(() => {
    if (activeLang !== "go" && activeLang !== "python") return null;
    const st = ide.debugAdapters[activeLang];
    if (!st || st.installed) return null;
    return st;
  });

  let customPlaceholder = $derived.by(() => {
    if (activeLang === "python") return "src/manage.py  or  -m uvicorn app.main:app";
    if (activeLang === "go") return "cmd/server/main.go  or  .";
    return "src/index.ts";
  });

  let argsPlaceholder = $derived.by(() => {
    if (activeLang === "python") return "args: e.g. runserver --noreload";
    return "args (space separated)...";
  });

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

  $effect(() => {
    void ide.activeProject?.info.root;
    void ide.refreshDebugAdapters();
  });

  function splitArgs(raw: string): string[] {
    const t = raw.trim();
    if (!t) return [];
    const out: string[] = [];
    let cur = "";
    let quote: string | null = null;
    for (let i = 0; i < t.length; i++) {
      const ch = t[i];
      if (quote) {
        if (ch === quote) quote = null;
        else cur += ch;
      } else if (ch === '"' || ch === "'") {
        quote = ch;
      } else if (/\s/.test(ch)) {
        if (cur) {
          out.push(cur);
          cur = "";
        }
      } else {
        cur += ch;
      }
    }
    if (cur) out.push(cur);
    return out;
  }

  async function runDebug() {
    const args = splitArgs(customArgs);
    if (launchMode === "custom" && customTarget.trim()) {
      const target = customTarget.trim();
      let lang = activeLang;
      if (target.endsWith(".py") || target.startsWith("-m ")) lang = "python";
      else if (target.endsWith(".go") || target === ".") lang = "go";
      else if (/\.(ts|tsx|js|jsx|mjs|cjs)$/.test(target)) lang = "typescript";
      if (!lang) lang = "python";
      await ide.startDebug({
        filePath: target,
        language: lang,
        mode: target.includes("pytest") || target.endsWith("_test.go") ? "test" : "debug",
        args,
      });
      return;
    }
    await ide.startDebug({ args });
  }

  async function installMissingAdapter() {
    if (!missingAdapter?.toolId || installingAdapter) return;
    installingAdapter = true;
    try {
      await ide.installTool(missingAdapter.toolId);
      await ide.refreshDebugAdapters();
    } finally {
      installingAdapter = false;
    }
  }

  async function runEval() {
    if (!evalExpr.trim()) return;
    evalOutput = await ide.evaluateDebugExpression(evalExpr.trim());
  }
</script>

<div class="dbg-shell">
  <div class="dbg-toolbar">
    <div class="tb-left">
      {#if ide.debugState === "idle"}
        <button
          type="button"
          class="tb-btn start"
          title="Start Debugging"
          onclick={() => void runDebug()}
        >
          ▶ Debug
        </button>
      {:else}
        <button
          type="button"
          class="tb-btn start"
          disabled={ide.debugState !== "paused"}
          title="Resume / Continue (F9)"
          onclick={() => void ide.debugContinue()}
        >
          ▶ Resume
        </button>
      {/if}
      <button
        type="button"
        class="tb-btn"
        disabled={ide.debugState !== "running"}
        title="Pause Execution"
        onclick={() => void ide.debugPause()}
      >
        ⏸
      </button>
      <button
        type="button"
        class="tb-btn danger"
        disabled={ide.debugState === "idle"}
        title={keys("Stop Debugger (⌘F2)")}
        onclick={() => void ide.debugStop()}
      >
        ■ Stop
      </button>

      <span class="sep"></span>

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
        title={keys("Step Out (⇧F8)")}
        onclick={() => void ide.debugStepOut()}
      >
        ↑ Out
      </button>

      <span class="sep"></span>

      <select
        class="tb-sel"
        aria-label="Debug target mode"
        bind:value={launchMode}
        disabled={ide.debugState !== "idle"}
      >
        <option value="active">Active File</option>
        <option value="custom">Entrypoint / Script</option>
      </select>

      {#if launchMode === "custom"}
        <input
          class="tb-inp target"
          bind:value={customTarget}
          disabled={ide.debugState !== "idle"}
          placeholder={customPlaceholder}
          onkeydown={(e) => {
            if (e.key === "Enter" && ide.debugState === "idle") void runDebug();
          }}
        />
        <input
          class="tb-inp args"
          bind:value={customArgs}
          disabled={ide.debugState !== "idle"}
          placeholder={argsPlaceholder}
          onkeydown={(e) => {
            if (e.key === "Enter" && ide.debugState === "idle") void runDebug();
          }}
        />
      {/if}

      <span
        class="state-badge"
        class:paused={ide.debugState === "paused"}
        class:running={ide.debugState === "running"}
      >
        {#if ide.debugState === "paused" && ide.debugPausedLoc}
          Paused at {ide.debugPausedLoc.file.split("/").pop()}:{ide.debugPausedLoc.line}
        {:else if ide.debugState === "running"}
          Running ({ide.debugSession?.adapter || "DAP"})
        {:else}
          {bpEntries.length} bp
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

  {#if missingAdapter}
    <div class="adapter-banner">
      <span>
        ⚠ <strong>{missingAdapter.adapter}</strong> is required to debug {missingAdapter.language} files.
      </span>
      <button
        type="button"
        class="tb-btn start"
        disabled={installingAdapter}
        onclick={() => void installMissingAdapter()}
      >
        {installingAdapter
          ? `Installing ${missingAdapter.adapter}...`
          : `Install ${missingAdapter.adapter}`}
      </button>
    </div>
  {/if}

  <div class="dbg-split">
    <!-- Left Column: Call Stack (Frames) + Breakpoints -->
    <div class="dbg-left">
      <div class="sec-hdr">Frames (Call Stack)</div>
      {#if ide.debugFrames.length === 0}
        <div class="dim-note">
          {#if ide.debugState === "running"}
            Running — execution will pause automatically when a red breakpoint <strong>●</strong> is hit.
          {:else}
            <div class="guide-step">
              <span class="g-num">1</span>Click any <strong>line number</strong> (or
              <code>{keys("⌘F8")}</code>) to place a red breakpoint <span class="g-dot"></span>
            </div>
            <div class="guide-step">
              <span class="g-num">2</span>Choose <strong>Active File</strong> or
              <strong>Entrypoint</strong>
              (e.g. <code>src/manage.py</code> + <code>runserver --noreload</code>) and press
              <strong>▶ Debug</strong>
            </div>
            <div class="guide-step">
              <span class="g-num">3</span>Use <strong>F8</strong> Over · <strong>F7</strong> Into ·
              <strong>F9</strong>
              Resume · <strong>■ Stop</strong>
            </div>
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
            <span class="fr-loc">
              {f.file ? `${f.file.split("/").pop()}:${f.line}` : `:${f.line}`}
            </span>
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
              onclick={async () => {
                const ok = await confirmDelete({
                  title: "Remove Breakpoint",
                  message: "Remove this breakpoint?",
                  items: [`${bp.name}:${bp.line}`],
                  confirmLabel: "Remove",
                });
                if (ok) void ide.toggleBreakpoint(bp.file, bp.line);
              }}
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
            placeholder={ide.debugState === "paused"
              ? "Evaluate expression in current frame (Enter)..."
              : "Pause at a breakpoint to evaluate expressions..."}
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
              {ide.debugState === "paused"
                ? "No local variables in this frame."
                : "Variables will appear here when paused at a breakpoint."}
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
        <pre class="dbg-console">{ide.debugConsoleLines.join("\n") ||
            "Debugger output will appear here."}</pre>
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
    background: var(--bg-elevated);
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
    background: var(--bg-active);
    margin: 0 2px;
  }

  .tb-btn,
  .tab-pill {
    height: 21px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
  }

  .tb-btn:hover:not(:disabled),
  .tab-pill:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .tb-btn:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .tb-sel {
    height: 21px;
    padding: 0 5px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-editor);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    outline: none;
  }

  .tb-inp {
    height: 21px;
    padding: 0 6px;
    border-radius: 3px;
    font-family: var(--font-mono);
    font-size: 11px;
    background: var(--bg-editor);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    outline: none;
  }

  .tb-inp:focus {
    border-color: var(--accent);
  }

  .tb-inp.target {
    width: 170px;
  }

  .tb-inp.args {
    width: 155px;
  }

  .adapter-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 5px 10px;
    font-size: 11.5px;
    background: color-mix(in srgb, var(--yellow) 12%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--yellow) 35%, transparent);
    color: var(--yellow);
    flex-shrink: 0;
  }

  .guide-step {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    margin-bottom: 5px;
    line-height: 1.45;
  }

  .guide-step code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    padding: 0 3px;
    border-radius: 2px;
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .g-num {
    width: 15px;
    height: 15px;
    border-radius: 50%;
    background: var(--bg-active);
    color: var(--text-secondary);
    font-size: 9.5px;
    font-weight: 600;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    margin-top: 1px;
  }

  .g-dot {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--red);
    vertical-align: middle;
    margin-left: 2px;
  }

  .tb-btn.start {
    background: color-mix(in srgb, var(--green) 20%, transparent);
    border-color: color-mix(in srgb, var(--green) 55%, transparent);
    color: var(--green);
    font-weight: 500;
  }

  .tb-btn.danger {
    background: color-mix(in srgb, var(--red) 20%, transparent);
    border-color: color-mix(in srgb, var(--red) 55%, transparent);
    color: var(--red);
  }

  .tab-pill.active {
    background: color-mix(in srgb, var(--accent) 20%, transparent);
    border-color: color-mix(in srgb, var(--accent) 55%, transparent);
    color: var(--accent-text);
  }

  .state-badge {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .state-badge.paused {
    color: var(--yellow);
    font-weight: 600;
  }

  .state-badge.running {
    color: var(--green);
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
    color: var(--red);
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
    background: color-mix(in srgb, var(--yellow) 16%, transparent);
    color: var(--yellow);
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
    background: var(--red);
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
    color: var(--red);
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
    border-bottom: 1px solid var(--border-strong);
    background: var(--bg-surface);
    flex-shrink: 0;
  }

  .eval-inp {
    flex: 1;
    height: 22px;
    padding: 0 8px;
    border-radius: 3px;
    background: var(--bg-bar);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .eval-res {
    padding: 4px 10px;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--green);
    background: color-mix(in srgb, var(--green) 8%, transparent);
    border-bottom: 1px solid var(--border-strong);
    -webkit-user-select: text;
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
    background: color-mix(in srgb, var(--text-primary) 4%, transparent);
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
    color: var(--purple);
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
    color: var(--green);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    -webkit-user-select: text;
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
    -webkit-user-select: text;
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
