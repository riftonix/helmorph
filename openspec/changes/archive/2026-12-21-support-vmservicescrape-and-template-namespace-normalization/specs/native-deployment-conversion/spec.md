# Native Deployment Conversion Delta Specification

## ADDED Requirements

### Requirement: Native VMServiceScrape mapping via nuc-victoria-metrics subchart
The system SHALL map `operator.victoriametrics.com/v1beta1` `VMServiceScrape` resources via `rules/subcharts/nuc_victoria_metrics/` into `nuc-victoria-metrics.vmServiceScrapes.<key>` with `enabled: true`, setting `name`, passing `spec` verbatim without `tpl` escaping, preserving cross-namespace `namespace` and non-default `apiVersion`, subtracting managed/common metadata, skipping `releasePrefix` fallback, and disambiguating colliding names.

#### Scenario: Convert a release-scoped VMServiceScrape natively in strict mode
- **GIVEN** an `operator.victoriametrics.com/v1beta1` `VMServiceScrape` named `payments-metrics` in release namespace `prod` with `spec.selector`, `spec.endpoints`, custom labels, and annotations
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod --strict`
- **THEN** the command exits with code `0`, emits `nuc-victoria-metrics.enabled: true` and `nuc-victoria-metrics.vmServiceScrapes.payments-metrics` with `name: payments-metrics` and matching `spec` without `namespace` or `apiVersion`, does not emit `releasePrefix: "-"`, and verifies the rendered output

#### Scenario: Preserve literal Go template delimiters inside VMServiceScrape spec without escaping
- **GIVEN** a `VMServiceScrape` whose `spec` contains a literal `{{ $labels.app }}` string
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod --strict`
- **THEN** the emitted `nuc-victoria-metrics.vmServiceScrapes.<key>.spec` keeps `{{ $labels.app }}` unescaped so `nuc-victoria-metrics` `toYaml` rendering reproduces `{{ $labels.app }}` verbatim and verification passes

#### Scenario: Preserve cross-namespace VMServiceScrape and disambiguate colliding names
- **GIVEN** two `VMServiceScrape` resources both named `shared-metrics`, one in release namespace `prod` and one in `monitoring`
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod --strict`
- **THEN** both resources map natively under distinct keys in `nuc-victoria-metrics.vmServiceScrapes` with `name: shared-metrics`, the cross-namespace entry sets `namespace: monitoring`, and verification passes

#### Scenario: Fall back VMServiceScrape with unrepresentable metadata fields to extraDeploy
- **GIVEN** a `VMServiceScrape` carrying unsupported metadata fields such as non-empty `metadata.finalizers`
- **WHEN** the user runs `helmorph convert` without `--strict`
- **THEN** the resource is routed to `extraDeploy` instead of `nuc-victoria-metrics.vmServiceScrapes` and verification passes; under `--strict`, conversion fails with a diagnostic error

## MODIFIED Requirements

### Requirement: Verification against the full rendered output
The system SHALL emit values only after merging any `--base-values` beneath the overlay, validating against the chart schema, and confirming that the normalized rendered resource set matches the normalized input set. Normalization SHALL strip runtime fields, ignore NXS-forced labels on resource/pod metadata (never on selectors), and normalize empty collections, release-scoped `metadata.namespace`, redundant release-scoped workload template `namespace`, and NXS-unavoidable K8s defaults.

#### Scenario: Key order and status do not affect the result
- **GIVEN** the baseline Deployment with reordered YAML keys and an added top-level `status`
- **WHEN** the user converts the manifest with the same rendering parameters
- **THEN** the command emits equivalent native values

#### Scenario: Legacy chart labels and cluster metadata do not cause mismatch
- **GIVEN** a Deployment migrated from a legacy Helm chart with `helm.sh/chart: legacy-1.0.0`, `metadata.uid`, and `metadata.resourceVersion`
- **WHEN** the user runs `helmorph convert`
- **THEN** the command maps the Deployment natively without falling back to `extraDeploy` and exits with code `0`

#### Scenario: Redundant release-scoped namespace in Job hook pod template maps natively
- **GIVEN** a `batch/v1` `Job` with `helm.sh/hook`, `helm.sh/hook-weight`, and `helm.sh/hook-delete-policy` annotations in release namespace `prod` whose `spec.template.metadata.namespace` is also `prod`
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod --strict`
- **THEN** the command maps the Job natively under `hooks.<key>` preserving hook annotations and exits with code `0`

