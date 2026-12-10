<script lang="ts">
  import { untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import TerminalPane from "./TerminalPane.svelte";
  import TerminalSplitNode, {
    type SplitDir,
    type TermPaneSpec,
    type TermSplitNode,
  } from "./TerminalSplitNode.svelte";

  interface TermTab {
    id: number;
    title: string;
    cwd: string;
    projectKey?: string;
    root: TermSplitNode;
    focusedPaneId: number;
  }

  let nextId = 10;

  function makeRemotePane(host: string, remoteRoot?: string): TermPaneSpec {
    const dir = (remoteRoot || "").trim();
    const args = dir
      ? ["-t", host, `cd -- '${dir.replace(/'/g, "'\\''")}' && exec "\${SHELL:-/bin/sh}" -l`]
      : [host];
    return {
      id: nextId++,
      title: `ssh: ${host}`,
      cwd: dir ? `${host}:${dir}` : host,
      program: "ssh",
      args,
    };
  }

  function makeLocalPane(): TermPaneSpec {
    const cwd = ide.workspace?.root || ide.defaultFolder || "";
    const title = ide.workspace?.name ? `Local (${ide.workspace.name})` : "Local";
    return { id: nextId++, title, cwd };
  }

  function makeTabFromPane(pane: TermPaneSpec, projectKey?: string): TermTab {
    return {
      id: nextId++,
      title: pane.title,
      cwd: pane.cwd,
      projectKey,
      root: { kind: "pane", pane },
      focusedPaneId: pane.id,
    };
  }

  function makeInitialTab(): TermTab {
    const active = ide.activeProject;
    if (active?.remoteHost) {
      const p = makeRemotePane(active.remoteHost, active.remoteRoot);
      return makeTabFromPane(p, `ssh://${active.remoteHost}${active.remoteRoot || ""}`);
    }
    return makeTabFromPane(makeLocalPane());
  }

  function countPanes(node: TermSplitNode): number {
    if (node.kind === "pane") return 1;
    return countPanes(node.first) + countPanes(node.second);
  }

  function findPane(node: TermSplitNode, paneId: number): TermPaneSpec | null {
    if (node.kind === "pane") return node.pane.id === paneId ? node.pane : null;
    return findPane(node.first, paneId) ?? findPane(node.second, paneId);
  }

  function firstPaneId(node: TermSplitNode): number {
    return node.kind === "pane" ? node.pane.id : firstPaneId(node.first);
  }

  function splitNodeInTree(
    node: TermSplitNode,
    targetPaneId: number,
    dir: SplitDir,
    newPane: TermPaneSpec
  ): TermSplitNode {
    if (node.kind === "pane") {
      if (node.pane.id !== targetPaneId) return node;
      return {
        kind: "split",
        id: nextId++,
        dir,
        ratio: 0.5,
        first: node,
        second: { kind: "pane", pane: newPane },
      };
    }
    return {
      ...node,
      first: splitNodeInTree(node.first, targetPaneId, dir, newPane),
      second: splitNodeInTree(node.second, targetPaneId, dir, newPane),
    };
  }

  function removePaneFromTree(node: TermSplitNode, targetPaneId: number): TermSplitNode | null {
    if (node.kind === "pane") {
      return node.pane.id === targetPaneId ? null : node;
    }
    const left = removePaneFromTree(node.first, targetPaneId);
    const right = removePaneFromTree(node.second, targetPaneId);
    if (!left && !right) return null;
    if (!left) return right;
    if (!right) return left;
    return { ...node, first: left, second: right };
  }

  function updateSplitRatio(node: TermSplitNode, splitId: number, ratio: number): TermSplitNode {
    if (node.kind === "pane") return node;
    if (node.id === splitId) {
      return { ...node, ratio };
    }
    return {
      ...node,
      first: updateSplitRatio(node.first, splitId, ratio),
      second: updateSplitRatio(node.second, splitId, ratio),
    };
  }

  const initialTab = makeInitialTab();
  let tabs = $state<TermTab[]>([initialTab]);
  let activeId = $state<number>(initialTab.id);
  const paneRefs = new Map<number, ReturnType<typeof TerminalPane>>();

  let activeTab = $derived(tabs.find((t) => t.id === activeId));
  let activePane = $derived(activeTab ? findPane(activeTab.root, activeTab.focusedPaneId) : null);

  function registerPane(paneId: number, ref: ReturnType<typeof TerminalPane> | undefined) {
    if (ref) {
      paneRefs.set(paneId, ref);
    } else {
      paneRefs.delete(paneId);
    }
  }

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
      const created = makeTabFromPane(makeRemotePane(host, root), key);
      tabs = [...tabs, created];
      activeId = created.id;
    });
  });

  $effect(() => {
    const cmd = ide.pendingTerminalCmd;
    if (!cmd) return;
    untrack(() => {
      ide.pendingTerminalCmd = null;
      const pane: TermPaneSpec = {
        id: nextId++,
        title: cmd.title,
        cwd: ide.defaultFolder || "",
        program: cmd.program,
        args: cmd.args,
      };
      const created = makeTabFromPane(pane);
      tabs = [...tabs, created];
      activeId = created.id;
    });
  });

  function addTab() {
    const activeProj = ide.activeProject;
    if (activeProj?.remoteHost) {
      const pane = makeRemotePane(activeProj.remoteHost, activeProj.remoteRoot);
      const created = makeTabFromPane(pane);
      tabs = [...tabs, created];
      activeId = created.id;
      return;
    }
    const created = makeTabFromPane(makeLocalPane());
    tabs = [...tabs, created];
    activeId = created.id;
  }

  function splitPaneInTab(tabId: number, targetPaneId: number, dir: SplitDir) {
    const tab = tabs.find((t) => t.id === tabId);
    if (!tab) return;
    const sourcePane = findPane(tab.root, targetPaneId);
    let newPane: TermPaneSpec;
    if (sourcePane?.program) {
      newPane = {
        id: nextId++,
        title: sourcePane.title,
        cwd: sourcePane.cwd,
        program: sourcePane.program,
        args: sourcePane.args ? [...sourcePane.args] : undefined,
      };
    } else if (ide.activeProject?.remoteHost) {
      newPane = makeRemotePane(ide.activeProject.remoteHost, ide.activeProject.remoteRoot);
    } else {
      newPane = makeLocalPane();
    }
    tab.root = splitNodeInTree(tab.root, targetPaneId, dir, newPane);
    tab.focusedPaneId = newPane.id;
  }

  function closePaneInTab(tabId: number, targetPaneId: number) {
    const tab = tabs.find((t) => t.id === tabId);
    if (!tab) return;
    const updated = removePaneFromTree(tab.root, targetPaneId);
    if (!updated) {
      closeTab(tabId);
      return;
    }
    tab.root = updated;
    if (tab.focusedPaneId === targetPaneId) {
      tab.focusedPaneId = firstPaneId(updated);
    }
  }

  function focusPaneInTab(tabId: number, paneId: number) {
    const tab = tabs.find((t) => t.id === tabId);
    if (tab) {
      tab.focusedPaneId = paneId;
    }
  }

  function resizeSplitInTab(tabId: number, splitId: number, nextRatio: number) {
    const tab = tabs.find((t) => t.id === tabId);
    if (tab) {
      tab.root = updateSplitRatio(tab.root, splitId, nextRatio);
    }
  }

  function closeTab(id: number) {
    if (tabs.length <= 1) {
      const t = tabs[0];
      if (t) {
        const p = findPane(t.root, t.focusedPaneId);
        void paneRefs.get(t.focusedPaneId)?.restart(p?.program ? undefined : ide.workspace?.root);
      }
      return;
    }
    const idx = tabs.findIndex((t) => t.id === id);
    const next = tabs.filter((t) => t.id !== id);
    tabs = next;
    if (activeId === id) {
      activeId = next[Math.max(0, idx - 1)].id;
    }
  }
