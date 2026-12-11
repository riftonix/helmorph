# How-to Guides

## Convert a Helm release via `helm get all`

Pipe `helm get all` directly into `helmorph convert`. Helmorph automatically detects the format, infers the release name and render namespace, includes both `MANIFEST:` and `HOOKS:`, maps supported resources natively, and falls back unsupported CRDs or fields to `extraDeploy`:

```sh
helm get all prototype -n prod | helmorph convert > values.yaml
```

With layered shared base values:

```sh
helm get all prototype -n prod \
  | helmorph convert \
      --base-values nxs.yaml \
      --base-values nxs-jmx.yaml \
      --base-values nxs-kerberos.yaml > values.yaml
```

## Convert from `helm get manifest`, `kubectl`, or a file

```sh
# From helm get manifest (inferred or explicit release name / namespace)
helm get manifest prototype -n prod | helmorph convert --base-values nxs.yaml > values.yaml
helm get manifest prototype -n prod \
  | helmorph convert --release-name prototype --namespace prod --base-values nxs.yaml > values.yaml

# From live cluster objects via kubectl
kubectl get deploy,svc,ing -n prod -l app.kubernetes.io/instance=prototype -o yaml \
  | helmorph convert --base-values nxs.yaml > values.yaml

# From explicit stdin ("-") or a manifest file
helmorph convert - < release.txt > values.yaml
helmorph convert --base-values nxs.yaml release.yaml > values.yaml
```

To use a byte-identical OCI mirror of `nxs-universal-chart:3.2.5`, add `--chart-source oci://registry.example.com/charts/nxs-universal-chart:3.2.5`.

## Disable `extraDeploy` fallback (`--strict`)

Pass `--strict` to fail instead of placing unsupported resources or fields under `extraDeploy`:

```sh
helm get all prototype -n prod \
  | helmorph convert --strict --base-values nxs.yaml > values.yaml
```

## Verify generated or edited Helm values

Pass the values file as the positional argument and pipe the reference release via `stdin` (or pass `--reference <file>`):

```sh
# Pipe helm get all into verify (omitting --reference and --release-name)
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

`verify` exits with code `0` and leaves `stdout` empty on match. On mismatch, it prints the differing resource identity and field path (or missing/unexpected/duplicate resources) to `stderr`. See [exit codes](../reference/README.md#exit-codes).
