## 1. Chart selection and workload mapping

- [x] 1.1 Centralize chart constants in `internal/ocichart/versions.go`, pin `3.2.6`, and derive CLI help and default-oriented checks from the descriptor. Test untagged and explicitly tagged sources, rejection of `3.2.5` before retrieval, and archive checksum and metadata validation.
- [x] 1.2 Extend the shared CUE rules for PodSpec `enableServiceLinks`, StatefulSet `podManagementPolicy`, and container `restartPolicy`, `terminationMessagePath` and `terminationMessagePolicy`. Verify strict round trips with an explicit governing Service, `enableServiceLinks: false`, and distinct Pod and init container restart policies. Keep tests for genuinely unsupported fields.

## 2. Compatibility and regression coverage

- [x] 2.1 Exercise the official pinned archive through rendering and verification: Deployment and StatefulSet family replicas, explicit zero, omission for an enabled chart-managed HPA, wildcard Ingress and derived TLS Secret name, templated tolerations, and explicit and default batch Pod restart policies. Check duplicate Pod `restartPolicy` keys in the raw YAML before decoding.
- [x] 2.2 Verify that an omitted inherited scalar causes fallback for only the affected workloads and a field diagnostic with no output in strict mode. Cover family `replicas` and generic `enableServiceLinks`; explicit local values and a matching native HPA case stay native.
- [x] 2.3 Update the supported chart references in root `README.md`, `testdata/README.md` and evergreen code comments and test names. Verify current instructions select the pinned chart and remove redundant pins from default-oriented fixtures. Run `go test ./...` through normal OCI resolution and `openspec validate upgrade-nxs-chart-3-2-6 --strict`.
