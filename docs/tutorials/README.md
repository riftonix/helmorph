# Tutorials

## Convert and verify the example Deployment

Run these commands from the repository root. You need Go to build Helmorph. The first conversion needs access to the public NXS registry and a writable per-user cache. The commands run locally without Kubernetes or an external Helm executable.

1. Build Helmorph:

   ```sh
   go build -o ./helmorph ./cmd/helmorph
   ```

2. Convert the example Deployment and verify the generated values:

   ```sh
   ./helmorph convert testdata/baseline-deployment.yaml > values.yaml
   ./helmorph verify values.yaml --reference testdata/baseline-deployment.yaml
   ```

The first conversion anonymously fetches the pinned NXS `3.2.5` chart and caches its verified archive. Later commands reuse that archive without contacting the registry. Helmorph infers `--release-name=prototype` from the manifest labels, writes native `deployments.web` values to `values.yaml`, and `verify` exits with code `0` and empty `stdout` when the rendered output matches.

## Convert a full Helm release via pipe

When converting a real Helm release (including hooks and CRDs):

```sh
helm get all prototype -n prod | ./helmorph convert > values.yaml
helm get all prototype -n prod | ./helmorph verify values.yaml
```
