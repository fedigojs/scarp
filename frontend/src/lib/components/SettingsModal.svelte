<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import ScarpLogo from "./ScarpLogo.svelte";
  import AppearanceSettings from "./AppearanceSettings.svelte";

  type Section =
    "appearance" | "editor" | "git" | "interface" | "terminal" | "tools" | "privacy" | "usage";

  let livePoll = $state(true);
  let confirmClearKey = $state<string | null>(null);

  $effect(() => {
    if (!ide.settingsOpen) return;
    if (ide.settingsSection === "tools") {
      void ide.refreshTools();
      return;
    }
    if (ide.settingsSection !== "usage") return;
    void ide.refreshResourceUsage();
    if (!livePoll) return;
    const timer = setInterval(() => {
      void ide.refreshResourceUsage(true);
    }, 3000);
    return () => clearInterval(timer);
  });

  function formatBytes(bytes: number): string {
    if (!bytes || bytes <= 0) return "0 B";
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  }

  function pct(part: number, total: number): number {
    if (!total || total <= 0 || !part || part <= 0) return 0;
    return Math.min(100, Math.max(1.5, (part / total) * 100));
  }

  function confirmAction(key: string, fn: () => void) {
    if (confirmClearKey === key) {
      confirmClearKey = null;
      fn();
    } else {
      confirmClearKey = key;
    }
  }

  function setSection(sec: Section) {
    ide.settingsSection = sec;
  }

  const FONT_PRESETS = [
    { label: "SF Mono", value: "SF Mono, Menlo, Monaco, Consolas, monospace" },
    { label: "Menlo", value: "Menlo, Monaco, Consolas, monospace" },
    { label: "Fira Code", value: "Fira Code, SF Mono, Menlo, monospace" },
    { label: "System Monospace", value: "ui-monospace, SF Mono, Menlo, monospace" },
  ];

  const TERMINAL_FONT_PRESETS = [
    { label: "SF Mono", value: "SF Mono, Menlo, Monaco, monospace" },
    { label: "Menlo", value: "Menlo, Monaco, monospace" },
    { label: "JetBrains Mono", value: "JetBrains Mono, SF Mono, Menlo, monospace" },
    { label: "Fira Code", value: "Fira Code, SF Mono, Menlo, monospace" },
    { label: "MesloLGS Nerd Font", value: "MesloLGS NF, MesloLGS Nerd Font, Menlo, monospace" },
    { label: "Hack Nerd Font", value: "Hack Nerd Font, Hack, Menlo, monospace" },
  ];

  let s = $derived(ide.settings);
  let lspMap = $derived(ide.activeProject?.lspStatuses ?? {});
  let lspTools = $derived(ide.toolsList.filter((t) => t.category === "lsp"));
  let formatterTools = $derived(ide.toolsList.filter((t) => t.category === "formatter"));
  let debuggerTools = $derived(ide.toolsList.filter((t) => t.category === "debugger"));
  let totalManagedToolsBytes = $derived(
    ide.toolsList.reduce((acc, t) => acc + (t.source === "managed" ? t.sizeBytes || 0 : 0), 0),
  );
  let installedToolsCount = $derived(ide.toolsList.filter((t) => t.installed).length);

  function isToolRunningInActiveProject(languages: string[] | null | undefined): boolean {
    if (!languages) return false;
    for (const lang of languages) {
      if (lspMap[lang]?.running) return true;
    }
    return false;
  }
</script>

