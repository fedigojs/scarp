## What does this change?

<!-- A short description of the change and why it is needed. Link the issue: "Fixes #123". -->

## How was it tested?

<!-- Commands you ran, platforms you checked, screenshots for UI changes. -->

## Checklist

- [ ] `go vet ./...` and `go test -race -count=1 ./internal/...` pass
- [ ] `npm --prefix frontend run check` and `npm --prefix frontend run build` pass with 0 errors and 0 warnings
- [ ] Wails bindings are regenerated if Go service methods or types changed
- [ ] Commit messages follow Conventional Commits
- [ ] I have read and signed the [Contributor License Agreement](https://github.com/fedigojs/scarp/blob/main/CLA.md) (the CLA bot will ask on your first PR)
