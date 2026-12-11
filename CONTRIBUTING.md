# Contributing to Scarp

Thank you for your interest in contributing to **Scarp**!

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
