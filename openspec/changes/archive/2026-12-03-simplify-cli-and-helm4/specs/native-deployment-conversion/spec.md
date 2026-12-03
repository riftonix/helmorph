# Native Deployment Conversion Delta Specification

## MODIFIED Requirements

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
