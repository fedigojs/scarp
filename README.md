<p align="center">
  <img src="build/appicon.png" alt="Scarp" width="112" height="112" />
</p>

<h1 align="center">Scarp</h1>

<p align="center">
  <strong>A fast, lightweight native code editor &amp; IDE built with Go, Wails v3, and Svelte 5.</strong><br/>
  First-class Git &amp; 3-Way Merge, GitHub Pull Requests, Database Tool, HTTP Client, Debugger &amp; Profiler, Remote SSH projects, Docker Services, Pro Split Terminals, and an isolated built-in LSP manager — without bundled Chromium or a JVM.
</p>

<p align="center">
  <img alt="Go 1.27" src="https://img.shields.io/badge/Go-1.27.5-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="Wails v3" src="https://img.shields.io/badge/Wails-v3.1-DF0000?style=flat-square" />
  <img alt="Svelte 5" src="https://img.shields.io/badge/Svelte-5-FF3E00?style=flat-square&logo=svelte&logoColor=white" />
  <img alt="CodeMirror 6" src="https://img.shields.io/badge/CodeMirror-6-D30707?style=flat-square" />
  <img alt="License: MIT" src="https://img.shields.io/badge/License-MIT-3574F0?style=flat-square" />
</p>

<p align="center">
  <a href="docs/FEATURES.md"><strong>Complete Feature Guide</strong></a> ·
  <a href="docs/ROADMAP.md">Roadmap</a> ·
  <a href="#installation">Installation</a> ·
  <a href="#keyboard-shortcuts-macos">Shortcuts</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#building-from-source">Build from Source</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

<p align="center">
  <img src="docs/images/overview-dark.png" alt="Scarp: project tree, editor and the Git window with worktrees, branch graph and changed files" width="100%" />
</p>

<table>
  <tr>
    <td width="50%"><img src="docs/images/merge-3way.png" alt="3-way merge window" /><br /><sub><b>3-way merge</b>: non-conflicting changes applied on open, word-level Resolve Simple, conflict overview strip</sub></td>
    <td width="50%"><img src="docs/images/db-table-editor.png" alt="Database tool" /><br /><sub><b>Database tool</b>: PostgreSQL, MySQL and SQLite with an editable grid, environments and transactions</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/images/pr-overview.png" alt="Pull requests" /><br /><sub><b>Pull requests</b>: why merging is blocked, checks, reviews, inline threads, create and edit from the editor</sub></td>
    <td width="50%"><img src="docs/images/overview-light.png" alt="Light theme" /><br /><sub><b>Themes and icon packs</b>: 18 built-in themes, your own JSON themes and SVG icon packs</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/images/ci-pipelines.png" alt="CI tool window" /><br /><sub><b>CI</b>: GitHub Actions and Woodpecker pipelines, jobs, steps and logs, deployments</sub></td>
    <td width="50%"><img src="docs/images/tests-tree.png" alt="Tests panel" /><br /><sub><b>Tests</b>: every test of every sub-project in one tree, related tests on top, run only the checked ones</sub></td>
  </tr>
</table>

<p align="center"><a href="docs/FEATURES.md">More screenshots in the Feature Guide</a></p>

---

## Why Scarp?

**Why the name?** A *scarp* is a steep cliff face, the clean edge left where the ground has been cut away. Scarp is what remains of a heavyweight IDE once everything it doesn't need is cut off: no Electron, no bundled Chromium, no JVM, no gigabytes of RAM. And from the top of a scarp you see the whole landscape, just as you see your whole codebase from here.

Modern editors often force a trade-off: heavyweight JVM-based IDEs offer deep Git, Database, HTTP, and debugging tools at the cost of high memory usage and slow startup, while browser-runtime editors consume gigabytes of RAM and ship minimal built-in tooling.

**Scarp** pairs a native Go backend with a thin Svelte 5 + CodeMirror 6 frontend inside the OS WebView (no bundled Chromium, no JVM):

- **Lightweight native architecture** across multiple open projects, background Git polling that reloads only what changed, backed by a Go soft memory limit (adjustable in Settings or via `GOMEMLIMIT`), compact idle-evicting symbol indexes, and live **Memory & Storage Diagnostics** with history charts and actionable hints.
- **Complete daily workflow out of the box** — Git Log + 3-Way Merge, GitHub Pull Requests, PostgreSQL/MySQL/SQLite Database Tool, `.http` / `.rest` HTTP Client, Go/Python/TypeScript Debugger & Profiler, Remote SSH, Docker Services, and Run Configurations.
- **Security-first & local-first** — Workspace Trust (Restricted Mode for untrusted repos), zero telemetry, atomic config writes, isolated secrets storage (`0600`), and verified in-app auto-updates.

> Looking for full usage guides, config formats (`.scarp/run.json`, `http-client.env.json`, `.editorconfig`), and detailed workflows? Read the **[Complete Feature Guide](docs/FEATURES.md)**.
>
> Curious what comes next? See the **[Roadmap](docs/ROADMAP.md)**.

---

## Features

