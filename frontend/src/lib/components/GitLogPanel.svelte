<script lang="ts">
  import { ide } from "../state/ide.svelte";

  // 8 restrained JetBrains-inspired branch graph colors
  const LANE_COLORS = [
    "#4e8ef7",
    "#4fb878",
    "#d89a4a",
    "#a77ef2",
    "#5cb9c9",
    "#de5d68",
    "#c9b065",
    "#8da0c4",
  ];

  const ROW_H = 26;
  const LANE_W = 14;
  const PAD_X = 10;

  let localBranches = $derived(ide.gitBranches.filter((b) => !b.isRemote));
  let remoteBranches = $derived(ide.gitBranches.filter((b) => b.isRemote));
  let activeFilter = $derived(ide.activeProject?.gitLogBranchFilter ?? "ALL");
  let detail = $derived(ide.activeProject?.selectedCommitDetail ?? null);
  let selectedHash = $derived(ide.activeProject?.selectedCommitHash ?? null);

  let searchInput = $state("");
  let creatingBranch = $state(false);
  let newBranchName = $state("");
  let resetMenuOpen = $state(false);
  let searchTimer: ReturnType<typeof setTimeout> | null = null;

  function onSearchInput() {
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      void ide.setGitLogFilter(activeFilter, searchInput);
    }, 200);
  }

  async function submitNewBranch() {
    const name = newBranchName.trim();
    creatingBranch = false;
    newBranchName = "";
    if (name) {
      await ide.createBranch(name, true);
    }
  }

  function laneX(lane: number): number {
    return PAD_X + lane * LANE_W;
  }

  function laneColor(idx: number): string {
    return LANE_COLORS[Math.abs(idx) % LANE_COLORS.length];
  }

  function fileStatusColor(st: string): string {
    switch (st) {
      case "A":
        return "var(--green)";
      case "D":
        return "var(--red)";
      case "R":
      case "C":
        return "var(--purple)";
      default:
        return "var(--blue)";
    }
  }

  function copyHash(hash: string) {
    void navigator.clipboard?.writeText(hash);
    ide.notify(`Copied ${hash.slice(0, 8)}`);
  }
</script>

