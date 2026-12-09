# How-to Guides

## Convert a Deployment to Helm values

Pass one `apps/v1 Deployment` with explicit `spec.replicas` and one container with an explicit image tag. Set the Helm release name and redirect `stdout` to a values file:

```sh
./helmorph convert \
  --release-name prototype deployment.yaml > values.yaml
```

The command writes verified YAML values. It uses the pinned official OCI chart by default and caches the verified archive for later conversions. To use a byte-identical mirror, add `--chart-source oci://registry.example.com/charts/nxs-universal-chart:3.2.5`.

## Check edited Helm values

Use the release name you used to generate the values. Pass the original Deployment as the reference:

```sh
./helmorph verify \
  --release-name prototype --values values.yaml --reference deployment.yaml
```

The command uses the pinned official chart by default. To use a byte-identical OCI mirror, add `--chart-source oci://registry.example.com/charts/nxs-universal-chart:3.2.5`. The tag can be omitted because `3.2.5` is the only supported version.

If the rendered output differs, use the field path or resource identity reported on `stderr` to find the difference. See [exit codes](../reference/README.md#exit-codes).

## Convert and verify with shared values

Pass one `--base-values` per file, from the most general layer to the most specific. When you verify the generated overlay, pass the same base files in the same order:

```sh
./helmorph convert \
  --release-name prototype \
  --base-values common.yaml \
  --base-values production.yaml \
  deployment.yaml > values.yaml

./helmorph verify \
  --release-name prototype \
  --base-values common.yaml \
  --base-values production.yaml \
  --values values.yaml \
  --reference deployment.yaml
```

For example, if both base files set `defaultImageTag`, `production.yaml` wins. The generated `values.yaml` contains the overrides still needed to reproduce `deployment.yaml`. If the base files already reproduce the Deployment with no extra resources, the overlay is `{}`.

The combined render must contain only the reference Deployment. If `common.yaml` defines a `services.api` entry, `convert` can emit `services.api.disabled: true` in the overlay to suppress that Service. When checking a hand-edited overlay, keep any such override that is needed to pass `verify`.