### First-Class Git & Version Control
- **3-Pane Git Log (`⌘9`)** — Prefix-grouped **Branch Tree** (`Tree / Flat` toggle for `origin/...`, `feat/...`, etc.), segmented high-contrast branch graph colors (`HEAD` bullseye, unpushed teal, pushed indigo, incoming sky blue, distinct side-branch colors, chronological `--date-order`, and current-branch row tint), green outgoing (`↗N`) / blue incoming (`↙N`) counts, **pinned branches** (`★`, shared by every worktree), quiet `origin & branch` labels in the log, **which branches contain a commit** in its details, click a branch to jump to it and double-click to show only it, **Worktrees** (create a tree, see every tree's branch and changes, bring its work in with a conflict preview, then remove it), live **CI status column** (`✓` / `!` / `●`) for GitHub Actions and, optionally, for outside CI that reports commit statuses, such as Woodpecker, changed files tree, and real Editor Diff Tabs (`⇄ file`).
- **Worktrees for Parallel Work** — Work (or let an agent work) in a second folder of the same repository on its own branch: a **Trees** strip in the Git window, a tree switcher in the title bar, colored tabs and log labels, **New Worktree**, **Bring into This Tree** with a commit/file/conflict preview (merge or squash, only in your tree), and **Remove Worktree** with its branch. [How it works](docs/FEATURES.md#worktrees).
- **Multi-Commit & Branch Power Tools** — `⌘Click` / `⇧Click` multi-select commits for combined file diffs, batch **Cherry-Pick**, **Squash**, and **Drop**; **Compare Branches** modal (`Only in Target`, `Only in Current`, `Changed Files` + `⇄ Swap`); a commit menu with **Undo Commit**, **Edit Commit Message**, **Push All up to Here**, Reset (soft/mixed/hard), Revert, New Branch and New Tag; **Checkout / Revert File** from any commit; **Delete Remote Branch** & **Fetch & Prune**; full **Tags** context menu (checkout, branch from tag, push, delete local/remote/both); **Git Reflog** recovery modal; **Manage Remotes**; and **Copy Commit / Branch / Open on Web / Create PR**.
- **Maximizable 3-Way Merge Window** — Dedicated floating/fullscreen (`⤢`) 3-pane merge tool (**Left / Result / Right**) backed by a Myers 3-way diff engine (no raw `<<<<<<<` conflict markers), smooth **SVG Bezier connector ribbons**, gutter arrows (`»`, `«`, `×`, `+»`, `«+`), non-conflicting changes **applied automatically on open** (or one click on **`«» Apply Non-Conflicting`**), word-level **Resolve Simple** for conflicts that touch different words (optionally for every file at once from the Conflicts dialog, with **Revert Resolution**), a clickable **conflict overview strip** beside the Result, **Apply** enabled only once every change is taken or ignored, live editing + undo/redo, and conflict file switcher.
- **Side-by-Side Diff Block Actions** — Each changed block in the diff view has controls in the gap between the panes: `»` reverts just that block (with confirmation) and `+` stages it; in a staged diff `»` unstages it. In a commit's diff `»` restores that block (or **Restore Previous Version** the whole file) in your working copy as it was before the commit, with a Local History copy to undo from.
- **Interactive Rebase & Conflict Safety Gate** — 2-pane *Interactively Rebase from Here* modal (`pick`, `reword`, `squash`, `fixup`, `drop`, multi-squash, drag/reorder) with mid-resolution **Abort & Rollback** guard and **Continue / Skip / Abort** across rebase, merge, cherry-pick, and revert. Rejected pushes explain themselves (**Update & Push** or **Force Push** with lease), **Stash & Switch** for blocked checkouts, **Undo Last Operation**, detached HEAD guard, stale lock removal, and remembered conflict resolutions.
- **Commit, Push, Stash & Patch (`⌘K`, `⇧⌘K`)** — Commit panel with **Changes | Stashes** tabs: directory-grouped Commit tree with Unversioned Files and partial hunk staging; a **Stashes** list with one-click **Restore** plus Apply, New Branch from Stash and Drop; **Stash Changes** dialog in plain language (include untracked, keep staged, stash single/selected files); patch actions in the panel's `⋯` menu (**Copy / Save Changes as Patch**, **Apply Patch** checked as you paste); **Git Console** with full ANSI color rendering and a persistent **git log file** (commands, exit codes, HEAD before/after); and 2-pane **Push Commits** dialog (Push Tags, Force Push) that closes at once while the push **runs in the background**. Push, pull and fetch show **live progress** in a balloon: Git's transfer phases and a pre-push hook phase with the time left, estimated from your last pushes.
- **Git Accounts** — Global GitHub / GitLab / Bitbucket / Gitea / any-server accounts in Settings with tokens in the **system keychain**. Scarp decides who commits and pushes: before the first commit, push, pull or fetch it asks which account the project uses and pins it; the account's author and token are used for that repository only (global identity and credential helpers are switched off), and unbound projects are never pushed or fetched behind your back. *System Git* stays available as an explicit choice. A linked worktree uses its repository's account unless it has its own.
- **Inline Git Blame, Gutter Hunks & Local History** — Clickable gutter bars to preview/revert individual hunks, clickable blame annotations to jump into Git Log, **Open in Browser / Copy Web Link** for the selected lines on GitHub, GitLab, Bitbucket or Gitea, an optional **Current Line Blame** (author, date and commit of the caret line, greyed out at its end), a right-click menu on line numbers (annotate, show the line's commit, copy a `path:line` reference), and independent **Local History** snapshots on save with named labels and diff rollback.
- **Behind Notices** — Optional notices after a background fetch when your branch's remote, or a watched branch such as `main` or `dev`, got commits your branch doesn't have yet, with **Update**, **Rebase** or **Merge** right in the notice (Rebase and Merge first fast-forward your local copy of the watched branch). Auto-fetch, watched branches, commit message rules and branch cleanup can be set per project.
- **Git Setup** — A project without Git gets **Initialize Git**: branch name, a starter `.gitignore` for every sub-project's stack (secrets and dependencies left out), author, `origin` remote (or a new private repository created on GitHub with your account) and a guarded first commit in one dialog. No remote yet? The Commit panel and Push lead you to **Manage Remotes**, where each remote can be tested. Projects whose sub-projects have their own repositories get a **Repository** picker next to the branch for all Git tools, showing what each repository has to push, and **Push Repositories** to push several of them at once.
- **Clean Up Branches** — Find merged, remote-deleted and stale local branches, see what deleting each would lose, and delete the ticked ones with a confirmation and a **Restore** button.
- **Commit Message Help** — Completion of Conventional Commits types, earlier scopes and the branch's issue key while you type, and an optional Conventional Commits / issue-key check that warns or blocks the commit.

### GitHub Pull Requests Panel
- Dedicated **Pull Requests** tool window for GitHub repositories (`origin` remote). Uses the project's Git account; projects on the system Git setup can use `GITHUB_TOKEN`, `GH_TOKEN`, `gh` CLI auth, or a Scarp-stored token (`0600`).
- Filter PRs (**Open**, **Mine**, **Review Requested**, **Closed**), inspect full Markdown descriptions, live CI check runs, submitted reviews, grouped review threads, and interactive line-numbered per-file diffs.
- **Code Review & Suggestions** — Click `+` on any diff line (or **Shift+Click** for multi-line ranges) to post inline comments or insert ```` ```suggestion ```` blocks; reply inline (`⌘↵`), **Resolve / Unresolve** conversations, queue pending comments and submit a full review (**Comment**, **Approve**, **Request changes**), and apply ```` ```suggestion ```` changes locally in one click (atomic write confined to the repo, live tab reload).
- **Create Pull Request** from the current branch with the repository's PR template, reviewers, assignees, labels, milestone and Draft; unpushed commits are pushed first.
- **Edit** title, description, base branch, reviewers, assignees, labels and milestone; **Ready for review / Convert to draft**, **Close / Reopen**; `PR #N` badge for the current branch in the status bar.
- Edit or delete your own comments and add reactions.
- **Checkout PR locally** (including fork PRs), post comments, and **Merge PR** with a live merge-readiness card explaining why merging is blocked (draft, conflicts, reviews, checks, unresolved threads, behind base), **Update branch** (merge or local rebase with `--force-with-lease`), **Resolve PR conflicts locally** in the 3-Way Merge tool, custom **squash / merge commit message**, **Delete branch after merge**, and **Auto-merge** toggle.
- **PR Notifications & Review Badge** — Status bar `Review (N)` chip for pull requests waiting for your review, plus background notifications for new review requests, comments, reviews, and newly failing checks on your open PRs.

### Built-in Database Tool (PostgreSQL, MySQL/MariaDB, SQLite)
- Connection dialog with **General / SSH / SSL / Advanced** tabs: paste a connection URL to fill every field, **SSH tunnel** (ssh-agent, key file or password, `~/.ssh/config` aliases, known_hosts checking), SSL modes with CA / client certificate / key files, timeouts, default schema, startup SQL and driver options.
- Passwords and SSH secrets in the **macOS Keychain** (or "ask on first connect"), never sent back to the WebView.
- **Environment colors** (Dev / Test / Staging / Production), connection groups, Duplicate, **Read-Only** mode and confirmation before `DROP`, `TRUNCATE` and `UPDATE`/`DELETE` without `WHERE`.
- Detailed **Test Connection** (each step, server version, round trip, TLS) with hints, and import of connections found in the project's `.env` and Docker Compose files.
- **Database Explorer:** databases → schemas → tables, views, materialized views, functions, sequences and types; columns, keys, indexes, foreign keys and triggers per table; lazy loading, counts, sizes, search and **Choose Databases…**.
- **Table data editor** in a tab next to the tree: sortable grid, `WHERE` filter with column / operator / value suggestions, per-column quick filters (value checklist with counts, date and number ranges), recent filters per table, paging with total count; edit cells, add / duplicate / delete rows, Set NULL / DEFAULT, paste ranges from a spreadsheet, Value Editor, Preview SQL and **Submit** in one transaction; **Tx: Auto / Manual** with Commit / Rollback. Tree context menu: Open Console, Generate `SELECT` / `INSERT` / DDL, Copy Name, Drop (confirmed).
- **Drop databases** one at a time or in bulk (multi-select or wildcard filter), with confirmation, optional `WITH (FORCE)` and a per-database report.
- Console **database and schema pickers**; project `.env` / Compose import also searches subfolders (e.g. `backend/.env`).
- **SQL console tabs** (several per connection, each with its own session): CodeMirror 6 with dialect-aware highlighting and schema autocomplete (`⌘↵` run current statement, `⇧⌘↵` run all), a Result tab per query plus an Output log, cancellation, row limits, result filtering and **CSV / JSON export**.

### Built-in HTTP Client (`.http` / `.rest`)
- Edit and execute requests directly inside `.http` and `.rest` files via inline gutter **`▶`** buttons or **`⌘↵`**, with custom syntax highlighting and a live side-by-side **HTTP Client** response panel.
- Full support for file variables (`@var = value`), environment files (`http-client.env.json`, `http-client.private.env.json`, `$shared`), `.env` integration, request body file inclusion, and dynamic variables (`{{$uuid}}`, `{{$timestamp}}`, `{{$isoTimestamp}}`, `{{$randomInt}}`, `{{$processEnv}}`, `{{$dotenv}}`).
- Inspect formatted/raw response body, status & timing, redirect chain, headers, sent request details, **Copy as cURL**, and cancel in-flight requests.

### Code Editor, Refactoring & Code Intelligence
- **CodeMirror 6 Editor** — Syntax highlighting for Go, Python, TypeScript/JS, JSX/TSX, Svelte, Rust, SQL, HTTP, HTML, CSS, JSON, YAML, Markdown, plus DevOps & config files (**Shell**, **Dockerfile**, **TOML**, **Nginx**, **`.env`/INI**, **Makefile**, **XML/SVG/plist**, **Diff/Patch**).
- **Ergonomic Editing & `.editorconfig`** — Automatic `.editorconfig` indentation/EOL/trimming rules, vertical **Indent Guides**, `⌥Click` multicursor, `⌘D` duplicate line, `⌘Backspace` delete line, `⇧Enter` new line below, `⇧⌥↑/↓` move line, `⌘R` Find & Replace, `⌃G` select next occurrence, `⇧⌘U` toggle case, smart `⌘/` comments, Split Editor (`⌘\`) with live sync, optional **Multi-Row File Tabs**, drag-to-reorder and **pinned** file and project tabs, and automatic background **Autosave** on focus loss, minimize, tab switch, before Git, and idle.
- **Fast Code Intelligence & Refactoring** — Compact parallel workspace symbol indexer (with automatic idle index eviction) powering instant **`⌘Click` / `⌘B` Go-to-Declaration**, **Quick Fix & Auto-Import (`⌥↵`)**, **Find Usages (`⇧F12`)**, **File Structure (`⌘F12`)**, **Navigate Back/Forward (`⌘[` / `⌘]`)**, **Search Everywhere (`Double ⇧`)**, **Locate Open File** in the Project tree, **Rename Symbol (`⇧F6`)**, **Extract Function (`⌥⌘M`)**, **Extract Variable (`⌥⌘V`)**, and **Move Symbol to File (`F6`)**.
- **Scratches** — Keep notes, drafts and throwaway code in a plain folder you choose, for this project or shared by all of them. New scratch from a name or from the selection, drag between the two, delete to the system Trash. Off by default: **Settings → Files & General → Scratches**.
- **Code Formatting (`⌥⌘L`) & TODO Scanner** — Built-in JSON formatter plus `goimports`/`gofmt`, `ruff`/`black`, `prettier`, and `rustfmt`; project-wide **TODO Panel** scanning `TODO`, `FIXME`, `HACK`, `XXX`, `BUG`, and `NOTE` comments across local and remote workspaces with tag filters and jump-to-line.

### Visual Debugger, Test Runner, Error Checker & Profiler
- **Visual Debugger (Go, Python, TypeScript/JS)** — Click/hover the slim editor gutter to set breakpoints, debug **Go** (`dlv` via DAP), **Python** (`debugpy` via DAP), and **TypeScript/JavaScript** (native Node.js V8 Inspector CDP with `--experimental-strip-types`), step (`F8` / `F7` / `⇧F8` / `F9`), inspect Call Stack & Local Variables, and evaluate expressions live.
- **Built-in Test Runner** — Finds every test of the project in every sub-project (`go test`, `pytest`/Django, `vitest`/`jest`/`node --test`, `cargo test`, or your own test command) and runs only the ones you check, each with its sub-project's own toolchain; inline **`▶`** run/debug gutter buttons, live pass/fail tree, Debug for Go, pytest, `vitest`/`jest` and Rust tests (`lldb-dap`), Run Failed, and failure output. Optional (Settings): group by folder (Django apps), file or status, tests affected by uncommitted or branch changes, `F8` to the next failure, and a run history marking new and flaky failures.
- **Project-Wide Error Checker** — One-click workspace diagnostics in **Problems** (`go vet ./...`, Python `ruff`/`pyright`/`ast.parse`, TypeScript `tsc --noEmit`) with inline editor squiggles.
- **Built-in CPU & Memory Profiler** — Profile files or tests via Go `pprof`, Python `cProfile` & `tracemalloc`, and Node.js V8 `--cpu-prof` / `--heap-prof` with Self/Total heat bars, `My Code` filtering, and one-click `file:line` jump.

### Run Configurations, Pro Split Terminal & Process Lifecycle
- **Run Configurations & Run Tool Window (`⌘4`)** — Define named launch commands (kept by Scarp outside the project, or ticked **Share** to store them in `<project>/.scarp/run.json` for your team to commit) with working directory, custom environment variables, and `.env` file loading, or as **Python configurations** (Script / Module / Django / FastAPI) that pick the sub-project's virtualenv, Poetry or pyenv interpreter automatically and show the exact command; failed runs get plain-words hints with a fix (e.g. convert a failing `uv run` command); each launched configuration gets its own output tab in the **Run** tool window with Rerun, Stop, Scroll to End and Clear; the title bar Run button turns into Rerun with a Stop next to it while the selected configuration runs.
- **Pro Per-Project Split Terminal (`⌘\``)** — Isolated `xterm.js` PTY shells per project with recursive **Split Right** / **Split Down**, a **Shell** choice in Settings (system default, any shell from `/etc/shells` or Homebrew, or a custom path), login-shell `PATH` loading at startup, batched high-throughput PTY output, clickable **`file:line`** error links, **Command Blocks** (copy or save one command's output, failed commands marked red, `⌘↑`/`⌘↓` between commands; zsh and bash), and **Smart Output Highlighting** (automatically colors plain log levels, timestamps, URLs, `[process]` prefixes, `key=value` pairs, and `PASS/FAIL` markers without touching ANSI-colored tools or full-screen apps like `vim`/`htop`).
- **CI Tool Window** — Woodpecker or GitHub Actions builds of the project: pipelines with filters, header and jobs/steps (services apart), a step log with find, first error, copy/save and clickable `file:line`, streamed live on Woodpecker; Approve, Decline, Cancel, Restart / Rerun Failed, Deploy (target and variables such as `SITE`) and Run Workflow (GitHub `workflow_dispatch` with its inputs form) with a confirmation, once allowed in Settings (read only by default); a Deployments view of what each target runs; and, when turned on, a notification when one of your own pipelines fails and the current branch's CI state in the status bar. Woodpecker servers are added with a personal access token kept in the system keychain; a CI badge in the Git Log opens its run here.
- **Ports Tool Window** — Every listening TCP port with its process, PID, bind address and owner (run configuration, terminal or Docker container): open it in the browser, copy the URL or PID, or stop it (run configurations through Stop, containers through `docker stop`, other processes with SIGTERM and an offered Force Kill), with guards against stopping Scarp, system or other users' processes or a reused pid. A run that fails with *address already in use* names who holds the port and offers **Stop It & Rerun**.
- **Clean Project Process Lifecycle** — Tracks child processes spawned inside each project's terminals and gracefully stops (asking first with **Stop and Close** / **Stop All and Quit**) when closing a project tab or quitting Scarp.

### Rich Diagrams, Markdown & Media Preview
- Integrated **`Code | Split | Preview`** live view with Fullscreen (`⤢` / `Esc`), smooth GPU-composited Pan/Zoom built for the trackpad (pinch to zoom at the fingers, two-finger scroll to pan, double-click for 100% / fit, `⌘+` / `⌘-` / `⌘0` over a diagram), hue-preserving Dark/Light mode, and SVG/PNG export for:
  - **PlantUML** (`.puml`, `.plantuml`, `.iuml` via local `plantuml` + Graphviz with automatic server fallback) and **Graphviz** (`@startdot`, `.dot`, `.gv` via local `dot` + Kroki fallback)
  - **Mermaid** (`.mmd`, `.mermaid`)
  - **Markdown** (`.md` with GFM, sanitized HTML/SVG, relative images, clickable workspace links, and live embedded PlantUML/Mermaid blocks that open in a zoomable view)
  - **CSV & Excel** (`.csv`, `.tsv`, `.xlsx`, `.xlsm`) as a table: automatic delimiter, sheet tabs, row filter, block copy, smooth with very long files. Excel files are read-only.
  - **SVG**, native **Image Viewer** (`.png`/`.jpg`/`.webp`/`.gif` with transparency checkerboard), **PDF Viewer** (`.pdf`), and **Audio/Video Player**.

### Remote SSH, Docker Services & Isolated Tools Manager
- **Multi-Project Tabs & Remote SSH** — Manage `~/.ssh/config`, connect via detached OpenSSH `ControlMaster` multiplexing with key or password sign-in (passwords in the OS keychain; works over plain SSH with zero install by default), and open remote folders as full project tabs (remote file tree, remembered folder picker, Quick Open, global search, remote Git, and remote SSH terminal).
- **Optional Remote Helper (`scarp-server`)** — Bundled, SHA-256-verified static Linux (`amd64`/`arm64`) helper running strictly over existing SSH stdio (no root, no open ports, exits on disconnect): unlocks fast server-side fuzzy Go to File & trigram search, live `inotify` file watching (with polling fallback), conflict-checked atomic saves, and remote LSP language servers (`⌘Click`, hover, completion, diagnostics across monorepos) with per-server **Ask / Auto / Never** control and seamless fallback to plain SSH.
- **2-Column Docker Services Panel** — Synced automatically to local Docker or the active Remote SSH server: Compose-grouped container tree (start/restart/stop stack or container), live streaming logs, Properties & Ports, Mounts, searchable Env inspector, `>_ Exec` terminal, and Images/Volumes tables.
- **Language Servers (`Settings → Language Servers`)** — Add any stdio LSP server (command, args, env, initializationOptions, settings, file extensions, highlighting), override or turn off the built-in ones, share per-project servers in `.scarp/lsp.json` (trusted projects only), and work in monorepos: each sub-project gets its own server and Python virtualenv. Clear not-found / crash status, Restart Language Servers and Reindex Project from the StatusBar.
- **Project Tools (`Settings → Project Tools`)** — Scarp detects the languages of the project and its sub-projects, lists every language server, formatter and debugger they need with its status, and offers **Install All** in one notification when some are missing (or **Not for This Project**).
- **Built-in Languages & Tools Manager** — Install and manage LSP servers (`pyright`, `gopls`, `typescript-language-server`, `svelteserver`, `rust-analyzer`), formatters (`ruff`, `prettier`, `goimports`), and debuggers (`dlv`, `debugpy`) inside Scarp's isolated tools directory without touching global system binaries.

### Themes, Flexible Layout, Security & Diagnostics
- **Theme Engine & Appearance** — **Dark / Light / System** modes with **18 built-in WCAG AA verified theme presets** (Default Dark/Light, Catppuccin, Dracula, Everforest, Gruvbox Material, Monokai, Nord, One Dark Pro / One Light, Tokyo Night / Day, Solarized Dark/Light, Vesper), custom background/foreground/accent overrides, **your own color themes (JSON) and icon packs (SVG)** reloaded live, four built-in icon packs, font settings, and UI scaling (`⌘+` / `⌘-` / `⌘0`).
- **Tool Windows: 4 Stripes, Dock & Float** — Drag-and-drop tool window buttons across four stripes (left top/bottom, right top/bottom) so left and right panes can be open simultaneously. Bottom tools (**Terminal**, **Run**, **Debug**, **Problems**, **Database**, **Docker**, **Ports**, **CI**, **Git**) each show only their own tabs and can be **docked bottom, left or right, or floated** by dragging the header, and the **Terminal, Run, Git, Problems, Ports, CI, Logs and Docker can move into their own window or together into one Tools Window with tabs** (e.g. on another monitor), terminals and run configurations still running; placement, sizes and the drag-to-reorder order of toolbar buttons are remembered, and each project tab keeps its own open tools and panels. With **Customizable Toolbars** (off by default) buttons can be hidden by right-click and the title bar's Git buttons dragged to its center. The main window reopens on the monitor, at the place and size, where you left it (on the main screen if that monitor is gone). The **Activity Log** opens from Notifications or **View → Activity Log**, the diagnostic **Logs** from **View → Logs**.
- **Project Tabs, Dialogs & Path Fields** — The open project tab is tinted with the project's color; projects can be removed from **Recent Projects** (title bar switcher and Welcome screen); Scarp can be the **default editor** for JSON, text, Markdown, YAML and other files opened from Finder (files outside projects open in a **Files** tab); dialogs share one look and move by their title bar; every file or folder path field has a button for the **native picker**; and **every delete, discard and reset asks for confirmation** in one consistent dialog.
- **AI Assistants (MCP)** — Let an AI client you connect read the CI pipelines and failed step logs of the projects open in Scarp, read only and without your tokens. Off by default: **Settings → Privacy & Security → AI Assistants (MCP)**, with a command to copy for Claude Code and a configuration for other clients.
- **Workspace Trust & Security Hardening** — Newly opened folders start in **Restricted Mode** (blocking automatic execution of project-local binaries like `node_modules/.bin` or `.venv/bin`, and every program a repository names in its own `.git/config` or hooks) until explicitly trusted (with parent-directory trust inheritance); strict HTML/SVG sanitization for previews and PR comments; atomic file writes; and HTTPS host/redirect/identity/SHA-256 verification on self-updates.
- **Memory & Storage Diagnostics (`Settings → Memory & Storage`)** — Live clickable StatusBar RAM meter with total footprint breakdown (Go backend, WebKit helper processes, LSP servers, terminal shells — accurately excluding user programs running inside terminals), 15-minute memory history chart & peaks, Go heap breakdown (symbol indexes, live heap, stacks, runtime, free held), actionable memory-freeing hints (`Run GC`, `Drop Inactive Indexes`), a **Memory Limit** choice for the Go process (Automatic 128 MB, Adaptive, up to No limit) with an optional warning when it runs short, disk storage cleanup, and opt-in `SCARP_PPROF=127.0.0.1:6060` runtime profiling.
- **Diagnostic Log, Logs tab & Export Logs** — Local `scarp.log` (on by default, one switch in Settings), viewable live in the **Logs** tab with level, Freezes and Processes filters and search, with errors, crashes, UI freezes and slow clicks plus what was busy at that moment, process lifecycle and slow git commands; secrets are masked. **Help → Export Logs…** packs every log and a short system description into one zip to send with a bug report.

---

## Keyboard Shortcuts (macOS)

| Category | Action | Shortcut |
| --- | --- | --- |
| **Search & Files** | Search Everywhere (Files, Symbols, Actions, Text) | `Double ⇧` |
| | Quick Open File | `⌘P` |
| | Go to Symbol | `⌥⌘O` |
| | Recent Files | `⌘E` |
| | Find Action | `⇧⌘A` |
| | Search & Replace in Project | `⇧⌘F` |
| | Open Project in New Tab | `⌘O` |
| | New File | `⌘N` |
| | New Scratch File (when Scratches are on) | `⇧⌘N` |
| | Save / Save All | `⌘S` / `⌥⌘S` |
| | Close Tab / Close Project | `⌘W` / `⇧⌘W` |
| **Navigation** | Go to Declaration / Definition | `⌘Click` / `⌘B` / `F12` |
| | Find Usages | `⇧F12` / `⌥F7` |
| | File Structure (Outline) | `⌘F12` |
| | Go to Line | `⌘L` |
| | Navigate Back / Forward | `⌘[` / `⌘]` |
| **Editing & Refactoring** | Quick Fix / Auto-Import | `⌥↵` |
| | Format File | `⌥⌘L` |
| | Rename Symbol | `⇧F6` |
| | Extract Function / Method | `⌥⌘M` |
| | Extract Variable | `⌥⌘V` |
| | Move Symbol to File | `F6` |
| | Duplicate Line / Selection | `⌘D` |
| | Delete Line | `⌘Backspace` |
| | Start New Line Below | `⇧Enter` |
| | Move Line Up / Down | `⇧⌥↑` / `⇧⌥↓` |
| | Toggle Comment | `⌘/` |
| | Find / Replace in File | `⌘F` / `⌘R` |
| | Add Cursor with Mouse | `⌥Click` |
| | Select Next Occurrence | `⌃G` |
| | Toggle Case (`UPPER` / `lower`) | `⇧⌘U` |
| | Split Editor Vertically | `⌘\` |
| **Git & Merge** | Commit Panel | `⌘K` |
| | Push Commits | `⇧⌘K` |
| | Update Project (`Fast-forward Only` / `Rebase` / `Merge`) | `⌘T` |
| | Git Log | `⌘9` |
| | Multi-Select Commits in Git Log | `⌘Click` / `⇧Click` |
| | Next / Prev Conflict in 3-Way Merge | `F7` / `⇧F7` |
| **Database & HTTP** | Run SQL Statement / Send HTTP Request | `⌘↵` |
| | Run All SQL Statements in Console | `⇧⌘↵` |
| **Run** | Run / Rerun Selected Configuration | `⌃R` (Linux, Windows: `Shift+F10`) |
| **Debugging** | Step Over / Step Into / Step Out | `F8` / `F7` / `⇧F8` |
| | Resume / Stop Debugger | `F9` / `⌘F2` |
| | Toggle Breakpoint | `⌘F8` |
| **Panels & App** | Project View | `⌘1` |
| | Built-in Terminal | `⌘\`` |
| | Run / Debug / Problems | `⌘4` / `⌘5` / `⌘6` |
| | Database / Docker | `⌘7` / `⌘8` |
| | Show / Hide Bottom Panel | `⌘J` |
| | Show / Hide Sidebar (outside the editor) | `⌘B` |
| | Previous / Next Project Tab | `⇧⌘[` / `⇧⌘]` |
| | Settings | `⌘,` |
| | Zoom In / Out / Reset (UI; over a diagram or image: zoom it, `⌘0` fits) | `⌘+` / `⌘-` / `⌘0` |

---

## Architecture

```text
scarp/
├── main.go                    # Wails v3 entrypoint, native menus, focus hooks & System Tray
├── memtune.go                 # Go soft memory limit (GOMEMLIMIT) & opt-in loopback pprof server
├── cmd/scarp-server/          # Optional static Linux remote helper binary (JSON-RPC over SSH stdio)
├── internal/
│   ├── workspace/             # Multi-workspace manager, file I/O, fsnotify, search, .editorconfig, settings & formatters
│   ├── git/                   # Git status, log, segmented graph, rebase, 3-way merge, reflog, remotes, CI & GitHub PRs
│   ├── gitaccounts/           # Git accounts (tokens in the OS keychain), per-project binding & sender enforcement
│   ├── database/              # PostgreSQL, MySQL/MariaDB & SQLite connections, SSH tunnels, keychain secrets, schema browser & SQL runner
│   ├── httpclient/            # .http/.rest parser, env & dynamic variable resolver, HTTP executor
│   ├── lsp/                   # JSON-RPC LSP client, project error checker, code actions, refactor & compact symbol index
│   ├── debug/                 # Visual DAP (Go dlv, Python debugpy) & Node.js V8 CDP debugger
│   ├── testrunner/            # Test discovery & runner per sub-project (go test, pytest/Django, vitest/jest/node --test, cargo test, custom)
│   ├── profiler/              # CPU & memory profiler (Go pprof, Python cProfile/tracemalloc, Node V8)
│   ├── preview/               # PlantUML, Graphviz dot, Mermaid, Markdown & local media server
│   ├── spreadsheet/           # Read-only Excel workbook reader for the table view, with size limits
│   ├── runconfig/             # Project Run Configurations (Scarp's folder or shared .scarp/run.json) & .env loader
│   ├── remote/                # ~/.ssh/config parser, ControlMaster pool, remote FS/Git, helper lifecycle & Docker
│   ├── remotehelper/          # Shared JSON-RPC protocol, scarp-server handlers (fs, trigram index, watch, LSP proxy), client & bundle
│   ├── terminal/              # Cross-platform PTY sessions (local shell, SSH, Docker exec) & process tree tracking
│   ├── lifecycle/             # Per-project background process stop & shutdown coordinator
│   ├── ports/                 # Listening TCP ports (lsof/ss), owner matching & guarded process stop
│   ├── trust/                 # Workspace Trust (Restricted Mode) persistence & path inheritance
│   ├── gitsafe/               # Neutralizes repo-defined git programs (filters, hooks, drivers) in untrusted repos
│   ├── history/               # Local History snapshot store
│   ├── tools/                 # Isolated Languages & Tools manager (LSPs, formatters & debuggers)
│   ├── diag/                  # Real-time footprint (app + WebKit + LSP + terminals), history chart, heap & storage diagnostics
│   ├── ci/                    # CI tool window backends (Woodpecker, GitHub Actions), pipelines, logs & deployments
│   ├── defaultapp/            # Default editor registration for file types (macOS, Windows)
│   ├── openwith/              # Files opened from Finder/Explorer handed to the running window
│   ├── toolwindow/            # Bottom tools in native windows of their own or the shared Tools Window
│   ├── applog/                # Diagnostic log (scarp.log) with masking & rotation
│   ├── memwatch/              # Go memory limit steps & short-of-memory detection
│   ├── cpupool/               # Shared CPU slots for search & indexing
│   ├── procgroup/             # Process groups so a stop reaches a command and all its children
│   ├── pyenv/                 # Python interpreter & virtualenv lookup per sub-project
│   ├── keyringerr/            # Plain-language system keychain errors
│   ├── buildfp/               # Backend fingerprint for frontend-only updates
│   ├── updater/               # GitHub Releases auto-updater with rate-limit fallback, SHA-256 & identity verification
│   ├── shellenv/              # Login-shell PATH & environment loader at startup
│   ├── pathpick/              # Native file/folder open & save dialogs for path fields
│   ├── trash/                 # Move to the system Trash / Recycle Bin (never a permanent delete)
│   ├── appearance/            # Custom color themes & icon packs from the config folder, validation & live reload
│   └── fsutil/                # Atomic file write helpers
├── frontend/
│   ├── src/
│   │   ├── App.svelte         # Main IDE layout, 4-stripe & dockable tool windows, keybindings & modal orchestration
│   │   └── lib/
│   │       ├── state/         # Svelte 5 runes IDE store (per-project isolated sessions & tool layout)
│   │       ├── editor/        # CodeMirror 6 wrapper, languages, indent guides, HTTP Client, diff block patches, 3-Way Merge & Previews
│   │       ├── database/      # Database store, SQL statement splitter, table filters & environment colors
│   │       ├── ci/            # CI tool window store & view helpers (pipelines, step logs)
│   │       ├── todo/          # TODO marker rules (comments only)
│   │       ├── git/           # Branch tree view, PR Markdown & unified diff/suggestion helpers
│   │       ├── terminal/      # ANSI renderer, clickable file:line links, smart log highlighter & Nerd Font fallback
│   │       ├── theme/         # 18 WCAG AA verified light/dark presets, custom themes & color mixing engine
│   │       ├── icons/         # icon registry and built-in icon packs (packs/<id>/manifest.json + SVGs)
│   │       ├── security/      # HTML/SVG & URL sanitization
│   │       ├── ui/            # Unified draggable Dialog primitive & PathInput (native picker)
│   │       ├── actions/       # Drag-to-reorder toolbars, portals for docked/floating tool windows
│   │       └── components/    # Git Log, PRs, Database, Commit, Rebase, Reflog, Remotes, Docker, SSH, Debug, Profiler, TODO & Settings
│   └── bindings/              # Auto-generated Wails v3 TypeScript bindings
└── build/                     # macOS / Linux / Windows packaging, DMG assets, app icon & tray icon
```

---

## Installation

**System requirements:** macOS 13 Ventura or later (Apple Silicon or Intel), or a Linux distribution with GTK4 & WebKitGTK 6.0.

### Option 1: Install on macOS via `.dmg` Installer (Recommended)

1. Download the latest macOS installer from **[GitHub Releases](https://github.com/fedigojs/scarp/releases/latest)**:
   - **Apple Silicon (M1 / M2 / M3 / M4):** `Scarp-darwin-arm64.dmg`
   - **Intel Mac:** `Scarp-darwin-amd64.dmg`
2. Double-click the downloaded `.dmg` file to open the installer window.
3. **Drag `Scarp` onto the `Applications` folder** inside the window.
4. Open **Scarp** from `/Applications` or Spotlight (`⌘Space → Scarp`). Releases are signed with a Developer ID and notarized by Apple, so macOS opens Scarp without a warning.
   - All **future updates** arrive automatically inside Scarp via one-click **`Update & Restart`** (with HTTPS host validation, SHA-256 checksum verification, bundle identity and signing team verification, and automatic quarantine cleanup).
   - Releases from before notarization are signed ad hoc, and Gatekeeper blocks their first launch. If you install one of those, clear the quarantine flag once in Terminal: `xattr -cr /Applications/Scarp.app`.
5. *(Optional)* Add the `scarp` CLI command to open any project from your terminal (`scarp .`):
   ```bash
   mkdir -p ~/.local/bin
   cat > ~/.local/bin/scarp <<'EOF'
   #!/usr/bin/env bash
   set -euo pipefail
   if [[ $# -eq 0 ]]; then
     open -a /Applications/Scarp.app
   else
     TARGET="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
     [[ -d "$1" ]] && TARGET="$(cd "$1" && pwd)"
     open -na /Applications/Scarp.app --args "$TARGET"
   fi
   EOF
   chmod +x ~/.local/bin/scarp
   ```

### Option 2: Install on Linux (`.deb`, `.rpm`, `.pkg.tar.zst`, or Portable `.tar.gz` with Auto-Update)

Download the Linux package from **[GitHub Releases](https://github.com/fedigojs/scarp/releases/latest)** (requires GTK4 & WebKitGTK 6.0, pre-installed or available on Ubuntu 24.04+, Debian 13+, Fedora 40+, Arch). On Omarchy, see [Option 3](#option-3-install-on-omarchy-arch-linux--hyprland).

- **Portable user install with one-click in-app `Update & Restart` (recommended for any distro):**
  ```bash
  mkdir -p scarp-install && tar -xzf Scarp-linux-amd64.tar.gz -C scarp-install
  ./scarp-install/install.sh
  ```
  Installs into `~/.local/bin/scarp` and adds the desktop launcher icon. Future releases update automatically inside Scarp via **`Update & Restart`**.
- **Debian / Ubuntu (`.deb`):**
  ```bash
  sudo apt install ./Scarp-linux-amd64.deb
  ```
- **Fedora / RHEL / AlmaLinux (`.rpm`):**
  ```bash
  sudo dnf install ./Scarp-linux-amd64.rpm
  ```
- **Arch Linux (`.pkg.tar.zst`):**
  ```bash
  sudo pacman -U ./Scarp-linux-amd64.pkg.tar.zst
  ```

The `.deb`, `.rpm` and `.pkg.tar.zst` packages install into `/usr/bin`, which Scarp can't write to: when a new release is out, Scarp says so and tells you which package to install the same way. Only the portable install updates itself.

### Option 3: Install on Omarchy (Arch Linux + Hyprland)

Scarp runs natively on Omarchy (Wayland, Hyprland). Pick **one** of the two ways and stick to it:

- **pacman package (system-wide, updated by hand):**
  ```bash
  cd ~/Downloads
  sudo pacman -U ./Scarp-linux-amd64.pkg.tar.zst
  ```
  pacman installs the `gtk4` and `webkitgtk-6.0` dependencies itself. To update, download the new `.pkg.tar.zst` and run the same command; to remove, `sudo pacman -R scarp`.
- **Portable install (for your user only, one-click `Update & Restart`):**
  ```bash
  sudo pacman -S --needed gtk4 webkitgtk-6.0
  mkdir -p scarp-install && tar -xzf Scarp-linux-amd64.tar.gz -C scarp-install
  ./scarp-install/install.sh
  ```
  If `~/.local/bin` is not on your `PATH`, the installer says so; the launcher entry works either way.

Then start **Scarp** from the Omarchy app launcher, or run `scarp .` in a project folder.

**What is different on Omarchy:**

- **Shortcuts use Ctrl.** Hyprland keeps the Super key for itself, so every `⌘` shortcut from this README is `Ctrl` on Linux (`Ctrl+P` Go to File, `Ctrl+Shift+K` Push, `Ctrl+K` Commit), and Scarp's menus and hints show them that way. **Run** the selected run configuration with `Shift+F10` (`Ctrl+R` is Find & Replace in the editor). In the terminal, copy and paste with `Ctrl+Shift+C` / `Ctrl+Shift+V`; `Ctrl+C` still interrupts the running command.
- **Windows are tiled.** Hyprland decides where Scarp's windows go (including a terminal opened in its own window), so the window position Scarp remembers on macOS has no effect there. Toggle floating with your Hyprland binding. For window rules, Scarp's class (Wayland `app_id`) is `io.github.fedigojs.Scarp`.
- **The menu bar** (File, Edit, Git…) sits at the top of the window, since Hyprland has no global menu bar. The Scarp icon appears in the Waybar tray.
- **Passwords and tokens** go to the system keyring (gnome-keyring, which Omarchy ships). If saving a Git account or CI token fails with *the system keyring is locked or not running*, unlock the **Login** keyring (for example in `seahorse`), or give it the same password as your user account so it unlocks when you sign in. Database passwords fall back to a private file (readable only by you) when no keyring is available.
- **NVIDIA:** Scarp turns off WebKit's DMA-BUF renderer by itself on NVIDIA GPUs, which prevents the blank white window those drivers cause. If the window still stays blank, start it with `WEBKIT_DISABLE_COMPOSITING_MODE=1 scarp`.

### Option 4: Install on Windows (Preview)

Download from **[GitHub Releases](https://github.com/fedigojs/scarp/releases/latest)** (Windows 10/11 x64; needs **Git for Windows** on `PATH` for Git features):

- **Installer:** `Scarp-windows-amd64-setup.exe` installs Scarp for the current user (no admin rights) with Start menu and desktop shortcuts, and installs the WebView2 runtime if it is missing.
- **Portable:** unpack `Scarp-windows-amd64.zip` anywhere and run `Scarp\scarp.exe`.

Both get one-click **Update & Restart** inside Scarp. The terminal uses PowerShell 7 when installed, else Windows PowerShell; cmd, Git Bash and WSL can be picked in **Settings → Terminal**. Windows builds are a preview, and the binaries are not code-signed yet, so Windows may show an "unknown publisher" warning on first launch.

---

## Building from Source

### Prerequisites

- **Go** `1.27.5+`
- **Node.js** `26` (Active LTS, see `frontend/.nvmrc`) and `npm`
- **Git** CLI (and **OpenSSH** / **Docker** CLI if using Remote SSH or Docker Services)
- **Wails v3 CLI** and **Task**:
  ```bash
  go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0   # the version pinned in go.mod
  brew install go-task   # or see https://taskfile.dev/installation/
  ```

### Run in Development Mode

```bash
git clone https://github.com/fedigojs/scarp.git
cd scarp
npm --prefix frontend install
task dev
```

`task dev` starts Vite HMR alongside Go live rebuilds and opens Scarp in the current directory (override with `DIR=/path/to/project task dev`).

### Build & Install on macOS (App, CLI & `.dmg` Installer)

```bash
task install    # Builds & installs /Applications/Scarp.app + ~/.local/bin/scarp CLI
task dmg        # Builds a distributable drag-to-Applications installer at bin/Scarp.dmg
```

Once installed, open any repository from your terminal:

```bash
scarp .
scarp /path/to/project
```

### Build for Linux / Windows

```bash
task build      # Build native binary for current OS
task package    # Create platform package
```

### Run Tests, Linters & Type Checks

```bash
go vet ./...
go test -race -count=1 ./internal/...
golangci-lint run ./...
npm --prefix frontend run check
npm --prefix frontend test
npm --prefix frontend run lint
npm --prefix frontend run format:check
```

Postgres and MySQL tests run only against disposable servers; see [Live Database Tests](CONTRIBUTING.md#live-database-tests).

### Publishing a Release (Auto-Update, macOS `.dmg`, Linux & Windows Packages)

Installed copies of Scarp automatically check GitHub Releases for newer versions (with a rate-limit-free fallback if the GitHub REST API returns HTTP 403/429) and offer one-click **Update & Restart**:

```bash
task release V=1.3.0    # or: task release:patch / task release:minor
```

This runs quality checks, bumps `VERSION` and `Info.plist`, tags `v1.3.0`, and pushes to GitHub where `.github/workflows/release.yml` builds macOS (`arm64`/`amd64` `.dmg` & `.zip`), Linux (`amd64` `.deb`, `.rpm`, pacman `.pkg.tar.zst`, `.tar.gz`), Windows (`amd64` installer `.exe` & portable `.zip`), and `checksums.txt`, plus the frontend on its own (`Scarp-frontend.tar.gz` and `frontend.json` with the backend fingerprint). With **Update Without Restarting** on (Settings, off by default), a release that changed only the interface is applied by reloading the windows instead of restarting.

---

## Data & Privacy

Scarp is **100% local-first** with zero telemetry, analytics, or cloud accounts. On macOS, application state lives under `~/Library/Application Support/scarp/` (on Linux: `~/.config/scarp/`):

| Data | Location |
| --- | --- |
| Settings, open projects & remote folders | `<ConfigDir>/scarp/` |
| Trusted workspace roots | `<ConfigDir>/scarp/trusted-projects.json` (`0600`) |
| Database connections (secrets in the OS keychain) | `<ConfigDir>/scarp/db-connections.json`, SSH host keys in `<ConfigDir>/scarp/known_hosts` |
| Git accounts (tokens in the OS keychain) | `<ConfigDir>/scarp/git-accounts.json` |
| GitHub token pasted in the Pull Requests panel | `<ConfigDir>/scarp/github-token` (`0600`) |
| Project Run Configurations | `<ConfigDir>/scarp/runconfigs/` (shared ones in `<project>/.scarp/run.json`) |
| Local History snapshots | `<ConfigDir>/scarp/local-history/` |
| Scratches (off by default) | The folder you choose in Settings → Files & General; Scarp writes only your files there |
| Managed LSP servers, formatters & debuggers | `<ConfigDir>/scarp/tools/` |
| Your language servers (Settings → Language Servers) | `<ConfigDir>/scarp/language-servers.json` |
| Your color themes ([format](docs/THEMES.md)) | `<ConfigDir>/scarp/themes/*.json` |
| Your icon packs ([format](docs/THEMES.md)) | `<ConfigDir>/scarp/icons/<pack>/` |
| Project language servers (trusted projects only) | `<project>/.scarp/lsp.json` |
| SSH ControlMaster sockets (temporary) | `$TMPDIR/scarp-ssh-ctl/` |
| Socket for connected AI clients (only while turned on) | `<ConfigDir>/scarp/mcp/` |
| Diagnostic logs (`scarp.log`, `git.log`, `crash.log`) | `~/Library/Logs/Scarp/` |

Every cache can be inspected and cleared directly inside **`Settings → Memory & Storage`**.

---

## Contributing

Contributions, bug reports, and pull requests are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup, Wails binding regeneration, linters, formatters, and Lefthook git hooks.

## License

Scarp is open-source software licensed under the [MIT License](LICENSE).
