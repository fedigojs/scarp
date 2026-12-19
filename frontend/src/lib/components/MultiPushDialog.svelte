<script lang="ts">
  // Push for a project whose sub-projects have their own repositories: every repository with
  // commits to push, each with a checkbox. Pushes the checked ones one after another; a
  // rejected one does not stop the rest.
  import Dialog from "../ui/Dialog.svelte";
  import { ide } from "../state/ide.svelte";

  let expanded = $state<Record<string, boolean>>({});

  let mp = $derived(ide.multiPush);
  let checked = $derived((mp?.items ?? []).filter((it) => it.checked && it.preview));
  let commitCount = $derived(checked.reduce((n, it) => n + (it.preview?.commits?.length ?? 0), 0));
  let loading = $derived((mp?.items ?? []).some((it) => !it.preview && !it.error));

  function push() {
    if (checked.length === 0 || ide.gitBusy) return;
    void ide.executeMultiPush();
  }
</script>

{#if mp}
  <Dialog
    title="Push Repositories"
    subtitle="Commits waiting in the repositories of this project"
    width={620}
    flush
    onclose={() => ide.closeMultiPush()}
    onsubmit={push}
  >
    <div class="list">
      {#each mp.items as it (it.root)}
        {@const p = it.preview}
        {@const open = expanded[it.root] ?? mp.items.length === 1}
        <div class="repo" class:off={!it.checked}>
          <div class="head">
            <input
              type="checkbox"
              checked={it.checked}
              disabled={!p}
              aria-label={`Push ${it.name}`}
              onchange={(e) => ide.setMultiPushChecked(it.root, e.currentTarget.checked)}
            />
            <button
              type="button"
              class="toggle"
              aria-expanded={open}
              onclick={() => (expanded = { ...expanded, [it.root]: !open })}
            >
              <span class="tw" class:open>▸</span>
              <span class="name">{it.name}</span>
              {#if p}
                <span class="route">
                  {p.branch} → {p.remote}/{p.targetBranch || p.branch}
                </span>
                {#if !p.hasUpstream}
                  <span
                    class="new"
                    title="This branch is not on the remote yet: the push creates it"
                  >
                    new
                  </span>
                {/if}
                <span class="count">↗{p.commits?.length ?? 0}</span>
              {:else if it.error}
                <span class="err">{it.error}</span>
              {:else}
                <span class="muted">Loading…</span>
              {/if}
            </button>
            {#if p}
              <button
                type="button"
                class="review"
                title="Open the full Push dialog for this repository (files, diffs, target branch, tags)"
                onclick={() => void ide.reviewMultiPushRepo(it.root)}
              >
                Details…
              </button>
            {/if}
          </div>
          {#if open && p}
            <div class="commits">
              {#each p.commits ?? [] as c (c.hash)}
                <div class="commit" title={`${c.hash}\n${c.author}, ${c.relDate}`}>
                  <span class="hash">{c.shortHash}</span>
                  <span class="subj">{c.subject}</span>
                  <span class="who">{c.author}</span>
                </div>
              {/each}
              {#if (p.commits?.length ?? 0) >= 100}
                <div class="muted more">Showing the first 100 commits.</div>
              {/if}
            </div>
          {/if}
        </div>
      {/each}
    </div>

    {#snippet footerStart()}
      <span class="summary">
        {#if loading}
          Reading repositories…
        {:else}
          {checked.length} of {mp.items.length}
          {mp.items.length === 1 ? "repository" : "repositories"}, {commitCount}
          {commitCount === 1 ? "commit" : "commits"}
        {/if}
      </span>
    {/snippet}
    {#snippet footer()}
      <button type="button" class="dlg-btn" onclick={() => ide.closeMultiPush()}>Cancel</button>
      <button
        type="button"
        class="dlg-btn primary"
        disabled={checked.length === 0 || ide.gitBusy}
        onclick={push}
      >
        Push
      </button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .list {
    max-height: min(60vh, 520px);
    overflow-y: auto;
    padding: 6px 0;
  }
  .repo {
    padding: 2px 12px;
  }
  .repo.off .toggle {
    opacity: 0.55;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 28px;
  }
  .toggle {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 3px 4px;
    border: none;
    border-radius: 5px;
    background: none;
    color: var(--text-primary);
    text-align: left;
    font-size: 12.5px;
    cursor: var(--cursor-action);
  }
  .toggle:hover {
    background: var(--bg-hover);
  }
  .tw {
    display: inline-block;
    width: 10px;
    font-size: 10px;
    color: var(--text-secondary);
    transition: transform 0.1s;
  }
  .tw.open {
    transform: rotate(90deg);
  }
  .name {
    font-weight: 600;
    flex-shrink: 0;
  }
  .route {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-secondary);
    font-family: var(--font-mono);
    font-size: 11.5px;
  }
  .new {
    font-size: 10.5px;
    padding: 0 5px;
    border-radius: 4px;
    color: var(--accent);
    border: 1px solid color-mix(in srgb, var(--accent) 50%, transparent);
    flex-shrink: 0;
  }
  .count {
    margin-left: auto;
    color: var(--green);
    font-family: var(--font-mono);
    font-size: 11.5px;
    flex-shrink: 0;
  }
  .err {
    color: var(--red);
    font-size: 11.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .muted {
    color: var(--text-secondary);
    font-size: 11.5px;
  }
  .review {
    flex-shrink: 0;
    padding: 2px 8px;
    border: 1px solid var(--border-subtle);
    border-radius: 5px;
    background: none;
    color: var(--text-secondary);
    font-size: 11.5px;
    cursor: var(--cursor-action);
  }
  .review:hover {
    color: var(--text-primary);
    background: var(--bg-hover);
  }
  .commits {
    margin: 2px 0 6px 44px;
    border-left: 1px solid var(--border-subtle);
  }
  .commit {
    display: flex;
    gap: 10px;
    align-items: baseline;
    padding: 2px 8px;
    font-size: 12px;
  }
  .hash {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    flex-shrink: 0;
  }
  .subj {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .who {
    color: var(--text-secondary);
    font-size: 11px;
    flex-shrink: 0;
  }
  .more {
    padding: 2px 8px;
  }
  .summary {
    font-size: 12px;
    color: var(--text-secondary);
  }
</style>
