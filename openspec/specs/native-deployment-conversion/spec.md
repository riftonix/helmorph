# Native Deployment Conversion Specification

## Purpose

Generate native Helm values (with render-verified `extraDeploy` fallback) for Kubernetes manifests and verify that rendering those values reproduces the input resource set.

## Requirements

### Requirement: Native conversion of a single Deployment
The system SHALL accept, via `helmorph convert`, one or more Kubernetes resources via a manifest file, `-`, or `stdin` (plain YAML or `helm get all` output), optional `--release-name` and `--namespace`, optional `--strict`, and zero or more `--base-values` files. It SHALL use OCI chart resolution, reject `--chart`, and convert offline without contacting Kubernetes or invoking external `helm` or `cue` binaries, emitting verified overlay YAML to `stdout`.

#### Scenario: Convert the baseline Deployment
- **GIVEN** a baseline Deployment named `prototype-web` with `replicas: 3`, one container with an explicit image tag, and metadata the default chart can reproduce
- **WHEN** the user runs `helmorph convert` with `--release-name prototype` and the baseline file, omitting `--chart-source` and `--base-values`
- **THEN** the command exits with code `0` and emits native values under `deployments.web` without `releasePrefix` or `extraDeploy` that render with the original resource name, namespace, replica count, container name, and image

#### Scenario: Reject the removed chart flag
- **WHEN** the user runs `helmorph convert` with `--chart`
- **THEN** the command exits with a nonzero code, reports the unsupported flag on `stderr`, and emits no values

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

### Requirement: Failure when conversion cannot be verified
The system SHALL exit with a nonzero code, leave `stdout` empty, and report a diagnostic in `stderr` if the input is empty or malformed, the release name cannot be resolved, the chart cannot be resolved, schema validation or rendering fails, or verification fails without a valid fallback.

#### Scenario: Unsupported input
- **GIVEN** a malformed YAML file, an empty manifest stream, or an unsupported resource under `--strict`
- **WHEN** the user runs the conversion
- **THEN** the command rejects the input, reports the reason in `stderr`, and emits no values

#### Scenario: Unsupported chart version
- **GIVEN** an OCI source with an explicit version tag other than the release's supported version
- **WHEN** the user passes that source to `helmorph convert` via `--chart-source`
- **THEN** the command reports the unsupported version and emits no values

### Requirement: Layered base values for conversion
The system SHALL accept zero or more repeatable `--base-values` YAML files on `helmorph convert`, merged left-to-right with Helm values merge semantics beneath the generated overlay. It SHALL emit only the overlay YAML on `stdout` and verify the merged render against the normalized input resource set.

#### Scenario: Merge multiple base values in flag order
- **GIVEN** a first base values file setting `defaultImage: nginx` and `defaultImageTag: "1.26.0"`, a second base values file overriding `defaultImageTag: "1.27.5"`, and an input Deployment named `prototype-web` with container `app` using `nginx:1.27.5` and `replicas: 3`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base1.yaml --base-values base2.yaml deployment.yaml`
- **THEN** the command exits with code `0`, applies `base2.yaml` over `base1.yaml`, verifies that rendering `base1.yaml + base2.yaml + output` matches the normalized input, and writes only the overlay values to `stdout`

#### Scenario: Reverse base values order changes precedence
- **GIVEN** the same `base1.yaml` (`defaultImageTag: "1.26.0"`) and `base2.yaml` (`defaultImageTag: "1.27.5"`), and an input Deployment whose container uses `nginx:1.27.5`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base2.yaml --base-values base1.yaml deployment.yaml`
- **THEN** `base1.yaml` overrides `base2.yaml`, so the generated overlay retains `imageTag: "1.27.5"` to reproduce the input Deployment

#### Scenario: Reject unreadable or malformed base values
- **GIVEN** a `--base-values` path that does not exist or contains invalid YAML
- **WHEN** the user runs `helmorph convert`
- **THEN** the command exits with a nonzero code, reports the base values error on `stderr`, and leaves `stdout` empty

