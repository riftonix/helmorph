# CLI Reference

```text
helmorph convert [--chart-source SOURCE] --release-name NAME DEPLOYMENT
helmorph verify [--chart-source SOURCE] --release-name NAME --values VALUES --reference DEPLOYMENT
```

Use `--` for long flags. Run `helmorph --help` or `helmorph <command> --help` to display help on `stdout`.

Both commands use `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5` by default. `SOURCE` selects an OCI repository with an optional `:3.2.5` tag; an omitted tag resolves to `3.2.5`. Local chart archives and the former `--chart` flag are not supported.

The first render anonymously fetches the chart, verifies its archive checksum and metadata, and saves it under `os.UserCacheDir()/helmorph/charts/`. A verified cached archive is reused without registry access. Each resolved OCI source has a separate cache entry.

Both commands require a YAML file containing exactly one `apps/v1 Deployment`. Rendering uses the Deployment's `metadata.namespace`, or `default` if missing or empty. `convert` requires explicit `spec.replicas` and one container with an explicit image tag. It writes verified YAML to `stdout`. `verify` reads one values file and writes no output on a match.

## Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success. |
| Nonzero | Invalid arguments or a chart resolution, input, rendering, or comparison error. See `stderr`. |
