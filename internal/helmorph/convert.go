package helmorph

import (
	"context"
	"fmt"
	"io"

	"github.com/riftonix/helmorph/internal/input"
	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/mapping"
	"github.com/riftonix/helmorph/internal/ocichart"
	"github.com/riftonix/helmorph/internal/optimizer"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// ConvertOptions configures multi-resource NXS conversion.
type ConvertOptions struct {
	Source      ocichart.Source
	Manifest    []byte
	ReleaseName string
	Namespace   string
	BaseValues  [][]byte
	Strict      bool
	Diagnostics io.Writer
}

// Convert generates verified NXS overlay values for all resources in opts.Manifest.
// It starts from a guaranteed-valid extraDeploy baseline and runs verified
// optimization passes (AdoptBasePass, NativeLiftPass, and PrunePass).
func Convert(ctx context.Context, loader *ocichart.Loader, opts ConvertOptions) ([]byte, error) {
	loaded, err := loader.Load(ctx, opts.Source)
	if err != nil {
		return nil, err
	}
	parsed, err := input.Parse(opts.Manifest)
	if err != nil {
		return nil, err
	}
	releaseName, inferred, err := input.ResolveReleaseName(opts.ReleaseName, parsed)
	if err != nil {
		return nil, err
	}
	if inferred && opts.Diagnostics != nil {
		fmt.Fprintf(opts.Diagnostics, "helmorph: inferred --release-name=%s\n", releaseName)
	}
	renderNamespace, err := input.ResolveRenderNamespace(opts.Namespace, parsed)
	if err != nil {
		return nil, err
	}

	baseLayers, err := parseBaseValues(opts.BaseValues)
	if err != nil {
		return nil, err
	}
	mergedBase := mergeValueMaps(baseLayers...)

	baseline, err := mapping.BuildExtraDeployBaseline(parsed.Resources, mapping.BaselineOptions{
		RenderNamespace: renderNamespace,
		Base:            mergedBase,
	})
	if err != nil {
		return nil, fmt.Errorf("convert baseline: %w", err)
	}
	extraMap := make(map[manifest.ResourceKey]string, len(baseline.Decisions))
	for _, d := range baseline.Decisions {
		extraMap[d.Key] = d.EntryKey
	}

	optCtx := newOptimizerContext(loaded, mergedBase, parsed.Resources, releaseName, renderNamespace)
	passes := []optimizer.Pass{
		optimizer.AdoptBasePass{Candidates: buildNXSAdoptCandidates},
		newNativeLiftPass(loaded, mergedBase, parsed.Resources, releaseName, renderNamespace, len(opts.BaseValues) > 0, opts.Strict),
	}
	if len(opts.BaseValues) > 0 {
		passes = append(passes, optimizer.PrunePass{})
	}

	finalState, err := optimizer.Run(optCtx, optimizer.State{
		Overlay:     baseline.Overlay,
		ExtraDeploy: extraMap,
	}, passes...)
	if err != nil {
		return nil, err
	}

	finalReport, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, finalState.Overlay), parsed.Resources, releaseName, renderNamespace)
	if err != nil {
		return nil, err
	}
	if !finalReport.OK() {
		return nil, finalReport.Err()
	}

	if opts.Diagnostics != nil {
		for _, fb := range finalState.Fallbacks {
			fmt.Fprintf(opts.Diagnostics, "helmorph: fallback to %s.%s for %s: %s\n", fb.Section, fb.EntryKey, fb.Identity, fb.Reason)
		}
	}

	output, err := yaml.Marshal(finalState.Overlay)
	if err != nil {
		return nil, fmt.Errorf("serialize values: %w", err)
	}
	return output, nil
}

