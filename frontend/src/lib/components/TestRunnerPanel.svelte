<script lang="ts">
  import { ide } from "../state/ide.svelte";

  let filterMode = $state<"all" | "failed">("all");
  let selectedCaseId = $state<string | null>(null);

  let visibleCases = $derived.by(() => {
    if (filterMode === "failed") {
      return ide.testCases.filter((c) => c.status === "failed");
    }
    return ide.testCases;
  });

  let selectedCase = $derived(ide.testCases.find((c) => c.id === selectedCaseId) ?? null);

  let passedCount = $derived(ide.testCases.filter((c) => c.status === "passed").length);
  let failedCount = $derived(ide.testCases.filter((c) => c.status === "failed").length);
  let skippedCount = $derived(ide.testCases.filter((c) => c.status === "skipped").length);

  let outputText = $derived.by(() => {
    if (selectedCase?.output) return selectedCase.output;
    if (ide.testOutputLines.length > 0) return ide.testOutputLines.join("\n");
    return ide.testSummary?.rawOutput || "";
  });

  function statusIcon(st: string): string {
    if (st === "passed") return "✓";
    if (st === "failed") return "✕";
    if (st === "skipped") return "○";
    return "●";
  }

  function runCurrentFile() {
    selectedCaseId = null;
    void ide.runTests();
  }

  function rerunCase(c: { name: string; suite: string; filePath: string }) {
    const lang =
      ide.activeTab?.language ||
      (c.filePath.endsWith(".py") ? "python" : c.filePath.endsWith(".go") ? "go" : "typescript");
    void ide.runTests({
      filePath: c.filePath,
      language: lang,
      testName: c.name,
      suiteName: c.suite,
    });
  }

  function debugCase(c: { name: string; suite: string; filePath: string }) {
    const lang = c.filePath.endsWith(".py")
      ? "python"
      : c.filePath.endsWith(".go")
        ? "go"
        : c.filePath.endsWith(".ts") || c.filePath.endsWith(".tsx")
          ? "typescript"
          : "javascript";
    void ide.startDebug({
      filePath: c.filePath,
      language: lang,
      mode: "test",
      testName: c.name,
      suiteName: c.suite,
    });
  }
</script>

