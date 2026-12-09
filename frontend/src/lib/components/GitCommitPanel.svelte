<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import type { FileChange } from "../../../bindings/scarp/internal/git/models";

  let status = $derived(ide.gitStatus);
  let changes = $derived(status?.changes ?? []);

  let conflictedFiles = $derived<FileChange[]>(
    changes.filter((c) => c.conflicted)
  );
  let stagedFiles = $derived<FileChange[]>(
    changes.filter((c) => !c.conflicted && (c.staged === "full" || c.staged === "partial"))
  );
  let unstagedFiles = $derived<FileChange[]>(
    changes.filter((c) => !c.conflicted && (c.staged === "none" || c.staged === "partial" || c.untracked))
  );

  let confirmDiscardPath = $state<string | null>(null);
  let stashPromptOpen = $state(false);
  let stashMsg = $state("");

  function fileName(p: string): string {
    const idx = p.lastIndexOf("/");
    return idx === -1 ? p : p.slice(idx + 1);
  }

  function dirName(p: string): string {
    const idx = p.lastIndexOf("/");
    return idx === -1 ? "" : p.slice(0, idx);
  }

  function statusLetter(ch: FileChange, staged: boolean): string {
    if (ch.conflicted) return "U";
    if (ch.untracked) return "?";
    return staged ? (ch.indexStatus || "M") : (ch.workStatus || "M");
  }

  function statusColor(letter: string): string {
    switch (letter) {
      case "A":
      case "?":
        return "var(--green)";
      case "D":
        return "var(--red)";
      case "U":
        return "var(--red)";
      case "R":
      case "C":
        return "var(--purple)";
      default:
        return "var(--blue)";
    }
  }

  function handleCommitKeydown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
      e.preventDefault();
      void ide.commitChanges(e.shiftKey);
    }
  }

  async function submitStash() {
    stashPromptOpen = false;
    await ide.stashSave(stashMsg, true);
    stashMsg = "";
  }
</script>

