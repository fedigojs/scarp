<p align="center">
  <img src="build/appicon.png" alt="Scarp" width="112" height="112" />
</p>

<h1 align="center">Scarp</h1>

<p align="center">
  <strong>A fast, lightweight native code editor &amp; IDE built with Go, Wails v3, and Svelte 5.</strong><br/>
  First-class Git &amp; 3-Way Merge, Remote SSH projects, Docker Services, Split Terminals, and an isolated built-in LSP manager — in ~150 MB of RAM.
</p>

<p align="center">
  <img alt="Go 1.27" src="https://img.shields.io/badge/Go-1.27.5-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="Wails v3" src="https://img.shields.io/badge/Wails-v3.1-DF0000?style=flat-square" />
  <img alt="Svelte 5" src="https://img.shields.io/badge/Svelte-5-FF3E00?style=flat-square&logo=svelte&logoColor=white" />
  <img alt="CodeMirror 6" src="https://img.shields.io/badge/CodeMirror-6-D30707?style=flat-square" />
  <img alt="License: GPL v3" src="https://img.shields.io/badge/License-GPLv3-3574F0?style=flat-square" />
</p>

---

## Why Scarp?

Modern editors often force a trade-off: heavyweight JVM-based IDEs offer deep Git tooling (Interactive Rebase, 3-Way Merge, Commit trees, Local History) at the cost of high memory usage and slow startup, while browser-runtime editors consume gigabytes of RAM and ship minimal Git UIs.

**Scarp** combines a native Go backend with a thin Svelte 5 + CodeMirror 6 frontend inside the OS WebView (no bundled Chromium, no JVM):

- **~150 MB RAM footprint** across multiple open projects, with a live built-in **Memory & Storage Diagnostics** screen.
- **Focused modern dark & light ergonomics**, familiar keyboard shortcuts, multi-project tabs, and zero-telemetry local-first design.
- **Built for daily backend, frontend, and DevOps work** — local repos, Remote SSH servers, and Docker Compose stacks side by side.

---

## Features

### First-Class Git & Version Control
- **3-Pane Git Log (`⌘9`)** — Branch rail (Local, Remote, Tags) with ahead/behind/merged badges, commit graph with `HEAD` indicator and unpushed commit tint, changed files tree, and side-by-side commit diffs. Filter by branch, author, date, path, hash, regex, or case sensitivity.
- **Maximizable 3-Way Merge Window** — Dedicated floating/fullscreen (`⤢`) 3-pane merge tool (**Left / Result / Right**) backed by a Myers 3-way diff engine (no raw `<<<<<<<` conflict markers):
  - Smooth interactive **SVG Bezier connector ribbons** between Left↔Result and Result↔Right.
  - Gutter action arrows (**`»`**, **`«`**, **`×`**, plus **`+»`** / **`«+`** to append both sides in either order).
  - **`«» Apply Non-Conflicting`** magic button to apply all blue/green changes in one click, leaving only true red conflicts.
  - Full live editing + `Undo`/`Redo` in the center Result pane, synchronized scrolling, and conflict file switcher.
- **Interactive Rebase** — 2-pane modal (*Interactively Rebase from Here*) supporting `pick`, `reword`, `squash`, `fixup`, `drop`, multi-squash, and commit reordering.
- **Conflict Safety Gate & Mid-Resolution Abort** — Nothing is committed or finalized until conflicts are resolved; one-click **Abort & Rollback** safely restores the repo during rebase, merge, cherry-pick, or revert and reloads open editor tabs.
- **Commit & Push Flow (`⌘K`, `⇧⌘K`)** — Directory-grouped Commit tree with Unversioned Files, partial hunk staging, Stash preview & apply, Git Console log, and a 2-pane Push Commits dialog with tag push and Force Push.
- **Inline Git Blame (Annotate) & Gutter Hunks** — Click any gutter change bar to preview and revert individual hunks; click blame annotations to jump directly to the commit in Git Log.
- **Local History** — Automatic local file snapshots on save with diff inspection and one-click rollback, independent of Git.

