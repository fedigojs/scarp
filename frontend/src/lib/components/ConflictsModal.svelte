<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import type { FileChange } from "../../../bindings/scarp/internal/git/models";

  let status = $derived(ide.gitStatus);
  let repoState = $derived(status?.state ?? "normal");
  let ctx = $derived(ide.conflictContext);
  let conflictedFiles = $derived<FileChange[]>(
    (status?.changes ?? []).filter((c) => c.conflicted)
  );
  let selectedPath = $state<string | null>(null);
  let confirmClose = $state(false);

  $effect(() => {
    if (ide.conflictsDialogOpen) {
      confirmClose = false;
      if (!selectedPath || !conflictedFiles.some((f) => f.path === selectedPath)) {
        selectedPath = conflictedFiles[0]?.path ?? null;
      }
    }
  });

  let oursBtnLabel = $derived(repoState === "rebasing" ? "Accept Target" : "Accept Yours");
  let theirsBtnLabel = $derived(repoState === "rebasing" ? "Accept Commit" : "Accept Theirs");

  function titleText(): string {
    if (repoState === "rebasing") {
      if (ctx && ctx.rebaseTotal > 0) {
        return `Conflicts — Rebasing Commit ${ctx.rebaseStep} of ${ctx.rebaseTotal}`;
      }
      return "Conflicts — Rebase in Progress";
    }
    if (repoState === "merging") return "Conflicts — Merge in Progress";
    if (repoState === "cherry-picking") return "Conflicts — Cherry-Pick in Progress";
    if (repoState === "reverting") return "Conflicts — Revert in Progress";
    return "Merge Conflicts";
  }

  function requestClose() {
    if (
      conflictedFiles.length > 0 &&
      (repoState === "rebasing" ||
        repoState === "merging" ||
        repoState === "cherry-picking" ||
        repoState === "reverting")
    ) {
      confirmClose = true;
    } else {
      ide.closeConflictsDialog();
    }
  }

  async function abortOperation() {
    confirmClose = false;
    await ide.abortCurrentOperation();
  }

  async function openThreeWay(path: string) {
    confirmClose = false;
    ide.closeConflictsDialog();
    await ide.openConflictMerge(path);
  }
</script>

