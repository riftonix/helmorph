## 1. Extract current probing and subtraction

- [ ] 1.1 Move probe planning and interpretation into `internal/basevalues` and wire workload descriptors, disablements and rendering from the existing owners. Verify existing workload probe behavior, conditional `extraDeploy` detection and error handling.
- [ ] 1.2 Move additive subtraction and family clear calculation while preserving pre-CUE subtraction, aggregation across mapped resources and original fallback manifests. Keep `internal/basevalues` free of dependencies on `internal/mapping` and the Helm SDK. Run existing mapping and conversion regressions for overlay, fallback and diagnostics, then `go test ./...` and `openspec validate extract-basevalues --strict`.
