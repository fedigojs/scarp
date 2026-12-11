# Contributing to Scarp

Thank you for your interest in contributing to **Scarp**!

## Before You Start

- **License.** Scarp is licensed under the [GNU GPL v3.0](LICENSE). By contributing, you agree that your work is distributed under it.
- **Contributor License Agreement.** On your first pull request, the CLA bot will ask you to sign the [CLA](CLA.md) by posting a comment. You keep the copyright to your code; the CLA lets the maintainer keep licensing decisions in one place. Pull requests can only be merged once the CLA check is green.
- **Name and logo.** The code is free, the "Scarp" name and logo are not. If you plan to ship your own fork, read [TRADEMARKS.md](TRADEMARKS.md).
- **Bigger changes.** For a new feature or a large refactor, please open an issue first so we can agree on the approach before you invest time in it.
- **Security issues.** Please report them privately via [Security → Report a vulnerability](https://github.com/fedigojs/scarp/security/advisories/new), not as a public issue.

## Finding Something to Work On

- [`good first issue`](https://github.com/fedigojs/scarp/labels/good%20first%20issue): small, well-described tasks that are a good way to learn the codebase.
- [`help wanted`](https://github.com/fedigojs/scarp/labels/help%20wanted): tasks where the maintainer would especially welcome help.

Comment on an issue before you start, so two people don't work on the same thing.

## Development Setup

1. Install prerequisites:
   - Go `1.27.5+`
   - Node.js `20+` & `npm`
   - Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@latest`
   - [Task](https://taskfile.dev/) (`brew install go-task`)
2. Install frontend dependencies:
   ```bash
   npm --prefix frontend install
   ```
3. Start development mode with hot reload:
   ```bash
   task dev
   ```

## Regenerating Wails TypeScript Bindings

Whenever you add or modify exported methods or types on any Go service in `internal/*`, regenerate bindings before building:

```bash
wails3 generate bindings -ts -d frontend/bindings
```

## Quality Checks

Before opening a pull request, please ensure all checks pass with **0 errors and 0 warnings**:

```bash
go vet ./...
go test -race -count=1 ./internal/...
npm --prefix frontend run check
npm --prefix frontend run build
```

### Test Isolation Note
Any Go test that initializes `workspace.NewService`, `history.NewService`, `remote.NewService`, or `tools.NewService` must isolate `HOME` using `t.Setenv("HOME", t.TempDir())` so tests never touch the developer's local `Application Support/scarp` state.

## Commit Style

We use [Conventional Commits](https://www.conventionalcommits.org/) in English (`feat:`, `fix:`, `perf:`, `style:`, `refactor:`, `docs:`, `chore:`).

## Pull Request Process

1. Fork the repository and create a branch from `main`.
2. Keep each pull request focused on one change. Fill in the pull request template.
3. Make sure all quality checks above pass.
4. Sign the CLA when the bot asks (once per contributor).
5. The maintainer aims to give a first review within a few days. Small fixes are usually merged quickly.