#### Scenario: Redundant release-scoped namespace in workload pod template maps natively
- **GIVEN** a `Deployment` (or `StatefulSet`, `DaemonSet`, `Job`, `CronJob`) in release namespace `prod` whose `spec.template.metadata.namespace` is `prod` (or empty/`null`)
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod --strict`
- **THEN** the command normalizes the redundant template namespace, maps the workload natively, and exits with code `0`

#### Scenario: Non-matching namespace in Job hook pod template fails closed
- **GIVEN** a `batch/v1` hook `Job` in release namespace `prod` whose `spec.template.metadata.namespace` is `other-ns`
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod`
- **THEN** the non-matching template namespace is preserved so native mapping rejects it and routes the Job to `extraDeploy` (or exits nonzero under `--strict`)

#### Scenario: The rendered selector differs from the input
- **GIVEN** an input Deployment with a selector the native values do not reproduce under `--strict`
- **WHEN** the command compares the rendered Deployment with the input
- **THEN** the command exits with a nonzero code, leaves `stdout` empty, and reports the mismatched field path in `stderr`

#### Scenario: The chart renders an extra resource
- **GIVEN** `--strict` is enabled and the rendered set contains an unexpected resource absent from the input
- **WHEN** the command verifies the full resource set
- **THEN** the command exits with a nonzero code, leaves `stdout` empty, and identifies the extra resource in `stderr`

### Requirement: Full native NXS 3.2.5 resource and field mapping via CUE
The system SHALL map Kubernetes resource kinds and fields supported natively by `nxs-universal-chart` `3.2.5` through embedded CUE rules, covering core workloads (`deployments`, `statefulSets`, `daemonSets`, `pods`, `jobs`, `cronJobs`, `hooks`), core supporting resources (`services`, `ingresses`, `networkPolicies`, `configMaps`, `secrets`, `hpas`, `pdbs`, `serviceAccount`, `pvcs`, `pvs`), `nuc-native-gateway` `HTTPRoute` resources, and `nuc-victoria-metrics` `VMServiceScrape` resources.

#### Scenario: Convert a multi-resource release with workloads, networking, and hooks
- **GIVEN** a manifest stream containing a Deployment with probes, resources, ports, env, secretKeyRef, and affinity, two Services, an Ingress, a pre-upgrade hook Job, an `HTTPRoute`, and a `VMServiceScrape`
- **WHEN** the user runs `helmorph convert` with compatible `--base-values`
- **THEN** the command emits verified native YAML entries under `deployments`, `services`, `ingresses`, `hooks`, `nuc-native-gateway.httpRoutes`, and `nuc-victoria-metrics.vmServiceScrapes`, and exits with code `0`

#### Scenario: Preserve custom immutable workload selectors natively
- **GIVEN** a Deployment and Service selecting pods solely by `app: prototype` without default NXS selector labels
- **WHEN** the user runs `helmorph convert`
- **THEN** the command sets `generic.useDefaultSelectorLabels: false` and maps `extraSelectorLabels: {app: prototype}` so the rendered selectors match strictly

#### Scenario: Preserve multi-container ordering when non-alphabetical
- **GIVEN** a Deployment with containers ordered `web`, then `alpha-sidecar`
- **WHEN** the user runs `helmorph convert`
- **THEN** the generated container entries preserve the exact container order in the rendered Deployment

### Requirement: Disable extraneous resources inherited from base values
When `--base-values` defines rendered resources absent from the input set, the system SHALL emit native disablement entries so the merged render produces only the input set. For an enabled base `nuc-native-gateway` or `nuc-victoria-metrics` subchart, it SHALL emit `enabled: false` when unused or `null` only for extraneous base entries when kept enabled. Inactive conditional `extraDeploy` entries SHALL NOT be nullified.

#### Scenario: Disable an extra Deployment and Service defined in base values
- **GIVEN** a base values file containing `deployments.other` and `services.api` in addition to shared defaults, and an input containing only Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay sets `disabled: true` for `deployments.other` and `services.api`, and rendering `base + overlay` reproduces only `Deployment/prototype-web`

#### Scenario: Disable an extraDeploy or shared env resource defined in base values
- **GIVEN** a base values file containing an active entry in `extraDeploy` or `envs`, and an input containing only Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay nullifies the extraneous entry so that rendering `base + overlay` reproduces only `Deployment/prototype-web`

#### Scenario: Disable entire nuc-native-gateway subchart when unused in input
- **GIVEN** a base values file with `nuc-native-gateway.enabled: true` and multiple `httpRoutes`, and an input containing only Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay sets `nuc-native-gateway.enabled: false` without emitting per-route `null` entries, and rendering `base + overlay` reproduces only `Deployment/prototype-web`

