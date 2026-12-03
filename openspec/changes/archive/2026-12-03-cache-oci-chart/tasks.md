# Tasks

## 1. Resolve and cache the chart

- [x] 1.1 Pin the official NXS `3.2.5` source, metadata, and archive SHA-256. Implement OCI reference validation and anonymous pulling in Go. Test default and explicit tag resolution, registry ports, malformed sources, anonymous bearer access, and rejection of an unexpected archive.
- [x] 1.2 Add the per-user archive cache and use the same resolver for conversion, verification, and real-chart tests. Test a cold fetch, an offline cache hit, cache isolation by source, and recovery from corrupt or incomplete entries. Remove archive-presence skips and update `testdata/README.md` to describe automatic acquisition.

## 2. Update the CLI and baseline

- [x] 2.1 Replace `--chart` with optional `--chart-source` in both subcommands and their help. Test omission, tagged and untagged sources, usage errors for the removed flag and invalid sources, and exit code `1` when chart retrieval fails.
- [x] 2.2 Check the `3.2.5` render from the independent baseline values and refresh the expected Deployment where the chart output differs. Verify that native conversion and verification still reproduce the baseline and that existing mismatch cases still fail.

## 3. Check the build and test workflow

- [x] 3.1 With an empty chart cache and ordinary Go dependencies available, confirm that `go build ./cmd/helmorph` compiles without accessing the chart registry and that `go test ./...` fetches the chart and runs the rendering tests. Repeat the chart-dependent tests with a warm cache and the registry unavailable, bypassing Go's test result cache with `-count=1`.
