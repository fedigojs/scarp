<script lang="ts">
  import { onMount, setContext, untrack } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { portal } from "../actions/portal";
  import {
    nextIdAfter,
    registerPanel,
    snapshotPanel,
    takePendingPanel,
    type TabState,
  } from "../terminal/handoff";
  import TerminalPane from "./TerminalPane.svelte";
  import TerminalSplitNode, {
    type SplitDir,
    type TermPaneSpec,
    type TermSplitNode,
  } from "./TerminalSplitNode.svelte";

  interface Props {
    /** Key of the project this panel belongs to (its root, or "__default__"). */
    projectKey: string;
    projectRoot: string;
    projectName: string;
    remoteHost?: string;
    remoteRoot?: string;
    panelActive: boolean;
  }

  let { projectKey, projectRoot, projectName, remoteHost, remoteRoot, panelActive }: Props =
    $props();

  // Terminal panes register their sessions under this project so closing the project (or
  // quitting) can list and stop what runs in them.
  setContext("scarp-terminal-project", () => projectKey);

  interface TermTab {
    id: number;
    title: string;
    cwd: string;
    root: TermSplitNode;
    focusedPaneId: number;
  }

  let nextId = 10;

  function makeRemotePane(host: string, dirPath?: string): TermPaneSpec {
    const dir = (dirPath || "").trim();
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
    const cwd = projectRoot || ide.defaultFolder || "";
    const title = projectName ? `Local (${projectName})` : "Local";
    return { id: nextId++, title, cwd };
  }

  function makeTabFromPane(pane: TermPaneSpec): TermTab {
    return {
      id: nextId++,
      title: pane.title,
      cwd: pane.cwd,
      root: { kind: "pane", pane },
      focusedPaneId: pane.id,
    };
  }

  function makeDefaultPane(): TermPaneSpec {
    if (remoteHost) {
      return makeRemotePane(remoteHost, remoteRoot);
    }
    return makeLocalPane();
  }

  function countPanes(node: TermSplitNode): number {
    if (node.kind === "pane") return 1;
    return countPanes(node.first) + countPanes(node.second);
  }

  function findPane(node: TermSplitNode, paneId: number): TermPaneSpec | null {
    if (node.kind === "pane") return node.pane.id === paneId ? node.pane : null;
    return findPane(node.first, paneId) ?? findPane(node.second, paneId);
  }

  function panesOf(node: TermSplitNode): TermPaneSpec[] {
    if (node.kind === "pane") return [node.pane];
    return [...panesOf(node.first), ...panesOf(node.second)];
  }

  function firstPaneId(node: TermSplitNode): number {
    return node.kind === "pane" ? node.pane.id : firstPaneId(node.first);
  }

  function splitNodeInTree(
    node: TermSplitNode,
    targetPaneId: number,
    dir: SplitDir,
    newPane: TermPaneSpec,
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

  let tabs = $state<TermTab[]>([]);
  let activeId = $state<number>(0);
  const paneRefs: Record<number, ReturnType<typeof TerminalPane> | undefined> = {};
  // Where each pane's terminal is shown: the slot TerminalSplitNode renders for it.
  let paneSlots = $state<Record<number, HTMLElement | undefined>>({});

  let activeTab = $derived(tabs.find((t) => t.id === activeId));
  let activePane = $derived(activeTab ? findPane(activeTab.root, activeTab.focusedPaneId) : null);

  onMount(() => {
    // Tabs moved here from another window (Terminal opened in its own window, or docked back).
    const restored = takePendingPanel(projectKey);
    if (restored && tabs.length === 0) {
      nextId = Math.max(nextId, nextIdAfter(restored));
      tabs = restored.tabs as TermTab[];
      activeId = restored.activeId;
    }
    if (tabs.length === 0) {
      const first = makeTabFromPane(makeDefaultPane());
      tabs = [first];
      activeId = first.id;
    }
    return registerPanel(projectKey, () =>
      snapshotPanel(
        $state.snapshot(tabs) as TabState[],
        activeId,
        (paneId) => paneRefs[paneId]?.currentSession() ?? null,
      ),
    );
  });

  function registerSlot(paneId: number, el: HTMLElement | undefined) {
    // A split or close re-creates the slot of a pane that stays. The old slot may unregister
    // after the new one registered, so unregistering is ignored: entries are dropped when the
    // pane itself goes away (closePaneInTab, closeTab).
    if (el) paneSlots[paneId] = el;
  }

  function forgetSlots(node: TermSplitNode) {
    for (const p of panesOf(node)) delete paneSlots[p.id];
  }

  $effect(() => {
    if (!panelActive) return;
    const cmd = ide.pendingTerminalCmd;
    if (!cmd) return;
    untrack(() => {
      ide.pendingTerminalCmd = null;
      const pane: TermPaneSpec = {
        id: nextId++,
        title: cmd.title,
        cwd: cmd.cwd || ide.defaultFolder || "",
        program: cmd.program,
        args: cmd.args,
        run: cmd.run,
      };
      const created = makeTabFromPane(pane);
      tabs = [...tabs, created];
      activeId = created.id;
    });
  });

  function addTab() {
    const created = makeTabFromPane(makeDefaultPane());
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
    } else {
      newPane = makeDefaultPane();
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
    delete paneSlots[targetPaneId];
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
        void paneRefs[t.focusedPaneId]?.restart(p?.program ? undefined : projectRoot);
      }
      return;
    }
    const idx = tabs.findIndex((t) => t.id === id);
    const closing = tabs[idx];
    if (closing) forgetSlots(closing.root);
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

      <button type="button" class="add-btn" title="New Terminal Tab" onclick={addTab}> + </button>
    </div>

    <div class="acts">
      {#if activeTab}
        <button
          type="button"
          class="tbtn icon-tbtn"
          title="Split Terminal Right"
          onclick={() => splitPaneInTab(activeTab!.id, activeTab!.focusedPaneId, "horizontal")}
        >
          <svg
            viewBox="0 0 14 14"
            width="12"
            height="12"
            fill="none"
            stroke="currentColor"
            stroke-width="1.3"
          >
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
          <svg
            viewBox="0 0 14 14"
            width="12"
            height="12"
            fill="none"
            stroke="currentColor"
            stroke-width="1.3"
          >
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
          if (activeTab) paneRefs[activeTab.focusedPaneId]?.clear();
        }}
      >
        Clear
      </button>
      <button
        type="button"
        class="tbtn"
        onclick={() => {
          if (activeTab) {
            void paneRefs[activeTab.focusedPaneId]?.restart(
              activePane?.program ? undefined : projectRoot,
            );
          }
        }}
      >
        {activePane?.program ? "Reconnect" : `Restart in ${projectName || "cwd"}`}
      </button>
    </div>
  </div>

  <div class="panes">
    {#each tabs as t (t.id)}
      {@const isTabActive = t.id === activeId}
      <div class="tab-container" class:hidden={!isTabActive}>
        <TerminalSplitNode
          node={t.root}
          tabActive={panelActive && isTabActive}
          isSplit={countPanes(t.root) > 1}
          focusedPaneId={t.focusedPaneId}
          onFocusPane={(paneId) => focusPaneInTab(t.id, paneId)}
          onSplitPane={(paneId, dir) => splitPaneInTab(t.id, paneId, dir)}
          onClosePane={(paneId) => closePaneInTab(t.id, paneId)}
          onRegisterSlot={registerSlot}
          onResizeSplit={(splitId, ratio) => resizeSplitInTab(t.id, splitId, ratio)}
        />
      </div>
    {/each}

    <!-- Terminals are rendered flat, keyed by pane id, and moved into their slot in the split
         tree. Splitting or closing a pane reshapes the tree but never re-creates another pane's
         terminal, so its shell session, scrollback and running process survive. -->
    <div class="pane-park" aria-hidden="true">
      {#each tabs as t (t.id)}
        {@const isTabActive = t.id === activeId}
        {#each panesOf(t.root) as p (p.id)}
          <!-- The outer div stays in the park for Svelte's own bookkeeping; only the inner host moves. -->
          <div class="pane-anchor">
            <div class="pane-host" use:portal={paneSlots[p.id]}>
              <TerminalPane
                bind:this={paneRefs[p.id]}
                cwd={p.cwd}
                active={panelActive && isTabActive}
                focused={panelActive && isTabActive && t.focusedPaneId === p.id}
                program={p.program}
                args={p.args}
                run={p.run}
                attach={p.attach}
                onFocus={() => focusPaneInTab(t.id, p.id)}
              />
            </div>
          </div>
        {/each}
      {/each}
    </div>
  </div>
</div>

<style>
  .term-shell {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-editor);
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
    cursor: var(--cursor-action);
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
    background: color-mix(in srgb, var(--accent) 20%, transparent);
    color: var(--accent-text);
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
    background: color-mix(in srgb, var(--text-primary) 12%, transparent);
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
    position: relative;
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

  .pane-park {
    position: absolute;
    inset: 0;
    visibility: hidden;
    pointer-events: none;
    overflow: hidden;
  }

  .pane-host {
    flex: 1;
    min-width: 0;
    min-height: 0;
    width: 100%;
    height: 100%;
    display: flex;
    overflow: hidden;
  }

  .tab-container.hidden {
    display: none;
  }
</style>
