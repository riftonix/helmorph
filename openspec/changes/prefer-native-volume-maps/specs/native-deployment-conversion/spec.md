# Native Deployment Conversion Delta Specification

## ADDED Requirements

### Requirement: Prefer map form for volumes and mounts
The system SHALL prefer `extraVolumes` maps keyed by volume `name` and `volumeMounts` maps keyed by `mountPath` when the candidate preserves the normalized render. This choice SHALL apply independently to workload volumes and to mounts in each main and init container. It SHALL use ordered lists when map order would change the render and a list candidate verifies.

The system SHALL support scoped map replacements and deletions. When a list alone would retain an unwanted or misplaced map entry, it SHALL support a `volumes` map with an ordered `extraVolumes` list, or a `volumeMounts` map with an ordered `extraVolumeMounts` list. These are the supported local volume and mount representation choices. If no supported native candidate verifies, the system SHALL use the existing fallback or fail in strict mode.

#### Scenario: Emit maps for representable volumes and mounts
- **GIVEN** a workload whose volumes and mounts have unique keys and match the order of map rendering
- **WHEN** the user runs `helmorph convert --strict`
- **THEN** the overlay uses maps keyed by `name` and `mountPath`, and the rendered workload matches the input

#### Scenario: Preserve order using a list
- **GIVEN** a workload with a volume or mount order that map rendering would change and a list can reproduce
- **WHEN** the user runs `helmorph convert --strict`
- **THEN** the overlay uses a list for that field and the rendered order matches the input

#### Scenario: Select volume and mount representations independently
- **GIVEN** generic lists supply volume `a` and its mount `/a`, and the input requires volumes `a`, `b` and mounts `/b`, `/a` in those orders
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the overlay adds `b` as an `extraVolumes` map entry and `/b` as a `volumeMounts` list item, preserving both orders without repeating `a` or `/a`

#### Scenario: Add a volume after an inherited map entry
- **GIVEN** `generic.extraVolumes` defines `a` as a map entry and the input needs `a` followed by `b`, with `a` unchanged
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the overlay adds only `b` as an `extraVolumes` map entry and the render preserves order

#### Scenario: Preserve a literal mount path without base values
- **GIVEN** an otherwise reproducible workload with a single mount whose literal path is `/logs/{{ .Release.Name }}`
- **WHEN** the user runs `helmorph convert --strict --release-name prototype` without base values
- **THEN** the `volumeMounts` map uses that literal key and the rendered path still contains `{{ .Release.Name }}`

#### Scenario: Override or remove inherited map entries
- **GIVEN** generic maps supply a raw `cache` volume and mounts at `/cache` and `/data`, and the target changes `cache` while omitting `/cache`
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the merged render replaces the volume, suppresses `/cache`, and keeps `/data` without duplication

#### Scenario: Suppress inherited maps while preserving non-alphabetical order
- **GIVEN** generic maps supply volume `a` and mount `/a`, and the input needs only volumes `z`, `b` in that order with mounts `/z`, `/b` in both container groups
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the workload overlay sets `volumes.a: null` and lists `z`, `b` in `extraVolumes`
- **AND** each container sets `volumeMounts["/a"]` to `null` and uses `extraVolumeMounts` for `/z`, `/b`; the merged render matches without `extraDeploy`

#### Scenario: Move an unchanged inherited map entry into the middle of a list
- **GIVEN** generic maps supply volume `a` and mount `/a`, and the input needs volumes `z`, `a`, `b` and mounts `/z`, `/a`, `/b` with the inherited entries unchanged
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the overlay uses `volumes.a: null` and `volumeMounts["/a"]: null` at the local scopes, and the companion lists reproduce each entry exactly once in input order

#### Scenario: Remove a typed volume at the same workload path
- **GIVEN** base `deployments.web.volumes` defines typed `emptyDir` entries `cache` and `data`, and the input retains only `data` unchanged
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the overlay sets `deployments.web.volumes.cache: null` without restating `data` and the merged workload renders only `data`

#### Scenario: Replace a typed volume with a raw volume at the same scope
- **GIVEN** base `deployments.web.volumes` defines typed `emptyDir` entries `cache` and `data`, and the input has a `downwardAPI` volume `cache` exposing `metadata.labels` followed by the unchanged `data` volume
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the overlay sets `deployments.web.volumes.cache: null` and supplies `cache` in the `extraVolumes` list, rendering each volume once in input order without `extraDeploy`
