# Tutorials

## Convert and verify the example Deployment

Run these commands from the repository root. You need Go to build Helmorph. The first conversion needs access to the public NXS registry and a writable per-user cache. The commands run locally without Kubernetes or an external Helm executable.

1. Build Helmorph:

   ```sh
   go build -o ./helmorph ./cmd/helmorph
   ```

2. Convert the example Deployment and check the resulting values:

   ```sh
   ./helmorph convert --release-name prototype testdata/baseline-deployment.yaml > values.yaml
   ./helmorph verify \
     --release-name prototype --values values.yaml --reference testdata/baseline-deployment.yaml
   ```

The first conversion anonymously fetches the pinned NXS `3.2.5` chart and caches its verified archive. Later commands reuse that archive without contacting the registry. `values.yaml` contains a `deployments` entry. If it reproduces the example Deployment, `verify` exits with code `0` and prints nothing.
