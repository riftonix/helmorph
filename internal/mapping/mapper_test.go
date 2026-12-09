package mapping

import (
	"reflect"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func makeDeployment(name string, replicas int64, containerName, image string) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata": map[string]any{
				"name":      name,
				"namespace": "default",
			},
			"spec": map[string]any{
				"replicas": replicas,
				"template": map[string]any{
					"spec": map[string]any{
						"containers": []any{
							map[string]any{
								"name":  containerName,
								"image": image,
							},
						},
					},
				},
			},
		},
	}
}

func TestMapDeploymentNaming(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		deployName  string
		releaseName string
		base        map[string]any
		wantKey     string
		wantErr     string
	}{
		{
			name:        "default release prefix without base",
			deployName:  "prototype-web",
			releaseName: "prototype",
			wantKey:     "web",
		},
		{
			name:        "unprefixed with releasePrefix dash in base",
			deployName:  "web",
			releaseName: "prototype",
			base:        map[string]any{"releasePrefix": "-"},
			wantKey:     "web",
		},
		{
			name:        "custom releasePrefix in base",
			deployName:  "prod-web",
			releaseName: "prototype",
			base:        map[string]any{"releasePrefix": "prod"},
			wantKey:     "web",
		},
		{
			name:        "nameOverride in base",
			deployName:  "myapp-web",
			releaseName: "prototype",
			base:        map[string]any{"nameOverride": "myapp"},
			wantKey:     "web",
		},
		{
			name:        "generic fullnameOverride and nameSuffix in base",
			deployName:  "custom-v2-web",
			releaseName: "prototype",
			base: map[string]any{
				"nameOverride": "ignored",
				"generic": map[string]any{
					"fullnameOverride": "custom",
					"nameSuffix":       "v2",
				},
			},
			wantKey: "web",
		},
		{
			name:        "releasePrefix takes precedence over nameOverride and generic",
			deployName:  "fixed-web",
			releaseName: "prototype",
			base: map[string]any{
				"releasePrefix": "fixed",
				"nameOverride":  "ignored",
				"generic": map[string]any{
					"fullnameOverride": "also-ignored",
					"nameSuffix":       "v2",
				},
			},
			wantKey: "web",
		},
		{
			name:        "rejects name without effective release prefix",
			deployName:  "web",
			releaseName: "prototype",
			wantErr:     `does not match effective NXS naming prefix "prototype-"`,
		},
		{
			name:        "rejects name equal to prefix with empty resource key",
			deployName:  "prototype-",
			releaseName: "prototype",
			wantErr:     `does not match effective NXS naming prefix "prototype-"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			input := makeDeployment(test.deployName, 3, "app", "registry.example.com:5000/nginx:1.27.5")
			got, err := MapDeployment(input, test.releaseName, test.base)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("expected error containing %q, got %v", test.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if _, hasPrefix := got["releasePrefix"]; hasPrefix {
				t.Fatalf("output must not emit releasePrefix: %#v", got)
			}
			want := map[string]any{
				"deployments": map[string]any{
					test.wantKey: map[string]any{
						"replicas": int64(3),
						"containers": map[string]any{
							"app": map[string]any{
								"image":    "registry.example.com:5000/nginx",
								"imageTag": "1.27.5",
							},
						},
					},
				},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("output mismatch:\ngot:  %#v\nwant: %#v", got, want)
			}
		})
	}
}

func TestMapDeploymentDisablementsAndReenable(t *testing.T) {
	t.Parallel()

	base := map[string]any{
		"deployments": map[string]any{
			"web": map[string]any{
				"disabled": true,
			},
			"other": map[string]any{
				"replicas": 1,
			},
			"alreadyOff": map[string]any{
				"disabled": true,
			},
		},
		"services": map[string]any{
			"api": map[string]any{
				"ports": []any{map[string]any{"port": 80}},
			},
			"off": map[string]any{
				"disabled": true,
			},
		},
		"jobs": "migrate:\n  containers: []\n",
		"extraDeploy": map[string]any{
			"raw": "apiVersion: v1\nkind: ConfigMap\n",
		},
		"imagePullSecrets": map[string]any{
			"regcred": "e30=",
		},
		"envs": map[string]any{
			"APP_ENV": "prod",
		},
		"envsString":       "FOO: bar\n",
		"secretEnvs":       map[string]any{},
		"secretEnvsString": "",
	}

	got, err := MapDeployment(makeDeployment("prototype-web", 2, "app", "nginx:1.27.5"), "prototype", base)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := map[string]any{
		"deployments": map[string]any{
			"web": map[string]any{
				"disabled": false,
				"replicas": int64(2),
				"containers": map[string]any{
					"app": map[string]any{
						"image":    "nginx",
						"imageTag": "1.27.5",
					},
				},
			},
			"other": map[string]any{
				"disabled": true,
			},
		},
		"services": map[string]any{
			"api": map[string]any{
				"disabled": true,
			},
		},
		"jobs": nil,
		"extraDeploy": map[string]any{
			"raw": nil,
		},
		"imagePullSecrets": map[string]any{
			"regcred": nil,
		},
		"envs":       nil,
		"envsString": nil,
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("disablement output mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}

	// Verify nil keys exist explicitly in the decoded map.
	for _, key := range []string{"jobs", "envs", "envsString"} {
		val, exists := got[key]
		if !exists || val != nil {
			t.Fatalf("expected explicit nil for key %q, exists=%v val=%#v", key, exists, val)
		}
	}
	if _, exists := got["secretEnvs"]; exists {
		t.Fatalf("empty secretEnvs should not be emitted: %#v", got["secretEnvs"])
	}
	if _, exists := got["secretEnvsString"]; exists {
		t.Fatalf("empty secretEnvsString should not be emitted: %#v", got["secretEnvsString"])
	}
}

func TestMapDeploymentRejectsUnsupportedShape(t *testing.T) {
	t.Parallel()

	t.Run("untagged image", func(t *testing.T) {
		t.Parallel()
		if _, err := MapDeployment(makeDeployment("prototype-web", 1, "app", "nginx"), "prototype", nil); err == nil {
			t.Fatal("expected error for untagged image")
		}
	})

	t.Run("digest image", func(t *testing.T) {
		t.Parallel()
		if _, err := MapDeployment(makeDeployment("prototype-web", 1, "app", "nginx@sha256:abc"), "prototype", nil); err == nil {
			t.Fatal("expected error for digest image")
		}
	})

	t.Run("missing replicas", func(t *testing.T) {
		t.Parallel()
		d := makeDeployment("prototype-web", 1, "app", "nginx:1.27.5")
		unstructured.RemoveNestedField(d.Object, "spec", "replicas")
		if _, err := MapDeployment(d, "prototype", nil); err == nil {
			t.Fatal("expected error for missing replicas")
		}
	})
}
