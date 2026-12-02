# Native Deployment Conversion Prototype Tasks

## 1. Render the Baseline Deployment

- [x] 1.1 Create a Go module with the Helm SDK and CUE, pin their versions, and verify that both SDKs build into the same test binary.
- [x] 1.2 Obtain the official NXS `3.2.0` archive with its dependencies, record its digest, and write native values for one container and `replicas: 3`. Add local rendering and schema validation through the Helm SDK, and save the baseline Deployment. Test that the hand-written values reproduce this manifest and that the chart renders no extra resources.

## 2. Native Conversion and Comparison

- [x] 2.1 Read a single `apps/v1 Deployment` and add a hand-written CUE rule for the replica count and container. Verify that the baseline produces a native `deployments` entry that preserves the container name and image tag, and that a different resource kind and a file containing multiple resources are rejected.
- [x] 2.2 Compare the full render of the serialized values against the input object. Verify that YAML key order and top-level `status` do not affect the result, and that a changed selector, a missing field, and an extra resource are rejected with the corresponding field path or resource identity.

## 3. The `convert` Command

- [x] 3.1 Wire the conversion into `./cmd/helmorph`, add the arguments from the design, and document them in `--help`. Verify that `go build ./cmd/helmorph` succeeds and that an unsupported chart version is rejected.
- [x] 3.2 Test the CLI end to end with a local NXS archive: the baseline Deployment exits with code `0` and emits verified YAML to `stdout`; the variant with a changed selector exits with a nonzero code, leaves `stdout` empty, and reports a diagnostic in `stderr`.
- [x] 3.3 Remove `--namespace` from CLI parsing, `--help`, and the README quick start. Derive the namespace from the input Deployment, defaulting to `default`. Test the updated quick start, a non-default namespace, a missing or empty namespace, and rejection of the removed flag.
