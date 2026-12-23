# OCI Chart Resolution Specification

## Purpose

Resolve the exact chart supported by Helmorph and make it available for repeatable rendering without a manually prepared archive.

## Requirements

### Requirement: Select an OCI chart source
Each Helmorph release SHALL support exactly one `nxs-universal-chart` version. This release SHALL support `3.2.6` only. `convert` and `verify` SHALL select `oci://registry.nixys.ru/nuc/nxs-universal-chart` when `--chart-source` is omitted. Both commands SHALL accept an OCI repository with an optional tag, default an omitted tag to the supported version, and display that tag in `--chart-source` help. The system SHALL reject malformed references and other explicit tags before retrieval.

#### Scenario: Omit the source flag
- **WHEN** the caller runs either command without `--chart-source`
- **THEN** the command selects the official NXS OCI source at `3.2.6`

#### Scenario: Select a mirror with or without the supported tag
- **WHEN** the caller passes `oci://registry.example.com/charts/nxs-universal-chart` with or without `:3.2.6`
- **THEN** the command selects that mirror at `3.2.6`

#### Scenario: Display the supported tag in help
- **WHEN** the caller runs `helmorph convert --help` or `helmorph verify --help`
- **THEN** `--chart-source` help shows the same tag selected when no tag is supplied

#### Scenario: Reject an unsupported tag or malformed source
- **WHEN** the caller supplies an empty `--chart-source`, a local path, a reference without `oci://`, an OCI digest reference, a source with embedded credentials, or a source with another tag such as `:3.2.5`
- **THEN** the command exits nonzero, reports a diagnostic on `stderr`, leaves `stdout` empty, and does not request the chart

### Requirement: Fetch the pinned archive anonymously
The system SHALL fetch a missing chart archive from the selected OCI source over HTTPS without using registry credentials. It SHALL accept only the pinned official `nxs-universal-chart` archive for the supported version, with bundled dependencies, and SHALL check its expected SHA-256, chart name, and version before caching or rendering it.

#### Scenario: Fetch the exact chart on first use
- **GIVEN** there is no valid cached archive for the selected source and it serves the pinned chart anonymously
- **WHEN** either command needs the chart for rendering
- **THEN** it fetches and verifies the archive, saves it locally, and renders with the bundled dependencies without fetching subcharts separately

#### Scenario: A registry requires credentials
- **GIVEN** the selected source cannot be accessed anonymously and there is no valid cached archive for it
- **WHEN** the command attempts to fetch the chart
- **THEN** it exits nonzero, reports a chart retrieval error on `stderr`, leaves `stdout` empty, and makes no attempt to use local registry credentials or fall back to another source

#### Scenario: A mirror serves a different archive under the supported tag
- **GIVEN** the selected source serves an archive under the supported tag whose SHA-256 differs from the pin
- **WHEN** the command fetches it
- **THEN** it exits nonzero, reports an integrity error on `stderr`, leaves `stdout` empty, and does not cache or render the archive

### Requirement: Reuse the verified local chart archive
The system SHALL share a persistent per-user cache across `convert` and `verify`, reusing verified archives without contacting the registry. On a cache miss or corrupt archive, it SHALL deduplicate concurrent downloads per cache path across goroutines and processes so only one registry fetch occurs, while preventing partial archives from being exposed as valid entries.

#### Scenario: Verify offline after converting online
- **GIVEN** conversion populated a valid archive for a source
- **WHEN** verification needs the chart under the same user and selects the same resolved source, even from a different working directory with the registry unreachable
- **THEN** it renders with the cached archive without making a registry request

#### Scenario: Deduplicate concurrent cold-cache fetches across callers
- **GIVEN** an empty chart cache and multiple concurrent `Loader.Load` calls (including separate `*Loader` instances or parallel processes) targeting the same resolved OCI source
- **WHEN** all callers request the chart simultaneously
- **THEN** only one registry pull is executed, the verified archive is written atomically to the cache, and all callers succeed using that cached archive

#### Scenario: Select a different source with a warm cache
- **GIVEN** the default source is cached and the explicitly selected mirror is not
- **WHEN** the user supplies that mirror via `--chart-source`
- **THEN** the command fetches from the mirror and does not use the default source's cache entry

#### Scenario: Recover from a corrupt cache entry
- **GIVEN** the selected source's cached archive fails verification
- **WHEN** either command needs the chart
- **THEN** it attempts to fetch a replacement from the selected source and renders only if the replacement passes verification

#### Scenario: A cache miss cannot be resolved
- **GIVEN** the cache lacks a valid archive for the selected source
- **WHEN** retrieval is interrupted, the registry is unreachable, or the archive cannot be saved to the cache
- **THEN** the command exits with a nonzero code, reports the failure on `stderr`, leaves `stdout` empty, and leaves no partial archive that a later command can use

### Requirement: Run Go builds and tests without preparing a chart
The project SHALL support `go build ./cmd/helmorph` without a chart archive or a chart registry request. Chart-dependent tests run by `go test ./...` SHALL use the normal chart resolution path and SHALL fail rather than skip if the chart cannot be resolved.

#### Scenario: Compile or test from a clean checkout
- **GIVEN** a clean checkout, ordinary Go dependencies available, and an empty chart cache
- **WHEN** a developer runs `go build ./cmd/helmorph` or runs `go test ./...` with the chart registry reachable
- **THEN** the build compiles without requesting a chart, while the tests acquire the chart automatically and exercise rendering

#### Scenario: A chart-dependent test cannot obtain the chart
- **GIVEN** no valid cached archive and an unavailable chart registry
- **WHEN** `go test ./...` executes a chart-dependent test
- **THEN** the test fails with the chart retrieval error
