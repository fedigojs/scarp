<script lang="ts">
  import { keys } from "../ui/keys";
  import { strategyLabel } from "../git/updateStrategy";
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import type { BranchInfo } from "../../../bindings/scarp/internal/git/models";

  interface Props {
    left?: number;
    onClose: () => void;
  }

  let { left = 180, onClose }: Props = $props();

  let search = $state("");
  let searchEl: HTMLInputElement | undefined = $state();
  let localOpen = $state(true);
  let remoteOpen = $state(true);
  let expandedBranch = $state<string | null>(null);

  // Inline sub-mode for "+ New Branch..." or "Checkout Tag or Revision..."
  let inlineMode = $state<"new-branch" | "checkout-rev" | null>(null);
  let inlineBaseBranch = $state<string>("");
  let inlineValue = $state("");
  let inlineInputEl: HTMLInputElement | undefined = $state();

  let currentBranch = $derived(ide.gitStatus?.branch || "HEAD");
  let localBranches = $derived(
    ide.gitBranches.filter(
      (b) =>
        !b.isRemote &&
        (!search.trim() || b.name.toLowerCase().includes(search.trim().toLowerCase())),
    ),
  );
  let remoteBranches = $derived(
    ide.gitBranches.filter(
      (b) =>
        b.isRemote &&
        (!search.trim() || b.name.toLowerCase().includes(search.trim().toLowerCase())),
    ),
  );

  function matchesAction(label: string): boolean {
    const q = search.trim().toLowerCase();
    return !q || label.toLowerCase().includes(q);
  }

  function startInline(mode: "new-branch" | "checkout-rev", base = "") {
    inlineMode = mode;
    inlineBaseBranch = base;
    inlineValue = "";
    tick().then(() => inlineInputEl?.focus());
  }

  async function submitInline() {
    const v = inlineValue.trim();
    const mode = inlineMode;
    const base = inlineBaseBranch;
    inlineMode = null;
    if (!v) return;
    onClose();
    if (mode === "new-branch") {
      await ide.createBranch(v, true, base);
    } else if (mode === "checkout-rev") {
      await ide.checkoutRevision(v);
    }
  }

  function toggleBranchExpand(b: BranchInfo) {
    expandedBranch = expandedBranch === b.fullName ? null : b.fullName;
  }

  $effect(() => {
    tick().then(() => searchEl?.focus());
  });
</script>

<svelte:window
  onkeydown={(e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      if (inlineMode) {
        inlineMode = null;
      } else {
        onClose();
      }
    }
  }}
/>

<button type="button" class="bp-backdrop" aria-label="Close branches popup" onclick={onClose}
></button>

