# OCI Chart Resolution Delta Specification

## MODIFIED Requirements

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
