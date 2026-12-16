<script lang="ts">
  // A bottom tool (the Terminal for now) in its own native window, e.g. on another monitor.
  // It shows the Terminal of the project that is active in the main window. Its layout came
  // from the main window through Go, and it reports the layout back to Go as it changes, so
  // closing this window (or the window hanging) gives the terminals back to the main window.
  import { flushSync, onMount, untrack } from "svelte";
  import { Events, Window } from "@wailsio/runtime";
  import { ide, type PendingTerminalCmd } from "./lib/state/ide.svelte";
  import * as ToolWindowService from "../bindings/scarp/internal/toolwindow/service";
  import TerminalPanel from "./lib/components/TerminalPanel.svelte";
  import ToolWindowIcon from "./lib/components/ToolWindowIcon.svelte";
  import ContextMenu, { type ContextMenuItem } from "./lib/components/ContextMenu.svelte";
  import {
    DEFAULT_TERMINAL_KEY,
    parseToolState,
    pendingKeys,
    setPendingState,
    snapshotAll,
    withHandoff,
  } from "./lib/terminal/handoff";
  import { BOTTOM_TOOL_NAMES, type BottomTool } from "./lib/state/toolWindows";

  let { tool }: { tool: BottomTool } = $props();

  interface MainProject {
    key: string;
    root: string;
    name: string;
    remoteHost: string;
    remoteRoot: string;
  }
  interface MainState {
    activeKey: string;
    defaultFolder: string;
    projects: MainProject[];
  }

  let main = $state<MainState>({
    activeKey: DEFAULT_TERMINAL_KEY,
    defaultFolder: "",
    projects: [],
  });
  let ready = $state(false);
  let mountedKeys = $state<string[]>([]);
  let dockMenu = $state<{ x: number; y: number } | null>(null);
  let dockingBack = false;
  let lastState = "";

  const isOpen = (key: string) =>
    key === DEFAULT_TERMINAL_KEY || main.projects.some((p) => p.key === key);
  let activeKey = $derived(isOpen(main.activeKey) ? main.activeKey : DEFAULT_TERMINAL_KEY);
  let activeProject = $derived(main.projects.find((p) => p.key === activeKey));
  let projectName = $derived(activeProject?.name || "Local");

  function applyMain(json: string) {
    try {
      const m = JSON.parse(json) as Partial<MainState>;
      if (!m || !Array.isArray(m.projects)) return;
      main = {
        activeKey: m.activeKey || DEFAULT_TERMINAL_KEY,
        defaultFolder: m.defaultFolder || "",
        projects: m.projects,
      };
      if (main.defaultFolder) ide.defaultFolder = main.defaultFolder;
    } catch {
      // keep the last state
    }
  }

  // The active project's panel mounts when needed; panels of closed projects go away (their
  // sessions were stopped by the main window when it closed the project).
  $effect(() => {
    if (!ready) return;
    const key = activeKey;
    const projects = main.projects;
    untrack(() => {
      const keep = mountedKeys.filter(
        (k) => k === DEFAULT_TERMINAL_KEY || projects.some((p) => p.key === k),
      );
      if (!keep.includes(key)) keep.push(key);
      if (keep.length !== mountedKeys.length || keep.some((k, i) => k !== mountedKeys[i])) {
        mountedKeys = keep;
      }
    });
  });

  $effect(() => {
    void Window.SetTitle(`${BOTTOM_TOOL_NAMES[tool]} — ${projectName}`).catch(() => undefined);
  });

  async function reportState() {
    if (dockingBack || !ready) return;
    const json = JSON.stringify(snapshotAll());
    if (json === lastState) return;
    lastState = json;
    await ToolWindowService.SetState(tool, json).catch(() => undefined);
  }

  /** Hands the panels back to the main window and closes this window. */
  async function dockBack(mode: string) {
    if (dockingBack) return;
    const json = JSON.stringify(snapshotAll());
    dockingBack = true;
    await ToolWindowService.SetState(tool, json).catch(() => undefined);
    // Unmount without stopping the sessions: the main window attaches to them.
    withHandoff(() => {
      ready = false;
      flushSync();
    });
    await ToolWindowService.DockBack(tool, mode).catch(() => undefined);
  }

  const dockItems: ContextMenuItem[] = [
    { label: "Dock Bottom", action: () => void dockBack("bottom") },
    { label: "Dock Left", action: () => void dockBack("left") },
    { label: "Dock Right", action: () => void dockBack("right") },
  ];

  onMount(() => {
    const unsubs: Array<() => void> = [];
    let timer: ReturnType<typeof setInterval> | undefined;
    void (async () => {
      await ide.initToolWindow();
      applyMain(await ToolWindowService.GetMainState().catch(() => ""));
      setPendingState(
        parseToolState(await ToolWindowService.GetState(tool).catch(() => ""), isOpen),
      );
      mountedKeys = [...new Set([...pendingKeys(), activeKey])];
      ready = true;
      timer = setInterval(() => void reportState(), 1000);
    })();

    unsubs.push(
      Events.On("toolwindow:main-state", (ev: { data?: string }) => {
        if (typeof ev?.data === "string") applyMain(ev.data);
      }),
      Events.On("toolwindow:close-request", (ev: { data?: { tool?: string } }) => {
        if (ev?.data?.tool === tool) void dockBack("");
      }),
      Events.On("toolwindow:command", (ev: { data?: { tool?: string; payload?: string } }) => {
        if (ev?.data?.tool !== tool || !ev.data.payload) return;
        try {
          ide.pendingTerminalCmd = JSON.parse(ev.data.payload) as PendingTerminalCmd;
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
  <div class="tw-header">
    <span class="tw-name">
      <ToolWindowIcon id={tool} />
      {BOTTOM_TOOL_NAMES[tool]}
      <span class="tw-project" title={activeProject?.root ?? ""}>{projectName}</span>
    </span>
    <div class="tw-acts">
      <button
        type="button"
        class="tw-btn"
        title="Put the Terminal back into the main window, where it was docked"
        onclick={() => void dockBack("")}
      >
        Dock Back
      </button>
      <button
        type="button"
        class="tw-btn icon"
        title="Dock to..."
        onclick={(e) => {
          const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
          dockMenu = { x: r.left, y: r.bottom + 2 };
        }}
      >
        <svg viewBox="0 0 16 16" width="12" height="12" fill="currentColor">
          <circle cx="3.5" cy="8" r="1.2" />
          <circle cx="8" cy="8" r="1.2" />
          <circle cx="12.5" cy="8" r="1.2" />
        </svg>
      </button>
    </div>
  </div>
  <div class="tw-body">
    {#if ready && tool === "terminal"}
      {#each mountedKeys as key (key)}
        {@const proj = main.projects.find((p) => p.key === key)}
        <div class="tw-pane" class:hidden={key !== activeKey}>
          <TerminalPanel
            projectKey={key}
            projectRoot={proj?.root || main.defaultFolder || ""}
            projectName={proj?.name || "Local"}
            remoteHost={proj?.remoteHost || undefined}
            remoteRoot={proj?.remoteRoot || undefined}
            panelActive={key === activeKey}
          />
        </div>
      {/each}
    {/if}
  </div>
  {#if ide.toast}
    <div class="tw-toast" role="status">{ide.toast}</div>
  {/if}
  {#if dockMenu}
    <ContextMenu
      x={dockMenu.x}
      y={dockMenu.y}
      items={dockItems}
      onClose={() => (dockMenu = null)}
    />
  {/if}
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
  .tw-header {
    height: 30px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }
  .tw-name {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-secondary);
    min-width: 0;
  }
  .tw-project {
    font-weight: 400;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tw-acts {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .tw-btn {
    height: 20px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    color: var(--text-secondary);
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    display: inline-flex;
    align-items: center;
  }
  .tw-btn.icon {
    padding: 0 5px;
  }
  .tw-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .tw-body {
    position: relative;
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .tw-pane {
    position: absolute;
    inset: 0;
    display: flex;
  }
  .tw-pane.hidden {
    display: none;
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
