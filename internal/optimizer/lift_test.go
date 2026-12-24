package optimizer

import (
	"errors"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestNativeLiftPass(t *testing.T) {
	t.Parallel()

	depKey := manifest.ResourceKey{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "default", Name: "web"}
	svcKey := manifest.ResourceKey{APIVersion: "v1", Kind: "Service", Namespace: "default", Name: "web"}
	stsKey := manifest.ResourceKey{APIVersion: "apps/v1", Kind: "StatefulSet", Namespace: "default", Name: "db"}
	headlessKey := manifest.ResourceKey{APIVersion: "v1", Kind: "Service", Namespace: "default", Name: "db"}

	t.Run("skips lift when all targets were already adopted", func(t *testing.T) {
		t.Parallel()

		liftCalled := false
		initial := State{
			Overlay: map[string]any{"services": map[string]any{"extra": map[string]any{"disabled": true}}},
		}
		got, err := Run(Context{}, initial, NativeLiftPass{
			Ops: LiftOps{
				Lift: func(LiftRequest) (*LiftResult, error) {
					liftCalled = true
					return nil, nil
				},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if liftCalled {
			t.Fatal("Lift must not be called when state.ExtraDeploy is empty")
		}
		if got.Overlay["services"] == nil {
			t.Fatalf("expected state preserved, got %#v", got)
		}
	})

	t.Run("happy path batch lift clears ExtraDeploy and Fallbacks", func(t *testing.T) {
		t.Parallel()

		ctx := Context{
			Merge: testMerge,
			VerifyReport: func(map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
				return &manifest.VerifyReport{}, nil, nil
			},
		}
		pass := NativeLiftPass{
			Ops: LiftOps{
				Lift: func(req LiftRequest) (*LiftResult, error) {
					return &LiftResult{
						Overlay: map[string]any{"deployments": map[string]any{"web": map[string]any{}}},
						Decisions: []LiftDecision{
							{Key: depKey, Identity: "apps/v1 default/web Deployment", Section: "deployments", EntryKey: "web"},
						},
					}, nil
				},
			},
		}
		got, err := Run(ctx, State{
			ExtraDeploy: map[manifest.ResourceKey]string{depKey: "deployment-web"},
		}, pass)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.ExtraDeploy) != 0 || len(got.Fallbacks) != 0 {
			t.Fatalf("expected zero fallbacks, got extra=%#v fallbacks=%#v", got.ExtraDeploy, got.Fallbacks)
		}
		if got.Overlay["deployments"] == nil {
			t.Fatalf("expected lifted deployments in overlay, got %#v", got.Overlay)
		}
	})

	t.Run("uses TryNameOverride on first failed attempt", func(t *testing.T) {
		t.Parallel()

		ctx := Context{
			Merge: testMerge,
			VerifyReport: func(map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
				return &manifest.VerifyReport{
					Mismatches: []manifest.ResourceMismatch{{Key: depKey, Kind: manifest.MismatchDiff, Reason: "spec.selector"}},
				}, nil, nil
			},
		}
		pass := NativeLiftPass{
			Strict: true,
			Ops: LiftOps{
				Lift: func(LiftRequest) (*LiftResult, error) {
					return &LiftResult{
						Overlay:   map[string]any{"deployments": map[string]any{"web": map[string]any{}}},
						Decisions: []LiftDecision{{Key: depKey, Section: "deployments", EntryKey: "web"}},
					}, nil
				},
				TryNameOverride: func() (*LiftResult, bool) {
					return &LiftResult{
						Overlay:   map[string]any{"nameOverride": "payments"},
						Decisions: []LiftDecision{{Key: depKey, Section: "deployments", EntryKey: "web"}},
					}, true
				},
			},
		}
		got, err := Run(ctx, State{
			ExtraDeploy: map[manifest.ResourceKey]string{depKey: "deployment-web"},
		}, pass)
		if err != nil {
			t.Fatalf("expected TryNameOverride to succeed, got %v", err)
		}
		if got.Overlay["nameOverride"] != "payments" {
			t.Fatalf("expected nameOverride overlay, got %#v", got.Overlay)
		}
	})

	t.Run("demotes mismatched and unexpected-owner resources while keeping healthy native resources", func(t *testing.T) {
		t.Parallel()

		ctx := Context{
			Merge: testMerge,
			VerifyReport: func(v map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
				var mismatches []manifest.ResourceMismatch
				if v["svcNative"] == true {
					mismatches = append(mismatches, manifest.ResourceMismatch{
						Key: svcKey, Identity: "v1 default/web Service", Kind: manifest.MismatchDiff, Reason: "spec.ports",
					})
				}
				if v["stsNative"] == true {
					mismatches = append(mismatches, manifest.ResourceMismatch{
						Key: headlessKey, Identity: "v1 default/db Service", Kind: manifest.MismatchUnexpected,
					})
				}
				return &manifest.VerifyReport{Mismatches: mismatches}, nil, nil
			},
		}
		pass := NativeLiftPass{
			Ops: LiftOps{
				Lift: func(req LiftRequest) (*LiftResult, error) {
					ov := map[string]any{"depNative": true}
					decisions := []LiftDecision{
						{Key: depKey, Identity: "apps/v1 default/web Deployment", Section: "deployments", EntryKey: "web"},
					}
					if reason, forced := req.ForceExtraDeploy[svcKey]; forced {
						decisions = append(decisions, LiftDecision{
							Key: svcKey, Identity: "v1 default/web Service", Section: "extraDeploy", EntryKey: "service-web", IsFallback: true, Reason: reason,
						})
					} else {
						ov["svcNative"] = true
						decisions = append(decisions, LiftDecision{Key: svcKey, Section: "services", EntryKey: "web"})
					}
					if reason, forced := req.ForceExtraDeploy[stsKey]; forced {
						decisions = append(decisions, LiftDecision{
							Key: stsKey, Identity: "apps/v1 default/db StatefulSet", Section: "extraDeploy", EntryKey: "statefulset-db", IsFallback: true, Reason: reason,
						})
					} else {
						ov["stsNative"] = true
						decisions = append(decisions, LiftDecision{Key: stsKey, Section: "statefulSets", EntryKey: "db"})
					}
					return &LiftResult{Overlay: ov, Decisions: decisions}, nil
				},
				OwningKeys: func(decisions []LiftDecision, unexpected manifest.ResourceKey) []manifest.ResourceKey {
					if unexpected == headlessKey {
						return []manifest.ResourceKey{stsKey}
					}
					return nil
				},
			},
		}
		got, err := Run(ctx, State{
			ExtraDeploy: map[manifest.ResourceKey]string{
				depKey: "deployment-web",
				svcKey: "service-web",
				stsKey: "statefulset-db",
			},
		}, pass)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got.ExtraDeploy) != 2 || len(got.Fallbacks) != 2 {
			t.Fatalf("expected 2 demoted fallbacks, got extra=%#v fallbacks=%#v", got.ExtraDeploy, got.Fallbacks)
		}
		if got.Overlay["depNative"] != true {
			t.Fatalf("expected healthy dep to stay native: %#v", got.Overlay)
		}
	})

	t.Run("isolates render errors and rejects in strict mode", func(t *testing.T) {
		t.Parallel()

		ctx := Context{
			Merge: testMerge,
			VerifyReport: func(v map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
				if v["broken"] == true {
					return nil, nil, errors.New("render boom")
				}
				return &manifest.VerifyReport{}, nil, nil
			},
		}
		ops := LiftOps{
			Lift: func(req LiftRequest) (*LiftResult, error) {
				if reason, forced := req.ForceExtraDeploy[depKey]; forced {
					return &LiftResult{
						Overlay: map[string]any{"extraDeploy": map[string]any{"deployment-web": map[string]any{}}},
						Decisions: []LiftDecision{
							{Key: depKey, Section: "extraDeploy", EntryKey: "deployment-web", IsFallback: true, Reason: reason},
						},
					}, nil
				}
				return &LiftResult{
					Overlay:   map[string]any{"broken": true},
					Decisions: []LiftDecision{{Key: depKey, Section: "deployments", EntryKey: "web"}},
				}, nil
			},
			IsolateRenderFailure: func(decisions []LiftDecision, forced map[manifest.ResourceKey]string, combinedErr error) bool {
				forced[depKey] = combinedErr.Error()
				return true
			},
		}

		got, err := Run(ctx, State{
			ExtraDeploy: map[manifest.ResourceKey]string{depKey: "deployment-web"},
		}, NativeLiftPass{Ops: ops})
		if err != nil {
			t.Fatalf("non-strict should isolate render failure, got %v", err)
		}
		if len(got.Fallbacks) != 1 || !strings.Contains(got.Fallbacks[0].Reason, "render boom") {
			t.Fatalf("expected render boom fallback reason, got %#v", got.Fallbacks)
		}

		if _, err := Run(ctx, State{
			ExtraDeploy: map[manifest.ResourceKey]string{depKey: "deployment-web"},
		}, NativeLiftPass{Ops: ops, Strict: true}); err == nil || !strings.Contains(err.Error(), "render boom") {
			t.Fatalf("expected strict render error, got %v", err)
		}
	})

	t.Run("retries full target set when partial adoption conflicts globally", func(t *testing.T) {
		t.Parallel()

		targets := map[manifest.ResourceKey]*unstructured.Unstructured{
			depKey: makeTestRes("apps/v1", "Deployment", "default", "web", nil),
			svcKey: makeTestRes("v1", "Service", "default", "web", nil),
		}
		ctx := Context{
			Targets: targets,
			Merge:   testMerge,
			VerifyReport: func(v map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
				if v["mode"] == "partial" {
					// Mismatch on adopted depKey (not in partial decisions) simulates global conflict.
					return &manifest.VerifyReport{
						Mismatches: []manifest.ResourceMismatch{{Key: depKey, Kind: manifest.MismatchMissing}},
					}, nil, nil
				}
				return &manifest.VerifyReport{}, nil, nil
			},
		}
		pass := NativeLiftPass{
			Strict: true,
			Ops: LiftOps{
				Lift: func(req LiftRequest) (*LiftResult, error) {
					if req.TargetKeys != nil {
						return &LiftResult{
							Overlay:   map[string]any{"mode": "partial"},
							Decisions: []LiftDecision{{Key: svcKey, Section: "services", EntryKey: "web"}},
						}, nil
					}
					return &LiftResult{
						Overlay: map[string]any{"mode": "full"},
						Decisions: []LiftDecision{
							{Key: depKey, Section: "deployments", EntryKey: "web"},
							{Key: svcKey, Section: "services", EntryKey: "web"},
						},
					}, nil
				},
			},
		}

		got, err := Run(ctx, State{
			ExtraDeploy: map[manifest.ResourceKey]string{svcKey: "service-web"},
			AdoptedKeys: map[string]map[string]bool{"deployments": {"web": true}},
		}, pass)
		if err != nil {
			t.Fatalf("expected full retry to recover from partial conflict, got %v", err)
		}
		if got.Overlay["mode"] != "full" || len(got.AdoptedKeys) != 0 {
			t.Fatalf("expected full overlay and cleared adopted keys, got %#v", got)
		}
	})

	t.Run("reconciles single workload with strict commit, residual diagnostics, and regression rejection", func(t *testing.T) {
		t.Parallel()

		renderedDep := makeTestRes("apps/v1", "Deployment", "default", "web", nil)
		cases := []struct {
			name        string
			initial     manifest.ResourceMismatch
			afterRec    []manifest.ResourceMismatch
			wantErrPart string
		}{
			{
				name:    "full strict commit before TryNameOverride",
				initial: manifest.ResourceMismatch{Key: depKey, Kind: manifest.MismatchDiff, Reason: "spec.volumes"},
			},
			{
				name:        "same-key residual diagnostic replaces stale reason",
				initial:     manifest.ResourceMismatch{Key: depKey, Identity: "apps/v1 default/web Deployment", Kind: manifest.MismatchDiff, Reason: "spec.volumeMounts"},
				afterRec:    []manifest.ResourceMismatch{{Key: depKey, Identity: "apps/v1 default/web Deployment", Kind: manifest.MismatchDiff, Reason: "spec.replicas"}},
				wantErrPart: "spec.replicas",
			},
			{
				name:        "regression with new mismatched key is rejected",
				initial:     manifest.ResourceMismatch{Key: depKey, Identity: "apps/v1 default/web Deployment", Kind: manifest.MismatchDiff, Reason: "original-reason"},
				afterRec:    []manifest.ResourceMismatch{{Key: svcKey, Identity: "v1 default/web Service", Kind: manifest.MismatchDiff, Reason: "regression"}},
				wantErrPart: "original-reason",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				nameOverrideCalled := false
				ctx := Context{
					Merge: testMerge,
					VerifyReport: func(v map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
						if v["reconciled"] == true {
							return &manifest.VerifyReport{Mismatches: tc.afterRec}, []*unstructured.Unstructured{renderedDep}, nil
						}
						return &manifest.VerifyReport{Mismatches: []manifest.ResourceMismatch{tc.initial}}, []*unstructured.Unstructured{renderedDep}, nil
					},
				}
				pass := NativeLiftPass{
					Strict: true,
					Ops: LiftOps{
						Lift: func(LiftRequest) (*LiftResult, error) {
							return &LiftResult{
								Overlay:   map[string]any{"dep": true},
								Decisions: []LiftDecision{{Key: depKey, Section: "deployments", EntryKey: "web"}},
							}, nil
						},
						Reconcile: func(_ map[string]any, _ []LiftDecision, rendered []*unstructured.Unstructured, _ map[string]map[string]bool) (map[string]any, bool) {
							if len(rendered) != 1 || rendered[0] != renderedDep {
								t.Fatalf("expected decoded rendered resources, got %#v", rendered)
							}
							return map[string]any{"reconciled": true}, true
						},
						TryNameOverride: func() (*LiftResult, bool) {
							nameOverrideCalled = true
							return nil, false
						},
					},
				}

				got, err := Run(ctx, State{ExtraDeploy: map[manifest.ResourceKey]string{depKey: "deployment-web"}}, pass)
				if tc.wantErrPart == "" {
					if err != nil || nameOverrideCalled || got.Overlay["reconciled"] != true {
						t.Fatalf("expected strict reconcile commit before TryNameOverride: err=%v override=%v overlay=%#v", err, nameOverrideCalled, got.Overlay)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), tc.wantErrPart) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErrPart, err)
				}
			})
		}
	})

	t.Run("partial reconciliation keeps repaired workload native and demotes only residual mismatch", func(t *testing.T) {
		t.Parallel()

		var seenAdopted map[string]map[string]bool
		ctx := Context{
			Merge: testMerge,
			VerifyReport: func(v map[string]any) (*manifest.VerifyReport, []*unstructured.Unstructured, error) {
				var ms []manifest.ResourceMismatch
				if v["depDup"] == true && v["reconciled"] != true {
					ms = append(ms, manifest.ResourceMismatch{Key: depKey, Kind: manifest.MismatchDiff, Reason: "spec.volumes"})
				}
				if v["svcBroken"] == true {
					ms = append(ms, manifest.ResourceMismatch{Key: svcKey, Kind: manifest.MismatchDiff, Reason: "spec.ports"})
				}
				return &manifest.VerifyReport{Mismatches: ms}, nil, nil
			},
		}
		pass := NativeLiftPass{
			Ops: LiftOps{
				Lift: func(req LiftRequest) (*LiftResult, error) {
					ov := map[string]any{"depDup": true}
					decisions := []LiftDecision{{Key: depKey, Section: "deployments", EntryKey: "web"}}
					if reason, forced := req.ForceExtraDeploy[svcKey]; forced {
						decisions = append(decisions, LiftDecision{Key: svcKey, Section: "extraDeploy", EntryKey: "service-web", IsFallback: true, Reason: reason})
					} else {
						ov["svcBroken"] = true
						decisions = append(decisions, LiftDecision{Key: svcKey, Section: "services", EntryKey: "web"})
					}
					return &LiftResult{Overlay: ov, Decisions: decisions}, nil
				},
				Reconcile: func(overlay map[string]any, _ []LiftDecision, _ []*unstructured.Unstructured, adoptedKeys map[string]map[string]bool) (map[string]any, bool) {
					seenAdopted = adoptedKeys
					out := deepCopyMap(overlay)
					out["reconciled"] = true
					return out, true
				},
			},
		}

		got, err := Run(ctx, State{
			ExtraDeploy: map[manifest.ResourceKey]string{depKey: "deployment-web", svcKey: "service-web"},
			AdoptedKeys: map[string]map[string]bool{"deployments": {"adopted": true}},
		}, pass)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !seenAdopted["deployments"]["adopted"] || len(got.Fallbacks) != 1 || got.Fallbacks[0].Key != svcKey || got.Overlay["reconciled"] != true {
			t.Fatalf("unexpected partial reconcile state: adopted=%#v fallbacks=%#v overlay=%#v", seenAdopted, got.Fallbacks, got.Overlay)
		}
	})
}