### Requirement: Prune overlay fields already satisfied by base values
When `--base-values` are supplied, the system SHALL remove generated overlay fields that are already reproduced by the merged base values whenever rendering the pruned overlay on top of the merged base values still matches the normalized input resource set. Fields not satisfied by `--base-values` SHALL remain in the emitted overlay.

#### Scenario: Omit image and imageTag already supplied by base defaults
- **GIVEN** a base values file setting `defaultImage: nginx` and `defaultImageTag: "1.27.5"`, and an input Deployment `prototype-web` with `replicas: 3` and one container `app` using `nginx:1.27.5`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay defines `deployments.web.replicas: 3` and `deployments.web.containers.app: {}` without repeating `image` or `imageTag`, and rendering `base + overlay` matches the normalized input

#### Scenario: Emit empty overlay when base values already reproduce the Deployment
- **GIVEN** a base values file that already renders the matching normalized resource set with no extra resources
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the command exits with code `0` and emits an empty YAML mapping (`{}`) on `stdout`

#### Scenario: Keep fields not satisfied by base values
- **GIVEN** a base values file setting only `releasePrefix: "-"` and an input Deployment `web` with `replicas: 3` and container `app` using `nginx:1.27.5`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the emitted overlay omits `releasePrefix` and keeps `replicas`, `image`, and `imageTag` under `deployments.web`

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

### Requirement: Resolve resource keys from effective NXS naming context
The system SHALL derive NXS map keys from `metadata.name` using the effective naming prefix from the release name and `--base-values` (`releasePrefix`, `nameOverride`, `generic.fullnameOverride`, `generic.nameSuffix`). When `--base-values` does not set `releasePrefix` and input names do not match the default prefix, the system SHALL fall back to emitting `releasePrefix: "-"` before falling back to `extraDeploy`.

#### Scenario: Default release-prefixed name without base values
- **GIVEN** an input Deployment named `prototype-web` with no `--base-values`
- **WHEN** the user runs `helmorph convert --release-name prototype deployment.yaml`
- **THEN** the command maps it under `deployments.web`, does not emit `releasePrefix`, verifies the render, and exits with code `0`

