<script lang="ts">
  import { keys } from "../ui/keys";
  import { draggable } from "../actions/draggable";
  import { tick } from "svelte";
  import { ide } from "../state/ide.svelte";

  let query = $state("");
  let selectedIdx = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();

  $effect(() => {
    if (ide.navOverlay) {
      selectedIdx = 0;
      if (ide.navOverlay.kind === "rename") {
        query = ide.navOverlay.initialName;
      } else if (ide.navOverlay.kind === "extract-fn" || ide.navOverlay.kind === "extract-var") {
        query = ide.navOverlay.suggestedName;
      } else if (ide.navOverlay.kind === "move-symbol") {
        query = ide.navOverlay.suggestedTarget;
      } else {
        query = "";
      }
      tick().then(() => {
        inputEl?.focus();
        inputEl?.select();
      });
    }
  });

  let filteredSymbols = $derived.by(() => {
    const ov = ide.navOverlay;
    if (!ov || ov.kind !== "outline") return [];
    const q = query.trim().toLowerCase();
    if (!q) return ov.symbols;
    return ov.symbols.filter(
      (s) => s.name.toLowerCase().includes(q) || s.kind.toLowerCase().includes(q),
    );
  });

  let filteredRefs = $derived.by(() => {
    const ov = ide.navOverlay;
    if (!ov || ov.kind !== "references") return [];
    const q = query.trim().toLowerCase();
    if (!q) return ov.refs;
    return ov.refs.filter(
      (r) => r.relPath.toLowerCase().includes(q) || r.preview.toLowerCase().includes(q),
    );
  });

  let filteredQuickFixes = $derived.by(() => {
    const ov = ide.navOverlay;
    if (!ov || ov.kind !== "quickfix") return [];
    const q = query.trim().toLowerCase();
    if (!q) return ov.actions;
    return ov.actions.filter(
      (a) => a.title.toLowerCase().includes(q) || a.kind.toLowerCase().includes(q),
    );
  });

  function submitGoToLine() {
    const tab = ide.activeTab;
    if (!tab) return;
    const raw = query.trim();
    const parts = raw.split(":");
    const ln = parseInt(parts[0], 10);
    const col = parts[1] ? parseInt(parts[1], 10) : 1;
    if (!Number.isFinite(ln) || ln < 1) return;
    ide.closeNavOverlay();
    void ide.openFileAt(tab.id, ln, Number.isFinite(col) && col > 0 ? col : 1);
  }

  function handleKeydown(e: KeyboardEvent) {
    const ov = ide.navOverlay;
    if (!ov) return;
    if (e.key === "Escape") {
      e.preventDefault();
      ide.closeNavOverlay();
      return;
    }

    if (ov.kind === "goto-line") {
      if (e.key === "Enter") {
        e.preventDefault();
        submitGoToLine();
      }
      return;
    }

    if (ov.kind === "rename") {
      if (e.key === "Enter") {
        e.preventDefault();
        if (query.trim()) void ide.executeRenameSymbol(query.trim());
      }
      return;
    }

    if (ov.kind === "extract-fn") {
      if (e.key === "Enter") {
        e.preventDefault();
        if (query.trim()) void ide.commitExtractFunction(query.trim());
      }
      return;
    }

    if (ov.kind === "extract-var") {
      if (e.key === "Enter") {
        e.preventDefault();
        if (query.trim()) void ide.commitExtractVariable(query.trim());
      }
      return;
    }

    if (ov.kind === "move-symbol") {
      if (e.key === "Enter") {
        e.preventDefault();
        if (query.trim()) void ide.commitMoveSymbol(query.trim());
      }
      return;
    }

    const listLen =
      ov.kind === "outline"
        ? filteredSymbols.length
        : ov.kind === "references"
          ? filteredRefs.length
          : filteredQuickFixes.length;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (listLen > 0) selectedIdx = (selectedIdx + 1) % listLen;
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (listLen > 0) selectedIdx = (selectedIdx - 1 + listLen) % listLen;
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (ov.kind === "outline") {
        const sym = filteredSymbols[selectedIdx];
        if (sym) {
          ide.closeNavOverlay();
          void ide.openFileAt(ov.filePath, sym.line, sym.col);
        }
      } else if (ov.kind === "references") {
        const ref = filteredRefs[selectedIdx];
        if (ref) {
          ide.closeNavOverlay();
          void ide.openFileAt(ref.filePath, ref.line, ref.col);
        }
      } else if (ov.kind === "quickfix") {
        const act = filteredQuickFixes[selectedIdx];
        if (act) void ide.applyCodeAction(act);
      }
    }
  }

  function kindShort(kind: string): string {
    switch (kind) {
      case "function":
        return "fn";
      case "method":
        return "m";
      case "class":
        return "C";
      case "type":
        return "T";
      case "section":
        return "#";
      default:
        return "s";
    }
  }
