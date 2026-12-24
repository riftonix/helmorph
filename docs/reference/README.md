# CLI Reference

```text
helmorph convert [--chart-source SOURCE] [--release-name NAME] [--namespace NS] [--base-values FILE]... [--strict] [MANIFEST | -]
helmorph verify  [--chart-source SOURCE] [--release-name NAME] [--namespace NS] [--base-values FILE]... [--reference MANIFEST | -] VALUES
helmorph basify  [--rewrite] VALUES1 VALUES2 [VALUES3...]
```

Use `--` for long flags. Run `helmorph --help` or `helmorph <command> --help` to display help on `stdout`.

## Chart Source and Caching

Both commands use `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.6` by default. `SOURCE` selects an OCI repository with an optional `:3.2.6` tag; an omitted tag resolves to `3.2.6`. Local chart archives and the former `--chart` flag are not supported.

The first render anonymously fetches the chart, verifies its archive checksum and metadata, and saves it under `os.UserCacheDir()/helmorph/charts/`. Concurrent downloads for the same cache entry are deduplicated across goroutines and processes so only one registry fetch occurs on a cold cache. A verified cached archive is reused without registry access. Each resolved OCI source has a separate cache entry.

## Input Formats and Standard Input

Both `convert` and `verify` accept either:

- `helm get all <release> [-n <ns>]` output (auto-detected by `NAME:` header and `HOOKS:` / `MANIFEST:` sections; extracts release name, optional namespace, and all hook and manifest resources while ignoring values and `NOTES:`); or
- Plain single- or multi-document Kubernetes YAML (`helm get manifest`, `kubectl get -o yaml`, or files).

On `convert`, omitting the positional path or passing `-` reads manifests from `stdin`. On `verify`, `VALUES` is passed as the required positional argument (the former `--values` flag is removed), and omitting `--reference` or passing `--reference -` reads reference manifests from `stdin`. Interactive terminal `stdin` is rejected when input is omitted.

## Optional `--release-name` and `--namespace`

- `--release-name` is optional. When omitted, it is inferred in order from:
  1. `helm get all` `NAME:` header;
  2. unambiguous `metadata.annotations["meta.helm.sh/release-name"]`;
  3. unambiguous `metadata.labels["app.kubernetes.io/instance"]`.
  Inferred release names are reported on `stderr`.
- `--namespace` is optional and used only for internal Helm rendering (never emitted into native `values.yaml`). When omitted, it is inferred from `helm get all` `NAMESPACE:`, then `meta.helm.sh/release-namespace`, then unambiguous resource `metadata.namespace`, defaulting to `default`.

## Base Values, Naming, and Fallbacks

- Each `--base-values` takes one YAML file, merged left-to-right before applying the overlay. Additive workload and container lists under `generic` and `*General` (`extraVolumes`/`volumes`, `extraImagePullSecrets`, `env`, `envFrom`, `volumeMounts`/`extraVolumeMounts`) are reconciled against the real rendered manifests, and overlay keys already reproduced by base values are pruned transactionally.
- Resource keys are derived from `metadata.name` using the effective NXS naming prefix (`releasePrefix`, `nameOverride`, `generic.fullnameOverride`, `generic.nameSuffix`). When `--base-values` does not set `releasePrefix` and input names are unprefixed, `convert` falls back to emitting `releasePrefix: "-"`.
- If conversion fails and `--base-values` sets neither `nameOverride` nor `generic.fullnameOverride`, `convert` tries the `app.kubernetes.io/name` shared by at least two resource selectors. All nonempty selectors on supported workloads, Services, and PodDisruptionBudgets must agree. The overlay includes `nameOverride` only if the full render matches the input. This retry also runs in `--strict` mode. Helmorph never infers `generic.fullnameOverride`.
- Native CUE rules cover core NXS sections (`deployments`, `statefulSets`, `daemonSets`, `pods`, `jobs`, `cronJobs`, `hooks`, `services`, `ingresses`, `networkPolicies`, `configMaps`, `secrets`, `hpas`, `pdbs`, `serviceAccount`, `pvcs`, and `pvs`), Gateway API `HTTPRoute` resources (`gateway.networking.k8s.io/v1` and `v1beta1`) mapped under the `nuc-native-gateway` subchart (`nuc-native-gateway.enabled: true` + `nuc-native-gateway.httpRoutes.<name>`), and VictoriaMetrics `VMServiceScrape` resources (`operator.victoriametrics.com/v1beta1`) mapped under the `nuc-victoria-metrics` subchart (`nuc-victoria-metrics.enabled: true` + `nuc-victoria-metrics.vmServiceScrapes.<key>`).
- Unsupported kinds/CRDs, unsupported fields, or resources failing render verification automatically fall back to `extraDeploy` (with Go template `{{`/`}}` escaping, release-scoped `metadata.namespace` stripped, and cross-namespace `metadata.namespace` preserved) and are logged to `stderr`. Pass `--strict` to disable `extraDeploy` fallback.

## Extracting Shared Base Values (`basify`)

`helmorph basify [--rewrite] VALUES1 VALUES2 [VALUES3...]` extracts a shared base Helm values YAML document from two or more explicit YAML files and writes it to `stdout` (emitting `{}` when nothing is shared). It runs completely offline without chart access:

- **Strict-presence majority rule (`N/2 + 1`):** a key is considered only when present in all `N` input files. When at least `floor(N/2) + 1` inputs hold a YAML mapping at a key, `basify` recurses across those mappings using only child keys present in all of them (keeping the `N/2 + 1` vote threshold across all `N` inputs, or emitting `{}` when at least `N/2 + 1` explicitly hold `{}`). Otherwise scalars, lists, and `null` are compared atomically and extracted when at least `floor(N/2) + 1` inputs agree.
- **Lossless pre-write self-check:** before emitting `stdout` or modifying any file, `basify` verifies via YAML round-trip parsing and Helm merge/coalesce semantics that layering every original file and every pruned overlay on top of the extracted base reproduces the original effective values.
- **`--rewrite`:** after writing base values to `stdout`, atomically rewrites each input file (preserving permissions) with extracted common keys stripped and newly empty parent mappings collapsed (writing `{}` if all keys were covered). Rewritten overlays are canonically serialized YAML, so comments and custom formatting are not preserved. Without `--rewrite`, input files are never modified.

## Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success. |
| Nonzero | Invalid arguments or a chart resolution, input, rendering, or comparison error. See `stderr`. |
