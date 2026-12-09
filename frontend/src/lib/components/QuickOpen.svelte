<script lang="ts">
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";
  import { getFileBadgeColor } from "../editor/languages";
  import type { QuickOpenEntry } from "../../../bindings/scarp/internal/workspace/models";

  let query = $state("");
  let selectedIdx = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();

  function fuzzyScore(text: string, pattern: string): number {
    if (!pattern) return 1;
    const t = text.toLowerCase();
    const p = pattern.toLowerCase();

    const exactIdx = t.indexOf(p);
    if (exactIdx !== -1) {
      // Strong preference for exact substring matches, especially near filename start.
      return 1000 - exactIdx;
    }

    // Subsequence match
    let ti = 0;
    let score = 0;
    let streak = 0;
    for (let pi = 0; pi < p.length; pi++) {
      const ch = p[pi];
      let found = false;
      while (ti < t.length) {
        if (t[ti] === ch) {
          streak++;
          score += 10 + streak * 5;
          ti++;
          found = true;
          break;
        }
        streak = 0;
        ti++;
      }
      if (!found) return -1;
    }
    return score;
  }

  let filtered = $derived.by<QuickOpenEntry[]>(() => {
    const q = query.trim();
    if (!q) return ide.quickOpenFiles.slice(0, 60);

    const scored: { entry: QuickOpenEntry; score: number }[] = [];
    for (const entry of ide.quickOpenFiles) {
      const nameScore = fuzzyScore(entry.name, q);
      const pathScore = fuzzyScore(entry.relPath, q);
      const best = Math.max(nameScore > 0 ? nameScore + 200 : -1, pathScore);
      if (best > 0) {
        scored.push({ entry, score: best });
      }
    }
    scored.sort((a, b) => b.score - a.score);
    return scored.slice(0, 60).map((s) => s.entry);
  });

  $effect(() => {
    if (ide.quickOpenVisible) {
      query = "";
      selectedIdx = 0;
      tick().then(() => inputEl?.focus());
    }
  });

  $effect(() => {
    // Keep selection within filtered bounds.
    if (selectedIdx >= filtered.length) {
      selectedIdx = Math.max(0, filtered.length - 1);
    }
  });

  function choose(entry: QuickOpenEntry | undefined) {
    if (!entry) return;
    ide.closeQuickOpen();
    void ide.openFile(entry.path);
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      ide.closeQuickOpen();
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      if (filtered.length > 0) {
        selectedIdx = (selectedIdx + 1) % filtered.length;
      }
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (filtered.length > 0) {
        selectedIdx = (selectedIdx - 1 + filtered.length) % filtered.length;
      }
    } else if (e.key === "Enter") {
      e.preventDefault();
      choose(filtered[selectedIdx]);
    }
  }
</script>

{#if ide.quickOpenVisible}
  <div
    class="backdrop"
    role="presentation"
    onclick={() => ide.closeQuickOpen()}
  >
    <div
      class="modal"
      role="dialog"
      aria-label="Quick Open"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={onKeydown}
    >
      <div class="input-row">
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.6">
          <circle cx="7" cy="7" r="4.5" />
          <path d="m10.5 10.5 3.2 3.2" stroke-linecap="round" />
        </svg>
        <input
          bind:this={inputEl}
          bind:value={query}
          type="text"
          placeholder="Jump to file by name or path..."
          autocomplete="off"
          spellcheck="false"
        />
        <span class="count">{filtered.length}</span>
      </div>

      <div class="results">
        {#if ide.quickOpenLoading}
          <div class="empty">Indexing workspace files...</div>
        {:else if filtered.length === 0}
          <div class="empty">No matching files found.</div>
        {:else}
          {#each filtered as entry, idx (entry.path)}
            <button
              class="item"
              class:selected={idx === selectedIdx}
              onmouseenter={() => (selectedIdx = idx)}
              onclick={() => choose(entry)}
            >
              <span class="dot" style:background={getFileBadgeColor(entry.name)}></span>
              <span class="name">{entry.name}</span>
              <span class="path">{entry.relPath}</span>
            </button>
          {/each}
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 6, 10, 0.55);
    display: flex;
    justify-content: center;
    align-items: flex-start;
    padding-top: 64px;
    z-index: 100;
  }

  .modal {
    width: min(580px, 90vw);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 10px;
    box-shadow: 0 24px 60px rgba(0, 0, 0, 0.6);
    overflow: hidden;
  }

  .input-row {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 11px 14px;
    border-bottom: 1px solid var(--border-subtle);
    color: var(--text-muted);
  }

  input {
    flex: 1;
    background: transparent;
    border: none;
    outline: none;
    font-size: 13.5px;
    color: var(--text-primary);
  }

  .count {
    font-size: 11px;
    font-family: var(--font-mono);
    color: var(--text-muted);
  }

  .results {
    max-height: 360px;
    overflow-y: auto;
    padding: 6px;
  }

  .item {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 10px;
    border-radius: 6px;
    text-align: left;
  }

  .item.selected {
    background: var(--bg-active);
  }

  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex-shrink: 0;
  }

  .name {
    color: var(--text-primary);
    font-size: 12.5px;
    font-weight: 500;
    flex-shrink: 0;
  }

  .path {
    color: var(--text-muted);
    font-size: 11.5px;
    font-family: var(--font-mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    margin-left: auto;
  }

  .empty {
    padding: 20px;
    text-align: center;
    color: var(--text-muted);
    font-size: 12.5px;
  }
</style>
