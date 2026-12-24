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
// Resources unsupported by the pinned NXS chart or failing render verification automatically
// fall back to extraDeploy unless opts.Strict is true.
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

	var optCtx optimizer.Context
	mappingResources := parsed.Resources
	var preservedKeys map[string]map[string]bool
	var preservedSubcharts map[string]map[string]map[string]bool
	var preservedTop map[string]bool
	hasAdoptedWorkloadWithoutChecksum := false
	usedPartialAdoption := false

	if len(opts.BaseValues) > 0 {
		optCtx = newOptimizerContext(loaded, mergedBase, parsed.Resources, releaseName, renderNamespace)
		baseline, baseErr := mapping.BuildExtraDeployBaseline(parsed.Resources, mapping.BaselineOptions{
			RenderNamespace: renderNamespace,
			Base:            mergedBase,
		})
		if baseErr != nil {
			return nil, fmt.Errorf("convert baseline: %w", baseErr)
		}
		extraMap := make(map[manifest.ResourceKey]string, len(baseline.Decisions))
		for _, d := range baseline.Decisions {
			extraMap[d.Key] = d.EntryKey
		}
		adoptedState, optErr := optimizer.Run(optCtx, optimizer.State{
			Overlay:     baseline.Overlay,
			ExtraDeploy: extraMap,
		}, optimizer.AdoptBasePass{
			Candidates: buildNXSAdoptCandidates,
		})
		if optErr != nil {
			return nil, optErr
		}
		if len(adoptedState.ExtraDeploy) == 0 {
			prunedState, pruneErr := optimizer.Run(optCtx, adoptedState, optimizer.PrunePass{})
			if pruneErr != nil {
				return nil, pruneErr
			}
			finalReport, verifyErr := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, prunedState.Overlay), parsed.Resources, releaseName, renderNamespace)
			if verifyErr != nil {
				return nil, verifyErr
			}
			if !finalReport.OK() {
				return nil, finalReport.Err()
			}
			output, marshalErr := yaml.Marshal(prunedState.Overlay)
			if marshalErr != nil {
				return nil, fmt.Errorf("serialize values: %w", marshalErr)
			}
			return output, nil
		}
		if len(adoptedState.ExtraDeploy) < len(extraMap) {
			usedPartialAdoption = true
			preservedKeys = adoptedState.AdoptedKeys
			preservedSubcharts = adoptedState.AdoptedSubchartKeys
			preservedTop = adoptedState.AdoptedTopSections
			remaining := make([]*unstructured.Unstructured, 0, len(adoptedState.ExtraDeploy))
			for _, r := range parsed.Resources {
				if r == nil {
					continue
				}
				norm := manifest.NormalizeResource(r, renderNamespace)
				if _, stillExtra := adoptedState.ExtraDeploy[manifest.KeyOf(norm)]; stillExtra {
					remaining = append(remaining, r)
				} else if mapping.IsWorkloadWithoutChecksum(r) {
					hasAdoptedWorkloadWithoutChecksum = true
				}
			}
			mappingResources = remaining
		}
	}

	result, err := runMappingLoop(loaded, mergedBase, mappingResources, parsed.Resources, mapping.MapOptions{
		ReleaseName:                        releaseName,
		RenderNamespace:                    renderNamespace,
		Base:                               mergedBase,
		PreservedBaseKeys:                  preservedKeys,
		PreservedSubchartKeys:              preservedSubcharts,
		PreservedTopSections:               preservedTop,
		HasExternalWorkloadWithoutChecksum: hasAdoptedWorkloadWithoutChecksum,
		Strict:                             opts.Strict,
	}, len(opts.BaseValues) > 0)
	if err != nil && usedPartialAdoption {
		// Retry without partial adoption in case global naming/settings for the
		// remaining resources interacted with an adopted base resource.
		if fullResult, fullErr := runMappingLoop(loaded, mergedBase, parsed.Resources, parsed.Resources, mapping.MapOptions{
			ReleaseName:     releaseName,
			RenderNamespace: renderNamespace,
			Base:            mergedBase,
			Strict:          opts.Strict,
		}, len(opts.BaseValues) > 0); fullErr == nil {
			result = fullResult
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}

	overlay := result.Overlay
	finalReport, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, overlay), parsed.Resources, releaseName, renderNamespace)
	if err != nil {
		return nil, err
	}
	if !finalReport.OK() {
		return nil, finalReport.Err()
	}

	if len(opts.BaseValues) > 0 {
		optState, err := optimizer.Run(optCtx, optimizer.State{Overlay: overlay}, optimizer.PrunePass{})
		if err != nil {
			return nil, err
		}
		overlay = optState.Overlay
		prunedReport, err := renderAndVerifySet(loaded, mergeValueMaps(mergedBase, overlay), parsed.Resources, releaseName, renderNamespace)
		if err != nil {
			return nil, err
		}
		if !prunedReport.OK() {
			return nil, prunedReport.Err()
		}
	}

	if opts.Diagnostics != nil {
		for _, d := range result.Decisions {
			if d.IsFallback {
				fmt.Fprintf(opts.Diagnostics, "helmorph: fallback to %s.%s for %s: %s\n", d.Section, d.EntryKey, d.Identity, d.Reason)
			}
		}
	}

	output, err := yaml.Marshal(overlay)
	if err != nil {
		return nil, fmt.Errorf("serialize values: %w", err)
	}
	return output, nil
}