### Code Editor & Navigation
- **CodeMirror 6 Editor** — Syntax highlighting for Go, Python, TypeScript/JS, JSX/TSX, Svelte, Rust, HTML, CSS, JSON, YAML, SQL, Markdown, plus DevOps & config files (**Shell**, **Dockerfile**, **TOML**, **Nginx**, **`.env`/INI**, **Makefile**, **XML/SVG/plist**, **Diff/Patch**).
- **Ergonomic Code Editing** — Vertical **Indent Guides**, `Alt+Click` multicursor, `⌘D` duplicate line, `⌘Backspace` delete line, `⇧Enter` new line below, `⇧⌥↑/↓` move line, `⌘R` Find & Replace, `⌃G` select next occurrence, `⇧⌘U` toggle case, smart `⌘/` comments, and a full editor right-click context menu.
- **Code Formatting (`⌥⌘L`)** — Built-in JSON formatter plus automatic detection of `goimports`/`gofmt`, `ruff`/`black`, `prettier`, and `rustfmt` (project-local, Scarp-managed, or system).
- **Fast Code Intelligence & Quick Fixes (`⌥↵`)** — Parallel in-memory workspace symbol indexer for instant **`⌘Click` / `⌘B` Go-to-Declaration** (import- and re-export-aware for Python, TypeScript, and Go), **Quick Fix & Auto-Import (`⌥↵`)** (LSP Code Actions + instant index-based auto-imports), **Find Usages (`⇧F12`)**, **File Structure (`⌘F12`)**, **Navigate Back/Forward (`⌘[` / `⌘]`)**, and **Search Everywhere (`Double ⇧`)**.
- **Smart Refactoring** — **Rename Symbol (`⇧F6`)**, **Extract Function / Method (`⌥⌘M`)** with automatic parameter & return-value inference, **Extract Variable (`⌥⌘V`)**, and **Move Symbol to File (`F6`)** with automatic import insertion.
- **Built-in Test Runner** — Inline green **`▶`** run/debug gutter buttons next to every `pytest`, `go test`, and `vitest`/`jest` test, plus a dedicated **Tests** bottom panel with live pass/fail tree, durations, filtering, and failure tracebacks.
- **Visual Debugger (Go, Python, TypeScript/JS)** — Click the editor gutter to set red breakpoints, step through **Go** (`dlv` via DAP), **Python** (`debugpy` via DAP), and **TypeScript/JavaScript** (native Node.js V8 Inspector CDP with `--experimental-strip-types` — zero extra adapter install!) apps & tests (`F8` Step Over, `F7` Step Into, `⇧F8` Step Out, `F9` Continue), inspect Call Stack frames, expand Local Variables, and evaluate expressions live in the **Debug** panel.
- **Project-Wide Code Error Checker (Go, Python, TypeScript)** — One-click full-workspace error scan in the **Problems** panel (`▶ Check Project Errors`, or targeted `Go` / `Py` / `TS` checks) running `go vet ./...`, Python `ruff` / `pyright` / stdlib `ast.parse`, and TypeScript `tsc --noEmit`, feeding diagnostics directly into the **Problems** list and inline editor squiggles.
- **Built-in CPU & Memory Profiler (Go, Python, TypeScript/JS)** — Profile the active file or test right from the **Profiler** bottom panel or editor context menu using Go `pprof` (`-cpuprofile` / `-memprofile`), Python stdlib `cProfile` & `tracemalloc`, and Node.js V8 `--cpu-prof` & `--heap-prof`, complete with Self/Total heat bars, `My Code` filtering, sorting, and one-click `file:line` jump to hotspots.
- **Rich Diagrams, Markdown & Media Preview** — Integrated **`Code | Split | Preview`** live view for **PlantUML** (`.puml`, `.plantuml`, `.iuml` via local `plantuml`+Graphviz with native Dark/Light mode, Pan/Zoom, and SVG/PNG export + automatic server fallback), **Mermaid** (`.mmd`, `.mermaid`), **Markdown** (`.md` with full GFM, relative images, clickable workspace links, and embedded live PlantUML/Mermaid code blocks), **SVG**, plus a native **Image Viewer** (`.png`/`.jpg`/`.webp`/`.gif` with Pan/Zoom & transparency checkerboard), **PDF Viewer** (`.pdf`), and **Audio/Video Player**.
- **Split Editor (`⌘\`) & Multi-Row File Tabs** — Live content sync when the same file is open in both panes; optional multi-row tab bar so open files never disappear off-screen.
- **Global Search & Replace (`⇧⌘F`)** — Regex, case-sensitive, and glob-filtered search/replace across local and remote projects.
- **Automatic Background Autosave** — Silent background save on native app focus-loss/minimize, tab/project switch, before Git operations, and on typing idle (all configurable in Settings).
- **Interactive StatusBar** — Clickable Git branch, Problems counter, LSP status, `Ln/Col` (`Go to Line`), Indentation cycler (`Spaces: 2/4`, `Tabs: 4`), `Wrap` toggle, background task progress bar, and live RAM meter.

### Built-in Languages & Tools Manager
- Manage language servers and formatters directly from **`Settings → Languages & Tools`** (or click `LSP: ...` in the StatusBar):
  - **LSP:** Python (`pyright`), Go (`gopls`), TypeScript/JS (`typescript-language-server`), Svelte (`svelteserver`), Rust (`rust-analyzer`).
  - **Formatters (`⌥⌘L`):** Python (`ruff`), Prettier (`prettier`), Go Imports (`goimports`).
  - **Visual Debuggers:** Go (`dlv` / Delve), Python (`debugpy`), TypeScript/JavaScript (built-in Node.js V8 Inspector).
- Installs into Scarp's isolated directory (`~/Library/Application Support/scarp/tools/`) without modifying global system binaries, automatically activates on open tabs, and falls back to workspace symbol + current-file completion when no LSP is running.

### Multi-Project Tabs & Remote SSH Development
- **Multi-Project Tabs** — Open multiple local and remote repositories in equal-width project tabs with isolated open files, Git state, search state, and terminals.
- **Remote SSH Config & Full Remote Projects** — Manage `~/.ssh/config` visually or edit it raw; connect using detached OpenSSH `ControlMaster` connection multiplexing (zero remote agent installation required!).
- Open any remote folder as a **full project tab** with remote file tree, folder picker with remembered directories, Quick Open (`⌘P`), remote search (`⇧⌘F`), remote Git status/diff/commit/push/pull, and an SSH terminal pre-opened in the project directory.

### Split Terminal & Docker Services
- **Per-Project Split Terminal (`⌘\``)** — Integrated `xterm.js` PTY shells isolated per open project (background project shells stay alive when switching projects and terminate cleanly on project close), with recursive **Split Right** & **Split Down**, draggable resizers, SSH shells, and Docker `exec` shells.
- **2-Column Docker Services Panel** — Automatically synced to your local Docker daemon or active Remote SSH server:
  - Left column: Compose-grouped container tree (start/restart/stop per stack or container) + Images & Volumes sections.
  - Right column: live streaming container logs (with filter & pause), Properties & Ports, Mounts, searchable Env inspector, `>_ Exec` terminal, and full Images/Volumes tables.

