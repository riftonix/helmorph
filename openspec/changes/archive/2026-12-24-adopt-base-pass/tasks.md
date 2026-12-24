## 1. Extend optimizer state and implement AdoptBasePass

- [x] 1.1 Extend `internal/optimizer` `State` (`ExtraDeploy`, `AdoptedKeys`, `AdoptedSubchartKeys`, `AdoptedTopSections`) and `Context` (`Targets`, `RenderResources`) while keeping `internal/optimizer` free of Helm SDK, CUE, and `internal/mapping` dependencies.
- [x] 1.2 Implement `AdoptBasePass` in `internal/optimizer/adopt_base.go` covering the whole-base fast path and transactional per-resource adoption across standard NXS sections, `extraDeploy`, `imagePullSecrets`, `envs`/`secretEnvs`, and enabled subcharts, with unit tests in `internal/optimizer/adopt_base_test.go`.

## 2. Preserve adopted base entries during mapping and wire into Convert

- [x] 2.1 Extend `mapping.MapOptions` and `MapResources` to preserve adopted base keys, subchart keys, and top-level sections in `#DisableBase` and account for adopted workloads in `autoRolloutChecksums`, with unit tests in `internal/mapping/mapper_test.go`.
- [x] 2.2 Wire `BuildExtraDeployBaseline` → `AdoptBasePass` into `Convert` when `--base-values` is supplied (including early `PrunePass` return on full adoption and partial-remainder mapping), add chart-rendered integration tests in `internal/helmorph/convert_test.go` (full adoption with CRD in `--strict`, partial Deployment adoption + new Service/ConfigMap, subchart route adoption), and run `gofmt -l .`, `go test ./...`, and `openspec validate adopt-base-pass --strict`.
