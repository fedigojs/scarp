<script lang="ts">
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { ports } from "../ports/ports.svelte";
  import { filterListeners, formatAddresses, listenerUrl } from "../ports/portsView";
  import type { Listener } from "../../../bindings/scarp/internal/ports/models";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";

  interface Props {
    /** The panel is on screen: only then it refreshes every few seconds. */
    active: boolean;
  }

  let { active }: Props = $props();

  const REFRESH_MS = 3000;

  let query = $state("");
  let hideSystem = $state(true);
  let highlight = $state<number | null>(null);
  let menu = $state<{ x: number; y: number; l: Listener } | null>(null);

  let all = $derived(ports.snapshot?.listeners ?? []);
  let rows = $derived(filterListeners(all, { query, hideSystem }));
  let hiddenCount = $derived(hideSystem ? all.filter((l) => l.system).length : 0);

  $effect(() => {
    if (!active) return;
    void ports.refresh();
    const timer = setInterval(() => {
      if (!document.hidden) void ports.refresh();
    }, REFRESH_MS);
    return () => clearInterval(timer);
  });

  // "Show in Ports" from a run's "port in use" hint: filter to that port.
  $effect(() => {
    const focus = ide.portsFocus;
    if (!focus) return;
    untrack(() => {
      query = String(focus.port);
      highlight = focus.port;
      void ports.refresh();
    });
  });

  function ownerText(l: Listener): string {
    switch (l.owner.kind) {
      case "run":
        return ports.runOf(l)?.name ?? l.owner.label;
      case "terminal":
        return "Terminal";
      case "docker":
        return l.owner.container || l.owner.label;
      default:
        return "—";
    }
  }

  function ownerTitle(l: Listener): string {
    switch (l.owner.kind) {
      case "run":
        return `Run configuration: ${l.owner.label}. Click to show its output.`;
      case "terminal":
        return "Started from a Scarp terminal. Click to show the terminal.";
      case "docker":
        return `Published port of the Docker container ${l.owner.container}. Click to show it.`;
      default:
        return "Not started from Scarp";
    }
  }

  function showOwner(l: Listener) {
    const run = ports.runOf(l);
    if (run) ide.showRunSession(run.key);
    else if (l.owner.kind === "terminal") ide.showBottomTab("terminal");
    else if (l.owner.kind === "docker" && l.owner.container)
      ide.showDockerContainer(l.owner.container);
  }

  async function copy(text: string, what: string) {
    try {
      await navigator.clipboard.writeText(text);
      ide.notify(`Copied ${what}`);
    } catch {
      ide.notify("Could not copy to the clipboard");
    }
  }

  function stopTitle(l: Listener): string {
    if (l.protected) return l.protected;
    if (l.owner.kind === "run") return "Stop the run configuration";
    if (l.owner.kind === "docker") return `Stop the container ${l.owner.container}`;
    return `Stop ${l.process || "the process"} (SIGTERM)`;
  }

  function menuItems(l: Listener): ContextMenuItem[] {
    const items: ContextMenuItem[] = [
      { label: "Open in Browser", action: () => void ide.openExternalURL(listenerUrl(l)) },
      { label: "Copy URL", action: () => void copy(listenerUrl(l), listenerUrl(l)) },
    ];
    if (l.pid) items.push({ label: "Copy PID", action: () => void copy(String(l.pid), "PID") });
    if (l.command)
      items.push({ label: "Copy Command Line", action: () => void copy(l.command, "command") });
    if (l.owner.kind) {
      items.push({ divider: true });
      items.push({
        label:
          l.owner.kind === "run"
            ? "Show Run Output"
            : l.owner.kind === "docker"
              ? "Show Container"
              : "Show Terminal",
        action: () => showOwner(l),
      });
    }
    items.push({ divider: true });
    items.push({
      label: l.owner.kind === "docker" ? "Stop Container..." : "Stop...",
      danger: true,
      disabled: !!l.protected,
      action: () => void ports.stopListener(l),
    });
    return items;
  }

  function openMenu(e: MouseEvent, l: Listener) {
    e.preventDefault();
    menu = { x: e.clientX, y: e.clientY, l };
  }
</script>

