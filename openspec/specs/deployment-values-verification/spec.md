# Deployment Values Verification Specification

## Purpose

Let users check whether a supplied Helm values file reproduces a reference Kubernetes resource set (from plain YAML or `helm get all`) with a supported OCI chart.

## Requirements

### Requirement: Strict verification of the full rendered resource set
The system SHALL merge `--base-values` beneath the positional values file, evaluate `Chart.yaml` subchart conditions on an isolated chart copy like `helm template`, validate active chart schemas, and render offline. It SHALL compare rendered and reference sets using shared normalization (runtime fields, NXS metadata labels never on selectors, empty collections, release-scoped resource and workload template `namespace`, and NXS defaults).

#### Scenario: Ignore only the supported structural differences
- **GIVEN** a multi-resource reference differing from the rendered set only in YAML key order, runtime cluster metadata, legacy chart labels on resource/pod metadata, empty collections, redundant release-scoped workload template `namespace`, or NXS-unavoidable K8s defaults
- **WHEN** the system compares the reference with the rendered resource set
- **THEN** the comparison reports a match

#### Scenario: Honor Chart.yaml subchart enabled conditions during verification
- **GIVEN** values defining `nuc-native-gateway.httpRoutes.payments-api` with `nuc-native-gateway.enabled: false` (or omitted), or `nuc-victoria-metrics.vmServiceScrapes.payments-metrics` with `nuc-victoria-metrics.enabled: false` (or omitted), and a reference manifest containing the corresponding resource
- **WHEN** the user runs `helmorph verify`
- **THEN** the disabled subchart renders no resource, and verification fails reporting the missing resource

#### Scenario: Detect selector drift despite metadata label normalization
- **GIVEN** a reference Deployment with `spec.selector.matchLabels` `{app: prototype}` and values that render default NXS selector labels
- **WHEN** the user runs `helmorph verify`
- **THEN** the command exits with a nonzero code and reports the `spec.selector.matchLabels` mismatch on `stderr`

#### Scenario: Reject values that violate the chart schema
- **GIVEN** a values file that violates the root or an enabled subchart schema
- **WHEN** the user runs `helmorph verify` with otherwise valid inputs
- **THEN** the command exits with a nonzero code, reports the validation error on `stderr`, and leaves `stdout` empty

### Requirement: Verification outcome through the CLI
The system SHALL exit with code `0` when the normalized rendered resource set matches the normalized reference resource set. On a mismatch it SHALL exit with a nonzero code and report the differing resource identity and field path, or identify missing, duplicate, or unexpected resources on `stderr`. It SHALL leave `stdout` empty and create no values or rendered-manifest output file.

#### Scenario: Baseline values reproduce the reference
- **GIVEN** the repository fixtures `testdata/baseline-values.yaml` and `testdata/baseline-deployment.yaml`, the release's supported NXS chart, release `prototype`, and namespace `default`
- **WHEN** the user runs `helmorph verify testdata/baseline-values.yaml --release-name prototype --reference testdata/baseline-deployment.yaml`
- **THEN** the command exits with code `0`, leaves `stdout` empty, and creates no verification output file

#### Scenario: Edited values change the replica count
- **GIVEN** the same reference and rendering context, and a copy of the baseline values with only `deployments.web.replicas` changed from `3` to `4`
- **WHEN** the user runs `helmorph verify` with the edited values
- **THEN** the command exits with a nonzero code, identifies `spec.replicas` in `stderr`, leaves `stdout` empty, and creates no verification output file

#### Scenario: Rendered resource set contains an additional resource
- **GIVEN** values that render the matching Deployment and an additional resource absent from the reference
- **WHEN** the user runs `helmorph verify` with those values
- **THEN** the command exits with a nonzero code, identifies the additional resource in `stderr`, leaves `stdout` empty, and creates no verification output file

### Requirement: Layered base values for verification
The system SHALL accept zero or more repeatable `--base-values` flags on `helmorph verify`, each pointing to one YAML file of Helm values. It SHALL merge the `--base-values` files left-to-right and then merge the positional values file on top using Helm values merge semantics (recursive map merge, scalar and list replacement, and `null` key deletion) before schema validation, rendering, and normalized full-resource-set comparison against the reference manifests.

#### Scenario: Verify overlay against multiple base values files in order
- **GIVEN** `base1.yaml` setting `defaultImage: nginx` and `defaultImageTag: "1.26.0"`, `base2.yaml` overriding `defaultImageTag: "1.27.5"`, `values.yaml` defining only `deployments.web.replicas: 3` and `deployments.web.containers.app: {}`, and a reference Deployment `prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base1.yaml --base-values base2.yaml --reference deployment.yaml`
- **THEN** the command merges `base1.yaml`, then `base2.yaml`, then `values.yaml`, validates and renders the merged result, confirms normalized equality with the reference, exits with code `0`, and leaves `stdout` empty

#### Scenario: Detect mismatch when base values order changes effective values
- **GIVEN** the same `base1.yaml`, `base2.yaml`, `values.yaml`, and reference Deployment `prototype-web` expecting `nginx:1.27.5`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base2.yaml --base-values base1.yaml --reference deployment.yaml`
- **THEN** `base1.yaml` overrides `base2.yaml` to `1.26.0`, the command exits with a nonzero code, reports the `spec.template.spec.containers[0].image` mismatch on `stderr`, and leaves `stdout` empty

#### Scenario: Reject extra resource from base values when not disabled in values
- **GIVEN** `base.yaml` defining an extra enabled `services.api` resource, `values.yaml` not disabling `services.api`, and a reference containing only `Deployment/prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base.yaml --reference deployment.yaml`
- **THEN** the command exits with a nonzero code, identifies the unexpected `Service` resource on `stderr`, and leaves `stdout` empty

#### Scenario: Accept verification when overlay disables extra base resource
- **GIVEN** `base.yaml` defining `services.api`, `values.yaml` disabling it (`services.api.disabled: true`) and defining `deployments.web`, and a reference containing only `Deployment/prototype-web`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --base-values base.yaml --reference deployment.yaml`
- **THEN** the command exits with code `0` and leaves `stdout` empty

