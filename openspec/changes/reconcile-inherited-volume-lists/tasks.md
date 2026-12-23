## 1. Reconcile shared list candidates

- [ ] 1.1 Track contributing scopes and try local, family and generic choices in that order. Verify partial retention, full clears, restoration for both container groups, and a generic list shared by a Deployment and a Job.
- [ ] 1.2 Verify that shared edits and local restorations are accepted or rejected together, unrelated values stay in place, and a changed native workload set recomputes the affected choices. Round-trip a generated overlay with the original base layers. Run `go test ./...` and `openspec validate reconcile-inherited-volume-lists --strict`.