func newNativeLiftPass(
	loaded *chart.Chart,
	mergedBase map[string]any,
	allTargets []*unstructured.Unstructured,
	releaseName, renderNamespace string,
	hasBaseValues, strict bool,
) optimizer.NativeLiftPass {
	// Cache base additive probes per distinct target subset (partial vs full).
	var probedPartial, probedFull bool
	var partialAdditive, fullAdditive map[string]mapping.WorkloadAdditive

	selectTargets := func(keys map[manifest.ResourceKey]bool) ([]*unstructured.Unstructured, bool) {
		if keys == nil {
			return allTargets, false
		}
		subset := make([]*unstructured.Unstructured, 0, len(keys))
		hasAdoptedWorkloadWithoutChecksum := false
		for _, r := range allTargets {
			if r == nil {
				continue
			}
			norm := manifest.NormalizeResource(r, renderNamespace)
			if keys[manifest.KeyOf(norm)] {
				subset = append(subset, r)
			} else if mapping.IsWorkloadWithoutChecksum(r) {
				hasAdoptedWorkloadWithoutChecksum = true
			}
		}
		return subset, hasAdoptedWorkloadWithoutChecksum
	}

	return optimizer.NativeLiftPass{
		Strict: strict,
		Ops: optimizer.LiftOps{
			Lift: func(req optimizer.LiftRequest) (*optimizer.LiftResult, error) {
				resources, hasAdoptedWorkloadWithoutChecksum := selectTargets(req.TargetKeys)
				mapOpts := mapping.MapOptions{
					ReleaseName:                        releaseName,
					RenderNamespace:                    renderNamespace,
					Base:                               mergedBase,
					PreservedBaseKeys:                  req.AdoptedKeys,
					PreservedSubchartKeys:              req.AdoptedSubchartKeys,
					PreservedTopSections:               req.AdoptedTopSections,
					HasExternalWorkloadWithoutChecksum: hasAdoptedWorkloadWithoutChecksum,
					ForceExtraDeploy:                   req.ForceExtraDeploy,
					Strict:                             req.Strict,
				}
				if hasBaseValues {
					if req.TargetKeys != nil {
						if !probedPartial {
							partialAdditive = probeBaseAdditive(loaded, mergedBase, resources, releaseName, renderNamespace)
							probedPartial = true
						}
						mapOpts.BaseAdditive = partialAdditive
					} else {
						if !probedFull {
							fullAdditive = probeBaseAdditive(loaded, mergedBase, resources, releaseName, renderNamespace)
							probedFull = true
						}
						mapOpts.BaseAdditive = fullAdditive
					}
				}
				res, err := mapping.MapResources(resources, mapOpts)
				if err != nil {
					return nil, err
				}
				return toOptimizerLiftResult(res), nil
			},
			TryNameOverride: func() (*optimizer.LiftResult, bool) {
				cand := trySelectorNameOverride(loaded, allTargets, mapping.MapOptions{
					ReleaseName:     releaseName,
					RenderNamespace: renderNamespace,
					Base:            mergedBase,
					Strict:          strict,
				})
				if cand == nil {
					return nil, false
				}
				return toOptimizerLiftResult(cand), true
			},
			IsolateRenderFailure: func(decisions []optimizer.LiftDecision, forceExtraDeploy map[manifest.ResourceKey]string, combinedErr error) bool {
				return isolateRenderFailures(loaded, mergedBase, allTargets, decisions, forceExtraDeploy, releaseName, renderNamespace, combinedErr)
			},
			OwningKeys: func(decisions []optimizer.LiftDecision, unexpected manifest.ResourceKey) []manifest.ResourceKey {
				return mapping.OwningResourceKeys(toMappingDecisions(decisions), unexpected)
			},
		},
	}
}

func toOptimizerLiftResult(res *mapping.MapResult) *optimizer.LiftResult {
	decisions := make([]optimizer.LiftDecision, len(res.Decisions))
	for i, d := range res.Decisions {
		decisions[i] = optimizer.LiftDecision{
			Key:        d.Key,
			Identity:   d.Identity,
			Section:    d.Section,
			EntryKey:   d.EntryKey,
			IsFallback: d.IsFallback,
			Reason:     d.Reason,
		}
	}
	return &optimizer.LiftResult{
		Overlay:   res.Overlay,
		Decisions: decisions,
	}
}

func toMappingDecisions(decisions []optimizer.LiftDecision) []mapping.ResourceDecision {
	out := make([]mapping.ResourceDecision, len(decisions))
	for i, d := range decisions {
		out[i] = mapping.ResourceDecision{
			Key:        d.Key,
			Identity:   d.Identity,
			Section:    d.Section,
			EntryKey:   d.EntryKey,
			IsFallback: d.IsFallback,
			Reason:     d.Reason,
		}
	}
	return out
}

func buildNXSAdoptCandidates(req optimizer.AdoptRequest) ([]optimizer.AdoptCandidate, error) {
	cands, err := mapping.BuildAdoptCandidates(mapping.AdoptCandidatesOptions{
		Base:                req.Base,
		CurrentOverlay:      req.CurrentOverlay,
		TargetKind:          req.TargetKey.Kind,
		TargetName:          req.TargetKey.Name,
		RemoveExtraKey:      req.RemoveExtraKey,
		AdoptedKeys:         req.AdoptedKeys,
		AdoptedSubchartKeys: req.AdoptedSubchartKeys,
		AdoptedTopSections:  req.AdoptedTopSections,
	})
	if err != nil {
		return nil, err
	}
	out := make([]optimizer.AdoptCandidate, len(cands))
	for i, c := range cands {
		out[i] = optimizer.AdoptCandidate{
			Overlay:    c.Overlay,
			Section:    c.Section,
			Subchart:   c.Subchart,
			Collection: c.Collection,
			Key:        c.Key,
			TopSection: c.TopSection,
		}
	}
	return out, nil
}

