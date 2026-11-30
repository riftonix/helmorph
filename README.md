# Helmorph

Converts plain Kubernetes manifests into values.yaml for a universal Helm chart (appchart / nxs-universal-chart).

Helmorph reads a set of kubectl manifests, generates chart values, and verifies the result by rendering the target chart with the generated values and comparing the rendered resource set against the input.

## Quick start

Pull the NXS chart archive:

```sh
helm pull oci://registry.nixys.ru/nuc/nxs-universal-chart --version 3.2.0 --destination testdata
```

Build `helmorph`:

```sh
go build -o ./helmorph ./cmd/helmorph
```

Convert the baseline Deployment:

```sh
./helmorph convert \
  --chart testdata/nxs-universal-chart-3.2.0.tgz \
  --release-name prototype \
  --namespace default \
  testdata/baseline-deployment.yaml
```

## How it works

```text
kubectl manifests
       │
       ▼
  normalize (resource identity, API defaults, status stripped)
       │
       ▼
  native mapping (versioned rules, one set per exact chart version)
       │
       ▼
  render + diff ──► whole-resource extraDeploy fallback (when allowed)
       │
       ▼
  render-verified optimizers (common images, env, resources → *General, generic)
       │
       ▼
  schema validation + final render + diff
       │
       ▼
  values.yaml
```

The Helm renderer is the source of truth for every stage. Mapping, optimization, and minimization only propose changes to `values.yaml`; a change is accepted only if the re-rendered resource set still matches the input (or the expected set when base values are used), otherwise it is rolled back.