<div class="tr-shell">
  <div class="tr-toolbar">
    <div class="tb-left">
      {#if ide.testRunning}
        <button type="button" class="tb-btn danger" onclick={() => void ide.stopTestRun()}>
          ■ Stop
        </button>
      {:else}
        <button type="button" class="tb-btn primary" onclick={runCurrentFile}>
          ▶ Run File Tests
        </button>
        <button type="button" class="tb-btn" onclick={() => void ide.rerunLastTests()}>
          ↻ Rerun
        </button>
      {/if}

      <span class="sep"></span>

      <button
        type="button"
        class="flt-btn"
        class:active={filterMode === "all"}
        onclick={() => (filterMode = "all")}
      >
        All ({ide.testCases.length})
      </button>
      <button
        type="button"
        class="flt-btn"
        class:active={filterMode === "failed"}
        onclick={() => (filterMode = "failed")}
      >
        Failed ({failedCount})
      </button>
    </div>

    <div class="tb-right">
      {#if ide.testRunning}
        <span class="pill running">Running {ide.testRunnerName || "tests"}...</span>
      {:else if ide.testSummary}
        <span class="pill ok">✓ {passedCount}</span>
        {#if failedCount > 0}
          <span class="pill err">✕ {failedCount}</span>
        {/if}
        {#if skippedCount > 0}
          <span class="pill dim">○ {skippedCount}</span>
        {/if}
        <span class="dur">{ide.testSummary.durationMs} ms</span>
      {/if}
    </div>
  </div>

  <div class="tr-split">
    <div class="tr-tree">
      {#if visibleCases.length === 0}
        <div class="empty">
          {#if ide.testRunning}
            Executing tests...
          {:else}
            Click <strong>▶</strong> next to any test in the editor gutter (<code>pytest</code>,
            <code>go test</code>, <code>vitest/jest</code>) or press
            <strong>Run File Tests</strong>.
          {/if}
        </div>
      {:else}
        {#each visibleCases as c (c.id)}
          <div
            class="tc-row"
            class:selected={selectedCaseId === c.id}
            role="button"
            tabindex="0"
            onclick={() => (selectedCaseId = selectedCaseId === c.id ? null : c.id)}
            onkeydown={(e) => {
              if (e.key === "Enter") selectedCaseId = selectedCaseId === c.id ? null : c.id;
            }}
          >
            <span class={`st st-${c.status}`}>{statusIcon(c.status)}</span>
            <span class="tc-name" title={c.id}>
              {#if c.suite}<span class="tc-suite">{c.suite}::</span>{/if}{c.name}
            </span>
            {#if c.durationMs > 0}
              <span class="tc-dur">{c.durationMs}ms</span>
            {/if}
            <div class="tc-acts">
              <button
                type="button"
                class="mini-btn"
                title="Re-run this test"
                onclick={(e) => {
                  e.stopPropagation();
                  rerunCase(c);
                }}
              >
                ▶
              </button>
              {#if c.filePath.endsWith(".go") || c.filePath.endsWith(".py") || c.filePath.endsWith(".ts") || c.filePath.endsWith(".js")}
                <button
                  type="button"
                  class="mini-btn dbg"
                  title="Debug this test"
                  onclick={(e) => {
                    e.stopPropagation();
                    debugCase(c);
                  }}
                >
                  🐞
                </button>
              {/if}
            </div>
          </div>
        {/each}
      {/if}
    </div>

    <div class="tr-out">
      {#if ide.testCommand}
        <div class="cmd-bar">$ {ide.testCommand}</div>
      {/if}
      <pre class="out-pre">{outputText || "Test output will appear here."}</pre>
    </div>
  </div>
</div>

<style>
  .tr-shell {
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    background: var(--bg-panel);
  }

  .tr-toolbar {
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
  .flt-btn {
    height: 21px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
  }

  .tb-btn:hover,
  .flt-btn:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .tb-btn.primary {
    background: color-mix(in srgb, var(--green) 20%, transparent);
    border-color: color-mix(in srgb, var(--green) 55%, transparent);
    color: var(--green);
    font-weight: 500;
  }

  .tb-btn.primary:hover {
    background: color-mix(in srgb, var(--green) 26%, transparent);
    color: var(--green);
  }

  .tb-btn.danger {
    background: color-mix(in srgb, var(--red) 20%, transparent);
    border-color: color-mix(in srgb, var(--red) 55%, transparent);
    color: var(--red);
  }

  .flt-btn.active {
    background: color-mix(in srgb, var(--accent) 20%, transparent);
    border-color: color-mix(in srgb, var(--accent) 55%, transparent);
    color: var(--accent-text);
  }

  .pill {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
    padding: 1px 6px;
    border-radius: 3px;
  }

  .pill.ok {
    background: color-mix(in srgb, var(--green) 16%, transparent);
    color: var(--green);
  }

  .pill.err {
    background: color-mix(in srgb, var(--red) 18%, transparent);
    color: var(--red);
  }

  .pill.dim {
    background: var(--bg-active);
    color: var(--text-muted);
  }

  .pill.running {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent-text);
  }

  .dur {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .tr-split {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: minmax(240px, 34%) 1fr;
    overflow: hidden;
  }

  .tr-tree {
    border-right: 1px solid var(--border-subtle);
    overflow: auto;
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .tc-row {
    height: 24px;
    padding: 0 6px;
    border-radius: 3px;
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    cursor: pointer;
  }

  .tc-row:hover {
    background: var(--bg-hover);
  }

  .tc-row.selected {
    background: var(--bg-selected);
  }

  .st {
    font-family: var(--font-mono);
    font-size: 11px;
    font-weight: 700;
    width: 14px;
    text-align: center;
    flex-shrink: 0;
  }

  .st-passed {
    color: var(--green);
  }

  .st-failed {
    color: var(--red);
  }

  .st-skipped {
    color: var(--text-muted);
  }

  .st-running {
    color: var(--accent-text);
  }

  .tc-name {
    font-family: var(--font-mono);
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
  }

  .tc-suite {
    color: var(--text-muted);
  }

  .tc-dur {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .tc-acts {
    display: none;
    align-items: center;
    gap: 3px;
    flex-shrink: 0;
  }

  .tc-row:hover .tc-acts {
    display: inline-flex;
  }

  .mini-btn {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    font-size: 9.5px;
    color: var(--green);
    background: var(--bg-active);
  }

  .mini-btn:hover {
    background: var(--border-strong);
  }

  .mini-btn.dbg {
    font-size: 10px;
  }

  .tr-out {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
  }

  .cmd-bar {
    padding: 4px 10px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-strong);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .out-pre {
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
    word-break: break-word;
  }

  .empty {
    padding: 16px 12px;
    font-size: 11.5px;
    color: var(--text-muted);
    line-height: 1.5;
  }

  .empty code {
    font-family: var(--font-mono);
    color: var(--accent-text);
  }
</style>
