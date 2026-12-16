# Native Deployment Conversion Delta Specification

## ADDED Requirements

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

## MODIFIED Requirements

### Requirement: Full native NXS 3.2.5 resource and field mapping via CUE
The system SHALL map Kubernetes resource kinds and fields supported natively by `nxs-universal-chart` `3.2.5` through embedded CUE rules, covering core workloads (`deployments`, `statefulSets`, `daemonSets`, `pods`, `jobs`, `cronJobs`, `hooks`), core supporting resources (`services`, `ingresses`, `networkPolicies`, `configMaps`, `secrets`, `hpas`, `pdbs`, `serviceAccount`, `pvcs`, `pvs`), and `nuc-native-gateway` `HTTPRoute` resources.

#### Scenario: Convert a multi-resource release with workloads, networking, and hooks
- **GIVEN** a manifest stream containing a Deployment with probes, resources, ports, env, secretKeyRef, and affinity, two Services, an Ingress, a pre-upgrade hook Job, and an `HTTPRoute`
- **WHEN** the user runs `helmorph convert` with compatible `--base-values`
- **THEN** the command emits verified native YAML entries under `deployments`, `services`, `ingresses`, `hooks`, and `nuc-native-gateway.httpRoutes`, and exits with code `0`

#### Scenario: Preserve custom immutable workload selectors natively
- **GIVEN** a Deployment and Service selecting pods solely by `app: prototype` without default NXS selector labels
- **WHEN** the user runs `helmorph convert`
- **THEN** the command sets `generic.useDefaultSelectorLabels: false` and maps `extraSelectorLabels: {app: prototype}` so the rendered selectors match strictly

#### Scenario: Preserve multi-container ordering when non-alphabetical
- **GIVEN** a Deployment with containers ordered `web`, then `alpha-sidecar`
- **WHEN** the user runs `helmorph convert`
- **THEN** the generated container entries preserve the exact container order in the rendered Deployment

### Requirement: Disable extraneous resources inherited from base values
When `--base-values` defines rendered resources absent from the input set, the system SHALL emit native disablement entries so the merged render produces only the input set. For an enabled base `nuc-native-gateway`, it SHALL emit `enabled: false` when unused or `null` only for extraneous base entries when kept enabled. Inactive conditional `extraDeploy` entries SHALL NOT be nullified.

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
- **GIVEN** a manifest stream containing a native Deployment plus a `VMServiceScrape`
- **WHEN** the user runs `helmorph convert`
- **THEN** the Deployment is mapped natively under `deployments`, the `VMServiceScrape` is emitted under `extraDeploy`, `stderr` lists the fallback reason, and the command exits with code `0`

#### Scenario: Fall back a Deployment with a field unsupported by NXS 3.2.5
- **GIVEN** a Deployment using `spec.template.spec.hostNetwork: true` or a digest-only container image (`nginx@sha256:...`)
- **WHEN** the user runs `helmorph convert`
- **THEN** the Deployment is placed under `extraDeploy` with a diagnostic reason on `stderr`, and the full rendered output passes verification

#### Scenario: Escape Go template delimiters in extraDeploy manifests
- **GIVEN** a fallback resource containing literal `{{ $labels.app }}` in an annotation or data value
- **WHEN** the user runs `helmorph convert`
- **THEN** the `extraDeploy` entry escapes `{{` and `}}` so Helm `tpl` rendering reproduces the literal `{{ $labels.app }}` string verbatim

#### Scenario: Strip release-scoped namespace and preserve cross-namespace metadata in extraDeploy
- **GIVEN** a `helm get all` dump in namespace `prod` containing a fallback `VMServiceScrape` with `metadata.namespace: prod` and a fallback `ServiceMonitor` with `metadata.namespace: istio-system`
- **WHEN** the user runs `helmorph convert`
- **THEN** the `VMServiceScrape` under `extraDeploy` omits `metadata.namespace`, the `ServiceMonitor` preserves `metadata.namespace: istio-system`, and verification passes

#### Scenario: Disable extraDeploy fallback in strict mode
- **GIVEN** a manifest stream containing an unsupported `VMServiceScrape`
- **WHEN** the user runs `helmorph convert --strict`
- **THEN** the command exits with a nonzero code, reports the unsupported resource on `stderr`, and leaves `stdout` empty
