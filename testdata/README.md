# NXS test fixture

Chart-dependent tests use the official `nxs-universal-chart` version `3.2.5` archive with its bundled dependencies. No archive needs to be prepared in `testdata`.

- Source: `oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5`
- Archive SHA-256: `c0ea105705902ee1e059cbc0dcb6144096928bf436412d401b8c23a883f8e3d5`
- Required shared dependency: `nuc-common` version `1.0.5`

Run `go test ./...` with registry access and an empty chart cache. The tests fetch the chart through the same anonymous OCI resolver as `convert` and `verify`, verify its digest and metadata, and store it under `os.UserCacheDir()/helmorph/charts/`. A test that cannot resolve the chart fails rather than skipping rendering.

Later runs reuse the verified archive without contacting the registry. Baseline rendering uses release name `prototype` (default NXS prefixed resource name `prototype-web`, without `releasePrefix: "-"`), namespace `default`, Kubernetes version `v1.31.0`, and the default API version set from the pinned Helm SDK.