#### Scenario: Unprefixed name with releasePrefix "-" in base values
- **GIVEN** a base values file with `releasePrefix: "-"` and an input Deployment named `web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the command maps it under `deployments.web`, omits `releasePrefix` from the overlay, verifies the render, and exits with code `0`

#### Scenario: Fallback to releasePrefix "-" when unprefixed input has no base releasePrefix
- **GIVEN** an input Deployment named `web` and no `--base-values` setting `releasePrefix`
- **WHEN** the user runs `helmorph convert --release-name prototype deployment.yaml`
- **THEN** the command emits `releasePrefix: "-"` alongside `deployments.web`, verifies the render, and exits with code `0`

#### Scenario: Custom releasePrefix in base values
- **GIVEN** a base values file with `releasePrefix: "prod"` and an input Deployment named `prod-web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml deployment.yaml`
- **THEN** the command maps it under `deployments.web`, verifies the render, and exits with code `0`

#### Scenario: Reject input name that does not match effective prefix
- **GIVEN** a base values file explicitly setting `releasePrefix: "prod"` and an input Deployment named `web`
- **WHEN** the user runs `helmorph convert --release-name prototype --base-values base.yaml --strict deployment.yaml`
- **THEN** the command exits with a nonzero code, reports the naming mismatch on `stderr`, and leaves `stdout` empty

### Requirement: Native NXS resource and field mapping via CUE
The system SHALL map Kubernetes resource kinds and fields supported natively by the selected `nxs-universal-chart` through embedded CUE rules, covering core workloads (`deployments`, `statefulSets`, `daemonSets`, `pods`, `jobs`, `cronJobs`, `hooks`), core supporting resources (`services`, `ingresses`, `networkPolicies`, `configMaps`, `secrets`, `hpas`, `pdbs`, `serviceAccount`, `pvcs`, and `pvs`), `nuc-native-gateway` `HTTPRoute` resources, and `nuc-victoria-metrics` `VMServiceScrape` resources. The workload mappings SHALL preserve explicit PodSpec `enableServiceLinks` including `false`, StatefulSet `spec.podManagementPolicy`, and `restartPolicy`, `terminationMessagePath`, and `terminationMessagePolicy` on main and init containers. Pod and container restart policies SHALL be mapped independently.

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

#### Scenario: Convert the newly supported fields natively
- **GIVEN** a reproducible StatefulSet and governing Service, where the StatefulSet sets `podManagementPolicy: Parallel`, `enableServiceLinks: false`, explicit termination message fields, and an init container restart policy
- **WHEN** the user runs `helmorph convert --strict`
- **THEN** the emitted values reproduce those fields natively without `extraDeploy`

### Requirement: Preserve presence of inherited workload scalars
The system SHALL preserve the input presence and value of `spec.replicas` and PodSpec `enableServiceLinks`. If the base renders either field that the input omits and the chart cannot omit it, conversion SHALL use per-resource fallback, or fail in strict mode, identifying the differing field. The system SHALL use chart-managed HPA omission of replicas when the HPA is mapped natively and the input omits `spec.replicas`.

#### Scenario: Fall back when an inherited replica count cannot be unset
- **GIVEN** base values set `deploymentsGeneral.replicas: 2`, and the input contains Deployment `web` without `spec.replicas` and Deployment `worker` with `spec.replicas: 5`, neither targeted by an HPA
- **WHEN** the user runs `helmorph convert --base-values base.yaml`
- **THEN** `worker` remains native, `web` is emitted under `extraDeploy` without `spec.replicas`, and `stderr` reports fallback for `web` and identifies `spec.replicas`
- **AND** running the same conversion with `--strict` exits nonzero, identifies `spec.replicas` on `stderr`, and leaves `stdout` empty

#### Scenario: Omit inherited replicas for an HPA target
- **GIVEN** base values set `deploymentsGeneral.replicas: 2`, and the input has a Deployment without `spec.replicas` and a natively representable HPA targeting it
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** both resources map natively and the rendered Deployment omits `spec.replicas`

#### Scenario: Fall back when Service link injection cannot be unset
- **GIVEN** base values set `generic.enableServiceLinks: false` and an otherwise reproducible input Deployment omits the field
- **WHEN** the user runs `helmorph convert --base-values base.yaml`
- **THEN** the Deployment is emitted under `extraDeploy` without `enableServiceLinks`, and `stderr` identifies the field
- **AND** running the same conversion with `--strict` exits nonzero, identifies the field on `stderr`, and leaves `stdout` empty

### Requirement: Per-resource extraDeploy fallback
When a resource kind or field is not supported natively by the selected `nxs-universal-chart`, or when native rendering fails per-resource verification, the system SHALL fall back by placing that resource under `extraDeploy` instead of failing the entire conversion, unless `--strict` is specified. Fallback entries SHALL escape Go template delimiters (`{{` and `}}`), strip release-scoped `metadata.namespace`, preserve cross-namespace `metadata.namespace`, and be reported on `stderr`.

#### Scenario: Fall back unsupported CRD resources to extraDeploy
- **GIVEN** a manifest stream containing a native Deployment plus a `ServiceMonitor`
- **WHEN** the user runs `helmorph convert`
- **THEN** the Deployment is mapped natively under `deployments`, the `ServiceMonitor` is emitted under `extraDeploy`, `stderr` lists the fallback reason, and the command exits with code `0`

#### Scenario: Fall back a Deployment with an unsupported field
- **GIVEN** a Deployment using `spec.template.spec.hostNetwork: true` or a digest-only container image (`nginx@sha256:...`)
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

### Requirement: Additive base-values subtraction for shared workload defaults
When `--base-values` defines additive workload or pod settings under `generic` or `*General` (such as `env`, `envFrom`, `extraVolumes`, `volumeMounts`, `annotations`, or `podAnnotations`), the system SHALL subtract entries already contributed by the merged base values from per-resource native mappings so they are not duplicated in the rendered output, and SHALL emit section-level overrides when an inherited list must be cleared.

#### Scenario: Avoid duplicating base envFrom and volumeMounts
- **GIVEN** `--base-values` defining `deploymentsGeneral.envFrom` and `generic.extraVolumes` / `volumeMounts`, and an input Deployment whose container already contains those entries plus service-specific `env`
- **WHEN** the user runs `helmorph convert --base-values nxs.yaml`
- **THEN** the emitted overlay contains only the service-specific `env` without duplicating the inherited `envFrom`, `volumes`, or `volumeMounts`

#### Scenario: Suppress inherited hooksGeneral envFrom when absent from hook Jobs
- **GIVEN** `--base-values` setting `hooksGeneral.envFrom` and an input hook Job whose containers have no `envFrom`
- **WHEN** the user runs `helmorph convert --base-values nxs.yaml`
- **THEN** the emitted overlay sets `hooksGeneral.envFrom: []` so the rendered hook Job matches the input

### Requirement: Render namespace selection for conversion
The system SHALL resolve the internal Helm render namespace using the `helm-release-input` precedence (`--namespace`, `helm get all` `NAMESPACE:`, unambiguous `meta.helm.sh/release-namespace`, unambiguous resource `metadata.namespace`, or `default`) without emitting a namespace field into native `values.yaml`.

#### Scenario: Infer a non-default namespace from the manifest
- **GIVEN** a reproducible Deployment with `metadata.namespace: staging`
- **WHEN** the user runs `helmorph convert` without `--namespace`
- **THEN** the command renders internally in `staging`, verifies the match, and emits native values without a namespace field

#### Scenario: Default an unspecified namespace
- **GIVEN** a reproducible Deployment with missing or empty `metadata.namespace`
- **WHEN** the user runs `helmorph convert` without `--namespace`
- **THEN** the command renders internally in `default`, verifies the match, and emits native values without a namespace field

#### Scenario: Use an explicit namespace override for rendering
- **GIVEN** a manifest without `metadata.namespace` and `--base-values` referencing `.Release.Namespace`
- **WHEN** the user runs `helmorph convert --namespace qa03`
- **THEN** the command renders internally in `qa03`, verifies the match, and emits native values without a namespace field

### Requirement: Native HTTPRoute mapping via nuc-native-gateway subchart
The system SHALL map `HTTPRoute` resources (`v1` and `v1beta1`) via `internal/mapping/rules/subcharts/nuc_native_gateway/` into `nuc-native-gateway.httpRoutes.<name>` with `nuc-native-gateway.enabled: true`. It SHALL pass `spec` through verbatim while escaping `{{` and `}}`, preserve cross-namespace `namespace`, emit non-default `apiVersion`, subtract managed/common labels and annotations, skip `releasePrefix` fallback, and route `__helm_docs_example__` to `extraDeploy`.

#### Scenario: Convert a full-featured HTTPRoute natively in strict mode
- **GIVEN** a `gateway.networking.k8s.io/v1` `HTTPRoute` named `payments-api` in release namespace `prod` with `parentRefs`, `hostnames`, `rules` (`matches`, `filters`, `backendRefs`, `timeouts`, `retry`), custom labels, and annotations
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod --strict`
- **THEN** the command exits with code `0`, emits `nuc-native-gateway.enabled: true` and `nuc-native-gateway.httpRoutes.payments-api` without `namespace` or `apiVersion`, does not emit `releasePrefix: "-"`, and verifies the rendered output

