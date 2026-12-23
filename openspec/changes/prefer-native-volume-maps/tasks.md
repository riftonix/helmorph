## 1. Native representations and scoped overrides

- [ ] 1.1 Build map and list candidates from workload volumes and each main or init container's mounts. Test literal keys, duplicate identities, immutability of source values and independent choices across fields.
- [ ] 1.2 Implement the CUE override rules and mixed candidates. Test scope precedence, same-path recursive merge, `null` in each supported map, same-scope key conflicts including nulls, and collisions with retained lists. Verify typed `cache` can be removed or replaced by a raw `downwardAPI` list item while retaining typed `data`.

## 2. Candidate selection and verification

- [ ] 2.1 Try map, list and supported mixed choices before fallback or a strict error. Test independent choices with inherited `a` and `/a`, the literal mount path without base values, and stable ordering for additions after an inherited map or list. Exercise the same candidate logic during naming retries and failure isolation.
- [ ] 2.2 Verify mixed round trips for removing inherited `a` and `/a` while retaining `z`, `b` and `/z`, `/b` in order, and for moving unchanged `a` and `/a` into the middle of those lists. Cover existing companion lists and both container groups. Assert required nulls and companion lists survive pruning and verify the serialized overlay with the original base layers.
- [ ] 2.3 Verify deterministic retries, no duplicate equivalent renders within the same context, and preservation of matching independent choices. Run `go test ./...` and `openspec validate prefer-native-volume-maps --strict`.