func newOptimizerContext(loaded *chart.Chart, mergedBase map[string]any, targets []*unstructured.Unstructured, releaseName, renderNamespace string) optimizer.Context {
	probeNamespace := renderNamespace
	if probeNamespace == "" && len(targets) > 0 {
		probeNamespace = targets[0].GetNamespace()
	}
	if probeNamespace == "" {
		probeNamespace = "default"
	}
	verifyNamespace := renderNamespace
	if verifyNamespace == "" {
		verifyNamespace = "default"
	}
	targetMap := make(map[manifest.ResourceKey]*unstructured.Unstructured, len(targets))
	for _, r := range targets {
		if r == nil {
			continue
		}
		norm := manifest.NormalizeResource(r, verifyNamespace)
		targetMap[manifest.KeyOf(norm)] = norm
	}
	verifyReport := func(values map[string]any) (*manifest.VerifyReport, error) {
		return renderAndVerifySet(loaded, values, targets, releaseName, renderNamespace)
	}
	return optimizer.Context{
		Base:    mergedBase,
		Targets: targetMap,
		Copy:    deepCopyMap,
		Merge:   mergeValueMaps,
		Render: func(values map[string]any) ([]byte, error) {
			return renderMap(loaded, values, releaseName, probeNamespace)
		},
		RenderResources: func(values map[string]any) ([]*unstructured.Unstructured, error) {
			renderedYAML, err := renderMap(loaded, values, releaseName, verifyNamespace)
			if err != nil {
				return nil, err
			}
			decoded, err := manifest.Decode(renderedYAML)
			if err != nil {
				return nil, err
			}
			normalized := make([]*unstructured.Unstructured, 0, len(decoded))
			for _, r := range decoded {
				normalized = append(normalized, manifest.NormalizeResource(r, verifyNamespace))
			}
			return normalized, nil
		},
		Verify: func(values map[string]any) bool {
			report, err := verifyReport(values)
			return err == nil && report.OK()
		},
		VerifyReport: verifyReport,
	}
}

// Try once before fallback. A failed guess must leave the original diagnostics
// and the user-supplied base used for pruning unchanged.
func trySelectorNameOverride(loaded *chart.Chart, resources []*unstructured.Unstructured, opts mapping.MapOptions) *mapping.MapResult {
	name := mapping.SelectorNameOverride(resources, opts)
	if name == "" {
		return nil
	}
	base := opts.Base
	opts.Base = mergeValueMaps(base, map[string]any{"nameOverride": name})
	// Base templates may depend on the new name, as may native resource keys.
	opts.BaseAdditive = probeBaseAdditive(loaded, opts.Base, resources, opts.ReleaseName, opts.RenderNamespace)
	candidate, err := mapping.MapResources(resources, opts)
	if err != nil {
		return nil
	}
	candidate.Overlay["nameOverride"] = name
	report, err := renderAndVerifySet(loaded, mergeValueMaps(base, candidate.Overlay), resources, opts.ReleaseName, opts.RenderNamespace)
	if err != nil || !report.OK() {
		return nil
	}
	return candidate
}

func probeBaseAdditive(loaded *chart.Chart, mergedBase map[string]any, resources []*unstructured.Unstructured, releaseName, renderNamespace string) map[string]mapping.WorkloadAdditive {
	specs := mapping.BaseProbeSpecs(mergedBase, resources)
	if len(specs) == 0 {
		return nil
	}
	out := map[string]mapping.WorkloadAdditive{}
	for _, spec := range specs {
		renderedYAML, err := renderMap(loaded, mergeValueMaps(mergedBase, spec.Overlay), releaseName, renderNamespace)
		if err != nil {
			continue
		}
		decoded, err := manifest.Decode(renderedYAML)
		if err != nil {
			continue
		}
		add := mapping.ExtractWorkloadAdditive(spec, decoded)
		if len(add.Annotations) > 0 || len(add.PodAnnotations) > 0 || len(add.Env) > 0 || len(add.EnvFrom) > 0 || len(add.Volumes) > 0 || len(add.VolumeMounts) > 0 {
			out[spec.Section] = add
		}
	}
	return out
}

func isolateRenderFailures(
	loaded *chart.Chart,
	mergedBase map[string]any,
	resources []*unstructured.Unstructured,
	decisions []optimizer.LiftDecision,
	forceExtraDeploy map[manifest.ResourceKey]string,
	releaseName, renderNamespace string,
	combinedErr error,
) bool {
	added := false
	for _, d := range decisions {
		if d.IsFallback {
			continue
		}
		if _, exists := forceExtraDeploy[d.Key]; exists {
			continue
		}
		// Test rendering with only this single resource mapped natively.
		var single *unstructured.Unstructured
		for _, r := range resources {
			if manifest.KeyOf(manifest.NormalizeResource(r, renderNamespace)) == d.Key {
				single = r
				break
			}
		}
		if single == nil {
			continue
		}
		probeRes, err := mapping.MapResources([]*unstructured.Unstructured{single}, mapping.MapOptions{
			ReleaseName:     releaseName,
			RenderNamespace: renderNamespace,
			Base:            mergedBase,
		})
		if err != nil {
			forceExtraDeploy[d.Key] = err.Error()
			added = true
			continue
		}
		if _, err := renderMap(loaded, mergeValueMaps(mergedBase, probeRes.Overlay), releaseName, renderNamespace); err != nil {
			forceExtraDeploy[d.Key] = err.Error()
			added = true
		}
	}
	if added {
		return true
	}
	// If no individual resource failed alone (cross-resource conflict), fall back the first remaining native resource.
	for _, d := range decisions {
		if !d.IsFallback {
			if _, exists := forceExtraDeploy[d.Key]; !exists {
				forceExtraDeploy[d.Key] = combinedErr.Error()
				return true
			}
		}
	}
	return false
}
