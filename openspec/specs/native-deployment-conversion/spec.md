# Native Deployment Conversion Specification

## Purpose

Generate native Helm values for a Deployment and verify that rendering those values reproduces the input resource.

## Requirements

### Requirement: Native conversion of a single Deployment
The system SHALL accept, via `helmorph convert`, one `apps/v1 Deployment` YAML file (explicit `spec.replicas` and one tagged main container), `--release-name`, and zero or more `--base-values` files. It SHALL use OCI chart resolution, reject `--chart`, and convert without contacting Kubernetes or invoking external `helm` or `cue` binaries. It SHALL emit verified native overlay YAML to `stdout` without injecting `releasePrefix: "-"` or `extraDeploy` resource definitions.

#### Scenario: Convert the baseline Deployment
- **GIVEN** a baseline Deployment named `prototype-web` with `replicas: 3`, one container with an explicit image tag, and metadata the default chart can reproduce
- **WHEN** the user runs `helmorph convert` with `--release-name prototype` and the baseline file, omitting `--chart-source` and `--base-values`
- **THEN** the command exits with code `0` and emits native values under `deployments.web` without `releasePrefix` that render with the original resource name, namespace, replica count, container name, and image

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
The system SHALL emit values only after merging any `--base-values` left-to-right beneath the generated overlay, validating the merged values against the chart schema, and confirming that the full rendered resource set strictly matches the input Deployment with the namespace treatment defined above. The comparison SHALL ignore YAML key order and top-level `status`, preserve list order, and apply no other Kubernetes defaults.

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

### Requirement: Layered base values for conversion
The system SHALL accept zero or more repeatable `--base-values` YAML files on `helmorph convert`, merged left-to-right with Helm values merge semantics beneath the generated overlay. It SHALL emit only the overlay YAML on `stdout` and verify the merged render strictly against the input Deployment.

#### Scenario: Merge multiple base values in flag order
- **GIVEN** a first base values file setting `defaultImage: nginx` and `defaultImageTag: "1.26.0"`, a second base values file overriding `defaultImageTag: "1.27.5"`, and an input Deployment named `prototype-web` with container `app` using `nginx:1.27.5` and `replicas: 3`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base1.yaml --base-values base2.yaml deployment.yaml`
- **THEN** the command exits with code `0`, applies `base2.yaml` over `base1.yaml`, verifies that rendering `base1.yaml + base2.yaml + output` strictly equals the input Deployment, and writes only the overlay values to `stdout`

#### Scenario: Reverse base values order changes precedence
- **GIVEN** the same `base1.yaml` (`defaultImageTag: "1.26.0"`) and `base2.yaml` (`defaultImageTag: "1.27.5"`), and an input Deployment whose container uses `nginx:1.27.5`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base2.yaml --base-values base1.yaml deployment.yaml`
- **THEN** `base1.yaml` overrides `base2.yaml`, so the generated overlay retains `imageTag: "1.27.5"` to reproduce the input Deployment

#### Scenario: Reject unreadable or malformed base values
- **GIVEN** a `--base-values` path that does not exist or contains invalid YAML
- **WHEN** the user runs `helmorph convert`
- **THEN** the command exits with a nonzero code, reports the base values error on `stderr`, and leaves `stdout` empty

### Requirement: Prune overlay fields already satisfied by base values
When `--base-values` are supplied, the system SHALL remove generated overlay fields that are already reproduced by the merged base values whenever rendering the pruned overlay on top of the merged base values still strictly equals the input Deployment. Fields not satisfied by `--base-values` SHALL remain in the emitted overlay.

#### Scenario: Omit image and imageTag already supplied by base defaults
- **GIVEN** a base values file setting `defaultImage: nginx` and `defaultImageTag: "1.27.5"`, and an input Deployment `prototype-web` with `replicas: 3` and one container `app` using `nginx:1.27.5`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay defines `deployments.web.replicas: 3` and `deployments.web.containers.app: {}` without repeating `image` or `imageTag`, and rendering `base + overlay` strictly equals the input Deployment

#### Scenario: Emit empty overlay when base values already reproduce the Deployment
- **GIVEN** a base values file that already renders the exact input Deployment with no extra resources
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the command exits with code `0` and emits an empty YAML mapping (`{}`) on `stdout`

#### Scenario: Keep fields not satisfied by base values
- **GIVEN** a base values file setting only `releasePrefix: "-"` and an input Deployment `web` with `replicas: 3` and container `app` using `nginx:1.27.5`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay omits `releasePrefix` and keeps `replicas`, `image`, and `imageTag` under `deployments.web`

### Requirement: Disable extraneous resources inherited from base values
When `--base-values` defines resources in NXS chart sections other than the target Deployment, the system SHALL emit native disablement entries in the generated overlay so that rendering the merged base values and overlay produces strictly the input Deployment and no extra resources. If an inherited resource cannot be disabled cleanly to achieve strict equivalence, the system SHALL fail verification without emitting values.

#### Scenario: Disable an extra Deployment and Service defined in base values
- **GIVEN** a base values file containing `deployments.other` and `services.api` in addition to shared defaults, and an input Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay sets `disabled: true` for `deployments.other` and `services.api`, and rendering `base + overlay` reproduces strictly `Deployment/prototype-web`

#### Scenario: Disable an extraDeploy or shared env resource defined in base values
- **GIVEN** a base values file containing an entry in `extraDeploy` or `envs`, and an input Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay nullifies the extraneous entry so that rendering `base + overlay` reproduces strictly `Deployment/prototype-web`

#### Scenario: Do not re-disable resources already disabled in base values
- **GIVEN** a base values file containing `services.api.disabled: true` and an input Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay does not emit `services.api`

### Requirement: Resolve resource keys from effective NXS naming context
The system SHALL derive the `deployments.<key>` entry name from `metadata.name` using the effective NXS naming prefix from `--release-name` and `--base-values` (`releasePrefix`, `nameOverride`, `generic.fullnameOverride`, `generic.nameSuffix`). It SHALL NOT emit `releasePrefix: "-"` automatically and SHALL fail on prefix mismatch.

#### Scenario: Default release-prefixed name without base values
- **GIVEN** an input Deployment named `prototype-web` with no `--base-values`
- **WHEN** the user runs `helmorph convert --release-name prototype deployment.yaml`
- **THEN** the command maps it under `deployments.web`, does not emit `releasePrefix`, verifies the render, and exits with code `0`

#### Scenario: Unprefixed name with releasePrefix "-" in base values
- **GIVEN** a base values file with `releasePrefix: "-"` and an input Deployment named `web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the command maps it under `deployments.web`, omits `releasePrefix` from the overlay, verifies the render, and exits with code `0`

#### Scenario: Custom releasePrefix in base values
- **GIVEN** a base values file with `releasePrefix: "prod"` and an input Deployment named `prod-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the command maps it under `deployments.web`, verifies the render, and exits with code `0`

#### Scenario: Reject input name that does not match effective prefix
- **GIVEN** an input Deployment named `web` and no `--base-values` (effective prefix `prototype-`)
- **WHEN** the user runs `helmorph convert --release-name prototype deployment.yaml`
- **THEN** the command exits with a nonzero code, reports the naming mismatch on `stderr`, and leaves `stdout` empty
