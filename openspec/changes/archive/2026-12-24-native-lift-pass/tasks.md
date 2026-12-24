## 1. Implement NativeLiftPass in internal/optimizer

- [x] 1.1 Rename `internal/optimizer/adopt_base.go`/`adopt_base_test.go` to `adopt.go`/`adopt_test.go`, extend `internal/optimizer` `State` (`Fallbacks`) and `Context` (`VerifyReport`), and implement `NativeLiftPass` with `LiftOps` in `internal/optimizer/lift.go` while keeping `internal/optimizer` free of Helm SDK, CUE, and `internal/mapping` dependencies.
- [x] 1.2 Add unit tests in `internal/optimizer/lift_test.go` covering empty remaining targets, happy-path batch lift, selector `nameOverride` retry, render-error isolation, mismatch and unexpected-resource owner demotion, `--strict` errors, and partial-adoption global-conflict fallback.

## 2. Unify Convert onto the optimizer pipeline

- [x] 2.1 Refactor `internal/helmorph/convert.go` so `Convert` always starts from `BuildExtraDeployBaseline` and runs `optimizer.Run` over `[AdoptBasePass, NativeLiftPass, PrunePass]`, removing `runMappingLoop` and `recordMismatchedFallbacks` and preserving exact diagnostics, strict errors, and verification.
- [x] 2.2 Add integration tests in `internal/helmorph/convert_test.go` covering partial adoption with global naming retry (`releasePrefix: "-"` interaction) and full pipeline execution, then run `gofmt -l .`, `go test ./...`, and `openspec validate native-lift-pass --strict`.
