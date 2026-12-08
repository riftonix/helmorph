# Tasks

## 1. CLI Migration to Cobra (`cmd/helmorph`)

- [x] 1.1 Rewrite `cmd/helmorph/main.go` to replace `github.com/alecthomas/kong` with `github.com/spf13/cobra`, adding `newRootCmd`, `newConvertCmd`, `newVerifyCmd`, `addChartFlags`, and a `chartSourceValue` `pflag.Value` adapter delegating to `ocichart.Source.UnmarshalText`, while removing `exitSentinel`, `recover()`, and `runEnv`. Verify `cmd/helmorph/main.go` compiles with `go build ./cmd/helmorph`.
- [x] 1.2 Update `cmd/helmorph/main_test.go` for Cobra/pflag error wording (`unknown flag: <flag>` in `TestCommandsRejectRemovedFlags`, missing required flag names and positional argument rejection in `TestVerifyArguments`), and verify `go test ./cmd/helmorph/...` passes including `TestConvertCommandEndToEnd`.

## 2. Module Dependencies and Verification

- [x] 2.1 Run `go mod tidy` to add direct `github.com/spf13/cobra` and prune `github.com/alecthomas/kong` from `go.mod` and `go.sum`. Verify `go mod why -m github.com/alecthomas/kong` reports that the main module does not need `github.com/alecthomas/kong`.
- [x] 2.2 Run `go vet ./...`, `go test ./...`, and `go build ./cmd/helmorph` to verify zero vet warnings, passing tests across all packages, and clean CLI compilation.

## Workflow follow-up

- Archive the change with `openspec archive` once review and implementation checks pass; confirm whether `docs/` needs any update (CLI flags and exit codes in `docs/reference/README.md` are unchanged).
