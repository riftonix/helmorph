# Native Deployment Conversion Delta Specification

## ADDED Requirements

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

## MODIFIED Requirements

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

## REMOVED Requirements

### Requirement: Render-verified per-resource extraDeploy fallback
**Reason:** The requirement and its unsupported-field scenario refer to `3.2.5`; `terminationMessagePolicy` is now supported natively.
**Migration:** Use `Per-resource extraDeploy fallback`, which preserves fallback behavior for fields unsupported by the selected chart.

## RENAMED Requirements

- FROM: `### Requirement: Full native NXS 3.2.5 resource and field mapping via CUE`
- TO: `### Requirement: Native NXS resource and field mapping via CUE`