#### Scenario: Reject unreadable or malformed base values
- **GIVEN** a `--base-values` path that does not exist or contains invalid YAML
- **WHEN** the user runs `helmorph verify`
- **THEN** the command exits with a nonzero code, reports the base values error on `stderr`, and leaves `stdout` empty

### Requirement: Verification inputs via positional values file and reference stream
The system SHALL accept `helmorph verify [flags] <values.yaml>` with exactly one positional argument for the overlay or standalone Helm values file, optional `--reference` (file path or `-`; defaulting to `stdin` when omitted), optional `--release-name`, optional `--namespace`, and repeatable `--base-values`. It SHALL use OCI chart resolution and reject `--chart` and the removed `--values` flag.

#### Scenario: Pipe helm get all into verify with positional values file
- **GIVEN** a `helm get all prototype -n prod` stream piped to `stdin`, base files `nxs.yaml` and `nxs-jmx.yaml`, and `values.yaml`
- **WHEN** the user runs `helmorph verify values.yaml --base-values nxs.yaml --base-values nxs-jmx.yaml`
- **THEN** the command reads the reference release from `stdin`, infers `prototype` and `prod`, verifies the merged values, and exits with code `0`

#### Scenario: Verify against an explicit reference file
- **GIVEN** a Helm values file `values.yaml` and a reference manifest file `deployment.yaml`
- **WHEN** the user runs `helmorph verify values.yaml --release-name prototype --reference deployment.yaml`
- **THEN** the command uses the default OCI chart source, verifies `values.yaml` against `deployment.yaml`, and exits with code `0` on match

#### Scenario: Reject missing positional values file or extra positional arguments
- **WHEN** the user runs `helmorph verify` with zero positional arguments or more than one positional argument
- **THEN** the command exits with a nonzero code, reports the argument error on `stderr`, and leaves `stdout` empty

#### Scenario: Reject missing reference when standard input is a terminal
- **GIVEN** `stdin` is an interactive terminal
- **WHEN** the user runs `helmorph verify values.yaml` without `--reference`
- **THEN** the command exits with a nonzero code, reports that reference manifest input is required on `stderr`, and leaves `stdout` empty

#### Scenario: Reject removed chart and values flags
- **WHEN** the user runs `helmorph verify` with `--chart` or `--values`
- **THEN** the command exits with a nonzero code, reports the unsupported flag on `stderr`, and leaves `stdout` empty

### Requirement: Render namespace selection for verification
The system SHALL resolve the internal Helm render namespace using the `helm-release-input` precedence (`--namespace`, `helm get all` `NAMESPACE:`, unambiguous `meta.helm.sh/release-namespace`, unambiguous resource `metadata.namespace`, or `default`) and normalize release-scoped `metadata.namespace` during comparison.

#### Scenario: Infer a non-default namespace from the reference
- **GIVEN** a reference manifest with `metadata.namespace: staging` and values that reproduce it in `staging`
- **WHEN** the user runs `helmorph verify values.yaml --reference manifest.yaml` without `--namespace`
- **THEN** the command renders in `staging` and exits with code `0`

#### Scenario: Default an unspecified namespace
- **GIVEN** a reference manifest with missing or empty `metadata.namespace` and values that reproduce it in `default`
- **WHEN** the user runs `helmorph verify values.yaml --reference manifest.yaml` without `--namespace`
- **THEN** the command renders in `default` and exits with code `0`

#### Scenario: Use an explicit namespace flag for rendering
- **GIVEN** a reference manifest without `metadata.namespace` and `--base-values` referencing `.Release.Namespace`
- **WHEN** the user runs `helmorph verify values.yaml --namespace qa03 --reference manifest.yaml`
- **THEN** the command renders internally in `qa03`, verifies the normalized resource set, and exits with code `0`

### Requirement: Verify values using the supported chart's rendering behavior
The system SHALL verify against the manifests rendered by the supported NXS chart, including its replica defaults, Ingress rendering, templated tolerations and batch Pod restart policies. The comparison SHALL apply the existing normalization rules.

#### Scenario: Verify inherited replicas and preserve explicit zero
- **GIVEN** Deployment and StatefulSet family replica defaults, a workload overriding the family count with `0`, and a workload targeted by an enabled chart-defined HPA
- **WHEN** the user verifies against a reference with the family counts for untargeted workloads without overrides, `0` for the override, and no `spec.replicas` for the HPA target
- **THEN** verification succeeds for the matching resource set

#### Scenario: Verify wildcard Ingress and templated tolerations
- **GIVEN** values for a wildcard Ingress with a templated name and chart-derived TLS Secret name, and workloads with templated local or generic tolerations
- **WHEN** the user verifies against a matching reference
- **THEN** verification succeeds with the literal wildcard host, resolved Ingress name and derived TLS Secret name, and evaluated tolerations

#### Scenario: Verify batch Pod restart policies
- **GIVEN** values for Jobs, CronJobs and hook Jobs with explicit or default Pod restart policies
- **WHEN** the user verifies against a matching reference
- **THEN** verification succeeds with the explicit Pod policy or `Never` as appropriate, and the raw render contains a single Pod `restartPolicy` key per workload
