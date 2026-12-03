# Native Deployment Conversion Specification

## Purpose

Generate native Helm values for a Deployment and verify that rendering those values reproduces the input resource.

## Requirements

### Requirement: Native conversion of a single Deployment
The system SHALL accept, via `helmorph convert`, one YAML file containing one `apps/v1 Deployment` with explicit `spec.replicas` and one main container with an explicit image tag, and a release name. It SHALL use OCI chart resolution and SHALL reject `--chart` as an unsupported flag. It SHALL convert without connecting to Kubernetes or invoking external `helm` or `cue` binaries. It SHALL emit verified YAML to `stdout` with a native `deployments` entry and no `extraDeploy`.

#### Scenario: Convert the baseline Deployment
- **GIVEN** a baseline Deployment with `replicas: 3`, one container with an explicit image tag, and metadata the default chart can reproduce
- **WHEN** the user runs `helmorph convert` with a release name and the baseline file, omitting `--chart-source`
- **THEN** the command exits with code `0` and emits native values that render with the original resource name, namespace, replica count, container name, and image

#### Scenario: Reject the removed chart flag
- **WHEN** the user runs `helmorph convert` with `--chart`
- **THEN** the command exits with a nonzero code, reports the unsupported flag on `stderr`, and emits no values

### Requirement: Namespace selection for conversion
The system SHALL use the input Deployment's non-empty `metadata.namespace` for Helm rendering and comparison, or `default` when the field is missing or empty. `helmorph convert` SHALL reject `--namespace` as an unsupported flag.

#### Scenario: Infer a non-default namespace from the manifest
- **GIVEN** an otherwise reproducible Deployment with `metadata.namespace: staging`
- **WHEN** the user runs `helmorph convert`
- **THEN** the command renders in `staging`, verifies the match, and emits the native values

#### Scenario: Default an unspecified namespace
- **GIVEN** an otherwise reproducible Deployment with missing or empty `metadata.namespace`
- **WHEN** the user runs `helmorph convert`
- **THEN** the command renders in `default`, verifies the match, and emits the native values

#### Scenario: Reject the removed namespace flag
- **WHEN** the user runs `helmorph convert` with `--namespace default`
- **THEN** the command exits with a nonzero code, reports the unsupported flag on `stderr`, and emits no values

### Requirement: Verification against the full rendered output
The system SHALL emit values only after validating them against the chart schema and confirming that the full rendered resource set structurally matches the input with the namespace treatment defined above. The comparison SHALL ignore YAML key order and top-level `status`, preserve list order, and apply no other Kubernetes defaults.

#### Scenario: Key order and status do not affect the result
- **GIVEN** the baseline Deployment with reordered YAML keys and an added top-level `status`
- **WHEN** the user converts the manifest with the same rendering parameters
- **THEN** the command emits equivalent native values

#### Scenario: The rendered selector differs from the input
- **GIVEN** an input Deployment with a selector the native values do not reproduce
- **WHEN** the command compares the rendered Deployment with the input
- **THEN** the command exits with a nonzero code, leaves `stdout` empty, and reports the mismatched field path in `stderr`

#### Scenario: The chart renders an extra resource
- **GIVEN** the rendered set contains the input Deployment and one additional resource
- **WHEN** the command verifies the full resource set
- **THEN** the command exits with a nonzero code, leaves `stdout` empty, and identifies the extra resource in `stderr`

### Requirement: Failure when conversion cannot be verified
The system SHALL exit with a nonzero code, leave `stdout` empty, and report a diagnostic in `stderr` if the input is unsupported, the chart cannot be resolved, schema validation or rendering fails, or the rendered resource set fails comparison.

#### Scenario: Unsupported input
- **GIVEN** a YAML file containing a `Service` or multiple resources
- **WHEN** the user runs the conversion
- **THEN** the command rejects the input, reports the reason in `stderr`, and emits no values

#### Scenario: Unsupported chart version
- **GIVEN** an OCI source with an explicit version tag other than `3.2.5`
- **WHEN** the user passes that source to `helmorph convert` via `--chart-source`
- **THEN** the command reports the unsupported version and emits no values
