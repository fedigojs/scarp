<script lang="ts">
  // Preview of bringing another worktree's work into this tree. Nothing changes until
  // "Bring In"; everything runs in this tree only, the other tree is never touched.
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";
  import { worktreeColor, worktreeName } from "../git/worktreeView";

  let mode = $state<"merge" | "squash">("merge");
  let message = $state("");
  let messageFor = "";

  let st = $derived(ide.bringIn);
  let p = $derived(st?.preview ?? null);
  let commits = $derived(p?.commits ?? []);
  let files = $derived(p?.files ?? []);
  let conflicts = $derived(p?.conflicts ?? []);

  // Default squash message: the branch and its commit subjects; reset when the source changes.
  $effect(() => {
    if (p && messageFor !== p.source) {
      messageFor = p.source;
      mode = "merge";
      message =
        `Squash '${p.sourceLabel}' into ${p.target}\n\n` +
        commits.map((c) => `- ${c.subject}`).join("\n");
    }
  });

  let nothing = $derived(!!p && (commits.length === 0 || p.alreadyIn));
  let blocked = $derived(
    !p || nothing || p.targetDetached || p.targetState !== "normal" || !!st?.busy,
  );
  let squashBlocked = $derived(!!p && (p.conflictCheck === "conflicts" || p.targetStaged > 0));

  $effect(() => {
    if (squashBlocked && mode === "squash") mode = "merge";
  });

  function close() {
    if (!st?.busy) ide.bringIn = null;
  }
  function run() {
    if (!blocked) void ide.runBringIn(mode, message);
  }
</script>

