## 1. Probe environment inheritance

- [ ] 1.1 Extend probe triggers and per-group capture; select the synthetic workload by identity. Check templated defaults, family shorthand, opted-in groups, and standard references with generated ConfigMaps and Secrets and auto-checksums disabled in the probe only.
- [ ] 1.2 Retry a failed opted-in workload probe once with distinct input name sets per group. Cover the `REGION` and `public` case, different name sets, an absent group, visible family entries, unconfirmed values remaining local, other families retaining their results, and no retry on decode or identity failures. Assert placeholders never reach the overlay.

## 2. Reconcile variables and imports

- [ ] 2.1 Implement local map replacements and null suppressions and family variable overrides. Verify shadowed and re-exposed variables, templated keys, order, repeated names, and exact absent, empty and null entry shapes. Cover moving a family variable while restoring it for another workload.
- [ ] 2.2 Adjust group opt-ins, family imports and selected keys only as needed. Check each whole-source field with nonempty and empty family lists, selected ConfigMap and Secret keys, `valueFrom`, both container groups, rollback of rejected edits, and the full real checksum render. Round-trip generated environment overrides through `verify` with the original layers. Run `go test ./...` and `openspec validate reconcile-shared-environment --strict`.
