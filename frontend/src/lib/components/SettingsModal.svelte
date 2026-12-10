<script lang="ts">
  import { ide } from "../state/ide.svelte";

  type Section = "editor" | "git" | "interface" | "terminal";

  let activeSection = $state<Section>("git");

  const FONT_PRESETS = [
    { label: "JetBrains Mono", value: "JetBrains Mono, SF Mono, Menlo, monospace" },
    { label: "SF Mono", value: "SF Mono, Menlo, Monaco, monospace" },
    { label: "Menlo", value: "Menlo, Monaco, monospace" },
    { label: "Fira Code", value: "Fira Code, JetBrains Mono, monospace" },
  ];

  const LSP_INFO = [
    { lang: "go", name: "Go (gopls)", install: "go install golang.org/x/tools/gopls@latest" },
    { lang: "typescript", name: "TypeScript / JS", install: "npm i -g typescript typescript-language-server" },
    { lang: "python", name: "Python (pyright)", install: "npm i -g pyright" },
    { lang: "rust", name: "Rust (rust-analyzer)", install: "rustup component add rust-analyzer" },
    { lang: "svelte", name: "Svelte", install: "npm i -g svelte-language-server" },
  ];

  let s = $derived(ide.settings);
  let lspMap = $derived(ide.activeProject?.lspStatuses ?? {});

  function copyCmd(cmd: string) {
    navigator.clipboard?.writeText(cmd).then(() => ide.notify("Copied install command"));
  }
</script>

