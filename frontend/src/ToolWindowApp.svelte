<script lang="ts">
  // Bottom tools in a native window of their own, e.g. on another monitor: one tool, or several
  // as tabs in the shared Tools Window. They show the project that is active in the main
  // window. The main window owns the projects and sends what each tool shows
  // (ide.applyToolWindowMirror); the tools' actions that belong there run there (see
  // lib/state/toolWindowMirror.ts). The Terminal also hands its panels over through Go and
  // reports them back as they change, so closing this window (or the window hanging) gives the
  // terminals back to the main window.
  import { flushSync, onMount } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import { Events, Window } from "@wailsio/runtime";
  import { ide, type PendingTerminalCmd } from "./lib/state/ide.svelte";
  import * as ToolWindowService from "../bindings/scarp/internal/toolwindow/service";
  import type { DockerLogEvent } from "../bindings/scarp/internal/remote/models";
  import BottomPanel from "./lib/components/BottomPanel.svelte";
  import ConfirmDialog from "./lib/components/ConfirmDialog.svelte";
  import GitAccountPromptModal from "./lib/components/GitAccountPromptModal.svelte";
  import ToolbarCustomizeHost from "./lib/components/ToolbarCustomizeHost.svelte";
  import ToolWindowIcon from "./lib/components/ToolWindowIcon.svelte";
  import {
    DEFAULT_TERMINAL_KEY,
    parseToolState,
    setPendingState,
    snapshotAll,
    withHandoff,
  } from "./lib/terminal/handoff";
  import {
    BOTTOM_TOOL_NAMES,
    SHARED_WINDOW,
    WINDOW_TOOLS,
    withoutTool,
    type BottomTool,
  } from "./lib/state/toolWindows";

  /** A tool's name, or SHARED_WINDOW for the Tools Window. */
  let { windowKey }: { windowKey: string } = $props();

  let shared = $derived(windowKey === SHARED_WINDOW);

  /** The tools this window shows (one unless shared), in tab order. */
  let tools = $state<BottomTool[]>([]);
  let active = $state<BottomTool | null>(null);
  let ready = $state(false);
  /** Tools on their way back to the main window (their panels are unmounting). */
  const leaving = new SvelteSet<BottomTool>();
  let lastState = "";

  let projectName = $derived(ide.activeProject?.info.name || "Local");

  $effect(() => {
    const name = shared ? "Tools" : BOTTOM_TOOL_NAMES[windowKey as BottomTool];
    void Window.SetTitle(`${name} — ${projectName}`).catch(() => undefined);
  });

  // Only the tab on screen counts as visible: hidden tabs stay mounted (terminals, runs keep
  // going) but stop polling.
  $effect(() => {
    ide.toolWindowOpen = active ? [active] : [];
  });

  const isOpen = (key: string) =>
    key === DEFAULT_TERMINAL_KEY || ide.projects.some((p) => p.info.root === key);

  const asTool = (v: unknown): BottomTool | null => WINDOW_TOOLS.find((t) => t === v) ?? null;

  async function reportState() {
    if (!ready || !tools.includes("terminal") || leaving.has("terminal")) return;
    const json = JSON.stringify(snapshotAll());
    if (json === lastState) return;
    lastState = json;
    await ToolWindowService.SetState("terminal", json).catch(() => undefined);
  }

  /** Starts showing tool here: its state from the main window and its handed-over panels. */
  async function addTool(tool: BottomTool) {
    if (tools.includes(tool)) {
      active = tool;
      return;
    }
    ide.toolDocks[tool].mode = "window";
    ide.toolDocks[tool].shared = shared;
    ide.setForwardedTools([...tools, tool]);
    ide.applyToolWindowMirror(tool, await ToolWindowService.GetMirror(tool).catch(() => ""));
    if (tool === "terminal") {
      setPendingState(
        parseToolState(await ToolWindowService.GetState(tool).catch(() => ""), isOpen),
      );
    }
    if (tools.includes(tool)) return; // added meanwhile
    tools = [...tools, tool];
    active = tool;
  }

  /** Hands tool back to the main window (or moves it to another window: mode). */
  async function dockBack(tool: BottomTool, mode: string) {
    if (leaving.has(tool) || !tools.includes(tool)) return;
    leaving.add(tool);
    const json = tool === "terminal" ? JSON.stringify(snapshotAll()) : "";
    await ToolWindowService.SetState(tool, json).catch(() => undefined);
    // Unmounting stops a Docker log stream too, but the window may be gone before that call
    // reaches Go; stop it first so no stream is left running.
    if (tool === "docker") await ide.stopDockerLogs().catch(() => undefined);
    // Unmount without stopping terminal sessions: the main window attaches to them.
    withHandoff(() => {
      const next = withoutTool(tools, active, tool);
      tools = next.tools;
      active = next.active;
      flushSync();
    });
    ide.setForwardedTools(tools);
    await ToolWindowService.DockBack(tool, mode).catch(() => undefined);
    leaving.delete(tool);
  }

  onMount(() => {
    const unsubs: Array<() => void> = [];
    let timer: ReturnType<typeof setInterval> | undefined;
    void (async () => {
      await ide.initToolWindow();
      ide.applyMainProjects(await ToolWindowService.GetMainState().catch(() => ""));
      const hosted = shared
        ? ((await ToolWindowService.Hosted(SHARED_WINDOW).catch(() => [])) ?? [])
        : [windowKey];
      for (const t of hosted) {
        const tool = asTool(t);
        if (tool) await addTool(tool);
      }
      active = tools[0] ?? null;
      ready = true;
      timer = setInterval(() => void reportState(), 1000);
    })();

    const mine = (t: unknown): BottomTool | null => {
      const tool = asTool(t);
      return tool && tools.includes(tool) ? tool : null;
    };

    unsubs.push(
      Events.On("toolwindow:main-state", (ev: { data?: string }) => {
        if (typeof ev?.data === "string") ide.applyMainProjects(ev.data);
      }),
      Events.On("toolwindow:add", (ev: { data?: { tool?: string } }) => {
        const tool = asTool(ev?.data?.tool);
        if (shared && ready && tool) void addTool(tool);
      }),
      Events.On("toolwindow:mirror", (ev: { data?: { tool?: string; payload?: string } }) => {
        const tool = mine(ev?.data?.tool);
        if (tool) ide.applyToolWindowMirror(tool, ev.data?.payload ?? "");
      }),
      Events.On("toolwindow:close-request", (ev: { data?: { tool?: string } }) => {
        const tool = mine(ev?.data?.tool);
        if (tool) void dockBack(tool, "");
      }),
      Events.On("toolwindow:command", (ev: { data?: { tool?: string; payload?: string } }) => {
        const tool = mine(ev?.data?.tool);
        if (!tool || !ev.data?.payload) return;
        try {
          const cmd = JSON.parse(ev.data.payload) as PendingTerminalCmd & { stopRun?: string };
          if (tool === "run") {
            // The main window stops a run configuration (Ports, closing its tab...).
            if (typeof cmd.stopRun === "string") void ide.stopRunSession(cmd.stopRun);
          } else if (tool === "terminal") {
            active = "terminal";
            ide.pendingTerminalCmd = cmd;
          }
        } catch {
          // ignore a malformed command
        }
      }),
      Events.On(
        "settings:changed",
        (ev: { data?: Parameters<typeof ide.onSettingsChanged>[0] }) => {
          ide.onSettingsChanged(ev?.data);
        },
      ),
      Events.On("remote:docker-log", (ev: { data?: DockerLogEvent }) => {
        if (ev?.data) ide.handleDockerLogEvent(ev.data);
      }),
      Events.On("appearance:changed", () => {
        void ide.loadAppearance();
      }),
    );
    return () => {
      if (timer) clearInterval(timer);
      for (const off of unsubs) off();
    };
  });