{#if st}
  {@const name = worktreeName(st.wt.path)}
  <Dialog
    title="Bring Work into This Tree"
    width={620}
    onclose={close}
    onsubmit={run}
    closeOnBackdrop={false}
  >
    <div class="route">
      <span class="tree" style:--wtc={worktreeColor(ide.gitWorktrees, st.wt)}>
        <span class="sq"></span>{name}
        <code>{p?.sourceLabel ?? st.wt.branch}</code>
      </span>
      <span class="arrow">→</span>
      <span class="tree here">
        this tree <code>{p?.target ?? ide.gitStatus?.branch ?? ""}</code>
      </span>
    </div>

    {#if st.error}
      <div class="dlg-error">{st.error}</div>
    {/if}

    {#if !p && !st.error}
      <p class="muted">Checking what would come…</p>
    {:else if p}
      <ul class="notes">
        {#if p.targetDetached}
          <li class="bad">This tree is not on a branch. Check out a branch first.</li>
        {/if}
        {#if p.targetState !== "normal"}
          <li class="bad">
            A {p.targetState} is in progress in this tree. Finish or abort it first.
          </li>
        {/if}
        {#if nothing}
          <li class="ok">Nothing to bring in: this branch already has that work.</li>
        {/if}
        {#if p.sourceChanges > 0}
          <li class="warn">
            {p.sourceChanges} uncommitted change{p.sourceChanges === 1 ? "" : "s"} in '{name}' will
            not come: only committed work can be brought in.
          </li>
        {/if}
        {#if p.sourceLocked}
          <li class="warn">
            '{name}' is locked{p.lockReason ? ` (${p.lockReason})` : ""}: someone may still be
            working there.
          </li>
        {/if}
        {#if p.sourceState !== "normal"}
          <li class="warn">A {p.sourceState} is in progress in '{name}': its branch may change.</li>
        {/if}
        {#if p.targetChanges > 0}
          <li class="info">
            You have {p.targetChanges} uncommitted change{p.targetChanges === 1 ? "" : "s"} here. They
            stay; if they touch the same files, git stops and nothing changes.
          </li>
        {/if}
      </ul>

      {#if !nothing}
        <div class="check {p.conflictCheck}">
          {#if p.conflictCheck === "clean"}
            ✓ Merges cleanly
          {:else if p.conflictCheck === "conflicts"}
            ⚠ Conflicts in {conflicts.length} file{conflicts.length === 1 ? "" : "s"}:
            <code>{conflicts.join(", ")}</code> — Merge will stop so you can resolve them.
          {:else}
            Couldn't check for conflicts in advance (git 2.38 or newer needed).
          {/if}
        </div>

        <div class="cols">
          <section>
            <h4>{commits.length} commit{commits.length === 1 ? "" : "s"} will come</h4>
            <div class="list">
              {#each commits as c (c.hash)}
                <div class="row" title={`${c.hash}\n${c.author}, ${c.relDate}`}>
                  <code class="h">{c.hash.slice(0, 7)}</code>
                  <span class="s">{c.subject}</span>
                </div>
              {/each}
            </div>
          </section>
          <section>
            <h4>{files.length} file{files.length === 1 ? "" : "s"} change</h4>
            <div class="list">
              {#each files as f (f.path)}
                <div class="row">
                  <span class="st st-{f.status}">{f.status}</span>
                  <span class="s mono">{f.path}</span>
                </div>
              {/each}
            </div>
          </section>
        </div>

        <div class="modes">
          <label class="mode">
            <input type="radio" bind:group={mode} value="merge" />
            <span>
              <b>Merge</b>
              <span class="muted">
                Keeps the {commits.length} commit{commits.length === 1 ? "" : "s"} as they are. Conflicts
                open the resolve window.
              </span>
            </span>
          </label>
          <label class="mode" class:disabled={squashBlocked}>
            <input type="radio" bind:group={mode} value="squash" disabled={squashBlocked} />
            <span>
              <b>Squash into one commit</b>
              <span class="muted">
                {#if p.conflictCheck === "conflicts"}
                  Not available with conflicts: use Merge.
                {:else if p.targetStaged > 0}
                  Not available while files are staged here.
                {:else}
                  Adds all the work as a single new commit.
                {/if}
              </span>
            </span>
          </label>
          {#if mode === "squash"}
            <textarea class="dlg-textarea mono msg" rows="4" bind:value={message}></textarea>
          {/if}
        </div>
        <p class="muted small">
          Runs in this tree only; '{name}' is not touched. Undo is offered afterwards.
        </p>
      {/if}
    {/if}

    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={close} disabled={st.busy}>Cancel</button>
      <button type="button" class="dlg-btn primary" disabled={blocked} onclick={run}>
        {st.busy ? "Bringing In…" : "Bring In"}
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .route {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 10px;
    font-size: 12.5px;
  }
  .tree {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 3px 8px;
    border-radius: 5px;
    border: 1px solid color-mix(in srgb, var(--wtc, var(--yellow)) 55%, transparent);
    color: var(--wtc, var(--yellow));
    font-weight: 600;
  }
  .tree.here {
    --wtc: var(--text-secondary);
    font-weight: 400;
  }
  .tree code {
    font-weight: 400;
    color: var(--text-secondary);
  }
  .sq {
    width: 8px;
    height: 8px;
    border-radius: 2px;
    background: var(--wtc);
  }
  .arrow {
    color: var(--text-muted);
  }
  .notes {
    margin: 0 0 8px;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12px;
  }
  .notes li::before {
    content: "• ";
  }
  .notes .bad {
    color: var(--red);
  }
  .notes .warn {
    color: var(--orange);
  }
  .notes .ok {
    color: var(--green);
  }
  .notes .info {
    color: var(--text-secondary);
  }
  .check {
    font-size: 12px;
    padding: 6px 8px;
    border-radius: 5px;
    margin-bottom: 10px;
    background: var(--bg-elevated);
  }
  .check.clean {
    color: var(--green);
  }
  .check.conflicts {
    color: var(--orange);
  }
  .cols {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
  .cols section {
    min-width: 0;
  }
  h4 {
    margin: 0 0 4px;
    font-size: 10.5px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
  }
  .list {
    max-height: 150px;
    overflow: auto;
    border: 1px solid var(--border-subtle);
    border-radius: 5px;
    padding: 3px 0;
  }
  .row {
    display: flex;
    gap: 6px;
    padding: 2px 8px;
    font-size: 11.5px;
    min-width: 0;
  }
  .h {
    color: var(--text-muted);
    font-size: 10.5px;
  }
  .s {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mono {
    font-family: var(--font-mono);
    font-size: 11px;
  }
  .st {
    width: 10px;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--blue);
  }
  .st-A {
    color: var(--green);
  }
  .st-D {
    color: var(--red);
  }
  .modes {
    margin-top: 12px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .mode {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font-size: 12px;
    cursor: var(--cursor-action);
  }
  .mode span {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .mode.disabled {
    opacity: 0.55;
    cursor: default;
  }
  .msg {
    margin-left: 22px;
    width: calc(100% - 22px);
  }
  .muted {
    color: var(--text-muted);
  }
  .small {
    font-size: 11px;
    margin: 10px 0 0;
  }
</style>
