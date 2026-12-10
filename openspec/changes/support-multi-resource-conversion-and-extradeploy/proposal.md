# Support Multi-Resource Conversion, `helm get all` Input, Expanded CUE Rules, and `extraDeploy` Fallback

## Why

### Initial Requirements and Drivers
- Teams migrating existing Helm releases to `nxs-universal-chart` (`3.2.5`) want to pipe real cluster/release manifests directly into `helmorph`:
  ```sh
  helm get all <release-name> -n <namespace> | helmorph convert --base-values nxs.yaml > values.yaml
  ```
  without manually splitting resources, extracting hooks separately, or repeating `--release-name`.
- Real Helm releases (such as CRPT services using shared `nxs*.yaml` base values and component `values*.yaml` overlays) contain multiple Kubernetes resource kinds (`Deployment`, `StatefulSet`, `Service`, `Ingress`, `Job` hooks, `ConfigMap`, `Secret`, `HPA`, `PDB`, CRDs such as `HTTPRoute`, `VMServiceScrape`, `ServiceMonitor`, etc.) and rich container/pod configurations far beyond `replicas` + single `image:tag`.
- `nxs-universal-chart` `3.2.5` cannot natively represent every Kubernetes resource kind or every field (for example CRDs, `image@sha256`, `hostNetwork`, `selector.matchExpressions`, or StatefulSet `podManagementPolicy`); those resources need an automatic, render-verified fallback to `extraDeploy`.

### Current Solution
- `helmorph convert` and `helmorph verify` accept only a single file containing exactly one `apps/v1 Deployment` with explicit `spec.replicas` and one tagged container.
- Both commands require `--release-name`, reject `--namespace`, do not read from `stdin`, and cannot parse `helm get all` output.
- Verification compares objects strictly with `cmp.Equal` after stripping only top-level `status`, which causes every manifest migrated from a non-NXS chart (or fetched via `kubectl get -o yaml`) to fail on chart-managed metadata (`helm.sh/chart`, `app.kubernetes.io/name`, `app.kubernetes.io/managed-by`, `app.kubernetes.io/version`) and Kubernetes defaults.
- `internal/mapping/rules/` only maps `Deployment.spec.replicas` and one container's `image`/`imageTag`, with no `extraDeploy` fallback and no `releasePrefix: "-"` fallback.

### Business Problems
- `helmorph` cannot convert real-world Helm releases end-to-end; engineers must still hand-write most of `values.yaml` for workloads, services, ingresses, hooks, and CRDs.
- Duplicating `--release-name` when piping `helm get manifest` and manually combining `helm get hooks` creates friction and error-prone workflows.
- Strict equality on non-functional chart labels and runtime Kubernetes fields blocks adoption on live releases and migrations from legacy Helm charts.

## What Changes

### Goals
- Support reading manifests from `stdin` (or `-`, or a file path) and automatically recognize and normalize both `helm get all` output (`NAME`, `NAMESPACE`, `HOOKS`, `MANIFEST`) and plain multi-document YAML (`helm get manifest`, `kubectl get -o yaml`, files).
- Make `--release-name` optional on `convert` and `verify` with deterministic resolution (`--release-name` -> `helm get all` `NAME:` -> `meta.helm.sh/release-name` annotation -> unambiguous `app.kubernetes.io/instance` label), and add optional `--namespace` used solely for internal Helm rendering (never emitted into native `values.yaml`).
- Upgrade the conversion, pruning, and verification pipeline from a single `Deployment` to arbitrary multi-resource sets, using shared normalization in both `convert` and `verify` (ignoring NXS-forced standard metadata labels on resource/pod metadata, runtime cluster fields, and Kubernetes/NXS defaults while keeping selectors strictly verified).
- Expand embedded CUE rules in `internal/mapping/rules/` to cover all fields supported natively by `nxs-universal-chart` `3.2.5` across workloads (`deployments`, `statefulSets`, `daemonSets`, `pods`, `jobs`, `cronJobs`, `hooks`) and supporting resources (`services`, `ingresses`, `networkPolicies`, `configMaps`, `secrets`, `hpas`, `pdbs`, `serviceAccount`, `pvcs`, `pvs`), including shared `#PodSpec`/`#Container` definitions, global NXS flags (`generic.useDefaultSelectorLabels`, `generic.hookAnnotations`, `generic.autoRolloutChecksums`), and additive base-values subtraction.
- Add `releasePrefix: "-"` as an automatic fallback when `--base-values` does not set `releasePrefix` and input resource names do not carry the default `<release>-` prefix.
- Add render-verified per-resource `extraDeploy` fallback for unsupported kinds/CRDs, resources containing fields absent from NXS `3.2.5`, or resources that fail native render verification, with Helm `tpl` escaping (`{{` -> `{{ "{{" }}`) and portable namespace handling.