#### Scenario: Nullify only extraneous base HTTPRoute when subchart stays enabled
- **GIVEN** a base values file with `nuc-native-gateway.enabled: true` defining `httpRoutes.route-a` and `httpRoutes.route-b`, and an input containing only `HTTPRoute/route-a`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml route-a.yaml`
- **THEN** the emitted overlay prunes `nuc-native-gateway.enabled` and `route-a` and emits only `nuc-native-gateway.httpRoutes.route-b: null`, and rendering `base + overlay` reproduces only `HTTPRoute/route-a`

#### Scenario: Disable entire nuc-victoria-metrics subchart when unused in input
- **GIVEN** a base values file with `nuc-victoria-metrics.enabled: true` and multiple `vmServiceScrapes`, and an input containing only Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay sets `nuc-victoria-metrics.enabled: false` without emitting per-entry `null` values, and rendering `base + overlay` reproduces only `Deployment/prototype-web`

#### Scenario: Nullify only extraneous base VMServiceScrape when subchart stays enabled
- **GIVEN** a base values file with `nuc-victoria-metrics.enabled: true` defining `vmServiceScrapes.scrape-a` and `vmServiceScrapes.scrape-b`, and an input containing only `VMServiceScrape/scrape-a`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml scrape-a.yaml`
- **THEN** the emitted overlay prunes `nuc-victoria-metrics.enabled` and `scrape-a` and emits only `nuc-victoria-metrics.vmServiceScrapes.scrape-b: null`, and rendering `base + overlay` reproduces only `VMServiceScrape/scrape-a`

#### Scenario: Preserve inactive conditional extraDeploy entries from base values
- **GIVEN** a base values file like CRPT `nxs.yaml` whose `extraDeploy.crpt-paas-tracing` renders empty when `paasTracing.enabled: false`
- **WHEN** the user runs `helmorph convert --base-values nxs.yaml manifest.yaml`
- **THEN** the emitted overlay does not unnecessarily emit `extraDeploy.crpt-paas-tracing: null`

#### Scenario: Do not re-disable resources already disabled in base values
- **GIVEN** a base values file containing `services.api.disabled: true` and an input Deployment `prototype-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay does not emit `services.api`

### Requirement: Render-verified per-resource extraDeploy fallback
When a resource kind or field is not supported natively by `nxs-universal-chart` `3.2.5`, or when native rendering fails per-resource verification, the system SHALL fall back by placing that resource under `extraDeploy` instead of failing the entire conversion, unless `--strict` is specified. Fallback entries SHALL escape Go template delimiters (`{{` and `}}`), strip release-scoped `metadata.namespace`, preserve cross-namespace `metadata.namespace`, and be reported on `stderr`.

#### Scenario: Fall back unsupported CRD resources to extraDeploy
- **GIVEN** a manifest stream containing a native Deployment plus a `ServiceMonitor`
- **WHEN** the user runs `helmorph convert`
- **THEN** the Deployment is mapped natively under `deployments`, the `ServiceMonitor` is emitted under `extraDeploy`, `stderr` lists the fallback reason, and the command exits with code `0`

#### Scenario: Fall back a Deployment with a field unsupported by NXS 3.2.5
- **GIVEN** a Deployment using `spec.template.spec.hostNetwork: true`, container `terminationMessagePolicy`, or a digest-only container image (`nginx@sha256:...`)
- **WHEN** the user runs `helmorph convert`
- **THEN** the Deployment is placed under `extraDeploy` with a diagnostic reason on `stderr`, and the full rendered output passes verification

#### Scenario: Escape Go template delimiters in extraDeploy manifests
- **GIVEN** a fallback resource containing literal `{{ $labels.app }}` in an annotation or data value
- **WHEN** the user runs `helmorph convert`
- **THEN** the `extraDeploy` entry escapes `{{` and `}}` so Helm `tpl` rendering reproduces the literal `{{ $labels.app }}` string verbatim

#### Scenario: Strip release-scoped namespace and preserve cross-namespace metadata in extraDeploy
- **GIVEN** a `helm get all` dump in namespace `prod` containing a fallback `PodMonitor` with `metadata.namespace: prod` and a fallback `ServiceMonitor` with `metadata.namespace: istio-system`
- **WHEN** the user runs `helmorph convert`
- **THEN** the `PodMonitor` under `extraDeploy` omits `metadata.namespace`, the `ServiceMonitor` preserves `metadata.namespace: istio-system`, and verification passes

#### Scenario: Disable extraDeploy fallback in strict mode
- **GIVEN** a manifest stream containing an unsupported `ServiceMonitor`
- **WHEN** the user runs `helmorph convert --strict`
- **THEN** the command exits with a nonzero code, reports the unsupported resource on `stderr`, and leaves `stdout` empty
