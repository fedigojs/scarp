<script lang="ts">
  // A bottom tool in its own native window, e.g. on another monitor. It shows the tool for the
  // project that is active in the main window. The main window owns the projects and sends what
  // the tool shows (ide.applyToolWindowMirror); the tool's actions that belong there run there
  // (see lib/state/toolWindowMirror.ts). The Terminal also hands its panels over through Go and
  // reports them back as they change, so closing this window (or the window hanging) gives the
  // terminals back to the main window.
  import { flushSync, onMount } from "svelte";
  import { Events, Window } from "@wailsio/runtime";
  import { ide, type PendingTerminalCmd } from "./lib/state/ide.svelte";
  import * as ToolWindowService from "../bindings/scarp/internal/toolwindow/service";
  import type { DockerLogEvent } from "../bindings/scarp/internal/remote/models";
  import BottomPanel from "./lib/components/BottomPanel.svelte";
  import ConfirmDialog from "./lib/components/ConfirmDialog.svelte";
  import {
    DEFAULT_TERMINAL_KEY,
    parseToolState,
    setPendingState,
    snapshotAll,
    withHandoff,
  } from "./lib/terminal/handoff";
  import { BOTTOM_TOOL_NAMES, type BottomTool } from "./lib/state/toolWindows";

  let { tool }: { tool: BottomTool } = $props();

  let ready = $state(false);
  let dockingBack = false;
  let lastState = "";

  let projectName = $derived(ide.activeProject?.info.name || "Local");

  $effect(() => {
    void Window.SetTitle(`${BOTTOM_TOOL_NAMES[tool]} — ${projectName}`).catch(() => undefined);
  });

  const isOpen = (key: string) =>
    key === DEFAULT_TERMINAL_KEY || ide.projects.some((p) => p.info.root === key);

  /** The Terminal's panels, as the main window gets them back. */
  function terminalState(): string {
    return tool === "terminal" ? JSON.stringify(snapshotAll()) : "";
  }

  async function reportState() {
    if (dockingBack || !ready || tool !== "terminal") return;
    const json = terminalState();
    if (json === lastState) return;
    lastState = json;
    await ToolWindowService.SetState(tool, json).catch(() => undefined);
  }

  /** Hands the tool back to the main window and closes this window. */
  async function dockBack(mode: string) {
    if (dockingBack) return;
    const json = terminalState();
    dockingBack = true;
    await ToolWindowService.SetState(tool, json).catch(() => undefined);
    // Unmounting stops a Docker log stream too, but the window may be gone before that call
    // reaches Go; stop it first so no stream is left running.
    if (tool === "docker") await ide.stopDockerLogs().catch(() => undefined);
    // Unmount without stopping terminal sessions: the main window attaches to them.
    withHandoff(() => {
      ready = false;
      flushSync();
    });
    await ToolWindowService.DockBack(tool, mode).catch(() => undefined);
  }

  onMount(() => {
    const unsubs: Array<() => void> = [];
    let timer: ReturnType<typeof setInterval> | undefined;
    void (async () => {
      await ide.initToolWindow(tool);
      ide.applyMainProjects(await ToolWindowService.GetMainState().catch(() => ""));
      ide.applyToolWindowMirror(tool, await ToolWindowService.GetMirror(tool).catch(() => ""));
      if (tool === "terminal") {
        setPendingState(
          parseToolState(await ToolWindowService.GetState(tool).catch(() => ""), isOpen),
        );
      }
      // Here the tool is always shown.
      ide.toolDocks[tool].mode = "window";
      ide.toolWindowOpen = [tool];
      ready = true;
      timer = setInterval(() => void reportState(), 1000);
    })();

    unsubs.push(
      Events.On("toolwindow:main-state", (ev: { data?: string }) => {
        if (typeof ev?.data === "string") ide.applyMainProjects(ev.data);
      }),
      Events.On("toolwindow:mirror", (ev: { data?: { tool?: string; payload?: string } }) => {
        if (ev?.data?.tool === tool) ide.applyToolWindowMirror(tool, ev.data.payload ?? "");
      }),
      Events.On("toolwindow:close-request", (ev: { data?: { tool?: string } }) => {
        if (ev?.data?.tool === tool) void dockBack("");
      }),
      Events.On("toolwindow:command", (ev: { data?: { tool?: string; payload?: string } }) => {
        if (ev?.data?.tool !== tool || !ev.data.payload) return;
        try {
          const cmd = JSON.parse(ev.data.payload) as PendingTerminalCmd & { stopRun?: string };
          if (tool === "run") {
            // The main window stops a run configuration (Ports, closing its tab...).
            if (typeof cmd.stopRun === "string") void ide.stopRunSession(cmd.stopRun);
          } else if (tool === "terminal") {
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
  {#if ready}
    <BottomPanel {tool} onDockBack={(mode) => void dockBack(mode)} />
  {/if}
  {#if ide.toast}
    <div class="tw-toast" role="status">{ide.toast}</div>
  {/if}
  <ConfirmDialog />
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
  .tw-shell > :global(.bottom-panel) {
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