### Scope
- **Input & CLI (`cmd/helmorph`, `internal/cli`, `internal/input`)**:
  - Keep `cmd/helmorph/main.go` as a thin entrypoint delegating to `internal/cli`.
  - Allow 0 or 1 positional argument on `helmorph convert` (`stdin` when omitted or `-`).
  - **BREAKING:** Change `helmorph verify` to take `<values.yaml>` as a required positional argument (removing `--values`) and make `--reference` optional (reading from `stdin` when omitted or `-`, rejecting TTY when omitted).
  - Auto-detect `helm get all` output in `internal/input` and extract `NAME`, optional `NAMESPACE`, `HOOKS`, and `MANIFEST` into a decoded Kubernetes resource stream.
  - Make `--release-name` optional (inferred when unambiguous, reported on `stderr`) and add optional `--namespace` (internal render context only; omitted from generated `values.yaml`).
- **Normalization & Multi-Resource Verification (`internal/manifest`, `internal/helmorph/verify.go`)**:
  - Replace single-Deployment verification with multi-resource identity-indexed comparison (`(apiVersion, kind, namespace, name)`) in `internal/manifest`.
  - Apply shared normalization (`internal/manifest/normalize.go`) in both `convert` and `verify`: strip cluster runtime fields (`status`, `uid`, `resourceVersion`, `generation`, `creationTimestamp`, `managedFields`, `selfLink`, `kubectl`/`helm` runtime annotations), ignore NXS-forced standard labels (`app.kubernetes.io/name`, `app.kubernetes.io/instance`, `helm.sh/chart`, `app.kubernetes.io/managed-by`, `app.kubernetes.io/version`) on resource and pod-template metadata (never on selectors), and normalize empty collections and NXS-unavoidable K8s defaults (`progressDeadlineSeconds: 600`, `imagePullPolicy: IfNotPresent`, `Service` port `protocol: TCP`, `Ingress` `pathType: Prefix`, release-scoped `metadata.namespace`).
- **Expanded CUE Mapping & Fallbacks (`internal/mapping/`)**:
  - Keep 100% of CUE execution and NXS chart knowledge inside `internal/mapping`.
  - Add reusable `#PodSpec` / `#Container` rules and full NXS `3.2.5` native rules for all supported resource kinds, plus base-values additive field subtraction and `releasePrefix: "-"` fallback.
  - Add per-resource `extraDeploy` fallback driven by CUE rejection or render-verification diff, escaping Go template delimiters and stripping `metadata.namespace` on release-scoped resources (preserving it on cross-namespace resources).
  - Update `pruneOverlay` to prune multi-resource overlays transactionally against `--base-values`.
- **Diagnostics & Documentation**:
  - Report inferred `--release-name` and any resources placed in `extraDeploy` (with reason) on `stderr`, keeping `stdout` strictly valid YAML.
  - Update unit tests, CLI tests, fixtures, and user docs.

### Non-Goals
- Automatic extraction of custom template variables or helper expressions (for example `crptTemplates`, `COCKROACH_DB_HOST`, or `{{ .Values.imageRepository }}`).
- Standalone optimizations when `--base-values` is not supplied (such as hoisting common fields into `*General` or `defaultImage`).
- Multi-version NXS chart support beyond the pinned `3.2.5` release or umbrella CRD subchart mapping (`nuc-istio`, `nuc-native-gateway`, `nuc-victoria-metrics`, etc. — those resources fall back cleanly to `extraDeploy`).
- Direct Kubernetes cluster access or shelling out to `helm` / `kubectl` / `cue`.

## Capabilities

