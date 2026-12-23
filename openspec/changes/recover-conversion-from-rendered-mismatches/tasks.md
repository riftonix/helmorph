## 1. Correct excess rendered entries

- [ ] 1.1 Propose one scoped correction from a decoded mismatch. Inject unavailable probe results; verify duplicate import removal and scoped volume and mount suppression, including entries absent from the overlay and mounts in both groups. Cover intentional repeats, unequal same-name entries, ambiguous keys and inherited lists, and assert no extra render without base values, decoded evidence or a safe edit.

## 2. Resolve remaining failures

- [ ] 2.1 Use attributable residual mismatches for fallback selection after other native alternatives. Verify `web` stays native while `worker` falls back for `stdin: false`, and that rebuilds preserve original fields. Cover clean isolation on ambiguous, rejected or failed corrections, final diagnostics, and strict failure with empty stdout.
- [ ] 2.2 Verify the combined probe and list-reconciliation scenario: duplicate shared `REGION` is shadowed locally, `public` appears once, and the unrelated unwanted family `cache` list is cleared. Run `go test ./...` and `openspec validate recover-conversion-from-rendered-mismatches --strict`.
