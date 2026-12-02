# How-to Guides

## Check edited Helm values

Use the chart archive and release name you used to generate the values. Pass the original Deployment as the reference:

```sh
./helmorph verify --chart ./nxs-universal-chart-3.2.0.tgz \
  --release-name prototype --values values.yaml --reference deployment.yaml
```

If the rendered output differs, use the field path or resource identity reported on `stderr` to find the difference. See [exit codes](../reference/README.md#exit-codes).