{#if ide.settingsOpen}
  <div
    class="backdrop"
    role="presentation"
    onclick={() => ide.closeSettings()}
  >
    <div
      class="modal"
      role="dialog"
      aria-label="Settings"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") ide.closeSettings();
      }}
    >
      <div class="header">
        <div class="hdr-spacer"></div>
        <h3>Settings</h3>
        <button type="button" class="close" title="Close (Esc)" onclick={() => ide.closeSettings()}>
          ×
        </button>
      </div>

      <div class="body">
        <nav class="nav" aria-label="Settings sections">
          <button
            type="button"
            class="nav-item"
            class:active={activeSection === "git"}
            onclick={() => (activeSection = "git")}
          >
            Git &amp; Version Control
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={activeSection === "editor"}
            onclick={() => (activeSection = "editor")}
          >
            Editor
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={activeSection === "interface"}
            onclick={() => (activeSection = "interface")}
          >
            Files &amp; Interface
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={activeSection === "terminal"}
            onclick={() => (activeSection = "terminal")}
          >
            Terminal &amp; LSP
          </button>
        </nav>

        <div class="content">
          {#if activeSection === "git"}
            <div class="sec-title">Git &amp; Version Control</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Update Project Strategy</div>
                <div class="r-desc">Default strategy used by <code>⌘T</code>, Update button, and branch Update.</div>
              </div>
              <select
                class="ctrl-select"
                value={s.gitUpdateStrategy}
                onchange={(e) =>
                  void ide.saveSettings({
                    gitUpdateStrategy: (e.currentTarget as HTMLSelectElement).value,
                  })}
              >
                <option value="rebase">Rebase (Recommended)</option>
                <option value="merge">Merge</option>
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Auto-stash on Rebase / Update</div>
                <div class="r-desc">Automatically stash &amp; re-apply local uncommitted changes (<code>--autostash</code>).</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.gitAutoStash}
                onchange={(e) =>
                  void ide.saveSettings({
                    gitAutoStash: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Background Auto-Fetch</div>
                <div class="r-desc">Periodically run <code>git fetch --all --prune</code> so incoming commits stay up to date.</div>
              </div>
              <select
                class="ctrl-select"
                value={String(s.gitAutoFetchMinutes)}
                onchange={(e) =>
                  void ide.saveSettings({
                    gitAutoFetchMinutes: Number((e.currentTarget as HTMLSelectElement).value),
                  })}
              >
                <option value="0">Off (Manual)</option>
                <option value="2">Every 2 minutes</option>
                <option value="5">Every 5 minutes</option>
                <option value="10">Every 10 minutes</option>
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Git Log Commit Limit</div>
                <div class="r-desc">Maximum number of commits loaded in the Git Log graph.</div>
              </div>
              <select
                class="ctrl-select"
                value={String(s.gitLogLimit)}
                onchange={(e) =>
                  void ide.saveSettings({
                    gitLogLimit: Number((e.currentTarget as HTMLSelectElement).value),
                  })}
              >
                <option value="100">100 commits</option>
                <option value="200">200 commits</option>
                <option value="500">500 commits</option>
                <option value="1000">1000 commits</option>
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Inline Git Blame (Annotate) by Default</div>
                <div class="r-desc">Show per-line Git author &amp; commit hash gutter when opening projects.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.gitBlameByDefault}
                onchange={(e) =>
                  void ide.saveSettings({
                    gitBlameByDefault: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>
          {:else if activeSection === "editor"}
            <div class="sec-title">Editor</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Font Family</div>
                <div class="r-desc">Monospace font used in code editors and diffs.</div>
              </div>
              <select
                class="ctrl-select wide"
                value={s.editorFontFamily}
                onchange={(e) =>
                  void ide.saveSettings({
                    editorFontFamily: (e.currentTarget as HTMLSelectElement).value,
                  })}
              >
                {#each FONT_PRESETS as fp}
                  <option value={fp.value}>{fp.label}</option>
                {/each}
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Font Size</div>
                <div class="r-desc">Editor code font size in pixels (10–24).</div>
              </div>
              <div class="num-wrap">
                <input
                  type="number"
                  class="ctrl-num"
                  min="10"
                  max="24"
                  value={s.editorFontSize}
                  onchange={(e) =>
                    void ide.saveSettings({
                      editorFontSize: Number((e.currentTarget as HTMLInputElement).value),
                    })}
                />
                <span class="unit">px</span>
              </div>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Line Height</div>
                <div class="r-desc">Vertical spacing between lines of code in the editor.</div>
              </div>
              <select
                class="ctrl-select"
                value={String(s.editorLineHeight || 1.5)}
                onchange={(e) =>
                  void ide.saveSettings({
                    editorLineHeight: Number((e.currentTarget as HTMLSelectElement).value),
                  })}
              >
                <option value="1.3">1.3 (Compact)</option>
                <option value="1.45">1.45</option>
                <option value="1.5">1.5 (Default)</option>
                <option value="1.65">1.65 (Relaxed)</option>
                <option value="1.8">1.8 (Spacious)</option>
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Tab Size</div>
                <div class="r-desc">Number of spaces per indentation level.</div>
              </div>
              <select
                class="ctrl-select"
                value={String(s.tabSize)}
                onchange={(e) =>
                  void ide.saveSettings({
                    tabSize: Number((e.currentTarget as HTMLSelectElement).value),
                  })}
              >
                <option value="2">2 spaces</option>
                <option value="4">4 spaces</option>
                <option value="8">8 spaces</option>
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Insert Spaces on Tab</div>
                <div class="r-desc">Insert spaces instead of literal tab characters.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.insertSpaces}
                onchange={(e) =>
                  void ide.saveSettings({
                    insertSpaces: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Word Wrap</div>
                <div class="r-desc">Soft-wrap long lines to fit inside the editor width.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.wordWrap}
                onchange={(e) =>
                  void ide.saveSettings({
                    wordWrap: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Show Line Numbers</div>
                <div class="r-desc">Display line numbers in the editor gutter.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.showLineNumbers}
                onchange={(e) =>
                  void ide.saveSettings({
                    showLineNumbers: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Highlight Active Line</div>
                <div class="r-desc">Subtly highlight the line where the cursor is currently located.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.highlightActiveLine}
                onchange={(e) =>
                  void ide.saveSettings({
                    highlightActiveLine: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Auto-close Brackets &amp; Quotes</div>
                <div class="r-desc">Automatically insert matching closing brackets and quotes while typing.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.autoCloseBrackets}
                onchange={(e) =>
                  void ide.saveSettings({
                    autoCloseBrackets: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Trim Trailing Whitespace on Save</div>
                <div class="r-desc">Strip trailing spaces and tabs from every line on explicit Save (⌘S).</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.trimTrailingWhitespace}
                onchange={(e) =>
                  void ide.saveSettings({
                    trimTrailingWhitespace: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Ensure Final Newline on Save</div>
                <div class="r-desc">End every saved file with a newline character (prevents Git EOF warnings).</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.ensureFinalNewline}
                onchange={(e) =>
                  void ide.saveSettings({
                    ensureFinalNewline: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="sub-hdr">Autosave (PyCharm-style)</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Save files on focus change (app switch, minimize, tabs &amp; projects)</div>
                <div class="r-desc">Uses native macOS app/window focus events — silently saves dirty files without losing cursor or focus.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.autoSaveOnFocusChange}
                onchange={(e) =>
                  void ide.saveSettings({
                    autoSaveOnFocusChange: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Save files before Git operations</div>
                <div class="r-desc">Automatically flush modified files to disk before Commit, Stage, Stash, Rebase, or Update.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.autoSaveBeforeGit}
                onchange={(e) =>
                  void ide.saveSettings({
                    autoSaveBeforeGit: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Save files when idle</div>
                <div class="r-desc">Silently saves modified files after typing pauses (records Local History automatically).</div>
              </div>
              <div class="num-wrap">
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.autoSaveOnIdle}
                  onchange={(e) =>
                    void ide.saveSettings({
                      autoSaveOnIdle: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
                <select
                  class="ctrl-select"
                  disabled={!s.autoSaveOnIdle}
                  value={String(s.autoSaveIdleSeconds)}
                  onchange={(e) =>
                    void ide.saveSettings({
                      autoSaveIdleSeconds: Number((e.currentTarget as HTMLSelectElement).value),
                    })}
                >
                  <option value="1">after 1 sec</option>
                  <option value="2">after 2 sec</option>
                  <option value="5">after 5 sec</option>
                  <option value="10">after 10 sec</option>
                  <option value="15">after 15 sec</option>
                </select>
              </div>
            </div>
          {:else if activeSection === "interface"}
            <div class="sec-title">Files &amp; Interface</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Show Hidden Files (dotfiles)</div>
                <div class="r-desc">Display files and directories starting with <code>.</code> in the Project tree.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.showHiddenFiles}
                onchange={(e) =>
                  void ide.saveSettings({
                    showHiddenFiles: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Show File Tabs in Multiple Rows</div>
                <div class="r-desc">Wrap open editor tabs onto multiple rows so all open files stay visible at once.</div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.multiRowTabs}
                onchange={(e) =>
                  void ide.saveSettings({
                    multiRowTabs: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">UI Scale</div>
                <div class="r-desc">Adjust interface sizing (shortcuts: ⌘+, ⌘-, ⌘0).</div>
              </div>
              <select
                class="ctrl-select"
                value={String(s.uiScale || 100)}
                onchange={(e) =>
                  void ide.saveSettings({
                    uiScale: Number((e.currentTarget as HTMLSelectElement).value),
                  })}
              >
                <option value="90">90% (Compact)</option>
                <option value="95">95%</option>
                <option value="100">100% (Default)</option>
                <option value="105">105%</option>
                <option value="110">110% (Large)</option>
                <option value="115">115%</option>
                <option value="120">120%</option>
                <option value="125">125%</option>
              </select>
            </div>

            <div class="info-box">
              <div class="ib-hdr">Key Shortcuts</div>
              <div class="kv"><span>Go to Declaration / Usages</span><kbd>⌘Click / ⌘B</kbd></div>
              <div class="kv"><span>Navigate Back / Forward</span><kbd>⌘[ / ⌘]</kbd></div>
              <div class="kv"><span>File Structure (Outline)</span><kbd>⌘F12</kbd></div>
              <div class="kv"><span>Search Everywhere</span><kbd>Double ⇧</kbd></div>
              <div class="kv"><span>Quick Open File</span><kbd>⌘P</kbd></div>
              <div class="kv"><span>Search in Project</span><kbd>⇧⌘F</kbd></div>
              <div class="kv"><span>Project View</span><kbd>⌘1</kbd></div>
              <div class="kv"><span>Commit Panel</span><kbd>⌘K</kbd></div>
              <div class="kv"><span>Push Commits</span><kbd>⇧⌘K</kbd></div>
              <div class="kv"><span>Update Project</span><kbd>⌘T</kbd></div>
              <div class="kv"><span>Git Log</span><kbd>⌘9</kbd></div>
              <div class="kv"><span>Terminal</span><kbd>⌘`</kbd></div>
              <div class="kv"><span>Zoom In / Out / Reset</span><kbd>⌘+ / ⌘- / ⌘0</kbd></div>
              <div class="kv"><span>Settings</span><kbd>⌘,</kbd></div>
            </div>
          {:else if activeSection === "terminal"}
            <div class="sec-title">Terminal &amp; Language Servers (LSP)</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Terminal Font Size</div>
                <div class="r-desc">Font size for the integrated PTY terminal (10–22 px).</div>
              </div>
              <div class="num-wrap">
                <input
                  type="number"
                  class="ctrl-num"
                  min="10"
                  max="22"
                  value={s.terminalFontSize}
                  onchange={(e) =>
                    void ide.saveSettings({
                      terminalFontSize: Number((e.currentTarget as HTMLInputElement).value),
                    })}
                />
                <span class="unit">px</span>
              </div>
            </div>

            <div class="sub-hdr">Language Servers (Code Intelligence)</div>
            <div class="lsp-list">
              {#each LSP_INFO as item}
                {@const st = lspMap[item.lang]}
                <div class="lsp-row">
                  <div class="lsp-main">
                    <span class="lsp-name">{item.name}</span>
                    <span
                      class="lsp-state"
                      class:ok={st?.running}
                      class:err={st ? !st.installed || !!st.error : false}
                    >
                      {st
                        ? st.running
                          ? "running"
                          : !st.installed
                            ? "not installed"
                            : st.error || "stopped"
                        : "idle (starts when file opens)"}
                    </span>
                  </div>
                  <div class="lsp-cmd-row">
                    <code>{item.install}</code>
                    <button type="button" class="copy-btn" onclick={() => copyCmd(item.install)}>
                      Copy
                    </button>
                  </div>
                </div>
              {/each}
            </div>
          {/if}
        </div>
      </div>

      <div class="footer">
        <button type="button" class="btn" onclick={() => void ide.resetSettings()}>
          Reset to Defaults
        </button>
        <button type="button" class="btn primary" onclick={() => ide.closeSettings()}>
          Done
        </button>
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
    z-index: 165;
  }

  .modal {
    width: min(740px, 90vw);
    height: min(520px, 80vh);
    display: flex;
    flex-direction: column;
    background: #1e2025;
    border: 1px solid #353b48;
    border-radius: 8px;
    box-shadow: 0 26px 70px rgba(0, 0, 0, 0.78);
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

  .body {
    flex: 1;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }

  .nav {
    width: 185px;
    flex-shrink: 0;
    padding: 8px 6px;
    background: #1a1c21;
    border-right: 1px solid #2b2f3a;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .nav-item {
    width: 100%;
    height: 28px;
    padding: 0 10px;
    border-radius: 4px;
    text-align: left;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .nav-item:hover {
    background: rgba(255, 255, 255, 0.05);
    color: var(--text-primary);
  }

  .nav-item.active {
    background: #2e436e;
    color: #ffffff;
    font-weight: 500;
  }

  .content {
    flex: 1;
    min-width: 0;
    overflow-y: auto;
    padding: 14px 18px;
    display: flex;
    flex-direction: column;
    gap: 10px;
    background: #1d2026;
  }

  .sec-title {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--text-primary);
    padding-bottom: 6px;
    border-bottom: 1px solid #2c313d;
    margin-bottom: 2px;
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 5px 0;
  }

  .r-info {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .r-lbl {
    font-size: 12px;
    color: var(--text-primary);
  }

  .r-desc {
    font-size: 11px;
    color: var(--text-muted);
  }

  .r-desc code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-secondary);
  }

  .ctrl-select {
    height: 26px;
    min-width: 155px;
    padding: 0 8px;
    border-radius: 4px;
    background: #14161b;
    border: 1px solid #394050;
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
    flex-shrink: 0;
  }

  .ctrl-select.wide {
    min-width: 185px;
  }

  .ctrl-check {
    width: 15px;
    height: 15px;
    accent-color: #366bd6;
    flex-shrink: 0;
    cursor: pointer;
  }

  .num-wrap {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
  }

  .ctrl-num {
    width: 64px;
    height: 26px;
    padding: 0 7px;
    border-radius: 4px;
    background: #14161b;
    border: 1px solid #394050;
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 12px;
    outline: none;
  }

  .unit {
    font-size: 11px;
    color: var(--text-muted);
  }

  .info-box {
    margin-top: 8px;
    padding: 10px 12px;
    border-radius: 5px;
    background: #16181d;
    border: 1px solid #2a2f3a;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .ib-hdr {
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
    margin-bottom: 2px;
  }

  .kv {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .kv kbd {
    font-family: var(--font-mono);
    font-size: 10.5px;
    padding: 1px 6px;
    border-radius: 3px;
    background: #232731;
    border: 1px solid #363c4b;
    color: var(--text-primary);
  }

  .sub-hdr {
    margin-top: 6px;
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-muted);
  }

  .lsp-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .lsp-row {
    padding: 7px 10px;
    border-radius: 4px;
    background: #16181d;
    border: 1px solid #292e39;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .lsp-main {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 12px;
  }

  .lsp-name {
    color: var(--text-primary);
    font-weight: 500;
  }

  .lsp-state {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .lsp-state.ok {
    color: var(--green);
  }

  .lsp-state.err {
    color: var(--dirty);
  }

  .lsp-cmd-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .lsp-cmd-row code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: #82aaff;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .copy-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 10.5px;
    background: #252a34;
    border: 1px solid #394050;
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .copy-btn:hover {
    background: #323846;
    color: var(--text-primary);
  }

  .footer {
    height: 44px;
    padding: 0 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: #23262d;
    border-top: 1px solid #303540;
    flex-shrink: 0;
  }

  .btn {
    height: 27px;
    padding: 0 13px;
    border-radius: 4px;
    font-size: 12px;
    background: #2b2f38;
    border: 1px solid #3e4554;
    color: var(--text-primary);
  }

  .btn:hover {
    background: #343945;
  }

  .btn.primary {
    background: #366bd6;
    border-color: transparent;
    color: #ffffff;
    font-weight: 500;
  }

  .btn.primary:hover {
    background: #4278e6;
  }
</style>
