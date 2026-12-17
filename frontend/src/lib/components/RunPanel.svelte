<script lang="ts">
  import { runShortcutLabel } from "../ui/keys";
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import TerminalPane from "./TerminalPane.svelte";
  import { reorderable } from "../actions/reorderable.svelte";
  import { ports } from "../ports/ports.svelte";

  interface Props {
    /** The Run output tab is the one on screen. */
    panelActive: boolean;
  }

  let { panelActive }: Props = $props();

  const paneRefs: Record<string, ReturnType<typeof TerminalPane> | undefined> = {};

  let sessions = $derived(ide.projectRunSessions);
  let active = $derived(
    sessions.find((r) => r.key === ide.activeRunKey) ?? sessions[sessions.length - 1] ?? null,
  );

  // A closed project takes its runs with it (its processes are already stopped). The main window
  // owns the runs: a Run tool window only shows them.
  $effect(() => {
    const open = new Set(ide.projects.map((p) => p.info.root));
    if (ide.isToolWindow) return;
    untrack(() => {
      for (const r of [...ide.runSessions]) {
        if (!open.has(r.projectRoot)) ide.closeRunSession(r.key);
      }
    });
  });

  function setRef(key: string, ref: ReturnType<typeof TerminalPane> | undefined) {
    if (ref) paneRefs[key] = ref;
    else delete paneRefs[key];
    ide.registerRunStopper(key, ref ? () => ref.stop() : null);
  }

  function stop(key: string) {
    void paneRefs[key]?.stop();
  }

  function close(key: string) {
    const r = ide.runSessions.find((x) => x.key === key);
    if (r?.running) stop(key);
    ide.closeRunSession(key);
  }
</script>