</script>

{#if ide.navOverlay}
  {@const ov = ide.navOverlay}
  <div class="backdrop" role="presentation" onclick={() => ide.closeNavOverlay()}>
    <div
      use:draggable
      class="modal"
      class:compact={ov.kind === "goto-line" ||
        ov.kind === "rename" ||
        ov.kind === "extract-fn" ||
        ov.kind === "extract-var" ||
        ov.kind === "move-symbol"}
      role="dialog"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={handleKeydown}
    >
      <div class="hdr">
        <span class="title">
          {#if ov.kind === "goto-line"}
            Go to Line / Column
          {:else if ov.kind === "outline"}
            File Structure — {ov.fileName}
          {:else if ov.kind === "references"}
            {ov.title || "Usages"} ({ov.refs.length})
          {:else if ov.kind === "quickfix"}
            Quick Fix &amp; Auto-Import (line {ov.line1})
          {:else if ov.kind === "extract-fn"}
            Extract Function / Method (lines {ov.startLine}–{ov.endLine})
          {:else if ov.kind === "extract-var"}
            Extract Variable (line {ov.line1})
          {:else if ov.kind === "move-symbol"}
            Move '{ov.symbolName}' to File
          {:else}
            Rename Symbol
          {/if}
        </span>
        <kbd>
          {#if ov.kind === "goto-line"}{keys("⌘L")}{:else if ov.kind === "outline"}{keys(
              "⌘F12",
            )}{:else if ov.kind === "references"}{keys(
              "⇧F12",
            )}{:else if ov.kind === "quickfix"}{keys("⌥↵")}{:else if ov.kind === "extract-fn"}{keys(
              "⌥⌘M",
            )}{:else if ov.kind === "extract-var"}{keys(
              "⌥⌘V",
            )}{:else if ov.kind === "move-symbol"}{keys("F6")}{:else}{keys("⇧F6")}{/if}
        </kbd>
      </div>

      <div class="input-row">
        <input
          bind:this={inputEl}
          bind:value={query}
          placeholder={ov.kind === "goto-line"
            ? "Line or line:column (e.g. 120 or 120:15)"
            : ov.kind === "outline"
              ? "Filter symbols..."
              : ov.kind === "references"
                ? "Filter usages by path or code..."
                : ov.kind === "quickfix"
                  ? "Filter quick fixes & imports..."
                  : ov.kind === "extract-fn"
                    ? "New function name..."
                    : ov.kind === "extract-var"
                      ? "New variable name..."
                      : ov.kind === "move-symbol"
                        ? "Target relative path (e.g. models/invoice.py)..."
                        : "New symbol name..."}
          autocomplete="off"
          spellcheck="false"
        />
        {#if ov.kind === "goto-line"}
          <button type="button" class="go-btn" onclick={submitGoToLine}>Go</button>
        {:else if ov.kind === "rename"}
          <button
            type="button"
            class="go-btn"
            disabled={!query.trim()}
            onclick={() => void ide.executeRenameSymbol(query.trim())}
          >
            Rename
          </button>
        {:else if ov.kind === "extract-fn"}
          <button
            type="button"
            class="go-btn"
            disabled={!query.trim()}
            onclick={() => void ide.commitExtractFunction(query.trim())}
          >
            Extract
          </button>
        {:else if ov.kind === "extract-var"}
          <button
            type="button"
            class="go-btn"
            disabled={!query.trim()}
            onclick={() => void ide.commitExtractVariable(query.trim())}
          >
            Extract
          </button>
        {:else if ov.kind === "move-symbol"}
          <button
            type="button"
            class="go-btn"
            disabled={!query.trim()}
            onclick={() => void ide.commitMoveSymbol(query.trim())}
          >
            Move
          </button>
        {/if}
      </div>

      {#if ov.kind === "outline"}
        <div class="list">
          {#if filteredSymbols.length === 0}
            <div class="empty">No symbols found in this file.</div>
          {:else}
            {#each filteredSymbols as sym, idx (sym.name + ":" + sym.line)}
              <button
                type="button"
                class="item"
                class:selected={idx === selectedIdx}
                onmouseenter={() => (selectedIdx = idx)}
                onclick={() => {
                  ide.closeNavOverlay();
                  void ide.openFileAt(ov.filePath, sym.line, sym.col);
                }}
              >
                <span class={`kbadge k-${sym.kind}`}>{kindShort(sym.kind)}</span>
                <span class="name">{sym.name}</span>
                {#if sym.detail}
                  <span class="detail">{sym.detail}</span>
                {/if}
                <span class="loc">:{sym.line}</span>
              </button>
            {/each}
          {/if}
        </div>
      {:else if ov.kind === "references"}
        <div class="list">
          {#if filteredRefs.length === 0}
            <div class="empty">No matching usages.</div>
          {:else}
            {#each filteredRefs as ref, idx (ref.filePath + ":" + ref.line + ":" + ref.col)}
              <button
                type="button"
                class="item ref-item"
                class:selected={idx === selectedIdx}
                onmouseenter={() => (selectedIdx = idx)}
                onclick={() => {
                  ide.closeNavOverlay();
                  void ide.openFileAt(ref.filePath, ref.line, ref.col);
                }}
              >
                <span class="ref-file">{ref.relPath}:{ref.line}</span>
                <span class="ref-prev">{ref.preview}</span>
              </button>
            {/each}
          {/if}
        </div>
      {:else if ov.kind === "quickfix"}
        <div class="list">
          {#if filteredQuickFixes.length === 0}
            <div class="empty">No matching quick fixes.</div>
          {:else}
            {#each filteredQuickFixes as act, idx (act.title + ":" + idx)}
              <button
                type="button"
                class="item"
                class:selected={idx === selectedIdx}
                onmouseenter={() => (selectedIdx = idx)}
                onclick={() => void ide.applyCodeAction(act)}
              >
                <span class="kbadge k-fix">{act.kind === "autoimport" ? "+" : "✦"}</span>
                <span class="name">{act.title}</span>
                <span class="loc">{act.source === "index" ? "auto-import" : act.kind}</span>
              </button>
            {/each}
          {/if}
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: var(--backdrop);
    display: flex;
    justify-content: center;
    align-items: flex-start;
    padding-top: 72px;
    z-index: 160;
  }

  .modal {
    width: min(580px, 90vw);
    background: var(--bg-panel);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 22px 56px var(--shadow-color);
    overflow: hidden;
  }

  .modal.compact {
    width: min(420px, 88vw);
  }

  .hdr {
    height: 28px;
    padding: 0 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-bar);
    border-bottom: 1px solid var(--border-subtle);
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .hdr kbd {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
  }

  .input-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 9px 12px;
    border-bottom: 1px solid var(--border-strong);
  }

  input {
    flex: 1;
    background: transparent;
    border: none;
    outline: none;
    font-family: var(--font-mono);
    font-size: 12.5px;
    color: var(--text-primary);
    -webkit-user-select: text;
    user-select: text;
  }

  .go-btn {
    height: 24px;
    padding: 0 11px;
    border-radius: 4px;
    background: var(--accent-fill);
    color: var(--on-accent);
    font-size: 11.5px;
    font-weight: 500;
  }

  .go-btn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .list {
    max-height: 360px;
    overflow-y: auto;
    padding: 5px;
  }

  .item {
    width: 100%;
    height: 27px;
    padding: 0 9px;
    border-radius: 4px;
    display: flex;
    align-items: center;
    gap: 8px;
    text-align: left;
  }

  .item.selected {
    background: color-mix(in srgb, var(--accent) 41%, var(--bg-editor));
  }

  .kbadge {
    width: 18px;
    height: 16px;
    border-radius: 3px;
    font-family: var(--font-mono);
    font-size: 10px;
    font-weight: 700;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .kbadge.k-function,
  .kbadge.k-method {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent-text);
  }

  .kbadge.k-class,
  .kbadge.k-type {
    background: color-mix(in srgb, var(--yellow) 18%, transparent);
    color: var(--yellow);
  }

  .name {
    font-family: var(--font-mono);
    font-size: 12px;
    color: var(--text-primary);
    white-space: nowrap;
  }

  .detail {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .loc {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  .ref-item {
    gap: 10px;
  }

  .ref-file {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--accent-text);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .ref-prev {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .empty {
    padding: 18px;
    text-align: center;
    font-size: 12px;
    color: var(--text-muted);
  }

  .k-fix {
    background: color-mix(in srgb, var(--yellow) 20%, transparent);
    color: var(--yellow);
  }
</style>
