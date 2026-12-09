<script lang="ts">
  import { ide } from "../state/ide.svelte";

  interface Props {
    hasWorkspace: boolean;
  }

  let { hasWorkspace }: Props = $props();
</script>

<div class="welcome">
  <div class="card">
    <div class="logo-row">
      <span class="glyph">◆</span>
      <h1>scarp</h1>
    </div>

    {#if !hasWorkspace}
      <p class="tagline">Fast Go + Svelte code editor built around JetBrains-grade Git.</p>

      <div class="actions">
        <button type="button" class="btn primary" onclick={() => ide.openFolderDialog()}>
          Open Project...
          <kbd>⌘O</kbd>
        </button>

        {#if ide.defaultFolder}
          <button type="button" class="btn secondary" onclick={() => ide.openFolder(ide.defaultFolder)}>
            Open Current Directory
            <span class="sub">{ide.defaultFolder.split("/").slice(-2).join("/")}</span>
          </button>
        {/if}
      </div>

      {#if ide.recentProjects.length > 0}
        <div class="recent">
          <div class="recent-label">Recent Projects</div>
          {#each ide.recentProjects.slice(0, 5) as proj (proj.root)}
            <button type="button" class="recent-row" onclick={() => ide.openFolder(proj.root)}>
              <span class="r-name">{proj.name}</span>
              <span class="r-path">{proj.root}</span>
            </button>
          {/each}
        </div>
      {/if}
    {:else}
      <p class="tagline">
        Project <strong>{ide.workspace?.name}</strong> is open. Pick a file from the sidebar or jump straight in.
      </p>
    {/if}

    <div class="shortcuts">
      <div class="row"><span>Quick Open File</span><kbd>⌘P</kbd></div>
      <div class="row"><span>Open Project Tab</span><kbd>⌘O</kbd></div>
      <div class="row"><span>Switch Project</span><kbd>⇧⌘[ / ]</kbd></div>
      <div class="row"><span>Save File</span><kbd>⌘S</kbd></div>
      <div class="row"><span>Toggle Sidebar</span><kbd>⌘B</kbd></div>
      <div class="row"><span>Toggle Bottom Panel</span><kbd>⌘J</kbd></div>
    </div>
  </div>
</div>

<style>
  .welcome {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--bg-editor);
    padding: 32px;
  }

  .card {
    width: 100%;
    max-width: 440px;
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    gap: 18px;
  }

  .logo-row {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .glyph {
    font-size: 24px;
    color: var(--accent);
  }

  h1 {
    margin: 0;
    font-size: 28px;
    font-weight: 600;
    letter-spacing: -0.02em;
    color: var(--text-primary);
  }

  .tagline {
    margin: 0;
    color: var(--text-secondary);
    font-size: 13px;
    line-height: 1.5;
  }

  .tagline strong {
    color: var(--text-primary);
  }

  .actions {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .btn {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 14px;
    border-radius: 8px;
    font-size: 13px;
    font-weight: 500;
    transition: background 0.14s, border-color 0.14s;
  }

  .btn.primary {
    background: var(--accent);
    color: #111216;
  }

  .btn.primary:hover {
    background: #eb9d52;
  }

  .btn.primary kbd {
    background: rgba(17, 18, 22, 0.18);
    color: #111216;
    border: none;
  }

  .btn.secondary {
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-primary);
  }

  .btn.secondary:hover {
    background: var(--bg-hover);
    border-color: var(--border-strong);
  }

  .sub {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
  }

  .recent {
    width: 100%;
    text-align: left;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .recent-label {
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    margin-bottom: 2px;
  }

  .recent-row {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 6px 10px;
    border-radius: 6px;
    background: var(--bg-surface);
    border: 1px solid var(--border-subtle);
  }

  .recent-row:hover {
    background: var(--bg-hover);
    border-color: var(--border-strong);
  }

  .r-name {
    font-size: 12.5px;
    font-weight: 500;
    color: var(--text-primary);
    flex-shrink: 0;
  }

  .r-path {
    font-size: 11px;
    font-family: var(--font-mono);
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .shortcuts {
    width: 100%;
    margin-top: 6px;
    padding-top: 16px;
    border-top: 1px solid var(--border-subtle);
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px 18px;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 12px;
    color: var(--text-muted);
  }

  kbd {
    font-family: var(--font-ui);
    font-size: 11px;
    padding: 2px 6px;
    border-radius: 4px;
    background: var(--bg-elevated);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }
</style>
