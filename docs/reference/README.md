# CLI Reference

```text
helmorph convert --chart ARCHIVE --release-name NAME DEPLOYMENT
helmorph verify --chart ARCHIVE --release-name NAME --values VALUES --reference DEPLOYMENT
```

Both commands require the local `nxs-universal-chart` `3.2.0` archive with bundled dependencies and a YAML file containing exactly one `apps/v1 Deployment`. Rendering uses the Deployment's `metadata.namespace`, or `default` if missing or empty.

`convert` requires explicit `spec.replicas` and one container with an explicit image tag. It writes verified YAML to `stdout`. `verify` reads one values file and writes no output on a match.

## Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success. |
| `1` | Input, rendering, or comparison error. See `stderr`. |
| `2` | Invalid command-line arguments. |
