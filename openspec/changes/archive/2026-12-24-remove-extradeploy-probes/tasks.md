## 1. Remove base extraDeploy synthetic probes

- [x] 1.1 Simplify `#DisableBase` in `internal/mapping/rules/disable.cue` (remove `filterExtraDeploy` and `activeExtraDeploy`), remove `ActiveBaseExtraDeploy` and `ExtraDeployProbeSpecs`/`BaseExtraDeployKeys`/`ExtraDeployProbeSpec` from `internal/mapping`, and update `internal/mapping/mapper_test.go`.
- [x] 1.2 Remove `probeActiveBaseExtraDeploy` from `internal/helmorph/convert.go`, verify active + inactive conditional `base.extraDeploy` handling through `Convert` (including `TestConvertCRPTStyleMultiResourceHelmGetAll` and a combined active+inactive case), and run `go test ./...` and `openspec validate remove-extradeploy-probes --strict`.
