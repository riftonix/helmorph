# NXS test fixture

`nxs-universal-chart-3.2.0.tgz` is the official `nxs-universal-chart` version `3.2.0` archive with its bundled dependencies. The archive is not committed to the repository.

- Source: `oci://registry.nixys.ru/nuc/nxs-universal-chart`
- OCI digest: `sha256:447d2caf4eb32ad9dc0702638d3b8822e8784c06d8ce79860a0e3df82bda37bb`
- Archive SHA-256: `07d3ff84cc13d053fd2fca16f53c707cf6ce63b3c9c02f5321dfc718c53ec50d`
- Required shared dependency: `nuc-common` version `1.0.5`

To prepare the archive again, run this command outside the test process:

```sh
helm pull oci://registry.nixys.ru/nuc/nxs-universal-chart --version 3.2.0 --destination testdata
sha256sum testdata/nxs-universal-chart-3.2.0.tgz
```

The converter itself uses the Helm Go SDK and does not invoke `helm`. Tests load the local archive and never download dependencies. Tests that require the archive are skipped when it is absent. Baseline rendering uses release name `prototype`, namespace `default`, Kubernetes version `v1.31.0`, and the default API version set from the pinned Helm SDK.