### Memory & Storage Diagnostics
- Live clickable RAM indicator in the bottom-right StatusBar opens **`Settings → Memory & Storage`**:
  - Real-time process-tree RSS breakdown (Main process, WebView, LSP servers, Terminals, Go heap & goroutines).
  - Per-project breakdown: LSP RAM, Symbol Index RAM (`Drop Index`), Editor Buffers, and Local History disk usage.
  - On-disk storage inspection & cleanup for Local History, Managed Language Tools, App Settings, and WebKit Cache, plus manual `Run GC`.

---

## Keyboard Shortcuts (macOS)

| Category | Action | Shortcut |
| --- | --- | --- |
| **Search & Files** | Search Everywhere (Files, Symbols, Actions, Text) | `Double ⇧` |
| | Quick Open File | `⌘P` |
| | Recent Files | `⌘E` |
| | Find Action | `⇧⌘A` |
| | Search & Replace in Project | `⇧⌘F` |
| | Open Project in New Tab | `⌘O` |
| **Navigation** | Go to Declaration / Definition | `⌘Click` / `⌘B` |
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
| | Update Project (`Rebase` / `Merge`) | `⌘T` |
| | Git Log | `⌘9` |
| | Next / Prev Conflict in 3-Way Merge | `F7` / `⇧F7` |
| **Debugging** | Step Over / Step Into / Step Out | `F8` / `F7` / `⇧F8` |
| | Resume / Stop Debugger | `F9` / `⌘F2` |
| **Panels & App** | Project View | `⌘1` |
| | Built-in Terminal | `⌘\`` |
| | Settings | `⌘,` |
| | Zoom In / Out / Reset | `⌘+` / `⌘-` / `⌘0` |

---

## Architecture

```text
scarp/
├── main.go                    # Wails v3 entrypoint, native menus, focus hooks & System Tray
├── internal/
│   ├── workspace/             # Multi-workspace manager, file I/O, fsnotify watcher, search, settings & formatter
│   ├── git/                   # Git status, log, branches, rebase, 3-way conflict stages, diff, blame & push
│   ├── lsp/                   # JSON-RPC LSP client + parallel in-memory workspace symbol indexer
│   ├── tools/                 # Isolated Languages & Tools manager (LSPs & formatters + macOS PATH discovery)
│   ├── remote/                # ~/.ssh/config parser, ControlMaster pool, remote FS/Git & Local/Remote Docker
│   ├── terminal/              # Cross-platform PTY sessions (local shell, SSH, Docker exec)
│   ├── history/               # Local History snapshot store
│   └── diag/                  # Real-time process-tree RSS & disk storage diagnostics
├── frontend/
│   ├── src/
│   │   ├── App.svelte         # Main IDE layout, global keybindings & modal orchestration
│   │   └── lib/
│   │       ├── state/         # Svelte 5 runes IDE store (per-project isolated sessions)
│   │       ├── editor/        # CodeMirror 6 wrapper, languages, indent guides, 3-way diff & Merge window
│   │       └── components/    # Git Log, Commit, Rebase, Push, Terminal splits, Docker, Remote SSH, Settings
│   └── bindings/              # Auto-generated Wails v3 TypeScript bindings
└── build/                     # macOS / Linux / Windows packaging, app icon & tray icon
```

