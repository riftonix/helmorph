# How-to Guides

## Convert a Deployment to Helm values

Pass one `apps/v1 Deployment` with explicit `spec.replicas` and one container with an explicit image tag. Set the Helm release name and redirect `stdout` to a values file:

```sh
./helmorph convert \
  --release-name prototype deployment.yaml > values.yaml
```

The command writes native values with a `deployments` entry only after rendering and comparison succeed. It uses the pinned official OCI chart by default and caches the verified archive for later conversions. To use a byte-identical mirror, add `--chart-source oci://registry.example.com/charts/nxs-universal-chart:3.2.5`.

## Check edited Helm values

Use the release name you used to generate the values. Pass the original Deployment as the reference:

```sh
./helmorph verify \
  --release-name prototype --values values.yaml --reference deployment.yaml
```

The command uses the pinned official chart by default. To use a byte-identical OCI mirror, add `--chart-source oci://registry.example.com/charts/nxs-universal-chart:3.2.5`. The tag can be omitted because `3.2.5` is the only supported version.

If the rendered output differs, use the field path or resource identity reported on `stderr` to find the difference. See [exit codes](../reference/README.md#exit-codes).
