# Explanation

## Why Helmorph renders the chart

Different values can produce the same Kubernetes manifests. Helmorph uses the embedded Helm v4 renderer (including `Chart.yaml` subchart dependency conditions such as `nuc-native-gateway.enabled` and `nuc-victoria-metrics.enabled`) as the source of truth: `convert` proposes native `nxs-universal-chart` `3.2.6` values via CUE rules, renders the full chart, and emits `values.yaml` only after verification confirms the rendered resource set matches the input. `verify` runs the exact same render and normalized comparison on values you supply.

## Shared normalization policy

Both `convert` and `verify` normalize input and rendered resources before comparing them:

- **Cluster runtime fields** (`status`, `metadata.uid`, `resourceVersion`, `generation`, `creationTimestamp`, `managedFields`, `selfLink`, and Helm/kubectl runtime annotations) are stripped so live `kubectl get -o yaml` exports verify cleanly.
- **NXS-forced metadata labels** (`app.kubernetes.io/name`, `app.kubernetes.io/instance`, `helm.sh/chart`, `app.kubernetes.io/managed-by`, `app.kubernetes.io/version`) are ignored on resource metadata and pod template metadata so releases migrated from legacy Helm charts do not fail on chart metadata. Selectors (`spec.selector.matchLabels`, `Service.spec.selector`) are **never** relaxed because selectors are immutable in Kubernetes.
- **Empty collections and NXS-unavoidable Kubernetes defaults** (empty `annotations`/`labels`/`volumes`/`volumeMounts`, `Deployment.spec.progressDeadlineSeconds: 600`, `imagePullPolicy: IfNotPresent`, `Service` port `protocol: TCP`, `Ingress` `pathType: Prefix`, release-scoped `metadata.namespace`, and redundant release-scoped `namespace` on workload template metadata) are normalized identically on both sides.

## Render-verified `extraDeploy` fallback and base pruning

Resources whose kind or fields cannot be represented natively in `nxs-universal-chart` `3.2.6` (such as CRDs, `hostNetwork`, digest images, or resources that fail per-resource render verification) automatically fall back to `extraDeploy` unless `--strict` is set. Fallback manifests escape `{{`/`}}` for Helm `tpl` rendering and strip release-scoped `metadata.namespace` while preserving cross-namespace metadata.

With `--base-values`, Helmorph reconciles additive workload and container lists from `generic` and `*General` directly against the real rendered manifests (preserving NXS concatenation order and emitting empty-list overrides when needed), disables extraneous rendered base resources without nullifying inactive conditional `extraDeploy` entries, and transactionally prunes redundant overlay keys (including map-merged annotations) only when re-rendering confirms full-set equivalence.