---

## Installation

### Option 1: Install on macOS via `.dmg` Installer (Recommended)

1. Download the latest macOS installer from **[GitHub Releases](https://github.com/fedigojs/scarp/releases/latest)**:
   - **Apple Silicon (M1 / M2 / M3 / M4):** `Scarp-darwin-arm64.dmg`
   - **Intel Mac:** `Scarp-darwin-amd64.dmg`
2. Double-click the downloaded `.dmg` file to open the installer window.
3. **Drag `Scarp` onto the `Applications` folder** inside the window.
4. **First-time launch (unsigned open-source build):** because Scarp is not yet notarized with a paid Apple Developer certificate, macOS Gatekeeper may warn on the very first launch. Clear the quarantine flag once in Terminal:
   ```bash
   xattr -cr /Applications/Scarp.app
   ```
5. Open **Scarp** from `/Applications` or Spotlight (`⌘Space → Scarp`).
   - All **future updates** arrive automatically inside Scarp via one-click **`Update & Restart`** (with SHA-256 verification and automatic quarantine cleanup).
6. *(Optional)* Add the `scarp` CLI command to open any project from your terminal (`scarp .`):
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

### Option 2: Install on Linux (`.deb`, `.rpm`, or Portable `.tar.gz` with Auto-Update)

Download the Linux package from **[GitHub Releases](https://github.com/fedigojs/scarp/releases/latest)** (requires GTK4 & WebKitGTK 6.0, pre-installed or available on Ubuntu 24.04+, Debian 13+, Fedora 40+, Arch):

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

---

## Building from Source

### Prerequisites

- **Go** `1.27.5+`
- **Node.js** `20+` and `npm`
- **Git** CLI (and **OpenSSH** / **Docker** CLI if using Remote SSH or Docker Services)
- **Wails v3 CLI** and **Task**:
  ```bash
  go install github.com/wailsapp/wails/v3/cmd/wails3@latest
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

### Run Tests & Type Checks

```bash
go vet ./...
go test -race -count=1 ./internal/...
npm --prefix frontend run check
```

### Publishing a Release (Auto-Update & `.dmg` Installers)

Installed copies of Scarp automatically check GitHub Releases for newer versions and offer one-click **Update & Restart** (with SHA-256 checksum verification):

```bash
task release V=1.0.1    # or: task release:patch / task release:minor
```

This runs all tests, bumps `VERSION` and `Info.plist`, tags `v1.0.1`, and pushes to GitHub where `.github/workflows/release.yml` automatically builds:
- `Scarp-darwin-arm64.dmg` & `Scarp-darwin-amd64.dmg` (styled drag-to-Applications macOS installers)
- `Scarp-darwin-arm64.zip` & `Scarp-darwin-amd64.zip` (in-app auto-updater archives)
- `checksums.txt` (SHA-256 checksums for every artifact)

---

## Data & Privacy

Scarp is **100% local-first** with zero telemetry, analytics, or cloud accounts. On macOS, all application state is stored under:

| Data | Location |
| --- | --- |
| Settings, open projects & remote folders | `~/Library/Application Support/scarp/` |
| Local History snapshots | `~/Library/Application Support/scarp/local-history/` |
| Managed LSP servers & formatters | `~/Library/Application Support/scarp/tools/` |
| SSH ControlMaster sockets (temporary) | `$TMPDIR/scarp-ssh-ctl/` |

Every cache can be inspected and cleared directly inside **`Settings → Memory & Storage`**.

---

## Contributing

Contributions, bug reports, and pull requests are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for development guidelines and how to regenerate Wails bindings. First-time contributors are asked to sign the [Contributor License Agreement](CLA.md); the CLA bot guides you through it on your first pull request.

Looking for a place to start? Check the issues labelled [`good first issue`](https://github.com/fedigojs/scarp/labels/good%20first%20issue).

## License

Copyright © 2026 Igor Fedianin.

Scarp is free software: you can redistribute it and/or modify it under the terms of the [GNU General Public License v3.0](LICENSE) as published by the Free Software Foundation. If you distribute a modified version, you must publish its source code under the same license.

Releases up to and including **v1.0.4** were published under the MIT License, and those releases stay under MIT. Everything after v1.0.4 is GPLv3.

### Trademark

The GPL covers the code, not the name. **"Scarp"** and the Scarp logo are trademarks of Igor Fedianin. Forks must use a different name and logo; see [TRADEMARKS.md](TRADEMARKS.md).
