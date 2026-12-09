# CLI Reference

```text
helmorph convert [--chart-source SOURCE] [--base-values FILE]... --release-name NAME DEPLOYMENT
helmorph verify [--chart-source SOURCE] [--base-values FILE]... --release-name NAME --values VALUES --reference DEPLOYMENT
```

Use `--` for long flags. Run `helmorph --help` or `helmorph <command> --help` to display help on `stdout`.

Both commands use `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5` by default. `SOURCE` selects an OCI repository with an optional `:3.2.5` tag; an omitted tag resolves to `3.2.5`. Local chart archives and the former `--chart` flag are not supported.

The first render anonymously fetches the chart, verifies its archive checksum and metadata, and saves it under `os.UserCacheDir()/helmorph/charts/`. A verified cached archive is reused without registry access. Each resolved OCI source has a separate cache entry.

Both commands require a YAML file containing exactly one `apps/v1 Deployment`. Rendering uses the Deployment's `metadata.namespace`, or `default` if missing or empty. `convert` requires explicit `spec.replicas` and one container with an explicit image tag. It writes verified overlay YAML to `stdout`. `verify` applies the file from `--values` as the overlay and writes no output on a match.

Each `--base-values` takes one YAML file. Both commands merge these files in flag order, with later files taking precedence, then apply the overlay last. Helm coalesces the result with the chart defaults and validates it before rendering.

The Deployment name must match how the chart renders it with the selected release name and values. For example, with the default naming rules, release `prototype` and key `web` produce `prototype-web`. For an unprefixed name such as `web`, set `releasePrefix: "-"` in a base file for `convert`.

## Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success. |
| Nonzero | Invalid arguments or a chart resolution, input, rendering, or comparison error. See `stderr`. |
