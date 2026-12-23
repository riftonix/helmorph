## 1. Extract pruning

- [ ] 1.1 Move pruning and its private helpers to `internal/optimizer`. Preserve the existing base-coverage checks, traversal order and rollback, and run the existing pruning tests through the new entry point.
- [ ] 1.2 Wire the operation into the existing `Convert` call site. Check the same overlays and full-set verification with and without base values, and run `go test ./...` and `openspec validate extract-overlay-pruning --strict`.
