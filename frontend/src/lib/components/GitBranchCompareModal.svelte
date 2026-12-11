<script lang="ts">
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  let tab = $state<"commits" | "files">("commits");

  // Generated bindings type Go slices as nullable; normalize once so the template stays simple.
  let targetOnly = $derived(ide.branchCompareData?.targetOnly ?? []);
  let baseOnly = $derived(ide.branchCompareData?.baseOnly ?? []);
  let files = $derived(ide.branchCompareData?.files ?? []);

  function close() {
    ide.branchCompareModalOpen = false;
  }

  function statusColor(st: string): string {
    if (st === "A") return "var(--green)";
    if (st === "D") return "var(--red)";
    if (st === "R") return "var(--purple)";
    return "var(--blue)";
  }
</script>

{#if ide.branchCompareModalOpen}
  {@const d = ide.branchCompareData}
  <Dialog title="Compare Branches" width={960} height="min(640px, 86vh)" flush onclose={close}>
    {#snippet subtitleSnippet()}
      {#if d}<code>{d.baseRef}</code> and <code>{d.targetRef}</code>{/if}
    {/snippet}
    {#snippet titlebarExtra()}
      {#if d}
        <button
          type="button"
          class="dlg-btn small"
          title="Swap base and target"
          onclick={() => void ide.openBranchCompare(d.baseRef, d.targetRef)}
        >
          Swap
        </button>
      {/if}
    {/snippet}

    <div class="wrap">
      <div class="dlg-filterbar">
        <div class="dlg-segmented" role="tablist">
          <button
            type="button"
            role="tab"
            aria-selected={tab === "commits"}
            class:active={tab === "commits"}
            onclick={() => (tab = "commits")}
          >
            Commits
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === "files"}
            class:active={tab === "files"}
            onclick={() => (tab = "files")}
          >
            Files
          </button>
        </div>
        {#if d}
          <span class="dlg-count">
            {#if tab === "commits"}
              {targetOnly.length} ahead, {baseOnly.length} behind
            {:else}
              {files.length} changed files
            {/if}
          </span>
        {/if}
      </div>

      {#if ide.branchCompareLoading}
        <div class="dlg-empty">Comparing…</div>
      {:else if !d}
        <div class="dlg-empty">Nothing to compare.</div>
      {:else if tab === "commits"}
        <div class="cols">
          <div class="col">
            <div class="col-hdr">
              Only in <code>{d.targetRef}</code><span class="dlg-count">{targetOnly.length}</span>
            </div>
            <div class="dlg-rows">
              {#if targetOnly.length === 0}
                <div class="dlg-empty">No commits.</div>
              {:else}
                {#each targetOnly as c (c.hash)}
                  <div class="dlg-rowline">
                    <code class="hash">{c.shortHash}</code>
                    <span class="subj" title={c.subject}>{c.subject}</span>
                    <span class="row-actions">
                      <button
                        type="button"
                        class="dlg-btn small"
                        title="Cherry-pick into the current branch"
                        onclick={() => void ide.cherryPickCommit(c.hash)}
                      >
                        Cherry-Pick
                      </button>
                    </span>
                    <span class="meta">{c.author}, {c.relDate}</span>
                  </div>
                {/each}
              {/if}
            </div>
          </div>
          <div class="col">
            <div class="col-hdr">
              Only in <code>{d.baseRef}</code><span class="dlg-count">{baseOnly.length}</span>
            </div>
            <div class="dlg-rows">
              {#if baseOnly.length === 0}
                <div class="dlg-empty">No commits.</div>
              {:else}
                {#each baseOnly as c (c.hash)}
                  <div class="dlg-rowline">
                    <code class="hash">{c.shortHash}</code>
                    <span class="subj" title={c.subject}>{c.subject}</span>
                    <span class="meta">{c.author}, {c.relDate}</span>
                  </div>
                {/each}
              {/if}
            </div>
          </div>
        </div>
      {:else}
        <div class="dlg-rows">
          {#if files.length === 0}
            <div class="dlg-empty">The trees are identical.</div>
          {:else}
            {#each files as f (f.path)}
              <button
                type="button"
                class="dlg-rowline file"
                onclick={() => void ide.openBranchCompareDiff(d.baseRef, d.targetRef, f.path)}
              >
                <span class="st" style:color={statusColor(f.status)}>{f.status}</span>
                <span class="path">{f.path}</span>
                <span class="stat">
                  {#if f.additions > 0}<span class="add">+{f.additions}</span>{/if}
                  {#if f.deletions > 0}<span class="del">−{f.deletions}</span>{/if}
                </span>
              </button>
            {/each}
          {/if}
        </div>
      {/if}
    </div>
  </Dialog>
{/if}

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    height: 100%;
  }

  code {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
  }

  .cols {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: 1fr 1fr;
  }

  .col {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }

  .col + .col {
    border-left: 1px solid var(--border-subtle);
  }

  .col-hdr {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 28px;
    flex-shrink: 0;
    padding: 0 12px;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    font-size: 11px;
    font-weight: 600;
    color: var(--text-secondary);
  }

  .col-hdr .dlg-count {
    margin-left: auto;
    font-weight: 400;
  }

  .hash {
    flex-shrink: 0;
    color: var(--accent-text);
  }

  .subj {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .meta {
    flex-shrink: 0;
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11px;
    color: var(--text-muted);
  }

  .file {
    width: 100%;
    text-align: left;
    color: var(--text-primary);
  }

  .st {
    width: 14px;
    flex-shrink: 0;
    font-family: var(--font-mono);
    font-weight: 600;
    font-size: 11px;
  }

  .path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: 11.5px;
  }

  .stat {
    display: flex;
    gap: 6px;
    font-family: var(--font-mono);
    font-size: 11px;
  }

  .add {
    color: var(--green);
  }

  .del {
    color: var(--red);
  }
</style>
