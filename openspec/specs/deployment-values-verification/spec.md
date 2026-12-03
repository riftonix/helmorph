# Deployment Values Verification Specification

## Purpose

Let users check whether a supplied Helm values file reproduces a reference Deployment with a supported local chart.

## Requirements

### Requirement: Explicit verification inputs
The system SHALL require `--release-name` (the Helm release name), `--values` (one YAML file with ready-to-use Helm values), and `--reference` (one YAML file with exactly one `apps/v1 Deployment`). The command SHALL use OCI chart resolution, reject `--chart` as an unsupported flag, and accept no positional arguments.

#### Scenario: Supply the verification inputs as flags
- **GIVEN** a Helm values file and a reference Deployment file
- **WHEN** the user runs `helmorph verify --release-name prototype --values values.yaml --reference deployment.yaml` with their input paths and release name
- **THEN** the system uses the default OCI chart source, the selected files, and the release name, and resolves the namespace from the reference Deployment or defaults it

#### Scenario: Omit a required flag
- **WHEN** the user omits any of the three required flags
- **THEN** the command exits with a nonzero code, reports the required arguments on `stderr`, and leaves `stdout` empty

#### Scenario: Supply a positional reference path instead of its flag
- **WHEN** the user supplies the reference path as a positional argument instead of `--reference`
- **THEN** the command exits with a nonzero code, reports that positional arguments are not accepted on `stderr`, and leaves `stdout` empty

#### Scenario: Reject the removed chart flag
- **WHEN** the user runs `helmorph verify` with `--chart`
- **THEN** the command exits with a nonzero code, reports the unsupported flag on `stderr`, and leaves `stdout` empty

### Requirement: Namespace selection for verification
The system SHALL use the reference Deployment's non-empty `metadata.namespace` for Helm rendering and comparison, or `default` when the field is missing or empty. `helmorph verify` SHALL reject `--namespace` as an unsupported flag.

#### Scenario: Infer a non-default namespace from the reference
- **GIVEN** a reference Deployment with `metadata.namespace: staging` and values that reproduce it in `staging`
- **WHEN** the user runs `helmorph verify`
- **THEN** the command renders in `staging` and exits with code `0`

#### Scenario: Default an unspecified namespace
- **GIVEN** a reference Deployment with missing or empty `metadata.namespace` and values that otherwise reproduce it in `default`
- **WHEN** the user runs `helmorph verify`
- **THEN** the command renders in `default` and exits with code `0`

#### Scenario: Reject the removed namespace flag
- **WHEN** the user runs `helmorph verify` with `--namespace default`
- **THEN** the command exits with a nonzero code, reports the unsupported flag on `stderr`, and leaves `stdout` empty

### Requirement: Strict verification of the full rendered resource set
The system SHALL validate the supplied values against the chart schema and render locally without contacting Kubernetes or generating replacement values. It SHALL compare the full rendered resource set against the reference Deployment with the namespace treatment defined above. The comparison SHALL ignore YAML mapping key order and top-level `status`, preserve list order, and apply no other Kubernetes defaults.

#### Scenario: Ignore only the supported structural differences
- **GIVEN** a reference that differs from the sole rendered Deployment only in YAML mapping key order and top-level `status`
- **WHEN** the system compares the reference with the rendered resource set
- **THEN** the comparison reports a match

#### Scenario: Reject values that violate the chart schema
- **GIVEN** a values file that violates the chart schema
- **WHEN** the user runs `helmorph verify` with otherwise valid inputs
- **THEN** the command exits with a nonzero code, reports the validation error on `stderr`, and leaves `stdout` empty

### Requirement: Verification outcome through the CLI
The system SHALL exit with code `0` when the rendered set contains exactly the matching reference Deployment. On a mismatch it SHALL exit with a nonzero code and report the first differing field path or identify a missing or unexpected resource on `stderr`. It SHALL leave `stdout` empty and create no values or rendered-manifest output file.

#### Scenario: Baseline values reproduce the reference
- **GIVEN** the repository fixtures `testdata/baseline-values.yaml` and `testdata/baseline-deployment.yaml`, the default NXS `3.2.5` chart, release `prototype`, and namespace `default`
- **WHEN** the user runs `helmorph verify` with these inputs
- **THEN** the command exits with code `0`, leaves `stdout` empty, and creates no verification output file

#### Scenario: Edited values change the replica count
- **GIVEN** the same reference and rendering context, and a copy of the baseline values with only `deployments.web.replicas` changed from `3` to `4`
- **WHEN** the user runs `helmorph verify` with the edited values
- **THEN** the command exits with a nonzero code, identifies `spec.replicas` in `stderr`, leaves `stdout` empty, and creates no verification output file

#### Scenario: Rendered resource set contains an additional resource
- **GIVEN** values that render the matching Deployment and an additional resource
- **WHEN** the user runs `helmorph verify` with those values
- **THEN** the command exits with a nonzero code, identifies the additional resource in `stderr`, leaves `stdout` empty, and creates no verification output file