func runMappingLoop(
	loaded *chart.Chart,
	mergedBase map[string]any,
	mappingResources []*unstructured.Unstructured,
	allTargets []*unstructured.Unstructured,
	mapOpts mapping.MapOptions,
	hasBaseValues bool,
) (*mapping.MapResult, error) {
	forceExtraDeploy := map[manifest.ResourceKey]string{}
	mapOpts.ForceExtraDeploy = forceExtraDeploy
	if hasBaseValues {
		probeBase(loaded, mappingResources, &mapOpts)
	}
	maxIterations := len(mappingResources) + 2

	var result *mapping.MapResult
	for iter := 0; iter < maxIterations; iter++ {
		var report *manifest.VerifyReport
		var renderErr error
		var err error
		result, err = mapping.MapResources(mappingResources, mapOpts)
		if err == nil {
			report, renderErr = renderAndVerifySet(loaded, mergeValueMaps(mergedBase, result.Overlay), allTargets, mapOpts.ReleaseName, mapOpts.RenderNamespace)
			if renderErr == nil && report.OK() {
				return result, nil
			}
		}

		if iter == 0 {
			fullOpts := mapOpts
			fullOpts.PreservedBaseKeys = nil
			fullOpts.PreservedSubchartKeys = nil
			fullOpts.PreservedTopSections = nil
			fullOpts.HasExternalWorkloadWithoutChecksum = false
			if candidate := trySelectorNameOverride(loaded, allTargets, fullOpts); candidate != nil {
				return candidate, nil
			}
		}
		if err != nil {
			return nil, fmt.Errorf("convert: %w", err)
		}
		if renderErr != nil {
			if mapOpts.Strict {
				return nil, renderErr
			}
			added := isolateRenderFailures(loaded, mergedBase, mappingResources, result.Decisions, forceExtraDeploy, mapOpts.ReleaseName, mapOpts.RenderNamespace, renderErr)
			if !added {
				return nil, renderErr
			}
			continue
		}

		if mapOpts.Strict {
			return nil, report.Err()
		}

		added := recordMismatchedFallbacks(result.Decisions, report, forceExtraDeploy)
		if !added {
			return nil, report.Err()
		}
	}
	return result, nil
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
			report, err := renderAndVerifySet(loaded, values, targets, releaseName, renderNamespace)
			return err == nil && report.OK()
		},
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
	probeBase(loaded, resources, &opts)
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

func probeBase(loaded *chart.Chart, resources []*unstructured.Unstructured, opts *mapping.MapOptions) {
	opts.BaseAdditive = probeBaseAdditive(loaded, opts.Base, resources, opts.ReleaseName, opts.RenderNamespace)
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

func recordMismatchedFallbacks(decisions []mapping.ResourceDecision, report *manifest.VerifyReport, forceExtraDeploy map[manifest.ResourceKey]string) bool {
	nativeKeys := map[manifest.ResourceKey]bool{}
	for _, d := range decisions {
		if !d.IsFallback {
			nativeKeys[d.Key] = true
		}
	}

	added := false
	for _, m := range report.Mismatches {
		switch m.Kind {
		case manifest.MismatchDiff, manifest.MismatchMissing, manifest.MismatchDuplicate:
			if nativeKeys[m.Key] {
				if _, exists := forceExtraDeploy[m.Key]; !exists {
					forceExtraDeploy[m.Key] = m.String()
					added = true
				}
			}
		case manifest.MismatchUnexpected:
			for _, owner := range mapping.OwningResourceKeys(decisions, m.Key) {
				if _, exists := forceExtraDeploy[owner]; !exists {
					forceExtraDeploy[owner] = m.String()
					added = true
				}
			}
		}
	}
	return added
}

func isolateRenderFailures(
	loaded *chart.Chart,
	mergedBase map[string]any,
	resources []*unstructured.Unstructured,
	decisions []mapping.ResourceDecision,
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
