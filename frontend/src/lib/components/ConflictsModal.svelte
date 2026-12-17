<script lang="ts">
  import { keys } from "../ui/keys";
  import { untrack } from "svelte";
  import { draggable } from "../actions/draggable";
  import { ide } from "../state/ide.svelte";
  import type { FileChange } from "../../../bindings/scarp/internal/git/models";
  import type { ConflictVerdict } from "../editor/autoResolve";

  let status = $derived(ide.gitStatus);
  let repoState = $derived(status?.state ?? "normal");
  let ctx = $derived(ide.conflictContext);
  let conflictedFiles = $derived<FileChange[]>((status?.changes ?? []).filter((c) => c.conflicted));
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

  // Simple conflicts wand (Settings → Git): which files can be resolved without a person, and
  // which were resolved in this step (they can be put back into conflict).
  let wand = $derived(ide.settings.gitConflictWand);
  let verdicts = $state<Record<string, ConflictVerdict>>({});
  let resolvedFiles = $state<string[]>([]);
  // One merge/rebase stop; the automatic resolution runs once per stop.
  let stopKey = $derived(
    `${repoState}|${ctx?.commitHash ?? ""}|${ctx?.rebaseStep ?? 0}|${ide.activeProject?.info.root ?? ""}`,
  );
  let scanKey = $derived(`${stopKey}|${conflictedFiles.map((f) => f.path).join("\0")}`);
  let autoPaths = $derived(
    conflictedFiles.filter((f) => verdicts[f.path]?.kind === "auto").map((f) => f.path),
  );
  let autoDoneFor = "";
  let scanToken = 0;

  $effect(() => {
    if (!ide.conflictsDialogOpen || !wand) return;
    // Only the key is tracked: a status refresh that keeps the same files must not rescan.
    const key = scanKey;
    const stop = stopKey;
    const paths = untrack(() => conflictedFiles.map((f) => f.path));
    const token = ++scanToken;
    void (async () => {
      const [v, resolved] = await Promise.all([
        ide.scanConflictFiles(paths),
        ide.listResolvedConflicts(),
      ]);
      if (token !== scanToken || key !== scanKey) return;
      verdicts = v;
      resolvedFiles = resolved.filter((p) => !paths.includes(p));
      if (ide.settings.gitConflictAutoResolve && autoDoneFor !== stop) {
        autoDoneFor = stop;
        const todo = paths.filter((p) => v[p]?.kind === "auto");
        if (todo.length > 0) await ide.resolveSimpleConflictFiles(todo, true);
      }
    })();
  });

  function verdictTitle(v: ConflictVerdict): string {
    if (v.kind === "auto") {
      return v.simple > 0
        ? `Can be merged automatically (${v.simple} simple conflict${v.simple === 1 ? "" : "s"}: different words changed)`
        : "Can be merged automatically: the changes do not overlap";
    }
    if (v.kind === "conflicts") {
      return `${v.count} conflict${v.count === 1 ? "" : "s"} need${v.count === 1 ? "s" : ""} you`;
    }
    return `Needs you: ${v.reason}`;
  }

  async function resolveSimple(paths: string[]) {
    confirmClose = false;
    await ide.resolveSimpleConflictFiles(paths);
  }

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
  <div class="backdrop" role="presentation" onclick={requestClose}>
    <div
      use:draggable={{ handle: ".dlg-titlebar" }}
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
          if (repoState === "merging") void ide.completeMerge();
          else if (repoState !== "normal") void ide.continueOperation();
        }
      }}
    >
      <div class="dlg-titlebar">
        <span class="dlg-title">{titleText()}</span>
        <span class="dlg-subtitle"></span>
        <button
          type="button"
          class="dlg-close"
          aria-label="Close"
          title="Close (Esc)"
          onclick={requestClose}
        >
          <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
            <path
              d="M1 1l8 8M9 1L1 9"
              stroke="currentColor"
              stroke-width="1.4"
              stroke-linecap="round"
            />
          </svg>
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

      <!-- Cancel Guard when unresolved conflicts remain -->
      {#if confirmClose}
        <div class="guard-bar">
          <div class="guard-text">
            <strong>Unresolved conflicts remain.</strong>
            Do you want to abort and revert everything cleanly, or leave the operation paused?
          </div>
          <div class="guard-acts">
            <button
              type="button"
              class="gbtn danger"
              disabled={ide.gitBusy}
              onclick={() => void abortOperation()}
            >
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
              {#if wand && verdicts[f.path]}
                {@const v = verdicts[f.path]}
                <span class="verdict" class:auto={v.kind === "auto"} title={verdictTitle(v)}>
                  {v.kind === "auto"
                    ? "✨ auto"
                    : v.kind === "conflicts"
                      ? `${v.count} conflict${v.count === 1 ? "" : "s"}`
                      : "manual"}
                </span>
              {/if}
              <div class="row-acts">
                {#if wand && verdicts[f.path]?.kind === "auto"}
                  <button
                    type="button"
                    class="act-btn wand"
                    disabled={ide.gitBusy}
                    title="Resolve this file automatically and stage it"
                    aria-label="Resolve simple conflicts in this file"
                    onclick={(e) => {
                      e.stopPropagation();
                      void resolveSimple([f.path]);
                    }}
                  >
                    ✨
                  </button>
                {/if}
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
        {#if wand && resolvedFiles.length > 0}
          <div class="resolved-head">Resolved in this step</div>
          {#each resolvedFiles as p (p)}
            <div class="row resolved">
              <span class="badge ok">✓</span>
              <span class="path ok" title={p}>{p}</span>
              <div class="row-acts">
                <button
                  type="button"
                  class="act-btn"
                  disabled={ide.gitBusy}
                  title="Put the file back into conflict, with its conflict markers"
                  onclick={() => void ide.revertConflictResolution(p)}
                >
                  Revert Resolution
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
              class="btn danger-text"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortRebase()}
            >
              Abort Rebase
            </button>
            <button
              type="button"
              class="dlg-btn"
              disabled={ide.gitBusy}
              onclick={() => void ide.skipOperation()}
            >
              Skip Commit
            </button>
          {:else if repoState === "merging"}
            <button
              type="button"
              class="btn danger-text"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortMerge()}
            >
              Abort Merge
            </button>
          {:else if repoState === "cherry-picking"}
            <button
              type="button"
              class="btn danger-text"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortCurrentOperation()}
            >
              Abort Cherry-Pick
            </button>
            <button
              type="button"
              class="dlg-btn"
              disabled={ide.gitBusy}
              onclick={() => void ide.skipOperation()}
            >
              Skip Commit
            </button>
          {:else if repoState === "reverting"}
            <button
              type="button"
              class="btn danger-text"
              disabled={ide.gitBusy}
              onclick={() => void ide.abortCurrentOperation()}
            >
              Abort Revert
            </button>
            <button
              type="button"
              class="dlg-btn"
              disabled={ide.gitBusy}
              onclick={() => void ide.skipOperation()}
            >
              Skip Commit
            </button>
          {/if}
        </div>

        <div class="foot-right">
          {#if wand && conflictedFiles.length > 0}
            <button
              type="button"
              class="dlg-btn"
              disabled={autoPaths.length === 0 || ide.gitBusy}
              title={autoPaths.length === 0
                ? "No file has only simple conflicts"
                : "Resolve and stage every file whose conflicts can all be merged automatically"}
              onclick={() => void resolveSimple(autoPaths)}
            >
              ✨ Resolve Simple{autoPaths.length ? ` (${autoPaths.length})` : ""}
            </button>
          {/if}
          <button type="button" class="dlg-btn" onclick={requestClose}>
            {conflictedFiles.length > 0 ? "Cancel" : "Close"}
          </button>
          {#if repoState === "rebasing" || repoState === "cherry-picking" || repoState === "reverting"}
            {@const op =
              repoState === "rebasing"
                ? "Rebase"
                : repoState === "cherry-picking"
                  ? "Cherry-Pick"
                  : "Revert"}
            <button
              type="button"
              class="dlg-btn primary"
              disabled={conflictedFiles.length > 0 || ide.gitBusy}
              title={conflictedFiles.length > 0
                ? "Resolve all conflicts first"
                : `Continue ${op} (${keys("⌘Enter")})`}
              onclick={() => void ide.continueOperation()}
            >
              {ide.gitBusy ? "Continuing..." : `Continue ${op}`}
            </button>
          {:else if repoState === "merging"}
            <button
              type="button"
              class="dlg-btn primary"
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
    background: var(--backdrop);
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
    background: var(--bg-panel);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 24px 64px var(--shadow-color);
    overflow: hidden;
  }

  .subbar {
    padding: 9px 14px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 11.5px;
    color: var(--text-secondary);
    background: var(--bg-elevated);
    border-bottom: 1px solid var(--border-strong);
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
    color: var(--accent-text);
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
    background: color-mix(in srgb, var(--red) 12%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--red) 35%, transparent);
    font-size: 11.5px;
    color: var(--red);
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
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .gbtn.danger {
    background: var(--red);
    border-color: transparent;
    color: var(--on-red);
    font-weight: 500;
  }

  .gbtn.primary {
    background: var(--accent-fill);
    border-color: transparent;
    color: var(--on-accent);
    font-weight: 500;
  }

  .list {
    flex: 1;
    min-height: 150px;
    overflow-y: auto;
    background: var(--bg-surface);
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
    cursor: var(--cursor-action);
    border-bottom: 1px solid color-mix(in srgb, var(--text-primary) 2.5%, transparent);
  }

  .row:hover {
    background: color-mix(in srgb, var(--text-primary) 4%, transparent);
  }

  .row.selected {
    background: color-mix(in srgb, var(--accent) 28%, var(--bg-editor));
  }

  .badge {
    width: 16px;
    height: 16px;
    border-radius: 3px;
    background: color-mix(in srgb, var(--red) 20%, transparent);
    color: var(--red);
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 700;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .verdict {
    flex-shrink: 0;
    padding: 1px 6px;
    border-radius: 8px;
    font-size: 10.5px;
    color: var(--text-muted);
    background: var(--bg-active);
  }

  .verdict.auto {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 14%, transparent);
  }

  .act-btn.wand {
    padding: 0 6px;
  }

  .resolved-head {
    padding: 8px 12px 4px;
    font-size: 10.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-muted);
  }

  .row.resolved {
    cursor: default;
  }

  .badge.ok {
    background: color-mix(in srgb, var(--green) 20%, transparent);
    color: var(--green);
  }

  .path.ok {
    color: var(--text-secondary);
  }

  .path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--red);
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
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .act-btn:hover:not(:disabled) {
    background: var(--border-strong);
  }

  .act-btn.merge {
    background: var(--accent-fill);
    border-color: var(--blue);
    color: var(--on-accent);
    font-weight: 500;
  }

  .act-btn.merge:hover:not(:disabled) {
    background: var(--accent-fill);
  }

  .act-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .footer {
    height: 44px;
    padding: 0 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    background: var(--bg-bar);
    border-top: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .foot-left,
  .foot-right {
    display: flex;
    align-items: center;
    gap: 8px;
  }
</style>