<div class="commit-panel">
  <div class="panel-header">
    <span class="title">Commit</span>
    {#if status?.isRepo}
      <div class="tools">
        <button
          type="button"
          class="tbtn"
          title="Stash Changes"
          onclick={() => (stashPromptOpen = !stashPromptOpen)}
        >
          Stash
        </button>
        <button
          type="button"
          class="tbtn"
          title="Refresh Git Status"
          onclick={() => void ide.refreshGit()}
        >
          ↻
        </button>
      </div>
    {/if}
  </div>

  {#if !ide.workspace}
    <div class="empty">Open a project to use Git.</div>
  {:else if !status?.isRepo}
    <div class="empty">
      <p><strong>{ide.workspace.name}</strong> is not a Git repository.</p>
    </div>
  {:else}
    {#if stashPromptOpen}
      <div class="stash-bar">
        <input
          bind:value={stashMsg}
          placeholder="Stash message (optional)..."
          onkeydown={(e) => {
            if (e.key === "Enter") void submitStash();
            if (e.key === "Escape") stashPromptOpen = false;
          }}
        />
        <button type="button" class="sbtn" onclick={() => void submitStash()}>Save</button>
      </div>
    {/if}

    {#if status.state === "merging"}
      <div class="state-banner">
        <span>MERGE IN PROGRESS</span>
        <div class="sb-acts">
          {#if conflictedFiles.length > 0}
            <button type="button" class="sb-btn primary" onclick={() => ide.openConflictsDialog()}>Resolve...</button>
          {/if}
          <button type="button" class="sb-btn danger" onclick={() => void ide.abortCurrentOperation()}>Abort</button>
        </div>
      </div>
    {:else if status.state === "rebasing"}
      <div class="state-banner">
        <span>REBASE IN PROGRESS</span>
        <div class="sb-acts">
          {#if conflictedFiles.length > 0}
            <button type="button" class="sb-btn primary" onclick={() => ide.openConflictsDialog()}>Resolve...</button>
          {:else}
            <button type="button" class="sb-btn primary" onclick={() => void ide.continueRebase()}>Continue</button>
          {/if}
          <button type="button" class="sb-btn" onclick={() => void ide.skipRebase()}>Skip</button>
          <button type="button" class="sb-btn danger" onclick={() => void ide.abortCurrentOperation()}>Abort</button>
        </div>
      </div>
    {:else if status.state === "cherry-picking" || status.state === "reverting"}
      <div class="state-banner">
        <span>{status.state === "cherry-picking" ? "CHERRY-PICK" : "REVERT"} IN PROGRESS</span>
        <div class="sb-acts">
          {#if conflictedFiles.length > 0}
            <button type="button" class="sb-btn primary" onclick={() => ide.openConflictsDialog()}>Resolve...</button>
          {/if}
          <button type="button" class="sb-btn danger" onclick={() => void ide.abortCurrentOperation()}>Abort</button>
        </div>
      </div>
    {/if}

    <div class="changes-scroll">
      {#if conflictedFiles.length > 0}
        <div class="group">
          <div class="group-hdr">
            <span class="group-title conflict-title">Merge Conflicts <span class="cnt">{conflictedFiles.length}</span></span>
          </div>
          {#each conflictedFiles as ch (ch.path + ":conflict")}
            {@const active = ide.activeConflict?.relPath === ch.path}
            <div
              class="file-row"
              class:active
              role="button"
              tabindex="0"
              onclick={() => void ide.openConflictMerge(ch.path)}
              onkeydown={(e) => {
                if (e.key === "Enter") void ide.openConflictMerge(ch.path);
              }}
            >
              <span class="fcode" style:color="var(--red)" style:margin-left="0">!</span>
              <span class="fname" style:color="var(--red)">{fileName(ch.path)}</span>
              {#if dirName(ch.path)}
                <span class="fdir">{dirName(ch.path)}</span>
              {/if}
              <span class="resolve-tag">3-Way</span>
            </div>
          {/each}
        </div>
      {/if}

      <!-- Staged Changes -->
      <div class="group">
        <div class="group-hdr">
          <span class="group-title">Staged Changes <span class="cnt">{stagedFiles.length}</span></span>
          {#if stagedFiles.length > 0}
            <button type="button" class="gact" onclick={() => void ide.unstageAll()} title="Unstage All">
              Unstage All
            </button>
          {/if}
        </div>

        {#each stagedFiles as ch (ch.path + ":staged")}
          {@const code = statusLetter(ch, true)}
          {@const active = ide.activeDiff?.kind === "working" && ide.activeDiff.relPath === ch.path && ide.activeDiff.staged}
          <div
            class="file-row"
            class:active
            role="button"
            tabindex="0"
            onclick={() => void ide.openWorkingDiff(ch.path, true)}
            onkeydown={(e) => {
              if (e.key === "Enter") void ide.openWorkingDiff(ch.path, true);
            }}
          >
            <input
              type="checkbox"
              checked={true}
              onclick={(e) => e.stopPropagation()}
              onchange={() => void ide.unstageFiles([ch.path])}
              title="Unstage file"
            />
            <span class="fname" style:color={statusColor(code)}>{fileName(ch.path)}</span>
            {#if dirName(ch.path)}
              <span class="fdir">{dirName(ch.path)}</span>
            {/if}
            <span class="fcode" style:color={statusColor(code)}>{code}</span>
          </div>
        {/each}
      </div>

      <!-- Unstaged / Untracked Changes -->
      <div class="group">
        <div class="group-hdr">
          <span class="group-title">Changes <span class="cnt">{unstagedFiles.length}</span></span>
          {#if unstagedFiles.length > 0}
            <button type="button" class="gact" onclick={() => void ide.stageAll()} title="Stage All">
              Stage All
            </button>
          {/if}
        </div>

        {#if unstagedFiles.length === 0 && stagedFiles.length === 0}
          <div class="clean-msg">Working tree clean.</div>
        {/if}

        {#each unstagedFiles as ch (ch.path + ":work")}
          {@const code = statusLetter(ch, false)}
          {@const active = ide.activeDiff?.kind === "working" && ide.activeDiff.relPath === ch.path && !ide.activeDiff.staged}
          <div
            class="file-row"
            class:active
            role="button"
            tabindex="0"
            onclick={() => void ide.openWorkingDiff(ch.path, false)}
            onkeydown={(e) => {
              if (e.key === "Enter") void ide.openWorkingDiff(ch.path, false);
            }}
            onmouseleave={() => {
              if (confirmDiscardPath === ch.path) confirmDiscardPath = null;
            }}
          >
            <input
              type="checkbox"
              checked={false}
              onclick={(e) => e.stopPropagation()}
              onchange={() => void ide.stageFiles([ch.path])}
              title="Stage file"
            />
            <span class="fname" style:color={statusColor(code)}>{fileName(ch.path)}</span>
            {#if dirName(ch.path)}
              <span class="fdir">{dirName(ch.path)}</span>
            {/if}
            <div class="row-acts">
              <button
                type="button"
                class="ract"
                class:danger={confirmDiscardPath === ch.path}
                title={confirmDiscardPath === ch.path ? "Click again to discard changes" : "Rollback / Discard file"}
                onclick={(e) => {
                  e.stopPropagation();
                  if (confirmDiscardPath !== ch.path) {
                    confirmDiscardPath = ch.path;
                    return;
                  }
                  confirmDiscardPath = null;
                  void ide.discardFiles([ch.path]);
                }}
              >
                {confirmDiscardPath === ch.path ? "✓" : "↺"}
              </button>
            </div>
            <span class="fcode" style:color={statusColor(code)}>{code}</span>
          </div>
        {/each}
      </div>
    </div>

    <!-- JetBrains-style bottom Commit composer -->
    {#if ide.activeProject}
      <div class="composer">
        <label class="amend-row">
          <input type="checkbox" bind:checked={ide.activeProject.commitAmend} />
          <span>Amend</span>
        </label>

        <textarea
          bind:value={ide.activeProject.commitMessage}
          placeholder="Commit message... (⌘Enter to commit)"
          rows="4"
          onkeydown={handleCommitKeydown}
        ></textarea>

        <div class="commit-btns">
          <button
            type="button"
            class="cbtn primary"
            disabled={ide.gitBusy || (stagedFiles.length === 0 && !ide.activeProject.commitAmend)}
            onclick={() => void ide.commitChanges(false)}
          >
            Commit
          </button>
          <button
            type="button"
            class="cbtn"
            disabled={ide.gitBusy || (stagedFiles.length === 0 && !ide.activeProject.commitAmend)}
            onclick={() => void ide.commitChanges(true)}
          >
            Commit &amp; Push
          </button>
        </div>
      </div>
    {/if}
  {/if}
</div>

<style>
  .commit-panel {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    overflow: hidden;
  }

  .panel-header {
    height: 31px;
    padding: 0 8px 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title {
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--text-secondary);
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .tbtn {
    height: 20px;
    padding: 0 6px;
    border-radius: 2px;
    font-size: 11px;
    color: var(--text-muted);
    border: 1px solid transparent;
  }

  .tbtn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
    border-color: var(--border-subtle);
  }

  .stash-bar {
    display: flex;
    gap: 4px;
    padding: 6px 8px;
    border-bottom: 1px solid var(--border-subtle);
    background: var(--bg-bar);
  }

  .stash-bar input {
    flex: 1;
    height: 22px;
    padding: 0 6px;
    background: var(--bg-editor);
    border: 1px solid var(--border-strong);
    border-radius: 2px;
    font-size: 11.5px;
    outline: none;
  }

  .stash-bar input:focus {
    border-color: var(--accent);
  }

  .sbtn {
    height: 22px;
    padding: 0 8px;
    border-radius: 2px;
    background: var(--accent);
    color: #0b0e14;
    font-size: 11px;
    font-weight: 500;
  }

  .changes-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 6px 0;
  }

  .group {
    margin-bottom: 8px;
  }

  .group-hdr {
    height: 22px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .group-title {
    font-size: 11px;
    font-weight: 600;
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .cnt {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .gact {
    font-size: 10.5px;
    color: var(--accent);
    padding: 1px 4px;
    border-radius: 2px;
  }

  .gact:hover {
    background: var(--accent-soft);
  }

  .file-row {
    height: 23px;
    padding: 0 8px 0 10px;
    display: flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
    font-size: 12px;
  }

  .file-row:hover {
    background: var(--bg-hover);
  }

  .file-row.active {
    background: var(--bg-active);
  }

  .file-row input[type="checkbox"] {
    margin: 0;
    accent-color: var(--accent);
    cursor: pointer;
    flex-shrink: 0;
  }

  .fname {
    font-weight: 500;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .fdir {
    color: var(--text-muted);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  .row-acts {
    display: none;
    margin-left: auto;
  }

  .file-row:hover .row-acts {
    display: inline-flex;
  }

  .ract {
    width: 18px;
    height: 18px;
    border-radius: 2px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .ract:hover {
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-primary);
  }

  .ract.danger {
    background: rgba(222, 93, 104, 0.22);
    color: var(--red);
  }

  .fcode {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
    flex-shrink: 0;
  }

  .file-row:hover .row-acts + .fcode {
    margin-left: 4px;
  }

  .clean-msg,
  .empty {
    padding: 16px 12px;
    color: var(--text-muted);
    font-size: 12px;
  }

  .empty p {
    margin: 0;
  }

  .state-banner {
    padding: 5px 8px;
    background: rgba(222, 93, 104, 0.14);
    border-bottom: 1px solid rgba(222, 93, 104, 0.32);
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    color: var(--red);
    flex-shrink: 0;
  }

  .sb-acts {
    display: flex;
    gap: 4px;
  }

  .sb-btn {
    height: 19px;
    padding: 0 7px;
    border-radius: 2px;
    font-size: 10.5px;
    font-weight: 500;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .sb-btn.primary {
    background: var(--accent);
    border-color: transparent;
    color: #0b0e14;
  }

  .sb-btn.danger {
    color: var(--red);
    border-color: rgba(222, 93, 104, 0.45);
  }

  .conflict-title {
    color: var(--red);
  }

  .resolve-tag {
    margin-left: auto;
    font-size: 10px;
    font-family: var(--font-mono);
    padding: 0 5px;
    border-radius: 2px;
    background: rgba(222, 93, 104, 0.2);
    color: var(--red);
  }

  .composer {
    border-top: 1px solid var(--border-subtle);
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 7px;
    background: var(--bg-bar);
    flex-shrink: 0;
  }

  .amend-row {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    color: var(--text-secondary);
    cursor: pointer;
    width: fit-content;
  }

  .amend-row input {
    margin: 0;
    accent-color: var(--accent);
  }

  textarea {
    width: 100%;
    resize: vertical;
    min-height: 68px;
    max-height: 180px;
    padding: 7px 8px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    font-size: 12px;
    line-height: 1.45;
    outline: none;
    user-select: text;
  }

  textarea:focus {
    border-color: var(--accent);
  }

  .commit-btns {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px;
  }

  .cbtn {
    height: 26px;
    border-radius: var(--radius-sm);
    font-size: 11.5px;
    font-weight: 500;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .cbtn:hover:not(:disabled) {
    background: var(--bg-hover);
  }

  .cbtn.primary {
    background: var(--accent);
    border-color: transparent;
    color: #0b0e14;
  }

  .cbtn.primary:hover:not(:disabled) {
    background: #619bf9;
  }

  .cbtn:disabled {
    opacity: 0.4;
    cursor: default;
  }
</style>