{#if ide.conflictsDialogOpen && status?.isRepo}
  <div
    class="backdrop"
    role="presentation"
    onclick={requestClose}
  >
    <div
      class="modal"
      role="dialog"
      aria-label={titleText()}
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") {
          if (confirmClose) confirmClose = false;
          else requestClose();
        } else if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && conflictedFiles.length === 0) {
          e.preventDefault();
          if (repoState === "rebasing") void ide.continueRebase();
          else if (repoState === "merging") void ide.completeMerge();
        }
      }}
    >
      <div class="header">
        <div class="hdr-spacer"></div>
        <h3>{titleText()}</h3>
        <button
          type="button"
          class="close"
          title="Close (Esc)"
          onclick={requestClose}
        >
          ×
        </button>
      </div>

      <!-- Commit context & safety gate banner -->
      <div class="subbar">
        {#if ctx?.commitSubject}
          <div class="commit-ctx">
            <span class="ctx-hash">{ctx.commitHash}</span>
            <span class="ctx-sub">{ctx.commitSubject}</span>
          </div>
        {/if}

        {#if conflictedFiles.length > 0}
          <span class="gate-note">
            {conflictedFiles.length} conflicted file{conflictedFiles.length === 1 ? "" : "s"} remaining.
            Nothing is committed or finalized until every file is resolved cleanly.
          </span>
        {:else}
          <span class="all-done">
            ✓ All conflicts resolved cleanly.
            {#if repoState === "rebasing"}
              Click <strong>Continue Rebase</strong> to apply this commit and continue.
            {:else if repoState === "merging"}
              Click <strong>Complete Merge Commit</strong> to finalize the merge.
            {/if}
          </span>
        {/if}
      </div>

      <!-- PyCharm-style Cancel Guard when unresolved conflicts remain -->
      {#if confirmClose}
        <div class="guard-bar">
          <div class="guard-text">
            <strong>Unresolved conflicts remain.</strong>
            Do you want to abort and revert everything cleanly, or leave the operation paused?
          </div>
          <div class="guard-acts">
            <button type="button" class="gbtn danger" disabled={ide.gitBusy} onclick={() => void abortOperation()}>
              Abort &amp; Revert All
            </button>
            <button type="button" class="gbtn" onclick={() => ide.closeConflictsDialog()}>
              Leave Paused
            </button>
            <button type="button" class="gbtn primary" onclick={() => (confirmClose = false)}>
              Keep Resolving
            </button>
          </div>
        </div>
      {/if}

      <div class="list">
        {#if conflictedFiles.length === 0}
          <div class="empty">No remaining conflicted files.</div>
        {:else}
          {#each conflictedFiles as f (f.path)}
            <div
              class="row"
              class:selected={selectedPath === f.path}
              role="button"
              tabindex="0"
              onclick={() => (selectedPath = f.path)}
              ondblclick={() => void openThreeWay(f.path)}
              onkeydown={(e) => {
                if (e.key === "Enter") void openThreeWay(f.path);
              }}
            >
              <span class="badge">U</span>
              <span class="path" title={f.path}>{f.path}</span>
              <div class="row-acts">
                <button
                  type="button"
                  class="act-btn"
                  disabled={ide.gitBusy}
                  title={ctx ? `Keep ${ctx.oursLabel}` : "Keep local (ours) version"}
                  onclick={(e) => {
                    e.stopPropagation();
                    void ide.acceptConflictSide(f.path, "ours");
                  }}
                >
                  {oursBtnLabel}
                </button>
                <button
                  type="button"
                  class="act-btn"
                  disabled={ide.gitBusy}
                  title={ctx ? `Keep ${ctx.theirsLabel}` : "Keep incoming (theirs) version"}
                  onclick={(e) => {
                    e.stopPropagation();
                    void ide.acceptConflictSide(f.path, "theirs");
                  }}
                >
                  {theirsBtnLabel}
                </button>
                <button
                  type="button"
                  class="act-btn merge"
                  disabled={ide.gitBusy}
                  title="Open 3-Way Merge Tool (in-memory buffer until Apply)"
                  onclick={(e) => {
                    e.stopPropagation();
                    void openThreeWay(f.path);
                  }}
                >
                  Merge...
                </button>
              </div>
            </div>
          {/each}
        {/if}
      </div>

      <div class="footer">
        <div class="foot-left">
          {#if repoState === "rebasing"}
            <button
              type="button"
              class="btn danger"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortRebase()}
            >
              Abort Rebase
            </button>
            <button
              type="button"
              class="btn"
              disabled={ide.gitBusy}
              onclick={() => void ide.skipRebase()}
            >
              Skip Commit
            </button>
          {:else if repoState === "merging"}
            <button
              type="button"
              class="btn danger"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortMerge()}
            >
              Abort Merge
            </button>
          {:else if repoState === "cherry-picking"}
            <button
              type="button"
              class="btn danger"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortCurrentOperation()}
            >
              Abort Cherry-Pick
            </button>
          {:else if repoState === "reverting"}
            <button
              type="button"
              class="btn danger"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortCurrentOperation()}
            >
              Abort Revert
            </button>
          {/if}
        </div>

        <div class="foot-right">
          <button type="button" class="btn" onclick={requestClose}>
            {conflictedFiles.length > 0 ? "Cancel" : "Close"}
          </button>
          {#if repoState === "rebasing"}
            <button
              type="button"
              class="btn primary"
              disabled={conflictedFiles.length > 0 || ide.gitBusy}
              title={conflictedFiles.length > 0 ? "Resolve all conflicts first" : "Continue Rebase (⌘Enter)"}
              onclick={() => void ide.continueRebase()}
            >
              {ide.gitBusy ? "Continuing..." : "Continue Rebase"}
            </button>
          {:else if repoState === "merging"}
            <button
              type="button"
              class="btn primary"
              disabled={conflictedFiles.length > 0 || ide.gitBusy}
              onclick={() => void ide.completeMerge()}
            >
              Complete Merge Commit
            </button>
          {/if}
        </div>
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 6, 10, 0.58);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 160;
  }

  .modal {
    width: min(760px, 92vw);
    max-height: 74vh;
    display: flex;
    flex-direction: column;
    background: #1e2025;
    border: 1px solid #383e4c;
    border-radius: 8px;
    box-shadow: 0 24px 64px rgba(0, 0, 0, 0.78);
    overflow: hidden;
  }

  .header {
    height: 32px;
    padding: 0 10px;
    display: grid;
    grid-template-columns: 24px 1fr 24px;
    align-items: center;
    background: #24272e;
    border-bottom: 1px solid #303540;
    flex-shrink: 0;
  }

  .header h3 {
    margin: 0;
    text-align: center;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .close {
    width: 22px;
    height: 22px;
    border-radius: 4px;
    font-size: 15px;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .close:hover {
    background: rgba(255, 255, 255, 0.08);
    color: var(--text-primary);
  }

  .subbar {
    padding: 9px 14px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 11.5px;
    color: var(--text-secondary);
    background: #1b1d22;
    border-bottom: 1px solid #2a2e38;
  }

  .commit-ctx {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }

  .ctx-hash {
    font-family: var(--font-mono);
    font-size: 11px;
    color: #6b9eff;
    flex-shrink: 0;
  }

  .ctx-sub {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .gate-note {
    color: var(--text-muted);
  }

  .all-done {
    color: var(--green);
  }

  .guard-bar {
    padding: 10px 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    background: rgba(222, 93, 104, 0.12);
    border-bottom: 1px solid rgba(222, 93, 104, 0.35);
    font-size: 11.5px;
    color: #f3c4c8;
  }

  .guard-acts {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }

  .gbtn {
    height: 24px;
    padding: 0 9px;
    border-radius: 3px;
    font-size: 11px;
    background: #2b2f38;
    border: 1px solid #444b5c;
    color: var(--text-primary);
  }

  .gbtn.danger {
    background: #b83a46;
    border-color: transparent;
    color: #ffffff;
    font-weight: 500;
  }

  .gbtn.primary {
    background: #366bd6;
    border-color: transparent;
    color: #ffffff;
    font-weight: 500;
  }

  .list {
    flex: 1;
    min-height: 150px;
    overflow-y: auto;
    background: #181a1f;
    padding: 4px 0;
  }

  .empty {
    padding: 36px 14px;
    text-align: center;
    font-size: 12px;
    color: var(--text-muted);
  }

  .row {
    height: 32px;
    padding: 0 10px;
    display: flex;
    align-items: center;
    gap: 8px;
    cursor: pointer;
    border-bottom: 1px solid rgba(255, 255, 255, 0.025);
  }

  .row:hover {
    background: rgba(255, 255, 255, 0.04);
  }

  .row.selected {
    background: #283650;
  }

  .badge {
    width: 16px;
    height: 16px;
    border-radius: 3px;
    background: rgba(222, 93, 104, 0.2);
    color: #f07b85;
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 700;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: #e4a6a6;
  }

  .row-acts {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
  }

  .act-btn {
    height: 22px;
    padding: 0 8px;
    border-radius: 3px;
    font-size: 11px;
    background: #282c36;
    border: 1px solid #3c4252;
    color: var(--text-primary);
  }

  .act-btn:hover:not(:disabled) {
    background: #333846;
  }

  .act-btn.merge {
    background: #2f55a4;
    border-color: #4672cf;
    color: #ffffff;
    font-weight: 500;
  }

  .act-btn.merge:hover:not(:disabled) {
    background: #3a65bf;
  }

  .act-btn:disabled {
    opacity: 0.4;
    cursor: default;
  }

  .footer {
    height: 44px;
    padding: 0 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    background: #23262d;
    border-top: 1px solid #303540;
    flex-shrink: 0;
  }

  .foot-left,
  .foot-right {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .btn {
    height: 27px;
    padding: 0 12px;
    border-radius: 4px;
    font-size: 12px;
    background: #2b2f38;
    border: 1px solid #3e4554;
    color: var(--text-primary);
  }

  .btn:hover:not(:disabled) {
    background: #343945;
  }

  .btn.primary {
    background: #366bd6;
    border-color: transparent;
    color: #ffffff;
    font-weight: 500;
  }

  .btn.primary:hover:not(:disabled) {
    background: #4278e6;
  }

  .btn.danger {
    color: #f08992;
    border-color: rgba(222, 93, 104, 0.45);
  }

  .btn.danger:hover:not(:disabled) {
    background: rgba(222, 93, 104, 0.18);
  }

  .btn:disabled {
    opacity: 0.42;
    cursor: default;
  }
</style>
