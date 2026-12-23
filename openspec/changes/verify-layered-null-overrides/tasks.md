## 1. Check the existing layered contract

- [ ] 1.1 Add CLI verification cases for manually authored scoped nulls across base layers and an overlay. Check retained entries, mismatch after removing one override, same-path replacement by null, a later user-layer replacement, and Helm coalescing of a chart-defaulted key. Run `go test ./...` and `openspec validate verify-layered-null-overrides --strict`.