<div class="ports">
  <div class="bar">
    <input
      class="filter"
      placeholder="Filter by port, process, PID or owner…"
      bind:value={query}
      spellcheck="false"
      oninput={() => (highlight = null)}
    />
    <label
      class="toggle"
      title="Hide other users' processes and system services (AirPlay, Handoff, …)"
    >
      <input type="checkbox" bind:checked={hideSystem} />
      Hide system processes
    </label>
    <span class="summary">
      {rows.length}
      {rows.length === 1 ? "port" : "ports"}{#if hiddenCount && !/^:?\d+$/.test(query.trim())}
        · {hiddenCount} hidden{/if}
    </span>
    <button
      type="button"
      class="refresh"
      disabled={ports.loading}
      title="Refresh (the list also refreshes every 3 seconds while it is on screen)"
      onclick={() => void ports.refresh()}
    >
      ⟳
    </button>
  </div>

  {#if ports.snapshot && !ports.snapshot.supported}
    <div class="empty">{ports.snapshot.error}</div>
  {:else if ports.snapshot?.error}
    <div class="empty err">Could not list ports: {ports.snapshot.error}</div>
  {:else if !ports.snapshot}
    <div class="empty">Loading…</div>
  {:else if rows.length === 0}
    <div class="empty">
      {#if query.trim()}
        Nothing listens on a port matching “{query.trim()}”.
      {:else}
        <p>
          No TCP port is listening{hideSystem && hiddenCount ? " outside system processes" : ""}.
        </p>
        <p>
          This panel shows every program on this machine that accepts network connections: dev
          servers, databases, containers. Start one from a run configuration and it shows up here
          with its owner, so you can open it in the browser or stop it when a port is taken.
        </p>
      {/if}
    </div>
  {:else}
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th class="c-port">Port</th>
            <th>Address</th>
            <th>Process</th>
            <th class="c-pid">PID</th>
            <th>Owner</th>
            <th class="c-acts"></th>
          </tr>
        </thead>
        <tbody>
          {#each rows as l (`${l.pid}:${l.port}`)}
            <tr
              class:hl={highlight === l.port}
              class:sys={l.system}
              class:busy={ports.stopping === `${l.pid}:${l.port}`}
              oncontextmenu={(e) => openMenu(e, l)}
            >
              <td class="c-port mono">{l.port}</td>
              <td class="addr" title={(l.addresses ?? []).join(", ")}>
                {formatAddresses(l.addresses)}
                {#if l.loopback}<span class="tag">local</span>{/if}
              </td>
              <td title={l.command || l.process}>
                <div class="proc">
                  <span class="pname">{l.process || "unknown"}</span>
                  {#if l.command && l.command !== l.process}
                    <span class="cmd">{l.command}</span>
                  {/if}
                </div>
              </td>
              <td class="c-pid mono">{l.pid || "—"}</td>
              <td class="owner">
                {#if l.owner.kind}
                  <button
                    type="button"
                    class="owner-link kind-{l.owner.kind}"
                    title={ownerTitle(l)}
                    onclick={() => showOwner(l)}
                  >
                    {ownerText(l)}
                  </button>
                {:else}
                  <span class="muted" title={l.user ? `User: ${l.user}` : undefined}>—</span>
                {/if}
              </td>
              <td class="c-acts">
                <button
                  type="button"
                  class="act"
                  title={`Open ${listenerUrl(l)}`}
                  onclick={() => void ide.openExternalURL(listenerUrl(l))}
                >
                  Open
                </button>
                <button
                  type="button"
                  class="act stop"
                  disabled={!!l.protected || ports.stopping !== null}
                  title={stopTitle(l)}
                  onclick={() => void ports.stopListener(l)}
                >
                  Stop
                </button>
                <button
                  type="button"
                  class="act more"
                  title="More actions"
                  onclick={(e) => {
                    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
                    menu = { x: r.left, y: r.bottom + 2, l };
                  }}
                >
                  ⋯
                </button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
  {#if ports.snapshot?.dockerError}
    <div class="foot" title={ports.snapshot.dockerError}>
      Docker is not reachable, so container ports are not attributed.
    </div>
  {/if}
</div>

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.l)} onClose={() => (menu = null)} />
{/if}

<style>
  .ports {
    display: flex;
    flex-direction: column;
    height: 100%;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
    background: var(--bg-editor);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 10px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .filter {
    flex: 1;
    min-width: 140px;
    max-width: 320px;
    padding: 3px 8px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
  }
  .toggle {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    user-select: none;
  }
  .summary {
    margin-left: auto;
    color: var(--text-muted);
  }
  .refresh {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    font-size: 14px;
  }
  .refresh:disabled {
    opacity: 0.5;
  }
  .table-wrap {
    flex: 1;
    overflow: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
  }
  th {
    position: sticky;
    top: 0;
    z-index: 1;
    background: var(--bg-editor);
    text-align: left;
    font-weight: 500;
    color: var(--text-muted);
    padding: 4px 10px;
    border-bottom: 1px solid var(--border-subtle);
  }
  td {
    padding: 3px 10px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    border-bottom: 1px solid color-mix(in srgb, var(--border-subtle) 60%, transparent);
  }
  tr:hover td {
    background: var(--bg-hover);
  }
  tr.hl td {
    background: var(--bg-selected);
  }
  tr.sys td {
    color: var(--text-secondary);
  }
  tr.busy td {
    opacity: 0.55;
  }
  .c-port {
    width: 64px;
  }
  .c-pid {
    width: 70px;
  }
  .c-acts {
    width: 128px;
    text-align: right;
  }
  .mono {
    font-family: var(--font-mono);
  }
  .c-port.mono {
    color: var(--text-bright);
  }
  .tag {
    margin-left: 4px;
    padding: 0 4px;
    border-radius: 3px;
    font-size: 10px;
    color: var(--text-muted);
    border: 1px solid var(--border-subtle);
  }
  .proc {
    display: flex;
    min-width: 0;
    gap: 8px;
    align-items: baseline;
  }
  .pname {
    flex: none;
    color: var(--text-bright);
  }
  .cmd {
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--text-muted);
    font-family: var(--font-mono);
    font-size: 11px;
  }
  .owner-link {
    border: none;
    background: transparent;
    padding: 0;
    font: inherit;
    color: var(--accent-text);
    cursor: var(--cursor-action);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .owner-link:hover {
    text-decoration: underline;
  }
  .owner-link.kind-docker {
    color: var(--cyan);
  }
  .owner-link.kind-terminal {
    color: var(--text-secondary);
  }
  .muted {
    color: var(--text-muted);
  }
  .act {
    padding: 1px 7px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    font-size: 11px;
    cursor: var(--cursor-action);
  }
  .act:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--text-primary);
  }
  .act.stop:hover:not(:disabled) {
    color: var(--red);
    border-color: var(--red);
  }
  .act:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .act.more {
    border-color: transparent;
  }
  .empty {
    padding: 14px;
    color: var(--text-muted);
    max-width: 640px;
    line-height: 1.5;
  }
  .empty p {
    margin: 0 0 6px;
  }
  .empty.err {
    color: var(--red);
  }
  .foot {
    padding: 4px 10px;
    border-top: 1px solid var(--border-subtle);
    color: var(--text-muted);
    font-size: 11px;
  }
</style>
