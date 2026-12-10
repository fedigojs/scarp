<script lang="ts">
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import TerminalPane from "./TerminalPane.svelte";

  interface TermTab {
    id: number;
    title: string;
    cwd: string;
    projectKey?: string;
    program?: "ssh" | "docker";
    args?: string[];
  }

  function makeRemoteTab(id: number, host: string, remoteRoot?: string): TermTab {
    const dir = (remoteRoot || "").trim();
    const args = dir
      ? ["-t", host, `cd -- '${dir.replace(/'/g, "'\\''")}' && exec "\${SHELL:-/bin/sh}" -l`]
      : [host];
    return {
      id,
      title: `ssh: ${host}`,
      cwd: dir ? `${host}:${dir}` : host,
      projectKey: `ssh://${host}${dir}`,
      program: "ssh",
      args,
    };
  }

  function makeInitialTab(): TermTab {
    const active = ide.activeProject;
    if (active?.remoteHost) {
      return makeRemoteTab(1, active.remoteHost, active.remoteRoot);
    }
    return {
      id: 1,
      title: ide.workspace?.name ? `Local (${ide.workspace.name})` : "Local",
      cwd: ide.workspace?.root || ide.defaultFolder || "",
    };
  }

  let nextId = 2;
  let tabs = $state<TermTab[]>([makeInitialTab()]);
  let activeId = $state<number>(1);
  let paneRefs = $state<Record<number, ReturnType<typeof TerminalPane> | undefined>>({});
  let activeTab = $derived(tabs.find((t) => t.id === activeId));

  // Auto-open or focus an SSH terminal in the remote project folder whenever Terminal is opened on a remote project.
  $effect(() => {
    const visible = ide.bottomVisible && ide.bottomTab === "terminal";
    const proj = ide.activeProject;
    if (!visible || !proj?.remoteHost) return;
    const host = proj.remoteHost;
    const root = proj.remoteRoot || "";
    const key = `ssh://${host}${root}`;
    untrack(() => {
      const existing = tabs.find((t) => t.projectKey === key);
      if (existing) {
        activeId = existing.id;
        return;
      }
      const created = makeRemoteTab(nextId++, host, root);
      tabs = [...tabs, created];
      activeId = created.id;
    });
  });

  $effect(() => {
    const cmd = ide.pendingTerminalCmd;
    if (!cmd) return;
    untrack(() => {
      ide.pendingTerminalCmd = null;
      const created: TermTab = {
        id: nextId++,
        title: cmd.title,
        cwd: ide.defaultFolder || "",
        program: cmd.program,
        args: cmd.args,
      };
      tabs = [...tabs, created];
      activeId = created.id;
    });
  });

  function addTab() {
    const activeProj = ide.activeProject;
    if (activeProj?.remoteHost) {
      const created = makeRemoteTab(nextId++, activeProj.remoteHost, activeProj.remoteRoot);
      tabs = [...tabs, created];
      activeId = created.id;
      return;
    }
    const cwd = ide.workspace?.root || ide.defaultFolder || "";
    const label = ide.workspace?.name ? `Local (${ide.workspace.name})` : `Local (${tabs.length + 1})`;
    const created: TermTab = { id: nextId++, title: label, cwd };
    tabs = [...tabs, created];
    activeId = created.id;
  }

  function closeTab(id: number) {
    if (tabs.length <= 1) {
      // Keep at least one terminal tab; restart it instead.
      const t = tabs[0];
      void paneRefs[id]?.restart(t?.program ? undefined : ide.workspace?.root);
      return;
    }
    const idx = tabs.findIndex((t) => t.id === id);
    const next = tabs.filter((t) => t.id !== id);
    tabs = next;
    delete paneRefs[id];
    if (activeId === id) {
      activeId = next[Math.max(0, idx - 1)].id;
    }
  }
</script>

<div class="term-shell">
  <div class="term-bar">
    <div class="term-tabs">
      {#each tabs as t (t.id)}
        <div
          class="ttab"
          class:active={t.id === activeId}
          role="tab"
          aria-selected={t.id === activeId}
          tabindex="0"
          title={t.cwd}
          onclick={() => (activeId = t.id)}
          onkeydown={(e) => {
            if (e.key === "Enter") activeId = t.id;
          }}
        >
          <span>{t.title}</span>
          <button
            type="button"
            class="tclose"
            title="Close Terminal Tab"
            onclick={(e) => {
              e.stopPropagation();
              closeTab(t.id);
            }}
          >
            ×
          </button>
        </div>
      {/each}

      <button type="button" class="add-btn" title="New Terminal Tab" onclick={addTab}>
        +
      </button>
    </div>

    <div class="acts">
      {#if ide.activeProject?.remoteHost && ide.activeProject.remoteRoot}
        <button
          type="button"
          class="tbtn"
          title={`Open SSH shell in ${ide.activeProject.remoteHost}:${ide.activeProject.remoteRoot}`}
          onclick={() => ide.openSSHTerminal(ide.activeProject!.remoteHost!, ide.activeProject!.remoteRoot!)}
        >
          + SSH ({ide.activeProject.remoteHost})
        </button>
      {/if}
      <button type="button" class="tbtn" onclick={() => paneRefs[activeId]?.clear()}>Clear</button>
      <button
        type="button"
        class="tbtn"
        onclick={() => void paneRefs[activeId]?.restart(activeTab?.program ? undefined : ide.workspace?.root)}
      >
        {activeTab?.program ? "Reconnect" : `Restart in ${ide.workspace?.name || "cwd"}`}
      </button>
    </div>
  </div>

  <div class="panes">
    {#each tabs as t (t.id)}
      <TerminalPane
        bind:this={paneRefs[t.id]}
        cwd={t.cwd}
        active={t.id === activeId}
        program={t.program}
        args={t.args}
      />
    {/each}
  </div>
</div>

<style>
  .term-shell {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: #0e1013;
    overflow: hidden;
  }

  .term-bar {
    height: 26px;
    padding: 0 6px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .term-tabs {
    display: flex;
    align-items: center;
    gap: 3px;
    min-width: 0;
    overflow-x: auto;
  }

  .ttab {
    height: 20px;
    padding: 0 6px 0 8px;
    border-radius: 3px;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--text-muted);
    cursor: pointer;
    flex-shrink: 0;
  }

  .ttab:hover {
    background: var(--bg-hover);
    color: var(--text-secondary);
  }

  .ttab.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .tclose {
    width: 14px;
    height: 14px;
    border-radius: 2px;
    font-size: 12px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .tclose:hover {
    background: rgba(255, 255, 255, 0.12);
    color: var(--text-primary);
  }

  .add-btn {
    width: 20px;
    height: 20px;
    border-radius: 3px;
    font-size: 14px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .add-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .acts {
    display: flex;
    gap: 5px;
    flex-shrink: 0;
  }

  .tbtn {
    height: 19px;
    padding: 0 6px;
    border-radius: 2px;
    font-size: 10.5px;
    color: var(--text-secondary);
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
  }

  .tbtn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .panes {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }
</style>
