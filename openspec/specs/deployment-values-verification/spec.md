# Deployment Values Verification Specification

## Purpose

Let users check whether a supplied Helm values file reproduces a reference Deployment with a supported local chart.

## Requirements

### Requirement: Explicit verification inputs
The system SHALL require `--release-name` (the Helm release name), `--values` (one YAML file with overlay or standalone Helm values), and `--reference` (one YAML file with exactly one `apps/v1 Deployment`), and SHALL accept zero or more repeatable `--base-values` flags. The command SHALL use OCI chart resolution, reject `--chart` as an unsupported flag, and accept no positional arguments.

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
The system SHALL merge any `--base-values` left-to-right beneath `--values`, validate the merged values against the chart schema, and render locally without contacting Kubernetes or generating replacement values. It SHALL compare the full rendered resource set strictly against the reference Deployment with the namespace treatment defined above. The comparison SHALL ignore YAML mapping key order and top-level `status`, preserve list order, and apply no other Kubernetes defaults.

#### Scenario: Ignore only the supported structural differences
- **GIVEN** a reference that differs from the sole rendered Deployment only in YAML mapping key order and top-level `status`
- **WHEN** the system compares the reference with the rendered resource set
- **THEN** the comparison reports a match

#### Scenario: Reject values that violate the chart schema
- **GIVEN** a values file that violates the chart schema
- **WHEN** the user runs `helmorph verify` with otherwise valid inputs
- **THEN** the command exits with a nonzero code, reports the validation error on `stderr`, and leaves `stdout` empty

### Requirement: Verification outcome through the CLI
The system SHALL exit with code `0` when the rendered set contains strictly the matching reference Deployment. On a mismatch it SHALL exit with a nonzero code and report the first differing field path or identify a missing or unexpected resource on `stderr`. It SHALL leave `stdout` empty and create no values or rendered-manifest output file.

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

### Requirement: Layered base values for verification
The system SHALL accept zero or more repeatable `--base-values` flags on `helmorph verify`, each pointing to one YAML file of Helm values. It SHALL merge the `--base-values` files left-to-right and then merge `--values` on top using Helm values merge semantics (recursive map merge, scalar and list replacement, and `null` key deletion) before schema validation, rendering, and strict full-resource-set comparison against `--reference`.

#### Scenario: Verify overlay against multiple base values files in order
- **GIVEN** `base1.yaml` setting `defaultImage: nginx` and `defaultImageTag: "1.26.0"`, `base2.yaml` overriding `defaultImageTag: "1.27.5"`, `values.yaml` defining only `deployments.web.replicas: 3` and `deployments.web.containers.app: {}`, and a reference Deployment `prototype-web`
- **WHEN** the user runs `helmorph verify --release-name prototype --base-values base1.yaml --base-values base2.yaml --values values.yaml --reference deployment.yaml`
- **THEN** the command merges `base1.yaml`, then `base2.yaml`, then `values.yaml`, validates and renders the merged result, confirms strict equality with `--reference`, exits with code `0`, and leaves `stdout` empty

#### Scenario: Detect mismatch when base values order changes effective values
- **GIVEN** the same `base1.yaml`, `base2.yaml`, `values.yaml`, and reference Deployment `prototype-web` expecting `nginx:1.27.5`
- **WHEN** the user runs `helmorph verify --release-name prototype --base-values base2.yaml --base-values base1.yaml --values values.yaml --reference deployment.yaml`
- **THEN** `base1.yaml` overrides `base2.yaml` to `1.26.0`, the command exits with a nonzero code, reports the `spec.template.spec.containers[0].image` mismatch on `stderr`, and leaves `stdout` empty

#### Scenario: Reject extra resource from base values when not disabled in values
- **GIVEN** `base.yaml` defining an extra enabled `services.api` resource, `values.yaml` not disabling `services.api`, and a reference containing only `Deployment/prototype-web`
- **WHEN** the user runs `helmorph verify --release-name prototype --base-values base.yaml --values values.yaml --reference deployment.yaml`
- **THEN** the command exits with a nonzero code, identifies the unexpected `Service` resource on `stderr`, and leaves `stdout` empty

#### Scenario: Accept verification when overlay disables extra base resource
- **GIVEN** `base.yaml` defining `services.api`, `values.yaml` disabling it (`services.api.disabled: true`) and defining `deployments.web`, and a reference containing only `Deployment/prototype-web`
- **WHEN** the user runs `helmorph verify --release-name prototype --base-values base.yaml --values values.yaml --reference deployment.yaml`
- **THEN** the command exits with code `0` and leaves `stdout` empty

#### Scenario: Reject unreadable or malformed base values
- **GIVEN** a `--base-values` path that does not exist or contains invalid YAML
- **WHEN** the user runs `helmorph verify`
- **THEN** the command exits with a nonzero code, reports the base values error on `stderr`, and leaves `stdout` empty
