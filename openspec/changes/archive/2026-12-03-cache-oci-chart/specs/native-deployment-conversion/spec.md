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
- **THEN** the command exits with code `2`, reports the unsupported flag on `stderr`, and emits no values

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