#### Scenario: Escape Go template delimiters inside HTTPRoute spec
- **GIVEN** an `HTTPRoute` whose `spec` contains a literal `{{ raw }}` string inside a filter value
- **WHEN** the user runs `helmorph convert --strict`
- **THEN** the emitted `nuc-native-gateway.httpRoutes.<name>.spec` escapes `{{` and `}}` so `nuc-native-gateway` `tpl` rendering reproduces `{{ raw }}` verbatim and verification passes

#### Scenario: Preserve cross-namespace and v1beta1 overrides on HTTPRoute
- **GIVEN** a `gateway.networking.k8s.io/v1beta1` `HTTPRoute` named `legacy-route` with `metadata.namespace: edge-gateway` converted in render namespace `prod`
- **WHEN** the user runs `helmorph convert --release-name prototype --namespace prod --strict`
- **THEN** the emitted `nuc-native-gateway.httpRoutes.legacy-route` includes `apiVersion: gateway.networking.k8s.io/v1beta1` and `namespace: edge-gateway`, and verification passes

#### Scenario: Convert a bare HTTPRoute without adding invalid disabled field
- **GIVEN** a `gateway.networking.k8s.io/v1` `HTTPRoute` named `bare-route` with no `spec`, no custom labels, and no annotations
- **WHEN** the user runs `helmorph convert --release-name prototype --strict`
- **THEN** the emitted `nuc-native-gateway.httpRoutes.bare-route` is `{}` (without `disabled`), passes `nuc-native-gateway` schema validation, and verifies cleanly

