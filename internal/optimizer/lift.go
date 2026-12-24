package optimizer

import (
	"errors"
	"fmt"

	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// LiftDecision describes how a single resource was represented during a lift attempt.
type LiftDecision struct {
	Key        manifest.ResourceKey
	Identity   string
	Section    string
	EntryKey   string
	IsFallback bool
	Reason     string
}

// LiftRequest carries the target subset to lift natively along with already-adopted
// base references and forced extraDeploy demotions.
type LiftRequest struct {
	TargetKeys          map[manifest.ResourceKey]bool
	AdoptedKeys         map[string]map[string]bool
	AdoptedSubchartKeys map[string]map[string]map[string]bool
	AdoptedTopSections  map[string]bool
	ForceExtraDeploy    map[manifest.ResourceKey]string
	Strict              bool
}

// LiftResult holds the candidate overlay and per-resource decisions from one lift attempt.
type LiftResult struct {
	Overlay   map[string]any
	Decisions []LiftDecision
}

// LiftOps decouples NativeLiftPass from chart-specific mapping and rendering logic.
type LiftOps struct {
	Lift                 func(req LiftRequest) (*LiftResult, error)
	Reconcile            func(overlay map[string]any, decisions []LiftDecision, rendered []*unstructured.Unstructured, adoptedKeys map[string]map[string]bool) (map[string]any, bool)
	TryNameOverride      func() (*LiftResult, bool)
	IsolateRenderFailure func(decisions []LiftDecision, forceExtraDeploy map[manifest.ResourceKey]string, combinedErr error) bool
	OwningKeys           func(decisions []LiftDecision, unexpected manifest.ResourceKey) []manifest.ResourceKey
}

// NativeLiftPass lifts remaining extraDeploy targets into native chart sections
// using optimistic batching, selector name-override retry, and verified
// mismatch/error demotion back to extraDeploy.
type NativeLiftPass struct {
	Ops    LiftOps
	Strict bool
}

// Name returns the stable pass name.
func (NativeLiftPass) Name() string {
	return "native-lift"
}

// Apply lifts remaining ExtraDeploy targets into native chart sections.
func (p NativeLiftPass) Apply(ctx Context, state State) (State, error) {
	if len(state.ExtraDeploy) == 0 {
		return state, nil
	}
	if p.Ops.Lift == nil {
		return State{}, errors.New("lift operation is required")
	}
	if ctx.VerifyReport == nil {
		return State{}, errors.New("verify report operation is required")
	}

	partialAdoption := len(ctx.Targets) > 0 && len(state.ExtraDeploy) < len(ctx.Targets)
	targetKeys := make(map[manifest.ResourceKey]bool, len(state.ExtraDeploy))
	for k := range state.ExtraDeploy {
		targetKeys[k] = true
	}

	res, usedNameOverride, err := p.runLiftLoop(ctx, targetKeys, state.AdoptedKeys, state.AdoptedSubchartKeys, state.AdoptedTopSections)
	if err != nil && partialAdoption {
		// Retry once across all targets in case global naming/settings for the
		// remaining targets conflicted with an adopted base resource.
		if fullRes, fullOverride, fullErr := p.runLiftLoop(ctx, nil, nil, nil, nil); fullErr == nil {
			res = fullRes
			usedNameOverride = fullOverride
			err = nil
			partialAdoption = false
		}
	}
	if err != nil {
		return State{}, err
	}

	remainingExtra := map[manifest.ResourceKey]string{}
	var fallbacks []Fallback
	for _, d := range res.Decisions {
		if !d.IsFallback {
			continue
		}
		remainingExtra[d.Key] = d.EntryKey
		fallbacks = append(fallbacks, Fallback{
			Key:      d.Key,
			Identity: d.Identity,
			Section:  d.Section,
			EntryKey: d.EntryKey,
			Reason:   d.Reason,
		})
	}

	out := State{
		Overlay:     res.Overlay,
		ExtraDeploy: remainingExtra,
		Fallbacks:   fallbacks,
	}
	if partialAdoption && !usedNameOverride {
		out.AdoptedKeys = cloneNestedBoolMap(state.AdoptedKeys)
		out.AdoptedSubchartKeys = cloneSubchartBoolMap(state.AdoptedSubchartKeys)
		out.AdoptedTopSections = state.AdoptedTopSections
	}
	return out, nil
}

func (p NativeLiftPass) runLiftLoop(
	ctx Context,
	targetKeys map[manifest.ResourceKey]bool,
	adoptedKeys map[string]map[string]bool,
	adoptedSubcharts map[string]map[string]map[string]bool,
	adoptedTop map[string]bool,
) (*LiftResult, bool, error) {
	forceExtraDeploy := map[manifest.ResourceKey]string{}
	count := len(targetKeys)
	if count == 0 {
		count = len(ctx.Targets)
	}
	maxIterations := count + 2

	var result *LiftResult
	for iter := 0; iter < maxIterations; iter++ {
		var report *manifest.VerifyReport
		var rendered []*unstructured.Unstructured
		var renderErr error
		var mapErr error
		result, mapErr = p.Ops.Lift(LiftRequest{
			TargetKeys:          targetKeys,
			AdoptedKeys:         adoptedKeys,
			AdoptedSubchartKeys: adoptedSubcharts,
			AdoptedTopSections:  adoptedTop,
			ForceExtraDeploy:    forceExtraDeploy,
			Strict:              p.Strict,
		})
		if mapErr == nil {
			merged := result.Overlay
			if ctx.Merge != nil {
				merged = ctx.Merge(ctx.Base, result.Overlay)
			}
			report, rendered, renderErr = ctx.VerifyReport(merged)
			if renderErr == nil && report.OK() {
				return result, false, nil
			}
			if renderErr == nil && !report.OK() && p.Ops.Reconcile != nil {
				if reconciled, changed := p.Ops.Reconcile(result.Overlay, result.Decisions, rendered, adoptedKeys); changed {
					recMerged := reconciled
					if ctx.Merge != nil {
						recMerged = ctx.Merge(ctx.Base, reconciled)
					}
					recReport, _, recErr := ctx.VerifyReport(recMerged)
					if recErr == nil && recReport.OK() {
						result.Overlay = reconciled
						return result, false, nil
					}
					if recErr == nil && !recReport.OK() && isMismatchSubset(recReport, report) {
						report = recReport
					}
				}
			}
		}

		if iter == 0 && p.Ops.TryNameOverride != nil {
			if candidate, ok := p.Ops.TryNameOverride(); ok && candidate != nil {
				return candidate, true, nil
			}
		}
		if mapErr != nil {
			return nil, false, fmt.Errorf("convert: %w", mapErr)
		}
		if renderErr != nil {
			if p.Strict {
				return nil, false, renderErr
			}
			if p.Ops.IsolateRenderFailure == nil || !p.Ops.IsolateRenderFailure(result.Decisions, forceExtraDeploy, renderErr) {
				return nil, false, renderErr
			}
			continue
		}

		if p.Strict {
			return nil, false, report.Err()
		}

		added := recordMismatchedFallbacks(result.Decisions, report, forceExtraDeploy, p.Ops.OwningKeys)
		if !added {
			return nil, false, report.Err()
		}
	}
	return result, false, nil
}

func recordMismatchedFallbacks(
	decisions []LiftDecision,
	report *manifest.VerifyReport,
	forceExtraDeploy map[manifest.ResourceKey]string,
	owningKeys func([]LiftDecision, manifest.ResourceKey) []manifest.ResourceKey,
) bool {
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
			if owningKeys == nil {
				continue
			}
			for _, owner := range owningKeys(decisions, m.Key) {
				if _, exists := forceExtraDeploy[owner]; !exists {
					forceExtraDeploy[owner] = m.String()
					added = true
				}
			}
		}
	}
	return added
}

func isMismatchSubset(candidate, baseline *manifest.VerifyReport) bool {
	if candidate == nil || baseline == nil {
		return false
	}
	baseKeys := make(map[manifest.ResourceKey]bool, len(baseline.Mismatches))
	for _, m := range baseline.Mismatches {
		baseKeys[m.Key] = true
	}
	for _, m := range candidate.Mismatches {
		if !baseKeys[m.Key] {
			return false
		}
	}
	return true
}