{#if !ide.gitStatus?.isRepo}
  <div class="no-repo">Open a Git repository to inspect branches, commit graph, and history.</div>
{:else}
  <div class="git-log-3pane">
    <!-- Pane 1: Branches & Stashes -->
    <div class="branches-pane">
      <div class="sub-hdr">
        <span>Branches</span>
        <button
          type="button"
          class="mini-btn"
          title="New Branch"
          onclick={() => (creatingBranch = !creatingBranch)}
        >
          +
        </button>
      </div>

      {#if creatingBranch}
        <div class="new-branch-box">
          <input
            bind:value={newBranchName}
            placeholder="feat/new-branch"
            onkeydown={(e) => {
              if (e.key === "Enter") void submitNewBranch();
              if (e.key === "Escape") creatingBranch = false;
            }}
          />
        </div>
      {/if}

      <div class="pane-scroll">
        <button
          type="button"
          class="b-row"
          class:active={activeFilter === "ALL"}
          onclick={() => void ide.setGitLogFilter("ALL")}
        >
          <span class="b-name">All Branches</span>
        </button>

        <div class="sec-label">Local ({localBranches.length})</div>
        {#each localBranches as b (b.fullName)}
          <div
            class="b-row"
            class:active={activeFilter === b.name}
            role="button"
            tabindex="0"
            onclick={() => void ide.setGitLogFilter(b.name)}
            ondblclick={() => {
              if (!b.isCurrent) void ide.checkoutBranch(b.name);
            }}
            onkeydown={(e) => {
              if (e.key === "Enter") void ide.setGitLogFilter(b.name);
            }}
          >
            <span class="b-mark">{b.isCurrent ? "●" : ""}</span>
            <span class="b-name" class:current={b.isCurrent}>{b.name}</span>
            {#if !b.isCurrent}
              <div class="b-acts">
                <button
                  type="button"
                  class="bact"
                  title="Checkout branch"
                  onclick={(e) => {
                    e.stopPropagation();
                    void ide.checkoutBranch(b.name);
                  }}
                >
                  ↗
                </button>
                <button
                  type="button"
                  class="bact"
                  title="Merge into current branch"
                  onclick={(e) => {
                    e.stopPropagation();
                    void ide.mergeBranch(b.name);
                  }}
                >
                  ⑂
                </button>
                <button
                  type="button"
                  class="bact"
                  title="Delete branch"
                  onclick={(e) => {
                    e.stopPropagation();
                    void ide.deleteBranch(b.name, false);
                  }}
                >
                  ×
                </button>
              </div>
            {/if}
          </div>
        {/each}

        {#if remoteBranches.length > 0}
          <div class="sec-label">Remote ({remoteBranches.length})</div>
          {#each remoteBranches as b (b.fullName)}
            <button
              type="button"
              class="b-row"
              class:active={activeFilter === b.name}
              onclick={() => void ide.setGitLogFilter(b.name)}
            >
              <span class="b-mark"></span>
              <span class="b-name remote">{b.name}</span>
            </button>
          {/each}
        {/if}

        {#if ide.gitStashes.length > 0}
          <div class="sec-label">Stashes ({ide.gitStashes.length})</div>
          {#each ide.gitStashes as st (st.ref)}
            <div class="b-row stash-row" title={st.message}>
              <span class="b-name">{st.message}</span>
              <div class="b-acts">
                <button type="button" class="bact" title="Pop stash" onclick={() => void ide.stashPop(st.ref)}>
                  Pop
                </button>
                <button type="button" class="bact" title="Drop stash" onclick={() => void ide.stashDrop(st.ref)}>
                  ×
                </button>
              </div>
            </div>
          {/each}
        {/if}
      </div>
    </div>

    <!-- Pane 2: Commit Graph & List -->
    <div class="graph-pane">
      <div class="graph-toolbar">
        <input
          bind:value={searchInput}
          oninput={onSearchInput}
          placeholder="Filter commits by message..."
          class="log-search"
        />
        <span class="filter-pill">{activeFilter === "ALL" ? "All" : activeFilter}</span>
        <button type="button" class="mini-btn" title="Refresh Log" onclick={() => void ide.refreshGit()}>
          ↻
        </button>
      </div>

      <div class="pane-scroll">
        {#if ide.gitLog.length === 0}
          <div class="empty-pane">No commits found.</div>
        {:else}
          {#each ide.gitLog as commit (commit.hash)}
            {@const graphW = Math.max(28, (commit.maxLanes + 1) * LANE_W + PAD_X)}
            <div
              class="commit-row"
              class:selected={selectedHash === commit.hash}
              style:height={`${ROW_H}px`}
              role="button"
              tabindex="0"
              onclick={() => void ide.selectCommit(commit.hash)}
              onkeydown={(e) => {
                if (e.key === "Enter") void ide.selectCommit(commit.hash);
              }}
            >
              <svg class="graph-svg" width={graphW} height={ROW_H} aria-hidden="true">
                {#each commit.edges as edge}
                  {@const x1 = laneX(edge.fromLane)}
                  {@const x2 = laneX(edge.toLane)}
                  {@const yMid = ROW_H / 2}
                  {#if edge.fromLane === edge.toLane}
                    <line
                      x1={x1}
                      y1={0}
                      x2={x2}
                      y2={ROW_H}
                      stroke={laneColor(edge.colorIdx)}
                      stroke-width="1.6"
                    />
                  {:else}
                    <path
                      d={`M ${x1} ${yMid} C ${x1} ${ROW_H}, ${x2} ${yMid}, ${x2} ${ROW_H}`}
                      fill="none"
                      stroke={laneColor(edge.colorIdx)}
                      stroke-width="1.6"
                    />
                  {/if}
                {/each}
                <!-- Incoming vertical rail from previous row into commit node -->
                <line
                  x1={laneX(commit.lane)}
                  y1={0}
                  x2={laneX(commit.lane)}
                  y2={ROW_H / 2}
                  stroke={laneColor(commit.colorIdx)}
                  stroke-width="1.6"
                  opacity="0.55"
                />
                <circle
                  cx={laneX(commit.lane)}
                  cy={ROW_H / 2}
                  r="3.4"
                  fill={laneColor(commit.colorIdx)}
                  stroke="#0e1013"
                  stroke-width="1.2"
                />
              </svg>

              <div class="c-refs">
                {#each commit.refs as ref}
                  <span
                    class="ref-tag"
                    class:head={ref.kind === "head"}
                    class:remote={ref.kind === "remote"}
                    class:tag={ref.kind === "tag"}
                  >
                    {ref.name}
                  </span>
                {/each}
              </div>

              <span class="c-subject">{commit.subject}</span>
              <span class="c-author">{commit.author}</span>
              <span class="c-date">{commit.relDate}</span>
              <span class="c-hash">{commit.shortHash}</span>
            </div>
          {/each}
        {/if}
      </div>
    </div>

    <!-- Pane 3: Selected Commit Detail & Changed Files -->
    <div class="detail-pane">
      {#if !detail}
        <div class="empty-pane">Select a commit to inspect changed files.</div>
      {:else}
        <div class="detail-meta">
          <div class="d-subject">{detail.subject}</div>
          {#if detail.body}
            <pre class="d-body">{detail.body}</pre>
          {/if}
          <div class="d-info">
            <span>{detail.author}</span>
            <span>·</span>
            <span>{detail.relDate}</span>
            <button
              type="button"
              class="hash-btn"
              title="Copy full commit hash"
              onclick={() => copyHash(detail.hash)}
            >
              {detail.shortHash}
            </button>
          </div>

          <div class="d-actions">
            <button
              type="button"
              class="dact"
              disabled={ide.gitBusy}
              title="Cherry-pick this commit onto current branch"
              onclick={() => void ide.cherryPickCommit(detail.hash)}
            >
              Cherry-pick
            </button>
            <button
              type="button"
              class="dact"
              disabled={ide.gitBusy}
              title="Create a revert commit"
              onclick={() => void ide.revertCommit(detail.hash)}
            >
              Revert
            </button>
            <button
              type="button"
              class="dact"
              disabled={ide.gitBusy}
              title="Interactive Rebase commits above this commit"
              onclick={() => void ide.openInteractiveRebase(detail.hash, detail.shortHash)}
            >
              Rebase -i
            </button>
            <div class="reset-wrap">
              <button
                type="button"
                class="dact"
                disabled={ide.gitBusy}
                onclick={() => (resetMenuOpen = !resetMenuOpen)}
              >
                Reset ▾
              </button>
              {#if resetMenuOpen}
                <div class="reset-pop">
                  <button
                    type="button"
                    onclick={() => {
                      resetMenuOpen = false;
                      void ide.resetBranch(detail.hash, "soft");
                    }}
                  >
                    Soft (keep staged)
                  </button>
                  <button
                    type="button"
                    onclick={() => {
                      resetMenuOpen = false;
                      void ide.resetBranch(detail.hash, "mixed");
                    }}
                  >
                    Mixed (keep working)
                  </button>
                  <button
                    type="button"
                    class="danger"
                    onclick={() => {
                      resetMenuOpen = false;
                      void ide.resetBranch(detail.hash, "hard");
                    }}
                  >
                    Hard (discard all)
                  </button>
                </div>
              {/if}
            </div>
          </div>
        </div>

        <div class="sub-hdr">
          <span>Changed Files ({(detail.files ?? []).length})</span>
        </div>

        <div class="pane-scroll">
          {#each detail.files ?? [] as f (f.path)}
            {@const active = ide.activeDiff?.kind === "commit" && ide.activeDiff.commitHash === detail.hash && ide.activeDiff.relPath === f.path}
            <button
              type="button"
              class="df-row"
              class:active
              onclick={() => void ide.openCommitDiff(detail.hash, f.path)}
              title={`Open diff for ${f.path}`}
            >
              <span class="df-st" style:color={fileStatusColor(f.status)}>{f.status}</span>
              <span class="df-path">{f.path}</span>
              {#if f.additions > 0 || f.deletions > 0}
                <span class="df-stat">
                  {#if f.additions > 0}<span class="add">+{f.additions}</span>{/if}
                  {#if f.deletions > 0}<span class="del">-{f.deletions}</span>{/if}
                </span>
              {/if}
            </button>
          {/each}
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .no-repo {
    padding: 16px;
    color: var(--text-muted);
    font-size: 12px;
  }

  .git-log-3pane {
    height: 100%;
    display: grid;
    grid-template-columns: 190px 1fr 290px;
    overflow: hidden;
  }

  .branches-pane,
  .graph-pane,
  .detail-pane {
    min-width: 0;
    height: 100%;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .branches-pane {
    border-right: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .graph-pane {
    border-right: 1px solid var(--border-subtle);
    background: var(--bg-editor);
  }

  .detail-pane {
    background: var(--bg-surface);
  }

  .sub-hdr,
  .graph-toolbar {
    height: 27px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    font-size: 10.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .mini-btn {
    width: 20px;
    height: 20px;
    border-radius: 2px;
    font-size: 13px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .mini-btn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .new-branch-box {
    padding: 5px 6px;
    border-bottom: 1px solid var(--border-subtle);
  }

  .new-branch-box input {
    width: 100%;
    height: 22px;
    padding: 0 6px;
    background: var(--bg-editor);
    border: 1px solid var(--accent);
    border-radius: 2px;
    font-family: var(--font-mono);
    font-size: 11px;
    outline: none;
  }

  .pane-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }

  .sec-label {
    padding: 7px 8px 3px;
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-muted);
  }

  .b-row {
    width: 100%;
    height: 23px;
    padding: 0 6px 0 8px;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11.5px;
    color: var(--text-secondary);
    cursor: pointer;
    text-align: left;
  }

  .b-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .b-row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .b-mark {
    width: 9px;
    font-size: 8px;
    color: var(--accent);
    flex-shrink: 0;
  }

  .b-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .b-name.current {
    color: var(--text-primary);
    font-weight: 600;
  }

  .b-name.remote {
    color: var(--text-muted);
  }

  .b-acts {
    display: none;
    gap: 2px;
    flex-shrink: 0;
  }

  .b-row:hover .b-acts {
    display: inline-flex;
  }

  .bact {
    padding: 0 4px;
    height: 17px;
    border-radius: 2px;
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .bact:hover {
    background: rgba(255, 255, 255, 0.1);
    color: var(--text-primary);
  }

  .log-search {
    flex: 1;
    height: 20px;
    padding: 0 6px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    border-radius: 2px;
    font-size: 11.5px;
    text-transform: none;
    letter-spacing: normal;
    font-weight: 400;
    color: var(--text-primary);
    outline: none;
  }

  .log-search:focus {
    border-color: var(--accent);
  }

  .filter-pill {
    font-family: var(--font-mono);
    font-size: 10px;
    text-transform: none;
    letter-spacing: normal;
    padding: 1px 5px;
    border-radius: 2px;
    background: var(--bg-elevated);
    color: var(--text-secondary);
  }

  .commit-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding-right: 10px;
    cursor: pointer;
    border-bottom: 1px solid rgba(255, 255, 255, 0.02);
  }

  .commit-row:hover {
    background: var(--bg-hover);
  }

  .commit-row.selected {
    background: var(--bg-active);
  }

  .graph-svg {
    flex-shrink: 0;
    display: block;
  }

  .c-refs {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }

  .ref-tag {
    font-family: var(--font-mono);
    font-size: 10px;
    padding: 0 5px;
    height: 16px;
    line-height: 16px;
    border-radius: 2px;
    background: rgba(78, 142, 247, 0.18);
    color: #8ab4f8;
    border: 1px solid rgba(78, 142, 247, 0.35);
  }

  .ref-tag.head {
    background: var(--accent);
    color: #0b0e14;
    border-color: transparent;
    font-weight: 600;
  }

  .ref-tag.remote {
    background: rgba(167, 126, 242, 0.14);
    color: #be9cf2;
    border-color: rgba(167, 126, 242, 0.3);
  }

  .ref-tag.tag {
    background: rgba(216, 173, 94, 0.16);
    color: var(--yellow);
    border-color: rgba(216, 173, 94, 0.32);
  }

  .c-subject {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-primary);
  }

  .c-author {
    font-size: 11px;
    color: var(--text-muted);
    max-width: 110px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .c-date {
    font-size: 10.5px;
    color: var(--text-muted);
    width: 82px;
    text-align: right;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    flex-shrink: 0;
  }

  .c-hash {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    width: 56px;
    text-align: right;
    flex-shrink: 0;
  }

  .detail-meta {
    padding: 8px 10px;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .d-subject {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-primary);
    line-height: 1.4;
    user-select: text;
  }

  .d-body {
    margin: 5px 0 0;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    white-space: pre-wrap;
    max-height: 60px;
    overflow-y: auto;
    user-select: text;
  }

  .d-info {
    margin-top: 6px;
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .hash-btn {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent);
    padding: 0 4px;
    border-radius: 2px;
  }

  .hash-btn:hover {
    background: var(--accent-soft);
  }

  .d-actions {
    margin-top: 7px;
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    position: relative;
  }

  .dact {
    height: 20px;
    padding: 0 6px;
    border-radius: 2px;
    font-size: 10.5px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }

  .dact:hover:not(:disabled) {
    background: var(--bg-hover);
    border-color: var(--border-strong);
    color: var(--text-primary);
  }

  .dact:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .reset-wrap {
    position: relative;
  }

  .reset-pop {
    position: absolute;
    right: 0;
    top: 23px;
    width: 150px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 3px;
    box-shadow: 0 10px 26px rgba(0, 0, 0, 0.55);
    padding: 3px;
    display: flex;
    flex-direction: column;
    z-index: 40;
  }

  .reset-pop button {
    padding: 4px 7px;
    text-align: left;
    font-size: 11px;
    border-radius: 2px;
    color: var(--text-secondary);
  }

  .reset-pop button:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .reset-pop button.danger {
    color: var(--red);
  }

  .df-row {
    width: 100%;
    height: 23px;
    padding: 0 8px;
    display: flex;
    align-items: center;
    gap: 7px;
    text-align: left;
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .df-row:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .df-row.active {
    background: var(--bg-active);
    color: var(--text-primary);
  }

  .df-st {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
    width: 12px;
    flex-shrink: 0;
  }

  .df-path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .df-stat {
    display: inline-flex;
    gap: 4px;
    font-family: var(--font-mono);
    font-size: 10px;
    flex-shrink: 0;
  }

  .df-stat .add {
    color: var(--green);
  }

  .df-stat .del {
    color: var(--red);
  }

  .empty-pane {
    padding: 16px 12px;
    color: var(--text-muted);
    font-size: 12px;
  }
</style>
