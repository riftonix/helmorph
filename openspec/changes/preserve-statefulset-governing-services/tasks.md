## 1. Governing Service handling

- [ ] 1.1 Add raw chart regressions for a portless StatefulSet without a Service key (render error) and a StatefulSet with a port (unexpected generated Service). Make the synthetic StatefulSet probe render with its governing Service suppressed. Verify it captures base defaults without leaking synthetic keys.
- [ ] 1.2 Resolve the effective governing Service key and suppress auto-generation during native mapping. Replace the existing StatefulSet fallback test with verified native conversion in both modes. Cover portless and ported workloads, base and no-base inputs, a distinct `serviceName`, a conflicting base name, and reuse of an already disabled base Service.
- [ ] 1.3 Cover preservation of a native governing Service over a disabled base entry, a Service emitted through fallback, and same-name Services in another namespace. Verify exact resource counts, obsolete suppression removal after fallback, and no spurious diagnostics after pruning.

## 2. Naming and final verification

- [ ] 2.1 Add the `releasePrefix: "-"` retry before reporting a governing Service prefix failure. Verify `prototype-db` referring to `storage`, a combined `nameOverride` retry, and rejection under an explicit nonempty base prefix. Verify that failed guesses leave overlay, base and diagnostics intact, and that retries recompute keys and Service suppression.
- [ ] 2.2 Run `go test ./...` and `openspec validate preserve-statefulset-governing-services --strict`. Verify accepted overlays against the full input with the original base layers.