{#if ide.settingsOpen}
  <div class="backdrop" role="presentation" onclick={() => ide.closeSettings()}>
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
        <div class="hdr-brand">
          <ScarpLogo size={15} />
          <span>Scarp</span>
        </div>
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
            class:active={ide.settingsSection === "git"}
            onclick={() => setSection("git")}
          >
            Git &amp; Version Control
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "appearance"}
            onclick={() => setSection("appearance")}
          >
            Appearance
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "editor"}
            onclick={() => setSection("editor")}
          >
            Editor
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "interface"}
            onclick={() => setSection("interface")}
          >
            Files &amp; General
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "terminal"}
            onclick={() => setSection("terminal")}
          >
            Terminal
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "tools"}
            onclick={() => setSection("tools")}
          >
            Languages &amp; Tools
          </button>
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "privacy"}
            onclick={() => setSection("privacy")}
          >
            Privacy &amp; Security
          </button>
          <div class="nav-sep"></div>
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "usage"}
            onclick={() => setSection("usage")}
          >
            Memory &amp; Storage
          </button>
        </nav>

        <div class="content">
          {#if ide.settingsSection === "appearance"}
            <AppearanceSettings />
          {:else if ide.settingsSection === "git"}
            <div class="sec-title">Git &amp; Version Control</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Update Project Strategy</div>
                <div class="r-desc">
                  Default strategy used by <code>⌘T</code>, Update button, and branch Update.
                </div>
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
                <div class="r-desc">
                  Automatically stash &amp; re-apply local uncommitted changes (<code>
                    --autostash
                  </code>).
                </div>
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
                <div class="r-desc">
                  Periodically run <code>git fetch --all --prune</code> so incoming commits stay up to
                  date.
                </div>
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
                <div class="r-desc">
                  Show per-line Git author &amp; commit hash gutter when opening projects.
                </div>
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
          {:else if ide.settingsSection === "editor"}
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
                <div class="r-lbl">Keymap</div>
                <div class="r-desc">
                  Vim mode adds modal editing (normal / insert / visual) with :w, dd, ciw and
                  friends.
                </div>
              </div>
              <select
                class="ctrl-select"
                value={s.editorKeymap || "default"}
                onchange={(e) =>
                  void ide.saveSettings({
                    editorKeymap: (e.currentTarget as HTMLSelectElement).value,
                  })}
              >
                <option value="default">Default</option>
                <option value="vim">Vim</option>
              </select>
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
                <div class="r-desc">
                  Subtly highlight the line where the cursor is currently located.
                </div>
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
                <div class="r-desc">
                  Automatically insert matching closing brackets and quotes while typing.
                </div>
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
                <div class="r-desc">
                  Strip trailing spaces and tabs from every line on explicit Save (⌘S).
                </div>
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
                <div class="r-desc">
                  End every saved file with a newline character (prevents Git EOF warnings).
                </div>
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

            <div class="sub-hdr">Autosave</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">
                  Save files on focus change (app switch, minimize, tabs &amp; projects)
                </div>
                <div class="r-desc">
                  Uses native macOS app/window focus events — silently saves dirty files without
                  losing cursor or focus.
                </div>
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
                <div class="r-desc">
                  Automatically flush modified files to disk before Commit, Stage, Stash, Rebase, or
                  Update.
                </div>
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
                <div class="r-desc">
                  Silently saves modified files after typing pauses (records Local History
                  automatically).
                </div>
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
          {:else if ide.settingsSection === "interface"}
            <div class="sec-title">Files &amp; General</div>

            <div class="update-box">
              <div class="upd-top">
                <div>
                  <div class="r-lbl">Scarp v{ide.appVersion}</div>
                  <div class="r-desc">
                    {#if ide.updateInfo?.available}
                      <span class="upd-avail">
                        Update available: <strong>v{ide.updateInfo.latestVersion}</strong>
                      </span>
                    {:else if ide.updateInfo}
                      Up to date (checked GitHub Releases)
                    {:else}
                      Automatic updates via GitHub Releases (<code>fedigojs/scarp</code>)
                    {/if}
                  </div>
                </div>
                <div class="upd-acts">
                  <button
                    type="button"
                    class="copy-btn"
                    disabled={ide.updateChecking || ide.updateInstalling}
                    onclick={() => void ide.checkForUpdates(false)}
                  >
                    {ide.updateChecking ? "Checking..." : "Check for Updates"}
                  </button>
                  {#if ide.updateInfo?.available && ide.updateInfo.canSelfUpdate}
                    <button
                      type="button"
                      class="install-btn"
                      disabled={ide.updateInstalling}
                      onclick={() => void ide.installAvailableUpdate()}
                    >
                      {ide.updateInstalling
                        ? "Updating..."
                        : `Update & Restart (v${ide.updateInfo.latestVersion})`}
                    </button>
                  {/if}
                </div>
              </div>
              {#if ide.updateInstalling && ide.updateProgress}
                <div class="upd-prog">
                  <div class="upd-bar-track">
                    <div
                      class="upd-bar-fill"
                      style:width={`${Math.max(4, ide.updateProgress.percent)}%`}
                    ></div>
                  </div>
                  <span class="upd-msg">{ide.updateProgress.message}</span>
                </div>
              {/if}
              {#if ide.updateInfo?.available && ide.updateInfo.releaseNotes}
                <pre class="upd-notes">{ide.updateInfo.releaseNotes}</pre>
              {/if}
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Show Hidden Files (dotfiles)</div>
                <div class="r-desc">
                  Display files and directories starting with <code>.</code> in the Project tree.
                </div>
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
          {:else if ide.settingsSection === "terminal"}
            <div class="sec-title">Terminal</div>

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

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Terminal Font</div>
                <div class="r-desc">
                  Ligature fonts (Fira Code, JetBrains Mono) and Nerd Fonts are supported.
                </div>
              </div>
              <select
                class="ctrl-select wide"
                value={s.terminalFontFamily}
                onchange={(e) =>
                  void ide.saveSettings({
                    terminalFontFamily: (e.currentTarget as HTMLSelectElement).value,
                  })}
              >
                <option value="">Same as editor</option>
                {#each TERMINAL_FONT_PRESETS as f (f.value)}
                  <option value={f.value}>{f.label}</option>
                {/each}
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Cursor Style</div>
                <div class="r-desc">Shape of the terminal cursor.</div>
              </div>
              <select
                class="ctrl-select"
                value={s.terminalCursorStyle}
                onchange={(e) =>
                  void ide.saveSettings({
                    terminalCursorStyle: (e.currentTarget as HTMLSelectElement).value,
                  })}
              >
                <option value="bar">Bar ▏</option>
                <option value="block">Block █</option>
                <option value="underline">Underline ▁</option>
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Scrollback</div>
                <div class="r-desc">Lines kept in terminal history.</div>
              </div>
              <select
                class="ctrl-select"
                value={String(s.terminalScrollback)}
                onchange={(e) =>
                  void ide.saveSettings({
                    terminalScrollback: Number((e.currentTarget as HTMLSelectElement).value),
                  })}
              >
                <option value="5000">5 000</option>
                <option value="10000">10 000</option>
                <option value="50000">50 000</option>
                <option value="100000">100 000</option>
              </select>
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Smart Highlighting</div>
                <div class="r-desc">
                  Colorize plain output: log levels (ERROR / WARN / INFO), timestamps, URLs, <code>
                    [process]
                  </code>
                  prefixes, <code>key=value</code> pairs. Output that is already colored is left untouched.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.terminalSmartHighlight}
                onchange={(e) =>
                  void ide.saveSettings({
                    terminalSmartHighlight: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Copy on Select</div>
                <div class="r-desc">
                  Copy selected terminal text to the clipboard automatically.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.terminalCopyOnSelect}
                onchange={(e) =>
                  void ide.saveSettings({
                    terminalCopyOnSelect: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="info-box">
              <div class="ib-hdr">Terminal Shortcuts</div>
              <div class="kv"><span>Find in terminal</span><kbd>⌘F</kbd></div>
              <div class="kv"><span>Clear</span><kbd>⌘K</kbd></div>
              <div class="kv"><span>Open link / file:line</span><kbd>Click</kbd></div>
            </div>

            <div class="info-box">
              <div class="ib-hdr">Language Servers &amp; Formatters</div>
              <div class="term-tools-row">
                <span class="r-desc">
                  Install and manage isolated LSP servers &amp; code formatters directly inside
                  Scarp.
                </span>
                <button type="button" class="copy-btn" onclick={() => setSection("tools")}>
                  Open Languages &amp; Tools →
                </button>
              </div>
            </div>
          {:else if ide.settingsSection === "privacy"}
            <div class="sec-title">Privacy &amp; Security</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Online Diagram Rendering</div>
                <div class="r-desc">
                  When PlantUML / Graphviz are not installed locally, send diagram sources
                  (including
                  <code>!include</code>d files) to plantuml.com and kroki.io for rendering. Off by
                  default.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.allowOnlineDiagramRendering}
                onchange={(e) =>
                  void ide.saveSettings({
                    allowOnlineDiagramRendering: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="sec-title sub">Trusted Projects</div>
            <div class="r-desc trust-desc">
              Untrusted projects open in Restricted Mode: Scarp does not start language servers or
              formatters shipped inside the project (<code>node_modules/.bin</code>,
              <code>.venv/bin</code>) and asks before running tests, debug sessions, profiles or Run
              Configurations. Trusting a folder also trusts everything inside it.
            </div>
            {#if ide.trustedRoots.length === 0}
              <div class="r-desc">No trusted folders yet.</div>
            {:else}
              {#each ide.trustedRoots as root (root)}
                <div class="row">
                  <div class="r-info"><code class="trust-path">{root}</code></div>
                  <button
                    type="button"
                    class="copy-btn"
                    onclick={() => void ide.setProjectTrust(root, false)}
                  >
                    Revoke
                  </button>
                </div>
              {/each}
            {/if}
          {:else if ide.settingsSection === "tools"}
            <div class="usage-hdr">
              <div class="sec-title" style="margin-bottom:0">Languages &amp; Tools</div>
              <div class="usage-tools">
                {#if ide.toolsList.length > 0}
                  <span class="tools-summary">
                    {installedToolsCount}/{ide.toolsList.length} ready{#if totalManagedToolsBytes > 0}
                      · {formatBytes(totalManagedToolsBytes)}{/if}
                  </span>
                {/if}
                <button
                  type="button"
                  class="copy-btn"
                  disabled={ide.toolsLoading}
                  onclick={() => void ide.refreshTools()}
                >
                  {ide.toolsLoading ? "..." : "↻ Refresh"}
                </button>
              </div>
            </div>

            <div class="tools-note">
              Modules install into Scarp's isolated folder (<code>
                Application Support/scarp/tools
              </code>) without modifying global system binaries, and activate automatically across
              open projects.
            </div>

            {#if ide.toolsLoading && ide.toolsList.length === 0}
              <div class="usage-loading">Checking installed language servers and formatters...</div>
            {:else}
              <div class="sub-hdr" style="margin-top:10px">
                Language Servers (LSP — Autocomplete, Types &amp; Problems)
              </div>
              <div class="tool-list">
                {#each lspTools as t (t.id)}
                  {@const prog = ide.toolProgressById[t.id]}
                  {@const running = isToolRunningInActiveProject(t.languages)}
                  <div class="tool-card" class:installing={t.installing}>
                    <div class="tool-left">
                      <div class="tool-head">
                        <span class="tool-name">{t.name}</span>
                        {#if running}
                          <span class="tool-badge running">● Running</span>
                        {/if}
                        {#if t.source === "managed"}
                          <span class="tool-badge managed">Managed</span>
                        {:else if t.source === "system"}
                          <span class="tool-badge system">System</span>
                        {:else}
                          <span class="tool-badge none">Not installed</span>
                        {/if}
                      </div>
                      <div class="tool-desc">{t.description}</div>
                      <div class="tool-meta">
                        {#if t.version}
                          <span class="tm-chip" title={t.path}>{t.version}</span>
                        {/if}
                        {#if t.source === "managed" && t.sizeBytes > 0}
                          <span class="tm-dim">{formatBytes(t.sizeBytes)} on disk</span>
                        {:else if t.source === "system" && t.path}
                          <span class="tm-dim" title={t.path}>{t.path}</span>
                        {:else if !t.prereqReady}
                          <span class="tm-warn">Requires {t.requires} — {t.prereqHint}</span>
                        {:else}
                          <span class="tm-dim">Requires {t.requires}</span>
                        {/if}
                      </div>
                      {#if prog && (t.installing || prog.stage === "error")}
                        <div class="tool-prog" class:err={prog.stage === "error"}>
                          {prog.message}
                        </div>
                      {/if}
                    </div>
                    <div class="tool-actions">
                      {#if t.installing}
                        <span class="tool-busy">Installing…</span>
                      {:else if t.source === "managed"}
                        <button
                          type="button"
                          class="copy-btn"
                          disabled={!t.prereqReady}
                          onclick={() => void ide.installTool(t.id)}
                        >
                          Update
                        </button>
                        <button
                          type="button"
                          class="copy-btn danger-btn"
                          onclick={() => void ide.uninstallTool(t.id)}
                        >
                          Uninstall
                        </button>
                      {:else if t.source === "system"}
                        {#if t.canUpdate}
                          <button
                            type="button"
                            class="copy-btn"
                            disabled={!t.prereqReady}
                            title="Install an isolated Scarp-managed copy"
                            onclick={() => void ide.installTool(t.id)}
                          >
                            Install Managed
                          </button>
                        {/if}
                      {:else}
                        <button
                          type="button"
                          class="install-btn"
                          disabled={!t.prereqReady}
                          title={!t.prereqReady ? t.prereqHint : `Install ${t.name}`}
                          onclick={() => void ide.installTool(t.id)}
                        >
                          Install
                        </button>
                      {/if}
                    </div>
                  </div>
                {/each}
              </div>

              <div class="sub-hdr">Code Formatters (⌥⌘L)</div>
              <div class="tool-list">
                {#each formatterTools as t (t.id)}
                  {@const prog = ide.toolProgressById[t.id]}
                  <div class="tool-card" class:installing={t.installing}>
                    <div class="tool-left">
                      <div class="tool-head">
                        <span class="tool-name">{t.name}</span>
                        {#if t.source === "managed"}
                          <span class="tool-badge managed">Managed</span>
                        {:else if t.source === "system"}
                          <span class="tool-badge system">System</span>
                        {:else}
                          <span class="tool-badge none">Not installed</span>
                        {/if}
                      </div>
                      <div class="tool-desc">{t.description}</div>
                      <div class="tool-meta">
                        {#if t.version}
                          <span class="tm-chip" title={t.path}>{t.version}</span>
                        {/if}
                        {#if t.source === "managed" && t.sizeBytes > 0}
                          <span class="tm-dim">{formatBytes(t.sizeBytes)} on disk</span>
                        {:else if t.source === "system" && t.path}
                          <span class="tm-dim" title={t.path}>{t.path}</span>
                        {:else if !t.prereqReady}
                          <span class="tm-warn">Requires {t.requires} — {t.prereqHint}</span>
                        {:else}
                          <span class="tm-dim">Requires {t.requires}</span>
                        {/if}
                      </div>
                      {#if prog && (t.installing || prog.stage === "error")}
                        <div class="tool-prog" class:err={prog.stage === "error"}>
                          {prog.message}
                        </div>
                      {/if}
                    </div>
                    <div class="tool-actions">
                      {#if t.installing}
                        <span class="tool-busy">Installing…</span>
                      {:else if t.source === "managed"}
                        <button
                          type="button"
                          class="copy-btn"
                          disabled={!t.prereqReady}
                          onclick={() => void ide.installTool(t.id)}
                        >
                          Update
                        </button>
                        <button
                          type="button"
                          class="copy-btn danger-btn"
                          onclick={() => void ide.uninstallTool(t.id)}
                        >
                          Uninstall
                        </button>
                      {:else if t.source === "system"}
                        {#if t.canUpdate}
                          <button
                            type="button"
                            class="copy-btn"
                            disabled={!t.prereqReady}
                            title="Install an isolated Scarp-managed copy"
                            onclick={() => void ide.installTool(t.id)}
                          >
                            Install Managed
                          </button>
                        {/if}
                      {:else}
                        <button
                          type="button"
                          class="install-btn"
                          disabled={!t.prereqReady}
                          title={!t.prereqReady ? t.prereqHint : `Install ${t.name}`}
                          onclick={() => void ide.installTool(t.id)}
                        >
                          Install
                        </button>
                      {/if}
                    </div>
                  </div>
                {/each}
              </div>

              <div class="sub-hdr">Visual Debuggers (DAP — Breakpoints &amp; Stepping)</div>
              <div class="tool-list">
                {#each debuggerTools as t (t.id)}
                  {@const prog = ide.toolProgressById[t.id]}
                  <div class="tool-card" class:installing={t.installing}>
                    <div class="tool-left">
                      <div class="tool-head">
                        <span class="tool-name">{t.name}</span>
                        {#if t.source === "managed"}
                          <span class="tool-badge managed">Managed</span>
                        {:else if t.source === "system"}
                          <span class="tool-badge system">System</span>
                        {:else}
                          <span class="tool-badge none">Not installed</span>
                        {/if}
                      </div>
                      <div class="tool-desc">{t.description}</div>
                      <div class="tool-meta">
                        {#if t.version}
                          <span class="tm-chip" title={t.path}>{t.version}</span>
                        {/if}
                        {#if t.source === "managed" && t.sizeBytes > 0}
                          <span class="tm-dim">{formatBytes(t.sizeBytes)} on disk</span>
                        {:else if t.source === "system" && t.path}
                          <span class="tm-dim" title={t.path}>{t.path}</span>
                        {:else if !t.prereqReady}
                          <span class="tm-warn">Requires {t.requires} — {t.prereqHint}</span>
                        {:else}
                          <span class="tm-dim">Requires {t.requires}</span>
                        {/if}
                      </div>
                      {#if prog && (t.installing || prog.stage === "error")}
                        <div class="tool-prog" class:err={prog.stage === "error"}>
                          {prog.message}
                        </div>
                      {/if}
                    </div>
                    <div class="tool-actions">
                      {#if t.installing}
                        <span class="tool-busy">Installing…</span>
                      {:else if t.source === "managed"}
                        <button
                          type="button"
                          class="copy-btn"
                          disabled={!t.prereqReady}
                          onclick={() => void ide.installTool(t.id)}
                        >
                          Update
                        </button>
                        <button
                          type="button"
                          class="copy-btn danger-btn"
                          onclick={() => void ide.uninstallTool(t.id)}
                        >
                          Uninstall
                        </button>
                      {:else if t.source === "system"}
                        {#if t.canUpdate}
                          <button
                            type="button"
                            class="copy-btn"
                            disabled={!t.prereqReady}
                            title="Install an isolated Scarp-managed copy"
                            onclick={() => void ide.installTool(t.id)}
                          >
                            Install Managed
                          </button>
                        {/if}
                      {:else}
                        <button
                          type="button"
                          class="install-btn"
                          disabled={!t.prereqReady}
                          title={!t.prereqReady ? t.prereqHint : `Install ${t.name}`}
                          onclick={() => void ide.installTool(t.id)}
                        >
                          Install
                        </button>
                      {/if}
                    </div>
                  </div>
                {/each}
              </div>
            {/if}
          {:else if ide.settingsSection === "usage"}
            {@const u = ide.resourceUsage}
            <div class="usage-hdr">
              <div class="sec-title" style="margin-bottom:0">Memory &amp; Storage Diagnostics</div>
              <div class="usage-tools">
                <label class="live-chk">
                  <input type="checkbox" bind:checked={livePoll} />
                  <span>Live (3s)</span>
                </label>
                <button
                  type="button"
                  class="copy-btn"
                  disabled={ide.usageLoading}
                  onclick={() => void ide.runMemoryGC()}
                >
                  Run GC
                </button>
                <button
                  type="button"
                  class="copy-btn"
                  disabled={ide.usageLoading}
                  onclick={() => void ide.refreshResourceUsage()}
                >
                  {ide.usageLoading ? "..." : "↻ Refresh"}
                </button>
              </div>
            </div>

            {#if !u}
              <div class="usage-loading">Measuring memory and disk cache...</div>
            {:else}
              {@const mem = u.memory}
              {@const localRows = (u.projects ?? []).map((p) => {
                const ui = ide.estimateProjectUIBufferBytes(p.root);
                return {
                  ...p,
                  remoteHost: "",
                  uiTabs: ui.tabsCount,
                  uiBytes: ui.bytes,
                  combinedRam: p.totalRamBytes + ui.bytes,
                };
              })}
              {@const remoteRows = ide.projects
                .filter((rp) => !!rp.remoteHost)
                .map((rp) => {
                  const ui = ide.estimateProjectUIBufferBytes(rp.info.root);
                  return {
                    root: rp.info.root,
                    name: rp.info.name,
                    active: rp.info.root === ide.activeProjectRoot,
                    remoteHost: rp.remoteHost ?? "",
                    indexFiles: 0,
                    indexSymbols: 0,
                    indexRamBytes: 0,
                    lspServers: [],
                    lspRamBytes: 0,
                    totalRamBytes: 0,
                    historyDiskBytes: 0,
                    historySnapshots: 0,
                    uiTabs: ui.tabsCount,
                    uiBytes: ui.bytes,
                    combinedRam: ui.bytes,
                  };
                })}
              {@const projRows = [...localRows, ...remoteRows]}
              {@const maxProjRam = Math.max(1, ...projRows.map((r) => r.combinedRam))}

              <div class="kpi-grid">
                <div class="kpi-card">
                  <div class="kpi-lbl">
                    Total App RAM ({mem.metric === "footprint" ? "Footprint" : "RSS"})
                  </div>
                  <div class="kpi-val">{formatBytes(mem.totalAppBytes)}</div>
                  <div class="kpi-sub">
                    PID {mem.mainPid} · {mem.goroutines} goroutines · incl. WebView
                  </div>
                </div>
                <div class="kpi-card">
                  <div class="kpi-lbl">Go Heap / Allocated</div>
                  <div class="kpi-val">{formatBytes(mem.goHeapAllocBytes)}</div>
                  <div class="kpi-sub">
                    Held from OS {formatBytes(mem.goRetainedBytes)}{#if mem.goMemoryLimitBytes > 0}
                      · limit {formatBytes(mem.goMemoryLimitBytes)}{/if}
                  </div>
                </div>
                <div class="kpi-card">
                  <div class="kpi-lbl">Total App Disk Cache</div>
                  <div class="kpi-val">{formatBytes(u.totalDiskBytes)}</div>
                  <div class="kpi-sub">History + Config + WebKit + SSH</div>
                </div>
              </div>

              <div class="ram-bar-box">
                <div class="ram-bar" title="Total process-tree RAM breakdown">
                  {#if mem.mainProcessBytes > 0}
                    <div
                      class="seg seg-core"
                      style:width={`${pct(mem.mainProcessBytes, mem.totalAppBytes)}%`}
                    ></div>
                  {/if}
                  {#if mem.webViewBytes > 0}
                    <div
                      class="seg seg-web"
                      style:width={`${pct(mem.webViewBytes, mem.totalAppBytes)}%`}
                    ></div>
                  {/if}
                  {#if mem.lspServersBytes > 0}
                    <div
                      class="seg seg-lsp"
                      style:width={`${pct(mem.lspServersBytes, mem.totalAppBytes)}%`}
                    ></div>
                  {/if}
                  {#if mem.terminalsBytes > 0}
                    <div
                      class="seg seg-term"
                      style:width={`${pct(mem.terminalsBytes, mem.totalAppBytes)}%`}
                    ></div>
                  {/if}
                </div>
                <div class="ram-legend">
                  <span>
                    <i class="lg-dot seg-core"></i>Scarp Core:
                    <strong>{formatBytes(mem.mainProcessBytes)}</strong>
                  </span>
                  <span
                    title={(mem.webViewProcesses ?? [])
                      .map((p) => `${p.name} (PID ${p.pid}): ${formatBytes(p.bytes)}`)
                      .join("\n")}
                  >
                    <i class="lg-dot seg-web"></i>WebView:
                    <strong>{formatBytes(mem.webViewBytes)}</strong>
                  </span>
                  <span>
                    <i class="lg-dot seg-lsp"></i>LSP Servers:
                    <strong>{formatBytes(mem.lspServersBytes)}</strong>
                  </span>
                  <span>
                    <i class="lg-dot seg-term"></i>Terminals:
                    <strong>{formatBytes(mem.terminalsBytes)}</strong>
                  </span>
                </div>
              </div>

              <div class="sub-hdr">Open Projects ({projRows.length})</div>
              {#if projRows.length === 0}
                <div class="usage-empty">No open projects.</div>
              {:else}
                <div class="proj-list">
                  {#each projRows as p (p.root)}
                    <div class="proj-card" class:active={p.active}>
                      <div class="proj-top">
                        <div class="proj-id">
                          <span class="proj-name">{p.name}</span>
                          {#if p.active}
                            <span class="active-pill">Active</span>
                          {/if}
                          <span class="proj-path" title={p.root}>{p.root}</span>
                        </div>
                        <div class="proj-total">{formatBytes(p.combinedRam)} RAM</div>
                      </div>

                      <div class="proj-meter">
                        <div
                          class="proj-meter-fill"
                          style:width={`${pct(p.combinedRam, maxProjRam)}%`}
                        ></div>
                      </div>

                      <div class="proj-metrics">
                        <div class="pm-item">
                          <span class="pm-k">LSP Servers</span>
                          <span class="pm-v">
                            {formatBytes(p.lspRamBytes)}
                            {#if (p.lspServers ?? []).length > 0}
                              <span class="pm-dim">
                                ({(p.lspServers ?? [])
                                  .map((s) => `${s.serverName} ${formatBytes(s.rssBytes)}`)
                                  .join(", ")})
                              </span>
                            {:else}
                              <span class="pm-dim">(none running)</span>
                            {/if}
                          </span>
                        </div>

                        <div class="pm-item">
                          <span class="pm-k">Symbol Index</span>
                          <span class="pm-v">
                            {formatBytes(p.indexRamBytes)}
                            <span class="pm-dim">
                              ({p.indexFiles} files · {p.indexSymbols} symbols)
                            </span>
                            {#if p.indexRamBytes > 0}
                              <button
                                type="button"
                                class="inline-act"
                                onclick={() => void ide.clearProjectIndexCache(p.root, p.name)}
                              >
                                Drop Index
                              </button>
                            {/if}
                          </span>
                        </div>

                        <div class="pm-item">
                          <span class="pm-k">Editor Buffers</span>
                          <span class="pm-v">
                            {formatBytes(p.uiBytes)}
                            <span class="pm-dim">
                              ({p.uiTabs} open {p.uiTabs === 1 ? "tab" : "tabs"} + tree/git state)
                            </span>
                          </span>
                        </div>

                        <div class="pm-item">
                          <span class="pm-k">Disk (Local History)</span>
                          <span class="pm-v">
                            {formatBytes(p.historyDiskBytes)}
                            <span class="pm-dim">({p.historySnapshots} snapshots)</span>
                            {#if p.historyDiskBytes > 0}
                              <button
                                type="button"
                                class="inline-act danger"
                                onclick={() =>
                                  confirmAction(
                                    `hist:${p.root}`,
                                    () => void ide.clearProjectHistoryCache(p.root, p.name),
                                  )}
                              >
                                {confirmClearKey === `hist:${p.root}` ? "Confirm?" : "Clear"}
                              </button>
                            {/if}
                          </span>
                        </div>
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}

              <div class="sub-hdr">Application Cache &amp; Storage</div>
              <div class="cache-list">
                {#each u.caches ?? [] as c (c.key)}
                  <div class="cache-row">
                    <div class="cache-info">
                      <div class="cache-lbl">
                        {c.label}
                        <span class="pm-dim">
                          ({c.fileCount}
                          {c.key === "local-history" ? "snapshots" : "files"})
                        </span>
                        {#if c.key === "local-history" && u.closedHistoryBytes > 0}
                          <span class="pm-dim">
                            · closed projects: {formatBytes(u.closedHistoryBytes)}
                          </span>
                        {/if}
                      </div>
                      <div class="cache-path" title={c.path}>{c.path || "—"}</div>
                    </div>
                    <div class="cache-right">
                      <span class="cache-size">{formatBytes(c.bytes)}</span>
                      {#if c.clearable && c.bytes > 0}
                        <button
                          type="button"
                          class="copy-btn danger-btn"
                          onclick={() =>
                            confirmAction(`cache:${c.key}`, () => {
                              if (c.key === "local-history") void ide.clearAllHistoryCache();
                              if (c.key === "language-tools") void ide.clearManagedToolsDiskCache();
                              if (c.key === "webkit-cache") void ide.clearWebKitDiskCache();
                            })}
                        >
                          {confirmClearKey === `cache:${c.key}` ? "Sure?" : "Clear"}
                        </button>
                      {/if}
                    </div>
                  </div>
                {/each}
              </div>

              {#if (u.terminals ?? []).length > 0}
                <div class="sub-hdr">
                  Active Terminals &amp; SSH Sessions ({(u.terminals ?? []).length})
                </div>
                <div class="cache-list">
                  {#each u.terminals ?? [] as t (t.id)}
                    <div class="cache-row">
                      <div class="cache-info">
                        <div class="cache-lbl">
                          {t.shell} <span class="pm-dim">PID {t.pid}</span>
                        </div>
                        <div class="cache-path">{t.cwd}</div>
                      </div>
                      <span class="cache-size">{formatBytes(t.rssBytes)}</span>
                    </div>
                  {/each}
                </div>
              {/if}
            {/if}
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
    background: var(--backdrop);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 165;
  }

  .modal {
    width: min(820px, 92vw);
    height: min(580px, 84vh);
    display: flex;
    flex-direction: column;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 26px 70px var(--shadow-color);
    overflow: hidden;
  }

  .header {
    height: 32px;
    padding: 0 10px;
    display: grid;
    grid-template-columns: 80px 1fr 80px;
    align-items: center;
    background: var(--bg-hover);
    border-bottom: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .hdr-brand {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-secondary);
    letter-spacing: 0.01em;
  }

  .header h3 {
    margin: 0;
    text-align: center;
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .close {
    justify-self: end;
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
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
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
    background: var(--bg-elevated);
    border-right: 1px solid var(--border-strong);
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
    background: color-mix(in srgb, var(--text-primary) 5%, transparent);
    color: var(--text-primary);
  }

  .nav-item.active {
    background: color-mix(in srgb, var(--accent) 41%, var(--bg-editor));
    color: var(--text-bright);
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
    background: var(--bg-elevated);
  }

  .sec-title.sub {
    margin-top: 18px;
    font-size: 12.5px;
  }

  .trust-desc {
    margin: 6px 0 10px;
    line-height: 1.5;
  }

  .trust-path {
    font-size: 12px;
    word-break: break-all;
  }

  .sec-title {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--text-primary);
    padding-bottom: 6px;
    border-bottom: 1px solid var(--border-strong);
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
    padding: 0 20px 0 8px;
    border-radius: 4px;
    background-color: var(--bg-bar);
    border: 1px solid var(--border-strong);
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
    accent-color: var(--accent);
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
    background: var(--bg-bar);
    border: 1px solid var(--border-strong);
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
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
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
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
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

  .copy-btn {
    height: 20px;
    padding: 0 7px;
    border-radius: 3px;
    font-size: 10.5px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
    flex-shrink: 0;
  }

  .copy-btn:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .footer {
    height: 44px;
    padding: 0 14px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background: var(--bg-hover);
    border-top: 1px solid var(--border-strong);
    flex-shrink: 0;
  }

  .btn {
    height: 27px;
    padding: 0 13px;
    border-radius: 4px;
    font-size: 12px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .btn:hover {
    background: var(--border-strong);
  }

  .btn.primary {
    background: var(--accent-fill);
    border-color: transparent;
    color: var(--on-accent);
    font-weight: 500;
  }

  .btn.primary:hover {
    background: var(--accent-fill);
  }

  .nav-sep {
    height: 1px;
    margin: 6px 4px;
    background: var(--bg-active);
  }

  .usage-hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-bottom: 12px;
  }

  .usage-tools {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .live-chk {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--text-muted);
    margin-right: 4px;
  }

  .usage-loading,
  .usage-empty {
    font-size: 12px;
    color: var(--text-muted);
    padding: 10px 0;
  }

  .kpi-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
    margin-bottom: 10px;
  }

  .kpi-card {
    padding: 9px 11px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .kpi-lbl {
    font-size: 10.5px;
    color: var(--text-muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .kpi-val {
    font-family: var(--font-mono);
    font-size: 17px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .kpi-sub {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ram-bar-box {
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    margin-bottom: 12px;
  }

  .ram-bar {
    height: 8px;
    border-radius: 4px;
    background: var(--bg-active);
    overflow: hidden;
    display: flex;
    margin-bottom: 7px;
  }

  .seg {
    height: 100%;
  }

  .seg-core {
    background: var(--accent-fill);
  }

  .seg-web {
    background: var(--cyan);
  }

  .seg-lsp {
    background: var(--purple);
  }

  .seg-term {
    background: var(--green);
  }

  .ram-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .ram-legend strong {
    font-family: var(--font-mono);
    font-weight: 600;
    color: var(--text-primary);
  }

  .lg-dot {
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    margin-right: 5px;
  }

  .proj-list,
  .cache-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-bottom: 12px;
  }

  .proj-card {
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .proj-card.active {
    border-color: color-mix(in srgb, var(--accent) 45%, transparent);
  }

  .proj-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .proj-id {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .proj-name {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-primary);
    flex-shrink: 0;
  }

  .active-pill {
    font-size: 9.5px;
    padding: 0 5px;
    height: 15px;
    line-height: 15px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .proj-path {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .proj-total {
    font-family: var(--font-mono);
    font-size: 12px;
    font-weight: 600;
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .proj-meter {
    height: 4px;
    border-radius: 2px;
    background: var(--bg-active);
    overflow: hidden;
  }

  .proj-meter-fill {
    height: 100%;
    border-radius: 2px;
    background: linear-gradient(90deg, var(--accent), var(--purple));
  }

  .proj-metrics {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 4px 12px;
    font-size: 11px;
  }

  .pm-item {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 0;
  }

  .pm-k {
    font-size: 10px;
    color: var(--text-muted);
  }

  .pm-v {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-primary);
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
  }

  .pm-dim {
    color: var(--text-muted);
    font-size: 10px;
  }

  .inline-act {
    height: 16px;
    padding: 0 5px;
    border-radius: 2px;
    font-family: var(--font-ui);
    font-size: 9.5px;
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    color: var(--text-secondary);
  }

  .inline-act:hover {
    background: var(--border-strong);
    color: var(--text-primary);
  }

  .inline-act.danger:hover,
  .danger-btn:hover {
    background: color-mix(in srgb, var(--red) 22%, transparent);
    border-color: color-mix(in srgb, var(--red) 55%, transparent);
    color: var(--red);
  }

  .cache-row {
    padding: 7px 10px;
    border-radius: 4px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }

  .cache-info {
    min-width: 0;
    flex: 1;
  }

  .cache-lbl {
    font-size: 12px;
    color: var(--text-primary);
  }

  .cache-path {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cache-right {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-shrink: 0;
  }

  .cache-size {
    font-family: var(--font-mono);
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .term-tools-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }

  .tools-summary {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
  }

  .tools-note {
    font-size: 11px;
    color: var(--text-muted);
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    border-radius: 4px;
    padding: 7px 10px;
    line-height: 1.45;
  }

  .tools-note code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
  }

  .tool-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .tool-card {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 10px;
    border-radius: 4px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    transition: border-color 120ms ease;
  }

  .tool-card:hover {
    border-color: var(--border-strong);
  }

  .tool-card.installing {
    border-color: color-mix(in srgb, var(--accent) 55%, transparent);
  }

  .tool-left {
    min-width: 0;
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .tool-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }

  .tool-name {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .tool-badge {
    font-size: 10px;
    font-weight: 500;
    padding: 0 5px;
    line-height: 16px;
    border-radius: 3px;
    flex-shrink: 0;
  }

  .tool-badge.running {
    background: color-mix(in srgb, var(--green) 16%, transparent);
    color: var(--green);
  }

  .tool-badge.managed {
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--accent-text);
  }

  .tool-badge.system {
    background: color-mix(in srgb, var(--text-primary) 14%, transparent);
    color: var(--text-secondary);
  }

  .tool-badge.none {
    background: var(--bg-hover);
    color: var(--text-muted);
  }

  .tool-desc {
    font-size: 11px;
    color: var(--text-secondary);
    line-height: 1.35;
  }

  .tool-meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 2px;
  }

  .tm-chip {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--accent-text);
    background: var(--bg-hover);
    padding: 0 5px;
    border-radius: 2px;
    line-height: 15px;
  }

  .tm-dim {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 300px;
  }

  .tm-warn {
    font-size: 10.5px;
    color: var(--orange);
  }

  .tool-prog {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
    margin-top: 3px;
  }

  .tool-prog.err {
    color: var(--red);
  }

  .tool-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }

  .install-btn {
    height: 24px;
    padding: 0 10px;
    border-radius: 3px;
    font-size: 11px;
    font-weight: 500;
    background: var(--accent-fill);
    border: 1px solid var(--blue);
    color: var(--on-accent);
    cursor: pointer;
  }

  .install-btn:hover:not(:disabled) {
    background: var(--accent-fill);
  }

  .install-btn:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .tool-busy {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
    padding: 0 6px;
  }

  .update-box {
    padding: 9px 11px;
    border-radius: 5px;
    background: var(--bg-surface);
    border: 1px solid var(--border-strong);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .upd-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }

  .upd-avail {
    color: var(--accent-text);
  }

  .upd-acts {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .upd-prog {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .upd-bar-track {
    height: 4px;
    border-radius: 2px;
    background: var(--bg-active);
    overflow: hidden;
  }

  .upd-bar-fill {
    height: 100%;
    background: var(--accent-fill);
    transition: width 120ms linear;
  }

  .upd-msg {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--accent-text);
  }

  .upd-notes {
    margin: 0;
    padding: 7px 9px;
    max-height: 110px;
    overflow: auto;
    border-radius: 4px;
    background: var(--bg-bar);
    border: 1px solid var(--border-strong);
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-secondary);
    white-space: pre-wrap;
    line-height: 1.45;
  }
</style>