<div class="bp-popup" style:left={`${left}px`} role="dialog" aria-label="Git Branches and Actions">
  <div class="bp-search">
    <svg
      viewBox="0 0 16 16"
      width="13"
      height="13"
      fill="none"
      stroke="currentColor"
      stroke-width="1.5"
    >
      <circle cx="7" cy="7" r="4.5" />
      <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
    </svg>
    <input
      bind:this={searchEl}
      bind:value={search}
      placeholder="Search for branches and actions"
      autocomplete="off"
      spellcheck="false"
    />
    <button
      type="button"
      class="hdr-icon"
      title="Fetch & Prune All Remotes"
      onclick={() => {
        onClose();
        void ide.fetchPruneRepo();
      }}
    >
      ↻
    </button>
  </div>

  {#if inlineMode}
    <div class="inline-form">
      <div class="if-label">
        {#if inlineMode === "new-branch"}
          New Branch{inlineBaseBranch ? ` from '${inlineBaseBranch}'` : ""}
        {:else}
          Checkout Tag or Revision
        {/if}
      </div>
      <div class="if-row">
        <input
          bind:this={inlineInputEl}
          bind:value={inlineValue}
          placeholder={inlineMode === "new-branch" ? "feat/branch-name" : "v0.1.0 or commit hash"}
          onkeydown={(e) => {
            if (e.key === "Enter") void submitInline();
            if (e.key === "Escape") inlineMode = null;
          }}
        />
        <button type="button" class="if-btn primary" onclick={() => void submitInline()}>
          {inlineMode === "new-branch" ? "Create" : "Checkout"}
        </button>
      </div>
    </div>
  {:else}
    <div class="bp-scroll">
      <!-- Core Git Actions -->
      {#if matchesAction("Update Project Pull Rebase")}
        <button
          type="button"
          class="bp-item"
          onclick={() => {
            onClose();
            void ide.updateBranch("");
          }}
        >
          <span class="ico">↙</span>
          <span class="lbl">
            Update Project ({strategyLabel(ide.settings.gitUpdateStrategy)})...
          </span>
          <span class="key">{keys("⌘T")}</span>
        </button>
      {/if}

      {#if matchesAction("Commit")}
        <button
          type="button"
          class="bp-item"
          onclick={() => {
            onClose();
            ide.sidebarTool = "git";
            ide.sidebarVisible = true;
            void ide.refreshGit();
          }}
        >
          <span class="ico">○</span>
          <span class="lbl">Commit...</span>
          <span class="key">{keys("⌘K")}</span>
        </button>
      {/if}

      {#if matchesAction("Push")}
        <button
          type="button"
          class="bp-item"
          onclick={() => {
            onClose();
            void ide.openPushDialog();
          }}
        >
          <span class="ico">↗</span>
          <span class="lbl">Push...</span>
          <span class="key">{keys("⇧⌘K")}</span>
        </button>
      {/if}

      <div class="bp-sep"></div>

      {#if matchesAction("New Branch")}
        <button
          type="button"
          class="bp-item"
          onclick={() => startInline("new-branch", currentBranch)}
        >
          <span class="ico">+</span>
          <span class="lbl">New Branch...</span>
          <span class="key">{keys("⌥⌘N")}</span>
        </button>
      {/if}

      {#if matchesAction("Checkout Tag or Revision")}
        <button type="button" class="bp-item" onclick={() => startInline("checkout-rev")}>
          <span class="ico"></span>
          <span class="lbl">Checkout Tag or Revision...</span>
        </button>
      {/if}

      {#if matchesAction("Git Reflog Recover")}
        <button
          type="button"
          class="bp-item"
          onclick={() => {
            onClose();
            void ide.openReflogModal();
          }}
        >
          <span class="ico">↺</span>
          <span class="lbl">Git Reflog (Recover Commits)...</span>
        </button>
      {/if}

      {#if matchesAction("Manage Remotes")}
        <button
          type="button"
          class="bp-item"
          onclick={() => {
            onClose();
            void ide.openRemotesModal();
          }}
        >
          <span class="ico">⇄</span>
          <span class="lbl">Manage Remotes...</span>
        </button>
      {/if}

      {#if matchesAction("Stash Changes")}
        <button
          type="button"
          class="bp-item"
          onclick={() => {
            onClose();
            ide.openStashModal([]);
          }}
        >
          <span class="ico">◫</span>
          <span class="lbl">Stash Changes...</span>
        </button>
      {/if}

      {#if matchesAction("Create Pull Request PR")}
        <button
          type="button"
          class="bp-item"
          onclick={() => {
            onClose();
            void ide.createPROnWeb();
          }}
        >
          <span class="ico">↗</span>
          <span class="lbl">Create Pull Request on Web...</span>
        </button>
      {/if}

      <div class="bp-sep"></div>

      <!-- Local Branches -->
      <button type="button" class="sec-toggle" onclick={() => (localOpen = !localOpen)}>
        <span class="chev" class:open={localOpen}>▸</span>
        <span>Local</span>
      </button>

      {#if localOpen}
        {#each localBranches as b (b.fullName)}
          <div class="branch-wrap">
            <button
              type="button"
              class="bp-item branch-item"
              class:current={b.isCurrent}
              class:expanded={expandedBranch === b.fullName}
              onclick={() => toggleBranchExpand(b)}
              ondblclick={() => {
                if (!b.isCurrent) {
                  onClose();
                  void ide.checkoutBranch(b.name);
                }
              }}
            >
              <span class="ico tag-ico" class:gold={b.isCurrent}>{b.isCurrent ? "◆" : "⑂"}</span>
              <span class="lbl mono">{b.name}</span>
              {#if b.ahead > 0 && b.behind > 0}
                <span
                  class="ab-diverged"
                  title={`Diverged: ${b.ahead} outgoing (↗) & ${b.behind} incoming (↙) — Update/Rebase or Force Push`}
                >
                  <span class="ab out">↗{b.ahead}</span>
                  <span class="ab in">↙{b.behind}</span>
                </span>
              {:else}
                {#if b.ahead > 0}
                  <span class="ab out" title={`${b.ahead} outgoing commit(s) to push`}>
                    ↗{b.ahead}
                  </span>
                {/if}
                {#if b.behind > 0}
                  <span class="ab in" title={`${b.behind} incoming commit(s) to pull`}>
                    ↙{b.behind}
                  </span>
                {/if}
              {/if}
              <span class="sub-arrow">›</span>
            </button>

            {#if expandedBranch === b.fullName}
              <div class="branch-sub">
                {#if !b.isCurrent}
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.checkoutBranch(b.name);
                    }}
                  >
                    Checkout
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.rebaseOnto(b.name);
                    }}
                  >
                    Rebase '{currentBranch}' onto '{b.name}'
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.checkoutAndRebase(b.name, currentBranch);
                    }}
                  >
                    Checkout and Rebase onto '{currentBranch}'
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.mergeBranch(b.name);
                    }}
                  >
                    Merge '{b.name}' into '{currentBranch}'
                  </button>
                {/if}
                <button
                  type="button"
                  class="sub-btn"
                  onclick={() => startInline("new-branch", b.name)}
                >
                  New Branch from '{b.name}'...
                </button>
                <button
                  type="button"
                  class="sub-btn"
                  onclick={() => {
                    onClose();
                    void ide.updateBranch(b.name);
                  }}
                >
                  Update '{b.name}'
                </button>
                <button
                  type="button"
                  class="sub-btn"
                  onclick={() => {
                    onClose();
                    void ide.openPushDialog(b.name);
                  }}
                >
                  Push...
                </button>
                <button
                  type="button"
                  class="sub-btn"
                  onclick={() => {
                    onClose();
                    void ide.openBranchCompare(b.name);
                  }}
                >
                  Compare '{b.name}' with '{currentBranch}'
                </button>
                <button
                  type="button"
                  class="sub-btn"
                  onclick={() => {
                    onClose();
                    void ide.compareRefWithLocal(b.name, b.name);
                  }}
                >
                  Show Diff with Working Tree
                </button>
                <button
                  type="button"
                  class="sub-btn"
                  onclick={() => {
                    onClose();
                    void ide.createPROnWeb(b.name);
                  }}
                >
                  Create Pull Request on Web...
                </button>
                {#if !b.isCurrent}
                  <button
                    type="button"
                    class="sub-btn danger"
                    onclick={() => {
                      onClose();
                      void ide.deleteBranch(b.name, false);
                    }}
                  >
                    Delete
                  </button>
                {/if}
              </div>
            {/if}
          </div>
        {/each}
      {/if}

      {#if remoteBranches.length > 0}
        <button type="button" class="sec-toggle" onclick={() => (remoteOpen = !remoteOpen)}>
          <span class="chev" class:open={remoteOpen}>▸</span>
          <span>Remote</span>
        </button>

        {#if remoteOpen}
          {#each remoteBranches as b (b.fullName)}
            <div class="branch-wrap">
              <button
                type="button"
                class="bp-item branch-item"
                class:expanded={expandedBranch === b.fullName}
                onclick={() => toggleBranchExpand(b)}
              >
                <span class="ico muted">⑂</span>
                <span class="lbl mono muted">{b.name}</span>
                <span class="sub-arrow">›</span>
              </button>

              {#if expandedBranch === b.fullName}
                <div class="branch-sub">
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.checkoutBranch(b.name);
                    }}
                  >
                    Checkout
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.rebaseOnto(b.name);
                    }}
                  >
                    Rebase '{currentBranch}' onto '{b.name}'
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.pullRebase(b.name);
                    }}
                  >
                    Pull into '{currentBranch}' using Rebase
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.mergeBranch(b.name);
                    }}
                  >
                    Merge '{b.name}' into '{currentBranch}'
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.openBranchCompare(b.name);
                    }}
                  >
                    Compare '{b.name}' with '{currentBranch}'
                  </button>
                  <button
                    type="button"
                    class="sub-btn"
                    onclick={() => {
                      onClose();
                      void ide.compareRefWithLocal(b.name, b.name);
                    }}
                  >
                    Show Diff with Working Tree
                  </button>
                  <button
                    type="button"
                    class="sub-btn danger"
                    onclick={() => {
                      onClose();
                      void ide.resetBranch(b.name, "hard");
                    }}
                  >
                    Reset '{currentBranch}' Hard to '{b.name}'
                  </button>
                  <button
                    type="button"
                    class="sub-btn danger"
                    onclick={() => {
                      onClose();
                      void ide.deleteRemoteBranch(b.name);
                    }}
                  >
                    Delete Remote Branch '{b.name}'
                  </button>
                </div>
              {/if}
            </div>
          {/each}
        {/if}
      {/if}
    </div>
  {/if}
</div>

<style>
  .bp-backdrop {
    position: fixed;
    inset: 0;
    z-index: 160;
    cursor: default;
  }

  .bp-popup {
    position: fixed;
    top: 36px;
    left: 195px;
    width: 340px;
    max-height: 480px;
    display: flex;
    flex-direction: column;
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
    border-radius: 7px;
    box-shadow: 0 18px 48px var(--shadow-color);
    overflow: hidden;
    z-index: 170;
  }

  .bp-search {
    height: 36px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 8px;
    border-bottom: 1px solid var(--border-strong);
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .bp-search input {
    flex: 1;
    background: transparent;
    border: none;
    outline: none;
    font-size: 12.5px;
    color: var(--text-primary);
    -webkit-user-select: text;
    user-select: text;
  }

  .hdr-icon {
    width: 22px;
    height: 22px;
    border-radius: 4px;
    color: var(--text-muted);
    font-size: 13px;
  }

  .hdr-icon:hover {
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-primary);
  }

  .bp-scroll {
    flex: 1;
    overflow-y: auto;
    padding: 5px;
  }

  .bp-sep {
    height: 1px;
    margin: 5px 4px;
    background: var(--bg-active);
  }

  .bp-item {
    width: 100%;
    height: 27px;
    padding: 0 8px;
    border-radius: 4px;
    display: flex;
    align-items: center;
    gap: 8px;
    text-align: left;
    font-size: 12.5px;
    color: var(--text-primary);
  }

  .bp-item:hover {
    background: color-mix(in srgb, var(--accent) 41%, var(--bg-editor));
    color: var(--text-bright);
  }

  .bp-item.expanded {
    background: color-mix(in srgb, var(--accent) 34%, var(--bg-editor));
  }

  .ico {
    width: 15px;
    text-align: center;
    font-size: 12px;
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .tag-ico.gold {
    color: var(--yellow);
  }

  .lbl {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .lbl.mono {
    font-family: var(--font-mono);
    font-size: 11.5px;
  }

  .muted {
    color: var(--text-secondary);
  }

  .key {
    font-family: var(--font-ui);
    font-size: 11px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .ab {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
  }

  .ab.out {
    color: #4ec97d;
  }

  .ab.in {
    color: #5b9bf8;
  }

  .sub-arrow {
    color: var(--text-muted);
    font-size: 14px;
    line-height: 1;
  }

  .sec-toggle {
    width: 100%;
    height: 24px;
    padding: 0 6px;
    margin-top: 2px;
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    color: var(--text-muted);
    text-align: left;
  }

  .sec-toggle:hover {
    color: var(--text-secondary);
  }

  .chev {
    display: inline-block;
    font-size: 10px;
    transition: transform 0.1s;
  }

  .chev.open {
    transform: rotate(90deg);
  }

  .branch-sub {
    margin: 2px 0 4px 20px;
    padding-left: 8px;
    border-left: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .sub-btn {
    height: 24px;
    padding: 0 8px;
    border-radius: 3px;
    text-align: left;
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .sub-btn:hover {
    background: color-mix(in srgb, var(--accent) 41%, var(--bg-editor));
    color: var(--text-bright);
  }

  .sub-btn.danger {
    color: var(--red);
  }

  .sub-btn.danger:hover {
    background: var(--red);
    color: var(--on-red);
  }

  .inline-form {
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .if-label {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-primary);
  }

  .if-row {
    display: flex;
    gap: 6px;
  }

  .if-row input {
    flex: 1;
    height: 26px;
    padding: 0 8px;
    background: var(--bg-editor);
    border: 1px solid var(--accent);
    border-radius: 4px;
    font-family: var(--font-mono);
    font-size: 12px;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  .if-btn {
    height: 26px;
    padding: 0 10px;
    border-radius: 4px;
    font-size: 11.5px;
    font-weight: 600;
    background: var(--accent-fill);
    color: var(--on-accent);
  }

  .ab-diverged {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0 4px;
    height: 16px;
    border-radius: 3px;
    background: rgba(229, 192, 123, 0.11);
    border: 1px solid rgba(229, 192, 123, 0.38);
  }
</style>
