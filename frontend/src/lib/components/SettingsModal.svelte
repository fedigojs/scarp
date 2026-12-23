<script lang="ts">
  import { keys } from "../ui/keys";
  import { draggable } from "../actions/draggable";
  import { ide } from "../state/ide.svelte";
  import { UPDATE_STRATEGIES, updateStrategy } from "../git/updateStrategy";
  import AppearanceSettings from "./AppearanceSettings.svelte";
  import GitAccountsSettings from "./GitAccountsSettings.svelte";
  import CIServersSettings from "./CIServersSettings.svelte";
  import DefaultAppSettings from "./DefaultAppSettings.svelte";
  import LanguageServersSettings from "./LanguageServersSettings.svelte";
  import type { SettingsSection } from "../state/ide.svelte";
  import MemoryUsagePanel from "./MemoryUsagePanel.svelte";
  import PathInput from "../ui/PathInput.svelte";
  import ScratchFolderField from "./ScratchFolderField.svelte";
  import * as TerminalService from "../../../bindings/scarp/internal/terminal/service";
  import {
    effectiveGit,
    isOverridden,
    type EffectiveGit,
    type ProjectGitKey,
  } from "../git/projectGit";

  type Section = SettingsSection;

  $effect(() => {
    if (!ide.settingsOpen) return;
    if (ide.settingsSection === "tools") {
      void ide.refreshTools();
    } else if (ide.settingsSection === "projectTools") {
      void ide.refreshTools();
      if (ide.activeProject) void ide.loadProjectTools(ide.activeProject, false);
    }
  });

  function formatBytes(bytes: number): string {
    if (!bytes || bytes <= 0) return "0 B";
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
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
    {
      label: "JetBrainsMono Nerd Font",
      value:
        "JetBrainsMono Nerd Font Mono, JetBrainsMono Nerd Font, JetBrains Mono, Menlo, monospace",
    },
    { label: "MesloLGS Nerd Font", value: "MesloLGS NF, MesloLGS Nerd Font, Menlo, monospace" },
    { label: "Hack Nerd Font", value: "Hack Nerd Font, Hack, Menlo, monospace" },
  ];

  let s = $derived(ide.settings);

  // Settings → Git: values for all projects, or the ones the open project overrides.
  let gitScope = $state<"all" | "project">("all");
  let gitProject = $derived(
    ide.activeProject && !ide.activeProject.remoteHost ? ide.activeProject : null,
  );
  let gitRoot = $derived(gitProject?.info.root ?? "");
  let pg = $derived(effectiveGit(s, gitRoot));
  function own(key: ProjectGitKey): boolean {
    return isOverridden(s, gitRoot, key);
  }
  function setOwn<K extends ProjectGitKey>(key: K, value: EffectiveGit[K] | null) {
    if (gitRoot) void ide.setProjectGit(gitRoot, key, value);
  }

  // Terminal shell: "" = system default, else a path from the list or typed / picked by hand.
  const CUSTOM_SHELL = "__custom__";
  let shellOptions = $state<{ systemDefault: string; available: string[] } | null>(null);
  let customShellMode = $state(false);
  // Follows the saved path; typing changes it until the next save.
  let customShellPath = $derived(s.terminalShell);
  let shellProblem = $state("");

  $effect(() => {
    if (!ide.settingsOpen || ide.settingsSection !== "terminal") return;
    TerminalService.GetShellOptions()
      .then((o) => {
        shellOptions = { systemDefault: o.systemDefault, available: o.available ?? [] };
      })
      .catch((err) => console.error("GetShellOptions:", err));
  });

  $effect(() => {
    const path = s.terminalShell;
    if (!path) {
      shellProblem = "";
      return;
    }
    TerminalService.CheckShell(path)
      .then((msg) => {
        if (s.terminalShell === path) shellProblem = msg;
      })
      .catch(() => {});
  });

  let shellIsCustom = $derived(
    customShellMode ||
      (shellOptions !== null &&
        s.terminalShell !== "" &&
        !shellOptions.available.includes(s.terminalShell)),
  );

  function selectShell(value: string) {
    if (value === CUSTOM_SHELL) {
      customShellMode = true;
      customShellPath = s.terminalShell;
      return;
    }
    customShellMode = false;
    void ide.saveSettings({ terminalShell: value });
  }

  function saveCustomShell() {
    const path = customShellPath.trim();
    if (path === s.terminalShell) return;
    if (path === "") customShellMode = false;
    void ide.saveSettings({ terminalShell: path });
  }

  let lspMap = $derived(ide.activeProject?.lspStatuses ?? {});
  // Project Tools: the project's tools, their status taken live from the tools list.
  let projectTools = $derived(
    (ide.activeProject ? (ide.projectTools[ide.activeProject.info.root] ?? []) : []).map((r) => ({
      ...r,
      tool: ide.toolsList.find((t) => t.id === r.tool.id) ?? r.tool,
    })),
  );
  let projectToolGroups = $derived(
    [
      {
        category: "lsp",
        title: "Language Servers",
        purpose: "Completion, errors, Go to Definition",
      },
      { category: "formatter", title: "Formatters", purpose: keys("Code formatting (⌥⌘L)") },
      { category: "debugger", title: "Debugging", purpose: "Breakpoints, stepping, variables" },
    ]
      .map((g) => ({ ...g, tools: projectTools.filter((r) => r.tool.category === g.category) }))
      .filter((g) => g.tools.length > 0),
  );
  let projectToolsMissing = $derived(
    projectTools.filter((r) => !r.tool.installed && !r.tool.installing),
  );
  let projectSuggestionsOff = $derived(
    ide.activeProject ? ide.dismissedTools(ide.activeProject.info.root).length > 0 : false,
  );

  function folderLabel(folders: string[] | null | undefined): string {
    const list = folders ?? [];
    if (list.length === 0) return "";
    return list.map((f) => (f === "." ? "project root" : f)).join(", ");
  }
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
      use:draggable={{ handle: ".dlg-titlebar" }}
      class="modal"
      role="dialog"
      aria-label="Settings"
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === "Escape") ide.closeSettings();
      }}
    >
      <div class="dlg-titlebar">
        <span class="dlg-title">Settings</span>
        <span class="dlg-subtitle"></span>
        <button
          type="button"
          class="dlg-close"
          aria-label="Close"
          title="Close (Esc)"
          onclick={() => ide.closeSettings()}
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

      <div class="body">
        <nav class="nav" aria-label="Settings sections">
          <button
            type="button"
            class="nav-item"
            class:active={ide.settingsSection === "projectTools"}
            onclick={() => setSection("projectTools")}
          >
            Project Tools
            {#if projectToolsMissing.length > 0}
              <span class="nav-count">{projectToolsMissing.length}</span>
            {/if}
          </button>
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
            class:active={ide.settingsSection === "languageServers"}
            onclick={() => setSection("languageServers")}
          >
            Language Servers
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
          {:else if ide.settingsSection === "languageServers"}
            <LanguageServersSettings />
          {:else if ide.settingsSection === "git"}
            <div class="sec-title">Git &amp; Version Control</div>

            {#if gitProject}
              <div class="row scope-row">
                <div class="r-info">
                  <div class="r-desc">
                    Auto-fetch, behind notices, commit message rules and branch cleanup can be set
                    for one project; the rest applies to all projects.
                  </div>
                </div>
                <div class="dlg-segmented" role="tablist">
                  <button
                    type="button"
                    class:active={gitScope === "all"}
                    onclick={() => (gitScope = "all")}
                  >
                    All Projects
                  </button>
                  <button
                    type="button"
                    class:active={gitScope === "project"}
                    onclick={() => (gitScope = "project")}
                  >
                    {gitProject.info.name}
                  </button>
                </div>
              </div>
            {/if}

            {#if gitScope === "project" && gitProject}
              {#snippet ownMark(key: ProjectGitKey)}
                {#if own(key)}
                  <button type="button" class="own-reset" onclick={() => setOwn(key, null)}>
                    Use value for all projects
                  </button>
                {:else}
                  <span class="own-note">Same as for all projects</span>
                {/if}
              {/snippet}

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Background Auto-Fetch</div>
                  <div class="r-desc">{@render ownMark("autoFetchMinutes")}</div>
                </div>
                <select
                  class="ctrl-select"
                  value={String(pg.autoFetchMinutes)}
                  onchange={(e) =>
                    setOwn(
                      "autoFetchMinutes",
                      Number((e.currentTarget as HTMLSelectElement).value),
                    )}
                >
                  <option value="0">Off (Manual)</option>
                  <option value="2">Every 2 minutes</option>
                  <option value="5">Every 5 minutes</option>
                  <option value="10">Every 10 minutes</option>
                </select>
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Notify When the Branch Falls Behind</div>
                  <div class="r-desc">{@render ownMark("behindNotify")}</div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={pg.behindNotify}
                  onchange={(e) =>
                    setOwn("behindNotify", (e.currentTarget as HTMLInputElement).checked)}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Watch Branches for New Commits</div>
                  <div class="r-desc">{@render ownMark("watchedBranches")}</div>
                </div>
                <input
                  type="text"
                  class="ctrl-text"
                  placeholder="main, dev"
                  spellcheck="false"
                  value={pg.watchedBranches}
                  onchange={(e) =>
                    setOwn("watchedBranches", (e.currentTarget as HTMLInputElement).value)}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Conventional Commits Check</div>
                  <div class="r-desc">{@render ownMark("commitConvention")}</div>
                </div>
                <select
                  class="ctrl-select"
                  value={pg.commitConvention}
                  onchange={(e) =>
                    setOwn("commitConvention", (e.currentTarget as HTMLSelectElement).value)}
                >
                  <option value="">Off</option>
                  <option value="warn">Warn</option>
                  <option value="block">Block</option>
                </select>
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Require an Issue Key</div>
                  <div class="r-desc">{@render ownMark("commitRequireIssue")}</div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={pg.commitRequireIssue}
                  onchange={(e) =>
                    setOwn("commitRequireIssue", (e.currentTarget as HTMLInputElement).checked)}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Issue Key Pattern</div>
                  <div class="r-desc">{@render ownMark("commitIssuePattern")}</div>
                </div>
                <input
                  type="text"
                  class="ctrl-text"
                  spellcheck="false"
                  placeholder="[A-Z][A-Z0-9]+-\d+"
                  value={pg.commitIssuePattern}
                  onchange={(e) =>
                    setOwn("commitIssuePattern", (e.currentTarget as HTMLInputElement).value)}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Clean Up Branches: Merged Into</div>
                  <div class="r-desc">{@render ownMark("cleanupBases")}</div>
                </div>
                <input
                  type="text"
                  class="ctrl-text"
                  spellcheck="false"
                  placeholder="main, dev"
                  value={pg.cleanupBases}
                  onchange={(e) =>
                    setOwn("cleanupBases", (e.currentTarget as HTMLInputElement).value)}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Clean Up Branches: Stale After</div>
                  <div class="r-desc">{@render ownMark("cleanupStaleDays")}</div>
                </div>
                <select
                  class="ctrl-select"
                  value={String(pg.cleanupStaleDays)}
                  onchange={(e) =>
                    setOwn(
                      "cleanupStaleDays",
                      Number((e.currentTarget as HTMLSelectElement).value),
                    )}
                >
                  <option value="0">Never</option>
                  <option value="30">30 days</option>
                  <option value="60">60 days</option>
                  <option value="90">90 days</option>
                  <option value="180">180 days</option>
                  <option value="365">1 year</option>
                </select>
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Clean Up Branches: Never Offer</div>
                  <div class="r-desc">{@render ownMark("cleanupExclude")}</div>
                </div>
                <input
                  type="text"
                  class="ctrl-text"
                  spellcheck="false"
                  placeholder="release/*, hotfix/*"
                  value={pg.cleanupExclude}
                  onchange={(e) =>
                    setOwn("cleanupExclude", (e.currentTarget as HTMLInputElement).value)}
                />
              </div>
            {:else}
              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Update Project Strategy</div>
                  <div class="r-desc">
                    Used by <code>{keys("⌘T")}</code>, the Update button and branch Update.
                    {UPDATE_STRATEGIES.find((x) => x.id === updateStrategy(s.gitUpdateStrategy))
                      ?.hint}
                  </div>
                </div>
                <select
                  class="ctrl-select"
                  value={updateStrategy(s.gitUpdateStrategy)}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitUpdateStrategy: (e.currentTarget as HTMLSelectElement).value,
                      gitUpdateStrategyChosen: true,
                    })}
                >
                  {#each UPDATE_STRATEGIES as opt (opt.id)}
                    <option value={opt.id}>
                      {opt.label}{opt.id === "ff-only" ? " (Recommended)" : ""}
                    </option>
                  {/each}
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
                    Periodically run <code>git fetch --all --prune</code> so incoming commits stay up
                    to date.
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
                  <div class="r-lbl">Notify When the Branch Falls Behind</div>
                  <div class="r-desc">
                    After a background fetch, tell when the current branch's remote got commits you
                    don't have yet, with Update right in the notice. Needs Background Auto-Fetch.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitBehindNotify}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitBehindNotify: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Watch Branches for New Commits</div>
                  <div class="r-desc">
                    After a background fetch, tell when these branches got commits the current
                    branch doesn't have, e.g. <code>main, dev</code> (the remote copy is used when there
                    is one). Offers Rebase and Merge. Leave empty to turn it off. Needs Background Auto-Fetch.
                  </div>
                </div>
                <input
                  type="text"
                  class="ctrl-text"
                  placeholder="main, dev"
                  spellcheck="false"
                  value={s.gitWatchedBranches}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitWatchedBranches: (e.currentTarget as HTMLInputElement).value,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Prune on Fetch</div>
                  <div class="r-desc">
                    Remove remote branches that were deleted on the server when fetching (<code>
                      --prune
                    </code>).
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitPruneOnFetch}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitPruneOnFetch: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Sign Commits &amp; Tags</div>
                  <div class="r-desc">
                    Follow Git Config uses <code>commit.gpgSign</code> / <code>tag.gpgSign</code>.
                    Always needs a signing key set up in Git (<code>user.signingKey</code>).
                  </div>
                </div>
                <select
                  class="ctrl-select"
                  value={s.gitSignCommits}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitSignCommits: (e.currentTarget as HTMLSelectElement).value,
                    })}
                >
                  <option value="">Follow Git Config</option>
                  <option value="always">Always</option>
                  <option value="never">Never</option>
                </select>
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Skip Git Hooks</div>
                  <div class="r-desc">
                    Commit and push without running pre-commit, commit-msg and pre-push hooks (<code>
                      --no-verify
                    </code>). The Commit panel and Push dialog show a warning while this is on.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitSkipHooks}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitSkipHooks: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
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
                  <div class="r-lbl">Git Log: First-Parent History Only</div>
                  <div class="r-desc">
                    Hide commits that merges brought in, so each branch shows its main line (<code>
                      --first-parent
                    </code>).
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitLogFirstParent}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitLogFirstParent: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Git Log: CI Statuses From Outside CI</div>
                  <div class="r-desc">
                    Besides GitHub Actions, show the statuses that other CI systems (Woodpecker,
                    Jenkins…) post to GitHub commits. Needs a GitHub token.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitCIOutsideStatuses}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitCIOutsideStatuses: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Collapse Remote Branch Folders</div>
                  <div class="r-desc">
                    In the Git Log branch tree, folders inside a remote (<code>origin/feat/…</code>)
                    start collapsed.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitCollapseRemoteFolders}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitCollapseRemoteFolders: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Show Branch Age</div>
                  <div class="r-desc">
                    Show how long ago each branch got its last commit (<code>5h</code>,
                    <code>3d</code>) and mark recently active branches.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitBranchShowAge}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitBranchShowAge: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Show Commit Counts</div>
                  <div class="r-desc">
                    Show commits a branch has that the current one lacks (<code>+3</code>), a
                    <code>✓</code> for merged branches, and the number of branches in each folder.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitBranchShowCounts}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitBranchShowCounts: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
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

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Current Line Blame</div>
                  <div class="r-desc">
                    Show who last changed the line under the caret, when and in which commit, greyed
                    out at the end of that line. Click it to show the commit in Git Log.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitCurrentLineBlame}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitCurrentLineBlame: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Links to the Repository Website</div>
                  <div class="r-desc">
                    Add <b>Open in Browser</b> and <b>Copy Web Link</b> to the editor and line-number
                    menus: a link to the selected lines on GitHub, GitLab, Bitbucket or Gitea. It points
                    at the pushed commit, so the link keeps showing the same lines.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitWebLinks}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitWebLinks: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Commit Message Completion</div>
                  <div class="r-desc">
                    While you type a commit message, suggest Conventional Commits types (<code>
                      feat
                    </code>, <code>fix</code>…), scopes used before in this repository and the issue
                    key from the branch name (<code>feature/KSU-123-login</code> →
                    <code>KSU-123</code>). ↑↓ to choose, Enter or Tab to insert.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitCommitCompletion}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitCommitCompletion: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Conventional Commits Check</div>
                  <div class="r-desc">
                    Check that the first line looks like <code>type(scope): what changed</code>, is
                    at most 72 characters and is followed by an empty line. <b>Warn</b> shows the
                    problems under the message; <b>Block</b> also stops the commit, with Commit Anyway
                    in the notice.
                  </div>
                </div>
                <select
                  class="ctrl-select"
                  value={s.gitCommitConvention}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitCommitConvention: (e.currentTarget as HTMLSelectElement).value,
                    })}
                >
                  <option value="">Off</option>
                  <option value="warn">Warn</option>
                  <option value="block">Block</option>
                </select>
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Require an Issue Key</div>
                  <div class="r-desc">
                    Every commit message must name an issue. Warns or blocks like the check above
                    (warns when that is off).
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitCommitRequireIssue}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitCommitRequireIssue: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Issue Key Pattern</div>
                  <div class="r-desc">
                    Regular expression for issue keys, used for completion and the check above.
                    Empty means <code>KEY-123</code>; e.g. <code>#\d+</code> for GitHub issues.
                  </div>
                </div>
                <input
                  type="text"
                  class="ctrl-text"
                  spellcheck="false"
                  placeholder="[A-Z][A-Z0-9]+-\d+"
                  value={s.gitCommitIssuePattern}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitCommitIssuePattern: (e.currentTarget as HTMLInputElement).value,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Apply Non-Conflicting Changes Automatically</div>
                  <div class="r-desc">
                    When the merge window opens, take every change made on one side only, so just
                    the real conflicts are left for you.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitMergeAutoApply}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitMergeAutoApply: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Resolve Simple Conflicts When the Merge Window Opens</div>
                  <div class="r-desc">
                    Also merge conflicts where both sides changed the same lines but different
                    words. Undo with {keys("⌘Z")}.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitMergeAutoSimple}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitMergeAutoSimple: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Simple Conflicts Wand in the Conflicts Dialog</div>
                  <div class="r-desc">
                    Find the files whose conflicts can all be merged automatically and resolve them
                    in one click, without opening each file. Resolved files can be put back into
                    conflict.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  checked={s.gitConflictWand}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitConflictWand: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Resolve Simple Conflicts on Every Step</div>
                  <div class="r-desc">
                    When a merge, rebase step or cherry-pick stops on conflicts, resolve those files
                    right away and leave only the real conflicts. The operation still waits for you
                    to continue.
                  </div>
                </div>
                <input
                  type="checkbox"
                  class="ctrl-check"
                  disabled={!s.gitConflictWand}
                  checked={s.gitConflictAutoResolve}
                  onchange={(e) =>
                    void ide.saveSettings({
                      gitConflictAutoResolve: (e.currentTarget as HTMLInputElement).checked,
                    })}
                />
              </div>

              <GitAccountsSettings />
              <CIServersSettings />
            {/if}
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
                  Strip trailing spaces and tabs from every line on explicit Save ({keys("⌘S")}).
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
                  {#if ide.updateInfo?.available && (ide.updateInfo.canSelfUpdate || ide.updateInfo.frontendOnly)}
                    <button
                      type="button"
                      class="install-btn"
                      disabled={ide.updateInstalling}
                      onclick={() => void ide.installAvailableUpdate()}
                    >
                      {ide.updateInstalling
                        ? "Updating..."
                        : ide.updateInfo.frontendOnly
                          ? `Update Now (v${ide.updateInfo.latestVersion})`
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
              {#if ide.updateInfo?.available && ide.updateInfo.updateHint}
                <div class="r-desc upd-hint">{ide.updateInfo.updateHint}</div>
              {/if}
              {#if ide.updateInfo?.available && ide.updateInfo.releaseNotes}
                <pre class="upd-notes">{ide.updateInfo.releaseNotes}</pre>
              {/if}
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Update Without Restarting</div>
                <div class="r-desc">
                  When a release changes only the interface, apply it by reloading the windows
                  instead of restarting Scarp. Unsaved files are settled first, and terminal
                  sessions end with the reload. Releases that change more still use Update &amp;
                  Restart. Turning this off goes back to the built-in interface on the next start.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.liveFrontendUpdates}
                onchange={async (e) => {
                  await ide.saveSettings({
                    liveFrontendUpdates: (e.currentTarget as HTMLInputElement).checked,
                  });
                  // Whether the available update can skip the restart depends on this switch.
                  if (ide.updateInfo?.available) void ide.checkForUpdates(true);
                }}
              />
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

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Open CSV and Excel Files as a Table</div>
                <div class="r-desc">
                  Show <code>.csv</code> and <code>.tsv</code> files as a table, with the text one
                  click away, and the sheets of <code>.xlsx</code> workbooks, which are read-only.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.tableView}
                onchange={(e) =>
                  void ide.saveSettings({
                    tableView: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="sec-title sub">Scratches</div>
            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Scratches</div>
                <div class="r-desc">
                  Quick files kept in one ordinary folder of your choice and shown under the Project
                  tree of every project. The current project's subfolder comes first; everything
                  else is under Shared.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.scratchesEnabled}
                onchange={async (e) => {
                  const box = e.currentTarget as HTMLInputElement;
                  await ide.setScratchesEnabled(box.checked);
                  // Unsaved scratches can cancel it.
                  box.checked = ide.settings.scratchesEnabled;
                }}
              />
            </div>
            {#if s.scratchesEnabled}
              <div class="row">
                <div class="r-info">
                  <div class="r-lbl">Scratch Folder</div>
                  <div class="r-desc">
                    Scarp adds nothing of its own to it, so other programs can use the same files.
                    Changing the folder does not move or delete anything.
                  </div>
                </div>
              </div>
              <div class="row-sub">
                <ScratchFolderField inputClass="ctrl-path" />
              </div>
            {/if}

            <div class="sec-title sub">Tests</div>
            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Test Tree: Groups, Related Tests and History</div>
                <div class="r-desc">
                  Group the Tests tree by folder (Django apps…), file or status, with pass and fail
                  counts on every group. Show the tests affected by uncommitted or branch changes,
                  or related to the open file. Jump between failed tests with F8, and keep a run
                  history that marks new failures and flaky tests.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.testTreeTools}
                onchange={(e) =>
                  void ide.saveSettings({
                    testTreeTools: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Show Icon in the Menu Bar</div>
                <div class="r-desc">
                  The Scarp icon next to the clock, with Settings, Check for Updates and Quit. With
                  several displays macOS redraws it on each of them whenever displays or Spaces
                  change, which can briefly hold up the window.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={!s.hideMenuBarIcon}
                onchange={(e) =>
                  void ide.saveSettings({
                    hideMenuBarIcon: !(e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="sec-title sub">Diagnostics</div>
            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Diagnostic Logging</div>
                <div class="r-desc">
                  Keep a local log of errors, UI freezes, slow clicks and background work (Scarp,
                  Git and crash logs, up to about 25 MB). Nothing is sent anywhere: use Export Logs
                  to save them into one file you can share. Passwords and tokens are masked.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.diagnosticLogging}
                onchange={(e) =>
                  void ide.saveSettings({
                    diagnosticLogging: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>
            <div class="row">
              <div class="r-info">
                <div class="r-desc">Also in the Help menu.</div>
              </div>
              <div class="log-actions">
                <button
                  type="button"
                  class="copy-btn"
                  onclick={() => {
                    ide.closeSettings();
                    ide.showLogs();
                  }}
                >
                  Show Logs
                </button>
                <button type="button" class="copy-btn" onclick={() => void ide.revealLogFile()}>
                  Reveal Log File
                </button>
                <button type="button" class="copy-btn" onclick={() => void ide.exportLogs()}>
                  Export Logs...
                </button>
              </div>
            </div>

            <div class="info-box">
              <div class="ib-hdr">Key Shortcuts</div>
              <div class="kv">
                <span>Go to Declaration / Usages</span><kbd>{keys("⌘Click / ⌘B")}</kbd>
              </div>
              <div class="kv"><span>Navigate Back / Forward</span><kbd>{keys("⌘[ / ⌘]")}</kbd></div>
              <div class="kv"><span>File Structure (Outline)</span><kbd>{keys("⌘F12")}</kbd></div>
              <div class="kv"><span>Search Everywhere</span><kbd>{keys("Double ⇧")}</kbd></div>
              <div class="kv"><span>Quick Open File</span><kbd>{keys("⌘P")}</kbd></div>
              <div class="kv"><span>Search in Project</span><kbd>{keys("⇧⌘F")}</kbd></div>
              <div class="kv"><span>Project View</span><kbd>{keys("⌘1")}</kbd></div>
              <div class="kv"><span>Commit Panel</span><kbd>{keys("⌘K")}</kbd></div>
              <div class="kv"><span>Push Commits</span><kbd>{keys("⇧⌘K")}</kbd></div>
              <div class="kv"><span>Update Project</span><kbd>{keys("⌘T")}</kbd></div>
              <div class="kv"><span>Git Log</span><kbd>{keys("⌘9")}</kbd></div>
              <div class="kv"><span>Terminal</span><kbd>{keys("⌘`")}</kbd></div>
              <div class="kv">
                <span>Zoom In / Out / Reset</span><kbd>{keys("⌘+ / ⌘- / ⌘0")}</kbd>
              </div>
              <div class="kv"><span>Settings</span><kbd>{keys("⌘,")}</kbd></div>
            </div>

            <DefaultAppSettings />
          {:else if ide.settingsSection === "terminal"}
            <div class="sec-title">Terminal</div>

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Shell</div>
                <div class="r-desc">
                  Used by new terminal tabs and Run Configurations. Open tabs keep their shell.
                </div>
              </div>
              <select
                class="ctrl-select wide"
                value={shellIsCustom ? CUSTOM_SHELL : s.terminalShell}
                onchange={(e) => selectShell((e.currentTarget as HTMLSelectElement).value)}
              >
                <option value="">
                  System default{shellOptions?.systemDefault
                    ? ` (${shellOptions.systemDefault})`
                    : ""}
                </option>
                {#each shellOptions?.available ?? [] as sh (sh)}
                  <option value={sh}>{sh}</option>
                {/each}
                <option value={CUSTOM_SHELL}>Custom…</option>
              </select>
            </div>
            {#if shellIsCustom}
              <div
                class="row-sub"
                role="presentation"
                onfocusout={saveCustomShell}
                onkeydown={(e) => {
                  if (e.key === "Enter") saveCustomShell();
                }}
              >
                <PathInput
                  class="ctrl-path"
                  bind:value={customShellPath}
                  kind="file"
                  title="Choose Shell"
                  placeholder="/opt/homebrew/bin/fish"
                  onpick={saveCustomShell}
                />
              </div>
            {/if}
            {#if shellProblem}
              <div class="row-warn">
                {shellProblem[0].toUpperCase() + shellProblem.slice(1)}. New terminals will use the
                system default shell.
              </div>
            {/if}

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
                  Ligature fonts (Fira Code, JetBrains Mono) and Nerd Fonts are supported. Nerd Font
                  icons render with any font.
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

            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Command Blocks</div>
                <div class="r-desc">
                  zsh and bash mark each command and its output, so you can copy or save one
                  command's output and jump between commands. Applies to new terminals.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.terminalCommandBlocks}
                onchange={(e) =>
                  void ide.saveSettings({
                    terminalCommandBlocks: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>

            <div class="info-box">
              <div class="ib-hdr">Terminal Shortcuts</div>
              <div class="kv"><span>Find in terminal</span><kbd>{keys("⌘F")}</kbd></div>
              <div class="kv"><span>Clear</span><kbd>{keys("⌘K")}</kbd></div>
              <div class="kv"><span>Previous / next command</span><kbd>{keys("⌘↑ ⌘↓")}</kbd></div>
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
          {:else if ide.settingsSection === "projectTools"}
            <div class="usage-hdr">
              <div class="sec-title" style="margin-bottom:0">
                Tools for {ide.activeProject?.info.name ?? "This Project"}
              </div>
              {#if ide.activeProject && !ide.activeProject.remoteHost}
                <div class="usage-tools">
                  {#if projectTools.length > 0}
                    <span class="tools-summary">
                      {projectTools.length - projectToolsMissing.length}/{projectTools.length} installed
                    </span>
                  {/if}
                  <button
                    type="button"
                    class="copy-btn"
                    onclick={() => {
                      void ide.refreshTools();
                      if (ide.activeProject) void ide.loadProjectTools(ide.activeProject, false);
                    }}
                  >
                    ↻ Refresh
                  </button>
                </div>
              {/if}
            </div>

            {#if !ide.activeProject}
              <div class="tools-note">Open a project to see the tools it needs.</div>
            {:else if ide.activeProject.remoteHost}
              <div class="tools-note">
                Tools for remote projects are not checked: they run on the remote host.
              </div>
            {:else if projectTools.length === 0}
              <div class="tools-note">
                No language this project uses needs extra tools. Scarp looks for project files such
                as <code>go.mod</code>, <code>package.json</code>, <code>tsconfig.json</code> or
                <code>pyproject.toml</code> in the root and up to two folders deep.
              </div>
            {:else}
              <div class="tools-note">
                What this project needs, found by its project files (sub-projects included).
                {#if projectToolsMissing.length === 0}
                  Everything is installed.
                {:else}
                  {projectToolsMissing.length} not installed yet.
                {/if}
              </div>

              {#each projectToolGroups as g (g.category)}
                <div class="sub-hdr">{g.title} <span class="sub-hdr-dim">— {g.purpose}</span></div>
                <div class="tool-list">
                  {#each g.tools as r (r.tool.id)}
                    {@const t = r.tool}
                    {@const prog = ide.toolProgressById[t.id]}
                    <div class="tool-card" class:installing={t.installing}>
                      <div class="tool-left">
                        <div class="tool-head">
                          <span class="tool-name">{t.name}</span>
                          {#if t.installing}
                            <span class="tool-badge managed">Installing…</span>
                          {:else if t.installed}
                            <span class="tool-badge running">✓ Installed</span>
                          {:else}
                            <span class="tool-badge missing">Not installed</span>
                          {/if}
                        </div>
                        <div class="tool-desc">{t.description}</div>
                        <div class="tool-meta">
                          <span class="tm-dim">
                            {r.languages?.join(", ")} · {folderLabel(r.folders)}
                          </span>
                          {#if t.installed && t.version}
                            <span class="tm-chip" title={t.path}>{t.version}</span>
                          {/if}
                          {#if t.installed}
                            <span class="tm-dim" title={t.path}>
                              {t.source === "managed" ? "Installed by Scarp" : "From the system"}
                            </span>
                          {:else if !t.prereqReady}
                            <span class="tm-warn">Requires {t.requires} — {t.prereqHint}</span>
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
                        {:else if !t.installed}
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
              {/each}

              <div class="term-tools-row" style="margin-top:12px">
                {#if projectSuggestionsOff || projectToolsMissing.length > 0}
                  <button
                    type="button"
                    class="copy-btn"
                    onclick={() => {
                      const root = ide.activeProject?.info.root;
                      if (!root) return;
                      ide.setDismissedTools(
                        root,
                        projectSuggestionsOff
                          ? []
                          : projectTools.filter((r) => !r.tool.installed).map((r) => r.tool.id),
                      );
                    }}
                    title={projectSuggestionsOff
                      ? "Show the notification about missing tools when this project opens"
                      : "Stop the notification about missing tools for this project"}
                  >
                    {projectSuggestionsOff ? "Suggest Missing Tools Again" : "Not for This Project"}
                  </button>
                {:else}
                  <span></span>
                {/if}
                {#if projectToolsMissing.length > 0}
                  <button
                    type="button"
                    class="install-btn"
                    disabled={projectToolsMissing.every((r) => !r.tool.prereqReady)}
                    onclick={() => {
                      if (ide.activeProject)
                        void ide.installProjectTools(ide.activeProject, projectToolsMissing);
                    }}
                  >
                    Install All Missing ({projectToolsMissing.length})
                  </button>
                {/if}
              </div>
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

              <div class="sub-hdr">Code Formatters ({keys("⌥⌘L")})</div>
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
            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Memory Limit</div>
                <div class="r-desc">
                  How much memory Scarp's own process uses before it frees memory more often. A
                  higher limit spends less processor time on that, but keeps up to that much memory
                  after busy moments such as indexing a large project. It does not cover the
                  interface windows or language servers. Adaptive starts at 128 MB and goes up a
                  step (256 MB, 512 MB, 1 GB) after a minute short of memory, until the next start.
                  GOMEMLIMIT, if set, overrides it.
                </div>
              </div>
              <select
                class="ctrl-select"
                value={String(s.memoryLimitMB)}
                onchange={(e) =>
                  void ide.saveSettings({
                    memoryLimitMB: Number((e.currentTarget as HTMLSelectElement).value),
                  })}
              >
                <option value="0">Automatic (128 MB)</option>
                <option value="-2">Adaptive (from 128 MB)</option>
                <option value="256">256 MB</option>
                <option value="512">512 MB</option>
                <option value="1024">1 GB</option>
                <option value="-1">No limit</option>
              </select>
            </div>
            <div class="row">
              <div class="r-info">
                <div class="r-lbl">Warn When Short of Memory</div>
                <div class="r-desc">
                  Tells you when, for a whole minute, what Scarp keeps has come close to the limit
                  and freeing memory takes more than a tenth of its processor time, and offers the
                  next limit. With Adaptive, the limit goes up a step on its own (up to 1 GB, until
                  the next start) and this tells you it did.
                </div>
              </div>
              <input
                type="checkbox"
                class="ctrl-check"
                checked={s.memoryPressureNotify}
                onchange={(e) =>
                  void ide.saveSettings({
                    memoryPressureNotify: (e.currentTarget as HTMLInputElement).checked,
                  })}
              />
            </div>
            <MemoryUsagePanel />
          {/if}
        </div>
      </div>

      <div class="footer">
        <button type="button" class="dlg-btn" onclick={() => void ide.resetSettings()}>
          Reset to Defaults
        </button>
        <button type="button" class="dlg-btn primary" onclick={() => ide.closeSettings()}>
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
    background: var(--bg-panel);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 26px 70px var(--shadow-color);
    overflow: hidden;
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

  .own-note {
    color: var(--text-muted);
  }

  .own-reset {
    padding: 0;
    background: none;
    border: none;
    color: var(--accent-text);
    font-size: inherit;
    cursor: var(--cursor-action);
  }

  .own-reset:hover {
    text-decoration: underline;
  }

  .scope-row {
    align-items: center;
  }

  .scope-row .dlg-segmented {
    flex-shrink: 0;
  }

  .scope-row .dlg-segmented > button {
    white-space: nowrap;
  }

  .ctrl-text {
    height: 26px;
    width: 185px;
    padding: 0 8px;
    border-radius: 4px;
    background-color: var(--bg-bar);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-size: 12px;
    font-family: var(--font-mono);
    outline: none;
    flex-shrink: 0;
  }

  .ctrl-text:focus {
    border-color: var(--accent);
  }

  .ctrl-select.wide {
    min-width: 185px;
  }

  .row-sub {
    padding: 0 0 5px;
  }

  .row-sub :global(.ctrl-path) {
    width: 100%;
    height: 26px;
    padding: 0 26px 0 7px;
    border-radius: 4px;
    background: var(--bg-bar);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: 12px;
    outline: none;
  }

  .row-warn {
    padding: 0 0 5px;
    font-size: 11px;
    color: var(--warning, #d29922);
  }

  .ctrl-check {
    width: 15px;
    height: 15px;
    accent-color: var(--accent);
    flex-shrink: 0;
    cursor: var(--cursor-action);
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

  .log-actions {
    display: flex;
    gap: 6px;
    flex-shrink: 0;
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
    background: var(--bg-bar);
    border-top: 1px solid var(--border-subtle);
    flex-shrink: 0;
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

  .usage-loading {
    font-size: 12px;
    color: var(--text-muted);
    padding: 10px 0;
  }

  .danger-btn:hover {
    background: color-mix(in srgb, var(--red) 22%, transparent);
    border-color: color-mix(in srgb, var(--red) 55%, transparent);
    color: var(--red);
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

  .tool-badge.missing {
    background: color-mix(in srgb, var(--orange) 16%, transparent);
    color: var(--orange);
  }

  .sub-hdr-dim {
    font-weight: 400;
    color: var(--text-muted);
    text-transform: none;
    letter-spacing: 0;
  }

  .nav-count {
    margin-left: 6px;
    font-size: 10px;
    padding: 0 5px;
    line-height: 15px;
    border-radius: 8px;
    background: color-mix(in srgb, var(--orange) 18%, transparent);
    color: var(--orange);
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
    cursor: var(--cursor-action);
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

  .upd-hint {
    margin-top: 8px;
    user-select: text;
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