#### Scenario: Fall back reserved __helm_docs_example__ HTTPRoute to extraDeploy
- **GIVEN** an `HTTPRoute` named `__helm_docs_example__`
- **WHEN** the user runs `helmorph convert` without `--strict`
- **THEN** the resource is routed to `extraDeploy` instead of `nuc-native-gateway.httpRoutes` and verification passes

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

### Requirement: Adopt input resources already reproduced by base values
When `--base-values` is supplied, the system SHALL check whether the merged base values already render normalized resources identical to one or more input resources before running native CUE mapping. Any input resource reproduced identically by the merged base values SHALL be adopted directly from the base layer—including resources from native sections, `base.extraDeploy`, shared `envs`/`secretEnvs`, or enabled subcharts, and including resource shapes outside the native CUE rules—without emitting an overlay `extraDeploy` fallback or failing `--strict` mode. Remaining non-adopted input resources SHALL still be converted natively (or routed to `extraDeploy` in non-strict mode), and extraneous base resources SHALL remain disabled.

#### Scenario: Adopt all resources from base values including a CRD in strict mode
- **GIVEN** a base values file rendering a Deployment and a custom resource via `base.extraDeploy` alongside an extraneous Service, and an input manifest containing only that Deployment and custom resource
- **WHEN** the user runs `helmorph convert --strict --base-values base.yaml`
- **THEN** the command exits with code `0`, adopts both resources directly from the base layer, emits only the disablement for the extraneous Service, and does not copy the custom resource into overlay `extraDeploy`

#### Scenario: Adopt an unchanged base Deployment while mapping a new Service natively
- **GIVEN** a base values file defining `deployments.web` and an extraneous `deployments.old`, and an input containing the matching Deployment `prototype-web` plus a new Service `prototype-web` absent from base
- **WHEN** the user runs `helmorph convert --strict --release-name prototype --base-values base.yaml`
- **THEN** the command adopts `deployments.web` from base without re-emitting it in the overlay, maps the new Service natively under `services.web`, disables `deployments.old`, and verifies against the full resource set

#### Scenario: Adopt one subchart route from base values while disabling extraneous base routes
- **GIVEN** a base values file enabling `nuc-native-gateway` with `httpRoutes.route-a` and `httpRoutes.route-b`, and an input containing only `HTTPRoute/route-a`
- **WHEN** the user runs `helmorph convert --strict --namespace prod --base-values base.yaml`
- **THEN** the command adopts `route-a` from base, emits only `nuc-native-gateway.httpRoutes.route-b: null`, and exits with code `0`