</script>

<div class="tw-shell">
  {#if ready && shared && tools.length > 0}
    <div class="tw-tabs" role="tablist">
      {#each tools as tool (tool)}
        <button
          type="button"
          role="tab"
          class="tw-tab"
          class:active={active === tool}
          aria-selected={active === tool}
          onclick={() => (active = tool)}
        >
          <ToolWindowIcon id={tool} />
          {BOTTOM_TOOL_NAMES[tool]}
        </button>
      {/each}
    </div>
  {/if}
  {#if ready}
    {#each tools as tool (tool)}
      <div class="tw-pane" class:hidden={active !== tool}>
        <BottomPanel {tool} onDockBack={(mode) => void dockBack(tool, mode)} />
      </div>
    {/each}
  {/if}
  {#if ide.toast}
    <div class="tw-toast" role="status">{ide.toast}</div>
  {/if}
  <ConfirmDialog />
  <!-- Pull Requests asks which Git account to use here, in the Git window. -->
  <GitAccountPromptModal />
  <ToolbarCustomizeHost />
</div>

<style>
  .tw-shell {
    position: fixed;
    inset: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
    color: var(--text-primary);
  }
  .tw-tabs {
    display: flex;
    gap: 2px;
    padding: 4px 6px 0;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-elevated);
    flex: none;
    overflow-x: auto;
  }
  .tw-tab {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 4px 10px;
    border: none;
    border-radius: 4px 4px 0 0;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    font-size: 12px;
    cursor: var(--cursor-action);
  }
  .tw-tab:hover {
    color: var(--text-primary);
  }
  .tw-tab.active {
    background: var(--bg-editor);
    color: var(--text-primary);
  }
  .tw-pane {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .tw-pane.hidden {
    display: none;
  }
  .tw-pane > :global(.bottom-panel) {
    flex: 1;
    min-height: 0;
  }
  .tw-toast {
    position: absolute;
    right: 12px;
    bottom: 12px;
    max-width: 60%;
    padding: 6px 10px;
    border-radius: 4px;
    font-size: 11.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    box-shadow: 0 4px 14px rgb(0 0 0 / 25%);
  }
</style>
