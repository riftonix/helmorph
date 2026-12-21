package helmorph

import (
	"reflect"
	"strings"
	"testing"

	"helm.sh/helm/v4/pkg/chart/common/util"
)

func TestBasify(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		inputs       []string
		wantBase     string
		wantOverlays []string
	}{
		{
			name:         "two files require unanimity",
			inputs:       []string{"a: 1\nb: foo\n", "a: 1\nb: bar\n"},
			wantBase:     "a: 1\n",
			wantOverlays: []string{"b: foo\n", "b: bar\n"},
		},
		{
			name:         "two identical files produce empty overlays",
			inputs:       []string{"a: 1\n", "a: 1\n"},
			wantBase:     "a: 1\n",
			wantOverlays: []string{"{}\n", "{}\n"},
		},
		{
			name:         "three files 2 of 3 majority with minority override",
			inputs:       []string{"foo: bar\n", "foo: bar\n", "foo: babar\n"},
			wantBase:     "foo: bar\n",
			wantOverlays: []string{"{}\n", "{}\n", "foo: babar\n"},
		},
		{
			name:         "four files enforce 3 of 4 strict majority",
			inputs:       []string{"r: 3\nt: v1\n", "r: 3\nt: v1\n", "r: 3\nt: v2\n", "r: 5\nt: v2\n"},
			wantBase:     "r: 3\n",
			wantOverlays: []string{"t: v1\n", "t: v1\n", "t: v2\n", "r: 5\nt: v2\n"},
		},
		{
			name:         "five files enforce 3 of 5 strict majority",
			inputs:       []string{"k: a\n", "k: a\n", "k: a\n", "k: b\n", "k: b\n"},
			wantBase:     "k: a\n",
			wantOverlays: []string{"{}\n", "{}\n", "{}\n", "k: b\n", "k: b\n"},
		},
		{
			name:         "absent key in minority is never extracted",
			inputs:       []string{"foo: bar\nx: 1\n", "foo: bar\nx: 1\n", "x: 1\n"},
			wantBase:     "x: 1\n",
			wantOverlays: []string{"foo: bar\n", "foo: bar\n", "{}\n"},
		},
		{
			name: "nested maps collapse empty parents and omit empty containers from base",
			inputs: []string{
				"deployments:\n  web:\n    replicas: 3\n    containers:\n      app:\n        tag: v1\n",
				"deployments:\n  web:\n    replicas: 3\n    containers:\n      app:\n        tag: v2\n",
				"deployments:\n  web:\n    replicas: 5\n    containers:\n      app:\n        tag: v3\n",
			},
			wantBase: "deployments:\n  web:\n    replicas: 3\n",
			wantOverlays: []string{
				"deployments:\n  web:\n    containers:\n      app:\n        tag: v1\n",
				"deployments:\n  web:\n    containers:\n      app:\n        tag: v2\n",
				"deployments:\n  web:\n    containers:\n      app:\n        tag: v3\n    replicas: 5\n",
			},
		},
		{
			name:         "explicit empty map majority",
			inputs:       []string{"a: {}\n", "a: {}\n", "a:\n  x: 1\n"},
			wantBase:     "a: {}\n",
			wantOverlays: []string{"{}\n", "{}\n", "a:\n  x: 1\n"},
		},
		{
			name: "lists compared atomically",
			inputs: []string{
				"args: [\"--port=8080\", \"--debug\"]\nenv: [a]\n",
				"args: [\"--port=8080\", \"--debug\"]\nenv: [b]\n",
				"args: [\"--port=8080\"]\nenv: [c]\n",
			},
			wantBase:     "args:\n- --port=8080\n- --debug\n",
			wantOverlays: []string{"env:\n- a\n", "env:\n- b\n", "args:\n- --port=8080\nenv:\n- c\n"},
		},
		{
			name:         "mixed map majority with explicit null minority",
			inputs:       []string{"cfg:\n  a: 1\n", "cfg:\n  a: 1\n", "cfg: null\n"},
			wantBase:     "cfg:\n  a: 1\n",
			wantOverlays: []string{"{}\n", "{}\n", "cfg: null\n"},
		},
		{
			name:         "explicit null majority with map minority",
			inputs:       []string{"cfg: null\n", "cfg: null\n", "cfg:\n  a: 1\n"},
			wantBase:     "cfg: null\n",
			wantOverlays: []string{"{}\n", "{}\n", "cfg:\n  a: 1\n"},
		},
		{
			name:         "five files mixed map plus null plus empty map avoids leaking into empty map",
			inputs:       []string{"a:\n  x: 1\n", "a:\n  x: 1\n", "a:\n  x: 1\n", "a: null\n", "a: {}\n"},
			wantBase:     "{}\n",
			wantOverlays: []string{"a:\n  x: 1\n", "a:\n  x: 1\n", "a:\n  x: 1\n", "a: null\n", "a: {}\n"},
		},
		{
			name:         "empty YAML file treated as empty mapping",
			inputs:       []string{"", "a: 1\n"},
			wantBase:     "{}\n",
			wantOverlays: []string{"{}\n", "a: 1\n"},
		},
		{
			name:         "disjoint inputs emit empty base",
			inputs:       []string{"a: 1\n", "b: 2\n"},
			wantBase:     "{}\n",
			wantOverlays: []string{"a: 1\n", "b: 2\n"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := make([][]byte, len(tc.inputs))
			for i, s := range tc.inputs {
				raw[i] = []byte(s)
			}

			res, err := Basify(raw)
			if err != nil {
				t.Fatalf("Basify() unexpected error: %v", err)
			}
			if string(res.Base) != tc.wantBase {
				t.Fatalf("base mismatch:\ngot:\n%s\nwant:\n%s", res.Base, tc.wantBase)
			}
			if len(res.Overlays) != len(tc.wantOverlays) {
				t.Fatalf("overlay count = %d, want %d", len(res.Overlays), len(tc.wantOverlays))
			}

			baseMap, err := parseValuesYAML(res.Base)
			if err != nil {
				t.Fatalf("parse base: %v", err)
			}
			for i, want := range tc.wantOverlays {
				if string(res.Overlays[i]) != want {
					t.Fatalf("overlay #%d mismatch:\ngot:\n%s\nwant:\n%s", i+1, res.Overlays[i], want)
				}
				origMap, _ := parseValuesYAML(raw[i])
				ovMap, _ := parseValuesYAML(res.Overlays[i])
				merged := mergeValueMaps(baseMap, ovMap)
				if !reflect.DeepEqual(merged, origMap) {
					t.Fatalf("overlay #%d failed mergeValueMaps invariant", i+1)
				}
				gotCoalesced := util.CoalesceTables(deepCopyMap(merged), map[string]any{})
				wantCoalesced := util.CoalesceTables(deepCopyMap(origMap), map[string]any{})
				if !reflect.DeepEqual(gotCoalesced, wantCoalesced) {
					t.Fatalf("overlay #%d failed CoalesceTables invariant", i+1)
				}
			}
		})
	}
}

func TestBasifyErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		inputs  [][]byte
		wantErr string
	}{
		{name: "zero inputs", inputs: nil, wantErr: "at least 2"},
		{name: "one input", inputs: [][]byte{[]byte("a: 1\n")}, wantErr: "at least 2"},
		{name: "invalid YAML", inputs: [][]byte{[]byte("a: 1\n"), []byte("a: [broken\n")}, wantErr: "parse values #2"},
		{name: "non-mapping list", inputs: [][]byte{[]byte("a: 1\n"), []byte("- item\n")}, wantErr: "mapping"},
		{name: "non-mapping scalar", inputs: [][]byte{[]byte("42\n"), []byte("a: 1\n")}, wantErr: "mapping"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Basify(tc.inputs); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}
