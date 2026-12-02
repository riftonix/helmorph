# Helmorph Verify Command Tasks

## 1. Share Deployment Parsing and Verification

- [x] 1.1 Separate single-Deployment parsing from native mapping validation and share the render, decode, and compare sequence. Run the existing conversion tests and cover a reference with more than one container so `verify` cannot accidentally inherit the converter's one-container limit.

## 2. Add the Verify CLI

- [x] 2.1 Register `helmorph verify`, document its flags in `--help`, and wire the values and reference files into the shared verification path. Test flag parsing and rejection of a positional reference path.
- [x] 2.2 Cover the CLI outcomes in the existing command tests: matching baseline values return `0`; modified replicas return `1` and identify `spec.replicas`; an extra rendered resource returns `1` and is identified. Verify empty `stdout` for match and mismatch.

## 3. Check the Built CLI with the Official Chart

- [x] 3.1 Run the baseline and replica count checks with an explicit namespace against an identified CLI build. Record the observed exit codes and output streams locally, with the build and fixture configuration or the reason a run could not be completed.
- [x] 3.2 Remove `--namespace` from `verify` CLI parsing, `--help`, and its example. Use the namespace handling from `add-native-deployment-prototype` with the reference Deployment. Test the four required flags, a non-default reference namespace, a missing or empty reference namespace, and rejection of the removed flag. Rerun and record the [baseline and replica count checks](specs/deployment-values-verification/spec.md#requirement-verification-outcome-through-the-cli) with the updated CLI.

### Reproduce the checks

Run from the repository root with a local `helmorph` build that includes `verify`. Prepare `testdata/nxs-universal-chart-3.2.0.tgz` using [testdata/README.md](../../../../testdata/README.md) and verify its SHA-256. Run offline without access to Kubernetes.

1. Run the baseline check:

   ```sh
   helmorph verify --chart testdata/nxs-universal-chart-3.2.0.tgz \
     --release-name prototype \
     --values testdata/baseline-values.yaml --reference testdata/baseline-deployment.yaml
   ```

2. Copy `testdata/baseline-values.yaml` to a temporary file, change only `deployments.web.replicas` from `3` to `4`, and set `MODIFIED_VALUES` to the copy's path. Run the mismatch check:

   ```sh
   helmorph verify --chart testdata/nxs-universal-chart-3.2.0.tgz \
     --release-name prototype \
     --values "$MODIFIED_VALUES" --reference testdata/baseline-deployment.yaml
   ```

For each run, capture the exit code, `stdout`, and `stderr` separately and check that the command creates no output file.

### Recorded results with namespace inference

Both scenarios were run without `--namespace` on `2026-12-02T06:56:16Z` on Linux amd64 with Go `go1.27.4-X:nodwarf5` in an isolated network namespace. The binary SHA-256 was `11c88b623b0cb0b99f0e2426391fa1ab642e7fe99497cac43585c945e19c5359`, built from commit `2e47e525e635d145041eedf05cde3b2cb3b828aa` with local changes to `cmd/helmorph/main.go`, `internal/convert/manifest.go`, and `internal/convert/verify.go` (Git diff SHA-256 `f7ca15ee4a85c12a0f03a35041828e25054b0b4926fc6307a45a1c2f7a65d590`). The run used release `prototype`, the repository fixtures, and the official chart archive checksum documented in `testdata/README.md`.

| Scenario | Exit code | `stdout` | `stderr` | Files created in working directory |
| --- | --- | --- | --- | --- |
| Baseline values | `0` | Empty | Empty | None |
| Replicas changed from `3` to `4` | `1` | Empty | `verify: resource apps/v1 default/web Deployment differs at spec.replicas: expected 3, got 4` | None |

### Recorded results before namespace inference

Both scenarios were run with explicit `--namespace default` on `2026-12-01T21:36:48Z` on Linux amd64 with Go `go1.27.4-X:nodwarf5` in an isolated network namespace. The binary SHA-256 was `4ec305865a364baf73683840ba1a0d34901e3bc5c6f6caa764066623d51a0f03`. It was built from commit `2e47e525e635d145041eedf05cde3b2cb3b828aa` plus a working-tree patch with SHA-256 `ee38963421b580020229b2741768b18c246fda4ca538e627b26441b6cc45a331`. The run used that commit's baseline fixtures and the official chart archive checksum documented in `testdata/README.md`.

| Scenario | Exit code | `stdout` | `stderr` |
| --- | --- | --- | --- |
| Baseline values | `0` | Empty | Empty |
| Replicas changed from `3` to `4` | `1` | Empty | `verify: resource apps/v1 default/web Deployment differs at spec.replicas: expected 3, got 4` |

The captured results cover exit codes and output streams. They do not record a separate check for output file creation.
