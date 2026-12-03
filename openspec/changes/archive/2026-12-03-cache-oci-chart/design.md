# Fetch and Cache the Helmorph Chart from OCI Design

## Glossary and References

### References

- The `Architecture and Component Boundaries` sections of the archived `add-native-deployment-prototype` and `add-verify-command` designs describe the CUE mapping, chart loading, and shared rendering and comparison paths.
- [NXS `v3.2.5` chart metadata](https://github.com/nixys/nxs-universal-chart/blob/v3.2.5/Chart.yaml) and [OCI chart resolution](specs/oci-chart-resolution/spec.md).

## Context

### Existing Technical Constraints

`internal/convert/chart.go` already validates the chart name and version after loading a local archive with the Helm v3 SDK. Both commands use that loader and share the render-and-compare path. The current CUE mapping has no version selection. The Go toolchain does not run package code during `go build`, so loading belongs in the runtime path that compilation and `--help` do not invoke.

## Architecture and Component Boundaries

### Component Responsibilities

- `cmd/helmorph/main.go` exposes `--chart-source`, validates the argument before requesting a chart, and maps argument errors to exit code `2` and retrieval or render errors to exit code `1`.
- `internal/convert` owns the default reference, chart identity and archive checksum, and shares one resolver between `Convert`, `VerifyValues`, and chart-dependent tests. Keep the existing Helm loader, renderer, and structural comparison. No chart acquisition goes in `init` or `TestMain`.

### Dependencies and Data Flows

The resolver checks the cache before making a registry request. For a miss it uses the public OCI chart layer with media type `application/vnd.cncf.helm.chart.content.v1.tar+gzip`. It verifies the bytes and loads them with the Helm SDK to check chart metadata before publishing the archive to the cache. Rendering receives the chart loaded from those verified bytes.

## Data Model

### Persistence Model

Keep the supported name, version and archive SHA-256 together in Go. The observed SHA-256 for the official NXS `3.2.5` archive is `c0ea105705902ee1e059cbc0dcb6144096928bf436412d401b8c23a883f8e3d5`; this is the digest of the chart layer, not the OCI manifest. The registry package already contains its subcharts, including `nuc-common` `1.0.5`.

Store archives under `os.UserCacheDir()/helmorph/charts/`. Derive the cache filename from the resolved OCI reference, including its registry, repository, and explicit tag, using a hash rather than interpreting the reference as a filesystem path. Untagged and explicitly tagged references to the same repository get the same key. Verify cached bytes against the checksum before loading them.

## Technical Contracts

### External Integrations

Use the Go OCI client from the Helm dependency stack with an explicitly anonymous client. Check the client setup against the pinned SDK: Helm v3's default registry authorizer can use Helm or Docker credentials. An anonymous OCI bearer challenge is part of public access and must work without sending user credentials or consulting credential helpers. Bound registry calls with a timeout. Parse the OCI reference as a repository plus optional tag so a colon in the registry port is distinct from a tag.

## Error Handling

### Retry and Recovery

Read, hash and load the same bytes. On a missing or invalid entry, fetch from the selected source. Publish verified bytes through a temporary file in the cache directory and rename after closing it. Concurrent misses may fetch the same pinned bytes; readers only consume a completed entry. Clean up temporary files after failures, and retry on the next invocation if there is still no valid entry. Include the failing operation and, where useful, the selected source or cache path in diagnostics without changing the existing CLI output channels.

## Decisions

### Decision: Fetch on demand and persist one verified archive per source

The existing local-path workflow keeps rendering offline but needs manual preparation. Embedding the archive would make a fresh binary self-contained but would require generating an input before `go test` and `go build`, or maintaining a separate Go module. On-demand fetching keeps both Go entry points usable without a preparatory step. A cold `go test ./...` exercising real-chart rendering is the distinguishing check: it must fetch and run the render tests; a subsequent run with a warm cache must need no registry request.

## Risks / Trade-offs

- A cold run depends on a reachable registry. Exercise retrieval failures and warm-cache operation separately so an unavailable registry cannot be mistaken for successful rendering.
- The new chart version can change rendered metadata or defaults. Render the independent hand-written `testdata/baseline-values.yaml` with the pinned chart and inspect the difference before updating the expected Deployment. Preserve strict comparison, including `helm.sh/chart`.

## Migration Plan

### Backward Compatibility

Remove `--chart` from existing invocations. For a byte-identical anonymous mirror, use `--chart-source oci://registry.example.com/charts/nxs-universal-chart:3.2.5`. Previously downloaded local archives need no migration. References that contain metadata rendered by the older chart can fail strict verification, so refresh those references where the goal is to verify rendering against `3.2.5`.
