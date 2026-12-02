# Tutorials

## Convert and verify the example Deployment

Run these commands from the repository root. You need Go to build and Helm to download the chart. The commands themselves run locally without Kubernetes.

1. Download the chart and build Helmorph:

   ```sh
   helm pull oci://registry.nixys.ru/nuc/nxs-universal-chart --version 3.2.0 --destination testdata
   go build -o ./helmorph ./cmd/helmorph
   ```

2. Convert the example Deployment and check the resulting values:

   ```sh
   ./helmorph convert --chart testdata/nxs-universal-chart-3.2.0.tgz \
     --release-name prototype testdata/baseline-deployment.yaml > values.yaml
   ./helmorph verify --chart testdata/nxs-universal-chart-3.2.0.tgz \
     --release-name prototype --values values.yaml --reference testdata/baseline-deployment.yaml
   ```

`values.yaml` contains a `deployments` entry. If it reproduces the example Deployment, `verify` exits with code `0` and prints nothing.