</script>

<div class="term-shell">
  <div class="term-bar">
    <div class="term-tabs">
      {#each tabs as t (t.id)}
        {@const cnt = countPanes(t.root)}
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
          {#if cnt > 1}
            <span class="split-cnt" title={`${cnt} split panes`}>{cnt}</span>
          {/if}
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
      {#if activeTab}
        <button
          type="button"
          class="tbtn icon-tbtn"
          title="Split Terminal Right"
          onclick={() => splitPaneInTab(activeTab!.id, activeTab!.focusedPaneId, "horizontal")}
        >
          <svg viewBox="0 0 14 14" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.3">
            <rect x="1.5" y="2" width="11" height="10" rx="1.2" />
            <path d="M7 2v10" />
          </svg>
          <span>Split Right</span>
        </button>
        <button
          type="button"
          class="tbtn icon-tbtn"
          title="Split Terminal Down"
          onclick={() => splitPaneInTab(activeTab!.id, activeTab!.focusedPaneId, "vertical")}
        >
          <svg viewBox="0 0 14 14" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.3">
            <rect x="1.5" y="2" width="11" height="10" rx="1.2" />
            <path d="M1.5 7h11" />
          </svg>
          <span>Split Down</span>
        </button>
      {/if}
      <button
        type="button"
        class="tbtn"
        onclick={() => {
          if (activeTab) paneRefs.get(activeTab.focusedPaneId)?.clear();
        }}
      >
        Clear
      </button>
      <button
        type="button"
        class="tbtn"
        onclick={() => {
          if (activeTab) {
            void paneRefs
              .get(activeTab.focusedPaneId)
              ?.restart(activePane?.program ? undefined : ide.workspace?.root);
          }
        }}
      >
        {activePane?.program ? "Reconnect" : `Restart in ${ide.workspace?.name || "cwd"}`}
      </button>
    </div>
  </div>

  <div class="panes">
    {#each tabs as t (t.id)}
      {@const isTabActive = t.id === activeId}
      <div class="tab-container" class:hidden={!isTabActive}>
        <TerminalSplitNode
          node={t.root}
          tabActive={isTabActive}
          isSplit={countPanes(t.root) > 1}
          focusedPaneId={t.focusedPaneId}
          onFocusPane={(paneId) => focusPaneInTab(t.id, paneId)}
          onSplitPane={(paneId, dir) => splitPaneInTab(t.id, paneId, dir)}
          onClosePane={(paneId) => closePaneInTab(t.id, paneId)}
          onRegisterPane={registerPane}
          onResizeSplit={(splitId, ratio) => resizeSplitInTab(t.id, splitId, ratio)}
        />
      </div>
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

  .split-cnt {
    font-family: var(--font-mono);
    font-size: 9.5px;
    padding: 0 4px;
    border-radius: 2px;
    background: rgba(78, 142, 247, 0.2);
    color: #8ab4f8;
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
    align-items: center;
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

  .icon-tbtn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  .panes {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }

  .tab-container {
    width: 100%;
    height: 100%;
    display: flex;
    overflow: hidden;
  }

  .tab-container.hidden {
    display: none;
  }
</style>