### New Capabilities
- `helm-release-input`: Unified input ingestion for `helmorph convert` and `helmorph verify` (reference manifests via `--reference` or `stdin`), covering `stdin` support, automatic `helm get all` parsing (`NAME`, `NAMESPACE`, `HOOKS`, `MANIFEST`), plain multi-document YAML ingestion, and optional `--release-name` / `--namespace` resolution.

### Modified Capabilities
- `native-deployment-conversion`: Expand from single-Deployment conversion to multi-resource conversion covering all NXS `3.2.5` native resource kinds and fields via CUE, add automatic `releasePrefix: "-"` fallback, add render-verified per-resource `extraDeploy` fallback, adopt shared migration-friendly normalization, and integrate with `helm-release-input`.
- `deployment-values-verification`: **BREAKING:** Replace `--values` with a positional `<values.yaml>` argument, make `--reference` optional (defaulting to `stdin`), replace single-Deployment strict-only verification with multi-resource verification using the shared normalization policy, and add optional `--release-name` / `--namespace`.

## Impact

### Users and Business Processes
- Primary workflows after implementation:
  ```sh
  # Convert a Helm release via helm get all (infers release name, namespace, MANIFEST, and HOOKS)
  helm get all prototype -n prod | helmorph convert > values.yaml

  # Convert with layered base values
  helm get all prototype -n prod \
    | helmorph convert \
        --base-values nxs.yaml \
        --base-values nxs-jmx.yaml \
        --base-values nxs-kerberos.yaml > values.yaml

  # Convert from helm get manifest (inferred or explicit release name / namespace)
  helm get manifest prototype -n prod | helmorph convert --base-values nxs.yaml > values.yaml
  helm get manifest prototype -n prod | helmorph convert --release-name prototype --namespace prod --base-values nxs.yaml > values.yaml

  # Convert live objects from kubectl
  kubectl get deploy,svc,ing -n prod -l app.kubernetes.io/instance=prototype -o yaml \
    | helmorph convert --base-values nxs.yaml > values.yaml

  # Explicit stdin ("-") or file input
  helmorph convert - < release.txt > values.yaml
  helmorph convert --base-values nxs.yaml release.yaml > values.yaml

  # Strict mode without extraDeploy fallback
  helm get all prototype -n prod | helmorph convert --strict --base-values nxs.yaml > values.yaml

  # Verify generated or edited values against helm get all via stdin
  helm get all prototype -n prod \
    | helmorph verify values.yaml \
        --base-values nxs.yaml \
        --base-values nxs-jmx.yaml

  # Verify against a file with explicit parameters
  helmorph verify values.yaml \
    --release-name prototype \
    --namespace prod \
    --base-values nxs.yaml \
    --reference release.yaml
  ```
- **BREAKING:** `helmorph verify` now takes `<values.yaml>` as its positional argument (replacing `--values`), defaults `--reference` to `stdin` when piped, uses the shared normalization policy (ignoring NXS-forced standard metadata labels and K8s/NXS defaults rather than failing on them), and accepts `--namespace` as an optional flag instead of rejecting it.
- Legacy single-file invocations (`helmorph convert --release-name prototype deployment.yaml`) remain supported.

### Systems and Components
- `cmd/helmorph/`: thin `main.go` entrypoint + binary E2E test (`main_test.go`)
- `internal/cli/`: Cobra CLI commands (`root.go`, `convert.go`, `verify.go`, `cli_test.go`)
- `internal/input/`: `helm get all` + YAML input parsing and release name / render namespace resolution (`input.go`, `input_test.go`)
- `internal/manifest/`: Kubernetes manifest decoding, shared normalization, and multi-resource diff/verification (`decode.go`, `normalize.go`, `diff.go`, unit tests)
- `internal/helmorph/`: pipeline orchestration (`convert.go`, `verify.go`, `values.go`, `render.go` and tests)
- `internal/mapping/`: updated `mapper.go`, `mapper_test.go`; expanded `rules/*.cue` (`context.cue`, `pod.cue`, `workloads.cue`, `networking.cue`, `config.cue`, `observability.cue`, `rbac.cue`, `storage.cue`, `disable.cue`, `extradeploy.cue`)
- `testdata/` and `docs/`

### Data and Integrations
- No new external Go dependencies; continues using `cuelang.org/go`, `helm.sh/helm/v4`, and `k8s.io/apimachinery` against the pinned `nxs-universal-chart` `3.2.5` OCI archive.