<div class="run-shell">
  {#if sessions.length === 0}
    <div class="empty">
      <p>Nothing is running.</p>
      <p>
        Start a run configuration with the ▶ button in the title bar ({runShortcutLabel()}). Its
        output shows up here, one tab per configuration.
      </p>
      <button type="button" class="link" onclick={() => ide.openRunConfigs()}>
        Edit Run Configurations...
      </button>
    </div>
  {:else}
    <div class="run-bar">
      <div class="run-tabs" role="tablist">
        {#each sessions as r (r.key)}
          <div
            class="rtab"
            class:active={r.key === active?.key}
            role="tab"
            aria-selected={r.key === active?.key}
            tabindex="0"
            title={`${r.command}\n${r.cwd}`}
            onclick={() => ide.selectRunSession(r.key)}
            onkeydown={(e) => {
              if (e.key === "Enter") ide.selectRunSession(r.key);
            }}
          >
            <span
              class="dot"
              class:running={r.running}
              class:failed={!r.running && r.exitCode !== null && r.exitCode !== 0}
            ></span>
            <span>{r.name}</span>
            <button
              type="button"
              class="tclose"
              title={r.running ? "Stop and Close" : "Close"}
              onclick={(e) => {
                e.stopPropagation();
                close(r.key);
              }}
            >
              ×
            </button>
          </div>
        {/each}
      </div>
    </div>
  {/if}

  <div class="run-main" class:hidden={sessions.length === 0}>
    {#if active}
      <div class="run-rail" use:reorderable={{ bar: "runRail", title: "Run Toolbar" }}>
        <button
          data-rid="rerun"
          data-label="Rerun"
          type="button"
          class="rr-btn"
          title={`Rerun '${active.name}' (${runShortcutLabel()})`}
          onclick={() => ide.rerunSession(active!.key)}
        >
          <svg
            viewBox="0 0 16 16"
            width="13"
            height="13"
            fill="none"
            stroke="currentColor"
            stroke-width="1.45"
          >
            <path
              d="M13 8a5 5 0 1 1-1.4-3.5M13 2.75v2.75h-2.75"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </button>
        <button
          data-rid="stop"
          data-label="Stop"
          type="button"
          class="rr-btn stop"
          title={`Stop '${active.name}'`}
          disabled={!active.running}
          onclick={() => stop(active!.key)}
        >
          <svg viewBox="0 0 16 16" width="11" height="11" fill="currentColor">
            <rect x="3" y="3" width="10" height="10" rx="1.5" />
          </svg>
        </button>
        <div data-rid="sep" class="rr-sep" aria-hidden="true"></div>
        <button
          data-rid="scroll"
          type="button"
          class="rr-btn"
          title="Scroll to End"
          onclick={() => paneRefs[active!.key]?.scrollToBottom()}
        >
          <svg
            viewBox="0 0 16 16"
            width="13"
            height="13"
            fill="none"
            stroke="currentColor"
            stroke-width="1.45"
          >
            <path
              d="M8 2.5v8M4.5 7 8 10.5 11.5 7M3.5 13.5h9"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </button>
        <button
          data-rid="clear"
          type="button"
          class="rr-btn"
          title="Clear Output"
          onclick={() => paneRefs[active!.key]?.clear()}
        >
          <svg
            viewBox="0 0 16 16"
            width="13"
            height="13"
            fill="none"
            stroke="currentColor"
            stroke-width="1.35"
          >
            <circle cx="8" cy="8" r="5.5" />
            <path d="m4.2 11.8 7.6-7.6" stroke-linecap="round" />
          </svg>
        </button>
      </div>
    {/if}

    <div class="run-col">
      {#if active?.hint && !active.running}
        {@const hint = active.hint}
        {@const cfgId = active.configId}
        <div class="run-hint" role="status">
          <svg class="hint-ico" viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
            <circle cx="8" cy="8" r="6.5" fill="none" stroke="currentColor" stroke-width="1.3" />
            <path
              d="M8 4.6v4.2M8 10.9v.5"
              stroke="currentColor"
              stroke-width="1.5"
              stroke-linecap="round"
            />
          </svg>
          <span class="hint-msg">
            {#if hint.action === "port-in-use" && active.portBlocker}
              {@const b = active.portBlocker}
              Port {hint.port} is used by <strong>{b.process || "an unknown process"}</strong>
              {#if b.pid}(pid {b.pid}){/if}{#if b.owner.label}
                · {b.owner.kind === "run"
                  ? "Run"
                  : b.owner.kind === "docker"
                    ? "container"
                    : "terminal"}
                {b.owner.label}{/if}.
            {:else}
              {hint.message}
            {/if}
          </span>
          {#if hint.action === "port-in-use"}
            {@const key = active.key}
            {@const port = hint.port ?? 0}
            <button type="button" class="hint-btn" onclick={() => ide.showPortsPanel(port)}>
              Show in Ports
            </button>
            {#if active.portBlocker && !active.portBlocker.protected}
              {@const blocker = active.portBlocker}
              <button
                type="button"
                class="hint-btn primary"
                onclick={() => void ports.stopListener(blocker, { rerunKey: key })}
              >
                Stop It &amp; Rerun
              </button>
            {/if}
          {/if}
          {#if hint.action === "convert-python"}
            <button
              type="button"
              class="hint-btn primary"
              onclick={() => void ide.convertRunConfigToPython(cfgId)}
            >
              Convert to Python Configuration...
            </button>
          {/if}
          {#if hint.action && hint.action !== "port-in-use"}
            <button type="button" class="hint-btn" onclick={() => ide.editRunConfig(cfgId)}>
              Edit Configuration...
            </button>
          {/if}
          <button
            type="button"
            class="hint-close"
            title="Dismiss"
            onclick={() => {
              if (active) ide.dismissRunHint(active.key);
            }}
          >
            ×
          </button>
        </div>
      {/if}
      <div class="run-out">
        {#each ide.runSessions as r (r.key)}
          <!-- Each start of the run (seq) gets its own pane; its reports name that start. -->
          {#each [r.seq] as runSeq (runSeq)}
            <div class="pane-slot" class:hidden={r.key !== active?.key}>
              <TerminalPane
                bind:this={() => paneRefs[r.key], (ref) => setRef(r.key, ref)}
                cwd={r.cwd}
                run={{ command: r.command, env: r.env }}
                attach={untrack(() => r.outputSessionId) || undefined}
                projectKey={r.projectRoot || "__default__"}
                active={panelActive && r.key === active?.key}
                onStart={(sessionId) => ide.runStarted(r.key, runSeq, sessionId)}
                onExit={(code, output) => ide.runExited(r.key, runSeq, code, output ?? "")}
                onRerun={() => ide.rerunSession(r.key)}
              />
            </div>
          {/each}
        {/each}
      </div>
    </div>
  </div>
</div>

<style>
  .run-shell {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
    overflow: hidden;
  }

  .empty {
    padding: 18px 20px;
    font-size: 12px;
    color: var(--text-muted);
    line-height: 1.5;
  }

  .empty p {
    margin: 0 0 6px;
  }

  .link {
    color: var(--accent-text);
    font-size: 12px;
    padding: 0;
  }

  .link:hover {
    text-decoration: underline;
  }

  .run-bar {
    height: 26px;
    padding: 0 6px;
    display: flex;
    align-items: center;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .run-tabs {
    display: flex;
    align-items: center;
    gap: 3px;
    min-width: 0;
    overflow-x: auto;
  }

  .rtab {
    height: 20px;
    padding: 0 6px 0 8px;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    color: var(--text-muted);
    cursor: var(--cursor-action);
    flex-shrink: 0;
  }

  .rtab:hover {
    background: var(--bg-hover);
    color: var(--text-secondary);
  }

  .rtab.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--text-muted);
    opacity: 0.6;
  }

  .dot.running {
    background: var(--green);
    opacity: 1;
  }

  .dot.failed {
    background: var(--red);
    opacity: 1;
  }

  .tclose {
    width: 14px;
    height: 14px;
    border-radius: 2px;
    font-size: 12px;
    line-height: 1;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .tclose:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .run-main {
    flex: 1;
    min-height: 0;
    display: flex;
  }

  .run-main.hidden,
  .pane-slot.hidden {
    display: none;
  }

  .run-rail {
    width: 30px;
    flex-shrink: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 2px;
    padding: 6px 0;
    border-right: 1px solid var(--border-subtle);
    background: var(--bg-surface);
  }

  .rr-btn {
    width: 24px;
    height: 24px;
    border-radius: 3px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .rr-btn:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .rr-btn.stop:not(:disabled) {
    color: var(--red);
  }

  .rr-btn:disabled {
    opacity: 0.35;
  }

  .rr-sep {
    width: 16px;
    height: 1px;
    margin: 4px 0;
    background: var(--border-subtle);
  }

  .run-col {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }

  .run-hint {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    font-size: 12px;
    color: var(--text-primary);
    background: color-mix(in srgb, var(--yellow, #d7a23a) 12%, var(--bg-surface));
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .hint-ico {
    color: var(--yellow, #d7a23a);
    flex-shrink: 0;
  }

  .hint-msg {
    flex: 1;
    min-width: 0;
    line-height: 1.4;
  }

  .hint-btn {
    height: 22px;
    padding: 0 9px;
    border-radius: 4px;
    font-size: 11.5px;
    color: var(--text-primary);
    border: 1px solid var(--border);
    background: var(--bg-surface);
    flex-shrink: 0;
    white-space: nowrap;
  }

  .hint-btn:hover {
    background: var(--bg-hover);
  }

  .hint-btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--accent-contrast, #fff);
  }

  .hint-close {
    width: 18px;
    height: 18px;
    border-radius: 3px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .hint-close:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .run-out {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
  }

  .pane-slot {
    flex: 1;
    min-width: 0;
    display: flex;
  }
</style>
