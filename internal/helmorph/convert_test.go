package helmorph

import (
	"bytes"
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riftonix/helmorph/internal/manifest"
	"github.com/riftonix/helmorph/internal/mapping"
	"github.com/riftonix/helmorph/internal/ocichart"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func TestConvertBaseline(t *testing.T) {
	t.Parallel()

	valuesYAML, err := Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
		Manifest:    readTestData(t, "baseline-deployment.yaml"),
		ReleaseName: testReleaseName,
	})
	if err != nil {
		t.Fatal(err)
	}

	values := decodeValues(t, valuesYAML)
	if _, found := values.Object["extraDeploy"]; found {
		t.Fatal("converted values must not contain extraDeploy")
	}
	if _, found := values.Object["releasePrefix"]; found {
		t.Fatalf("converted values must not emit releasePrefix: %#v", values.Object["releasePrefix"])
	}
	deployment, found, err := unstructured.NestedMap(values.Object, "deployments", "web")
	if err != nil || !found {
		t.Fatalf("missing native deployments.web entry: found %v, err %v", found, err)
	}
	replicas, found, err := unstructured.NestedFloat64(deployment, "replicas")
	if err != nil || !found || replicas != 3 {
		t.Fatalf("expected 3 native replicas, got %v, found %v, err %v", replicas, found, err)
	}
	container, found, err := unstructured.NestedMap(deployment, "containers", "app")
	if err != nil || !found {
		t.Fatalf("missing native app container: found %v, err %v", found, err)
	}
	if container["image"] != "nginx" || container["imageTag"] != "1.27.5" {
		t.Fatalf("unexpected native container: %#v", container)
	}
}

func TestConvertBareResources(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		manifest string
		section  string
		key      string
	}{
		{
			name: "ServiceAccount",
			manifest: `apiVersion: v1
kind: ServiceAccount
metadata:
  name: prototype-workload
  annotations:
`,
			section: "serviceAccount",
			key:     "workload",
		},
		{
			name: "ConfigMap",
			manifest: `apiVersion: v1
kind: ConfigMap
metadata:
  name: prototype-empty
`,
			section: "configMaps",
			key:     "empty",
		},
		{
			name: "Secret",
			manifest: `apiVersion: v1
kind: Secret
metadata:
  name: prototype-empty
type: Opaque
`,
			section: "secrets",
			key:     "empty",
		},
		{
			name: "PodDisruptionBudget",
			manifest: `apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: prototype-empty
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
`,
			section: "pdbs",
			key:     "empty",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			valuesYAML, err := Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
				Manifest:    []byte(tc.manifest),
				ReleaseName: testReleaseName,
				Strict:      true,
			})
			if err != nil {
				t.Fatal(err)
			}
			values := decodeValues(t, valuesYAML)
			disabled, found, err := unstructured.NestedBool(values.Object, tc.section, tc.key, "disabled")
			if err != nil || !found || disabled {
				t.Fatalf("expected a native enabled %s, got %s (err: %v)", tc.name, valuesYAML, err)
			}
		})
	}
}

func TestConvertRejectsEmptyAndMalformedInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		manifest []byte
		contains string
	}{
		{name: "empty input", manifest: []byte(""), contains: "contains no resources"},
		{name: "malformed YAML", manifest: []byte("apiVersion: [unclosed\n"), contains: "decode YAML"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
				Manifest:    test.manifest,
				ReleaseName: testReleaseName,
			})
			if err == nil || !strings.Contains(err.Error(), test.contains) {
				t.Fatalf("expected error containing %q, got %v", test.contains, err)
			}
		})
	}
}

func TestConvertTaggedDigestImage(t *testing.T) {
	t.Parallel()

	tag := "1.27.5@sha256:" + strings.Repeat("a", 64)
	bases := []string{"nginx", "registry.example.com:5000/team/nginx"}
	for _, image := range bases {
		t.Run(image, func(t *testing.T) {
			t.Parallel()

			input := bytes.ReplaceAll(readTestData(t, "baseline-deployment.yaml"), []byte("nginx:1.27.5"), []byte(image+":"+tag))
			valuesYAML, err := Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
				Manifest:    input,
				ReleaseName: testReleaseName,
				Strict:      true,
			})
			if err != nil {
				t.Fatal(err)
			}
			values := decodeValues(t, valuesYAML)
			container, _, err := unstructured.NestedMap(values.Object, "deployments", "web", "containers", "app")
			if err != nil || container["image"] != image || container["imageTag"] != tag {
				t.Fatalf("unexpected native container: %#v (err: %v)", container, err)
			}
		})
	}
}

func TestConvertRejectsUnsupportedDeploymentShape(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*unstructured.Unstructured)
	}{
		{
			name: "hostNetwork unsupported field",
			mutate: func(u *unstructured.Unstructured) {
				if err := unstructured.SetNestedField(u.Object, true, "spec", "template", "spec", "hostNetwork"); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "untagged image",
			mutate: func(u *unstructured.Unstructured) {
				containers, _, _ := unstructured.NestedSlice(u.Object, "spec", "template", "spec", "containers")
				containers[0].(map[string]any)["image"] = "nginx"
				_ = unstructured.SetNestedSlice(u.Object, containers, "spec", "template", "spec", "containers")
			},
		},
		{
			name: "digest image",
			mutate: func(u *unstructured.Unstructured) {
				containers, _, _ := unstructured.NestedSlice(u.Object, "spec", "template", "spec", "containers")
				containers[0].(map[string]any)["image"] = "nginx@sha256:abc"
				_ = unstructured.SetNestedSlice(u.Object, containers, "spec", "template", "spec", "containers")
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			variant := readBaseline(t).DeepCopy()
			test.mutate(variant)
			variantYAML, err := yaml.Marshal(variant.Object)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
				Manifest:    variantYAML,
				ReleaseName: testReleaseName,
				Strict:      true,
			}); err == nil {
				t.Fatalf("expected strict Convert to reject %s", test.name)
			}
		})
	}
}

func TestConvertIgnoresKeyOrderAndTopLevelStatus(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()
	baselineValues, err := Convert(ctx, loader, ConvertOptions{
		Manifest:    readTestData(t, "baseline-deployment.yaml"),
		ReleaseName: testReleaseName,
	})
	if err != nil {
		t.Fatal(err)
	}

	variant := readBaseline(t).DeepCopy()
	variant.Object["status"] = map[string]any{"readyReplicas": int64(3)}
	variantYAML, err := yaml.Marshal(variant.Object)
	if err != nil {
		t.Fatal(err)
	}
	variantValues, err := Convert(ctx, loader, ConvertOptions{
		Manifest:    variantYAML,
		ReleaseName: testReleaseName,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(variantValues, baselineValues) {
		t.Fatalf("expected equivalent values, got:\n%s\nwant:\n%s", variantValues, baselineValues)
	}
}

func TestConvertSelectorNameOverride(t *testing.T) {
	t.Parallel()

	loaded := loadTestChart(t)
	loader := ocichart.DefaultLoader()
	const values = `nameOverride: payments
deployments:
  web:
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
services:
  web:
    ports:
      - port: 80
        targetPort: 8080
`
	const common = "releasePrefix: \"-\"\n"
	render := func(base string) []byte {
		t.Helper()
		data, err := Render(loaded, []byte(base+values), testReleaseName, testNamespace)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	plain := render(common)
	const withSuffix = common + "generic:\n  nameSuffix: prod\n"
	const customSelectors = common + "generic:\n  useDefaultSelectorLabels: false\n"
	dump := append([]byte(`NAME: prototype
USER-SUPPLIED VALUES:
nameOverride: ignored
COMPUTED VALUES:
generic:
  fullnameOverride: ignored
MANIFEST:
`), plain...)

	for _, tc := range []struct {
		name     string
		input    []byte
		base     string
		strict   bool
		wantName string
		wantErr  bool
	}{
		{name: "strict with common base", input: dump, base: common, strict: true, wantName: "payments"},
		{name: "before fallback", input: plain, base: common, wantName: "payments"},
		{name: "remap prefixed names", input: render(""), strict: true, wantName: "payments"},
		{name: "already reproducible", input: plain, base: customSelectors, strict: true},
		{name: "matching base", input: plain, base: common + "nameOverride: payments\n", strict: true},
		{name: "explicit name", input: plain, base: common + "nameOverride: other\n", strict: true, wantErr: true},
		{name: "explicit fullname", input: plain, base: common + "generic:\n  fullnameOverride: other\n", strict: true, wantErr: true},
		{name: "reject mismatched render", input: plain, base: withSuffix, strict: true, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := ConvertOptions{Manifest: tc.input, ReleaseName: testReleaseName, Strict: tc.strict}
			if tc.base != "" {
				opts.BaseValues = [][]byte{[]byte(tc.base)}
			}
			out, err := Convert(t.Context(), loader, opts)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "spec.selector") {
					t.Fatalf("expected selector mismatch, got %v", err)
				}
				if tc.base == withSuffix && !strings.Contains(err.Error(), "prototype-prod") {
					t.Fatalf("expected the original render error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			overlay := decodeValues(t, out).Object
			name, _ := overlay["nameOverride"].(string)
			if name != tc.wantName || nestedKeyExists(overlay, []string{"generic", "fullnameOverride"}) || overlay["extraDeploy"] != nil {
				t.Fatalf("unexpected naming or fallback in overlay:\n%s", out)
			}
			if tc.base == "" && (overlay["releasePrefix"] != nil || !nestedKeyExists(overlay, []string{"deployments", "web"})) {
				t.Fatalf("expected native key web under the inferred prefix:\n%s", out)
			}
			if err := VerifyValues(t.Context(), loader, VerifyOptions{
				Reference: tc.input, ReleaseName: testReleaseName, BaseValues: opts.BaseValues, Values: out,
			}); err != nil {
				t.Fatal(err)
			}
		})
	}

	t.Run("failed guess keeps fallback", func(t *testing.T) {
		out, err := Convert(t.Context(), loader, ConvertOptions{
			Manifest: plain, ReleaseName: testReleaseName, BaseValues: [][]byte{[]byte(withSuffix)},
		})
		if err != nil {
			t.Fatal(err)
		}
		overlay := decodeValues(t, out).Object
		if overlay["nameOverride"] != nil || overlay["extraDeploy"] == nil {
			t.Fatalf("expected fallback without the rejected override:\n%s", out)
		}
	})
}

func TestConvertRejectsChangedSelector(t *testing.T) {
	t.Parallel()

	variant := readBaseline(t).DeepCopy()
	selector, found, err := unstructured.NestedMap(variant.Object, "spec", "selector", "matchLabels")
	if err != nil || !found {
		t.Fatalf("read selector: found %v, err %v", found, err)
	}
	selector["app.kubernetes.io/name"] = "different"
	if err := unstructured.SetNestedMap(variant.Object, selector, "spec", "selector", "matchLabels"); err != nil {
		t.Fatal(err)
	}
	variantYAML, err := yaml.Marshal(variant.Object)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
		Manifest:    variantYAML,
		ReleaseName: testReleaseName,
		Strict:      true,
	})
	if err == nil || !strings.Contains(err.Error(), "spec.selector.matchLabels.app.kubernetes.io/name") {
		t.Fatalf("expected selector field path in strict mode, got %v", err)
	}
}

func TestConvertNormalizesDefaultProgressDeadlineAndRejectsNonDefault(t *testing.T) {
	t.Parallel()

	t.Run("omitted default progressDeadlineSeconds matches NXS default 600", func(t *testing.T) {
		t.Parallel()
		variant := readBaseline(t).DeepCopy()
		unstructured.RemoveNestedField(variant.Object, "spec", "progressDeadlineSeconds")
		variantYAML, err := yaml.Marshal(variant.Object)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
			Manifest:    variantYAML,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("expected default progressDeadlineSeconds to normalize cleanly, got %v", err)
		}
	})

	t.Run("non-default progressDeadlineSeconds is mapped natively", func(t *testing.T) {
		t.Parallel()
		variant := readBaseline(t).DeepCopy()
		if err := unstructured.SetNestedField(variant.Object, int64(300), "spec", "progressDeadlineSeconds"); err != nil {
			t.Fatal(err)
		}
		variantYAML, err := yaml.Marshal(variant.Object)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Convert(context.Background(), ocichart.DefaultLoader(), ConvertOptions{
			Manifest:    variantYAML,
			ReleaseName: testReleaseName,
		})
		if err != nil {
			t.Fatalf("expected non-default progressDeadlineSeconds to map natively, got %v", err)
		}
		if !strings.Contains(string(out), "progressDeadlineSeconds: 300") {
			t.Fatalf("expected progressDeadlineSeconds: 300 in output:\n%s", out)
		}
	})
}

func TestVerifyRejectsExtraResource(t *testing.T) {
	t.Parallel()

	extra := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":      "extra",
			"namespace": testNamespace,
		},
	}}
	err := manifest.VerifySet([]*unstructured.Unstructured{readBaseline(t)}, []*unstructured.Unstructured{readBaseline(t), extra}, testNamespace).Err()
	if err == nil || !strings.Contains(err.Error(), "unexpected resource") || !strings.Contains(err.Error(), "ConfigMap") || !strings.Contains(err.Error(), "extra") {
		t.Fatalf("expected extra resource identity, got %v", err)
	}
}

func TestVerifyValuesAcceptsMultipleContainers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()
	values := append(readTestData(t, "baseline-values.yaml"), []byte("      sidecar:\n        image: nginx\n        imageTag: 1.27.5\n")...)
	reference, err := Render(loadTestChart(t), values, testReleaseName, testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Convert(ctx, loader, ConvertOptions{
		Manifest:    reference,
		ReleaseName: testReleaseName,
	}); err != nil {
		t.Fatalf("expected Convert to support multiple containers, got %v", err)
	}
	if err := VerifyValues(ctx, loader, VerifyOptions{
		Values:      values,
		Reference:   reference,
		ReleaseName: testReleaseName,
	}); err != nil {
		t.Fatalf("verify values with multiple containers: %v", err)
	}
}

func TestVerifyPreservesListOrder(t *testing.T) {
	t.Parallel()

	expected := readBaseline(t)
	actual := expected.DeepCopy()
	containers, found, err := unstructured.NestedSlice(actual.Object, "spec", "template", "spec", "containers")
	if err != nil || !found {
		t.Fatalf("read containers: found %v, err %v", found, err)
	}
	containers[0].(map[string]any)["args"] = []any{"first", "second"}
	if err := unstructured.SetNestedSlice(expected.Object, containers, "spec", "template", "spec", "containers"); err != nil {
		t.Fatal(err)
	}
	containers[0].(map[string]any)["args"] = []any{"second", "first"}
	if err := unstructured.SetNestedSlice(actual.Object, containers, "spec", "template", "spec", "containers"); err != nil {
		t.Fatal(err)
	}
	err = manifest.VerifySet([]*unstructured.Unstructured{expected}, []*unstructured.Unstructured{actual}, testNamespace).Err()
	if err == nil || !strings.Contains(err.Error(), "spec.template.spec.containers[0].args[0]") {
		t.Fatalf("expected list item path, got %v", err)
	}
}

func TestVerifyValuesMultiResourceAndMigrationNormalization(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()
	values := []byte(`deployments:
  web:
    replicas: 2
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
services:
  web:
    ports:
      - name: http
        port: 80
        targetPort: 8080
`)
	reference := []byte(`NAME: prototype
NAMESPACE: prod
STATUS: deployed
MANIFEST:
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  uid: "live-uid-123"
  resourceVersion: "42"
  labels:
    helm.sh/chart: legacy-chart-0.9.0
    app.kubernetes.io/name: legacy-name
    app.kubernetes.io/instance: prototype
spec:
  replicas: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      labels:
        app.kubernetes.io/name: legacy-name
        app.kubernetes.io/instance: prototype
    spec:
      containers:
        - name: app
          image: nginx:1.27.5
status:
  availableReplicas: 2
---
apiVersion: v1
kind: Service
metadata:
  name: prototype-web
  labels:
    helm.sh/chart: legacy-chart-0.9.0
spec:
  selector:
    app.kubernetes.io/name: prototype
    app.kubernetes.io/instance: prototype
  ports:
    - name: http
      port: 80
      targetPort: 8080
NOTES:
Deployed!
`)

	if err := VerifyValues(ctx, loader, VerifyOptions{
		Values:    values,
		Reference: reference,
	}); err != nil {
		t.Fatalf("expected multi-resource migration verify to pass, got %v", err)
	}

	// Ensure selector drift is NOT ignored by normalization.
	driftedSelector := bytes.Replace(reference, []byte("      app.kubernetes.io/name: prototype\n"), []byte("      app.kubernetes.io/name: legacy-name\n"), 1)
	if err := VerifyValues(ctx, loader, VerifyOptions{
		Values:    values,
		Reference: driftedSelector,
	}); err == nil || !strings.Contains(err.Error(), "spec.selector.matchLabels.app.kubernetes.io/name") {
		t.Fatalf("expected selector mismatch error, got %v", err)
	}
}

func TestMapResourcesRoundTripWithNXSChart325(t *testing.T) {
	t.Parallel()

	loaded := loadTestChart(t)
	rawYAML := []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: prod
  labels:
    app: prototype
spec:
  replicas: 2
  selector:
    matchLabels:
      app: prototype
  template:
    metadata:
      labels:
        app: prototype
    spec:
      containers:
        - name: web
          image: nginx:1.27.5
          ports:
            - name: http
              containerPort: 8080
          env:
            - name: MODE
              value: prod
          resources:
            requests:
              cpu: 100m
              memory: 128Mi
        - name: alpha-sidecar
          image: busybox:1.36
          command: ["sh", "-c", "sleep infinity"]
---
apiVersion: v1
kind: Service
metadata:
  name: prototype-web
  namespace: prod
spec:
  selector:
    app: prototype
  ports:
    - name: http
      port: 80
      targetPort: 8080
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: prototype-web
  namespace: prod
  annotations:
    nginx.ingress.kubernetes.io/proxy-body-size: 32m
spec:
  ingressClassName: nginx
  rules:
    - host: prototype.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: prototype-web
                port:
                  number: 80
---
apiVersion: batch/v1
kind: Job
metadata:
  name: prototype-migrate
  annotations:
    helm.sh/hook: pre-install,pre-upgrade
    helm.sh/hook-weight: "0"
    helm.sh/hook-delete-policy: before-hook-creation,hook-succeeded
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: busybox:1.36
          command: ["sh", "-ec", "echo ok"]
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prototype-cfg
  namespace: prod
data:
  LOG_LEVEL: info
---
apiVersion: v1
kind: Secret
metadata:
  name: prototype-creds
  namespace: prod
type: Opaque
data:
  token: c2VjcmV0
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: prototype-route
  namespace: prod
  annotations:
    expr: "{{ $labels.app }}"
spec:
  hostnames:
    - prototype.example.com
`)

	resources, err := manifest.Decode(rawYAML)
	if err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	mapped, err := mapping.MapResources(resources, mapping.MapOptions{
		ReleaseName:     "prototype",
		RenderNamespace: "prod",
	})
	if err != nil {
		t.Fatalf("MapResources failed: %v", err)
	}

	renderedYAML, err := renderMap(loaded, mapped.Overlay, "prototype", "prod")
	if err != nil {
		t.Fatalf("renderMap against pinned NXS chart failed: %v\noverlay: %#v", err, mapped.Overlay)
	}
	rendered, err := manifest.Decode(renderedYAML)
	if err != nil {
		t.Fatalf("decode rendered YAML: %v", err)
	}

	report := manifest.VerifySet(resources, rendered, "prod")
	if !report.OK() {
		t.Fatalf("round-trip NXS render mismatch: %v", report.Err())
	}
}

func TestVerifyValuesWithBaseValues(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()
	reference := readTestData(t, "baseline-deployment.yaml")

	base1 := []byte("defaultImage: nginx\ndefaultImageTag: \"1.26.0\"\n")
	base2 := []byte("defaultImageTag: \"1.27.5\"\n")
	overlay := []byte("deployments:\n  web:\n    replicas: 3\n    containers:\n      app: {}\n")

	t.Run("merges base layers left-to-right beneath overlay", func(t *testing.T) {
		t.Parallel()
		err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base1, base2},
			Values:      overlay,
			Reference:   reference,
			ReleaseName: testReleaseName,
		})
		if err != nil {
			t.Fatalf("expected layered values to match reference: %v", err)
		}
	})

	t.Run("reversed base order changes effective tag and fails verification", func(t *testing.T) {
		t.Parallel()
		err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base2, base1},
			Values:      overlay,
			Reference:   reference,
			ReleaseName: testReleaseName,
		})
		if err == nil || !strings.Contains(err.Error(), "spec.template.spec.containers[0].image") {
			t.Fatalf("expected container image mismatch, got %v", err)
		}
	})

	t.Run("rejects extra resource from base when not disabled", func(t *testing.T) {
		t.Parallel()
		baseWithExtra := []byte(`defaultImage: nginx
defaultImageTag: "1.27.5"
services:
  api:
    ports:
      - port: 80
        targetPort: 8080
`)
		err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{baseWithExtra},
			Values:      overlay,
			Reference:   reference,
			ReleaseName: testReleaseName,
		})
		if err == nil || !strings.Contains(err.Error(), "unexpected resource") || !strings.Contains(err.Error(), "Service") {
			t.Fatalf("expected unexpected Service error, got %v", err)
		}
	})

	t.Run("accepts overlay disabling extra base resource", func(t *testing.T) {
		t.Parallel()
		baseWithExtra := []byte(`defaultImage: nginx
defaultImageTag: "1.27.5"
services:
  api:
    ports:
      - port: 80
        targetPort: 8080
`)
		overlayDisabling := []byte(`services:
  api:
    disabled: true
deployments:
  web:
    replicas: 3
    containers:
      app: {}
`)
		err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{baseWithExtra},
			Values:      overlayDisabling,
			Reference:   reference,
			ReleaseName: testReleaseName,
		})
		if err != nil {
			t.Fatalf("expected disabled extra service to verify: %v", err)
		}
	})

	t.Run("rejects malformed base values", func(t *testing.T) {
		t.Parallel()
		err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{[]byte("- not-a-map\n")},
			Values:      overlay,
			Reference:   reference,
			ReleaseName: testReleaseName,
		})
		if err == nil || !strings.Contains(err.Error(), "parse base values #1") {
			t.Fatalf("expected base values parse error, got %v", err)
		}
	})
}

func TestConvertWithBaseValues(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()
	baseline := readTestData(t, "baseline-deployment.yaml")

	base1 := []byte("defaultImage: nginx\ndefaultImageTag: \"1.26.0\"\n")
	base2 := []byte("defaultImageTag: \"1.27.5\"\n")

	t.Run("prunes defaults satisfied by multiple base files in order", func(t *testing.T) {
		t.Parallel()
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    baseline,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base1, base2},
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		app, found, err := unstructured.NestedMap(values.Object, "deployments", "web", "containers", "app")
		if err != nil || !found {
			t.Fatalf("missing deployments.web.containers.app: found=%v err=%v", found, err)
		}
		if len(app) != 0 {
			t.Fatalf("expected image and imageTag to be pruned, got %#v", app)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base1, base2},
			Values:      valuesYAML,
			Reference:   baseline,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("verify converted overlay failed: %v", err)
		}
	})

	t.Run("reversed base order keeps imageTag in overlay", func(t *testing.T) {
		t.Parallel()
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    baseline,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base2, base1},
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		app, found, err := unstructured.NestedMap(values.Object, "deployments", "web", "containers", "app")
		if err != nil || !found {
			t.Fatalf("missing deployments.web.containers.app: found=%v err=%v", found, err)
		}
		if app["imageTag"] != "1.27.5" {
			t.Fatalf("expected imageTag 1.27.5 to be retained, got %#v", app)
		}
		if _, hasImage := app["image"]; hasImage {
			t.Fatalf("expected image to be pruned from base1, got %#v", app)
		}
	})

	t.Run("emits empty overlay when base already reproduces deployment", func(t *testing.T) {
		t.Parallel()
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    baseline,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{readTestData(t, "baseline-values.yaml")},
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		if strings.TrimSpace(string(valuesYAML)) != "{}" {
			t.Fatalf("expected empty YAML mapping, got %q", string(valuesYAML))
		}
	})

	t.Run("supports unprefixed name via releasePrefix dash in base and retains unsatisfied fields", func(t *testing.T) {
		t.Parallel()
		unprefixed := readBaseline(t).DeepCopy()
		unprefixed.SetName("web")
		unprefixedYAML, err := yaml.Marshal(unprefixed.Object)
		if err != nil {
			t.Fatal(err)
		}
		base := []byte("releasePrefix: \"-\"\n")
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    unprefixedYAML,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		if _, hasPrefix := values.Object["releasePrefix"]; hasPrefix {
			t.Fatalf("overlay must not repeat releasePrefix from base: %#v", values.Object)
		}
		app, found, err := unstructured.NestedMap(values.Object, "deployments", "web", "containers", "app")
		if err != nil || !found || app["image"] != "nginx" || app["imageTag"] != "1.27.5" {
			t.Fatalf("expected unsatisfied image and imageTag to remain, got %#v", app)
		}
	})

	t.Run("disables extra deployment, service, extraDeploy, and envs from base", func(t *testing.T) {
		t.Parallel()
		base := []byte(`defaultImage: nginx
defaultImageTag: "1.27.5"
deployments:
  other:
    replicas: 1
    containers:
      app: {}
services:
  api:
    ports:
      - port: 80
        targetPort: 8080
  alreadyOff:
    disabled: true
    ports:
      - port: 80
        targetPort: 8080
extraDeploy:
  cm: |
    apiVersion: v1
    kind: ConfigMap
    metadata:
      name: raw-cm
      namespace: default
envs:
  APP_ENV: prod
`)
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    baseline,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		otherDisabled, found, err := unstructured.NestedBool(values.Object, "deployments", "other", "disabled")
		if err != nil || !found || !otherDisabled {
			t.Fatalf("expected deployments.other.disabled=true, got found=%v val=%v err=%v", found, otherDisabled, err)
		}
		svcDisabled, found, err := unstructured.NestedBool(values.Object, "services", "api", "disabled")
		if err != nil || !found || !svcDisabled {
			t.Fatalf("expected services.api.disabled=true, got found=%v val=%v err=%v", found, svcDisabled, err)
		}
		if _, exists, _ := unstructured.NestedFieldNoCopy(values.Object, "services", "alreadyOff"); exists {
			t.Fatalf("already-disabled services.alreadyOff should not appear in overlay: %#v", values.Object)
		}
		if val, exists := values.Object["envs"]; !exists || val != nil {
			t.Fatalf("expected envs: null in overlay, exists=%v val=%#v", exists, val)
		}
		extraMap, found, err := unstructured.NestedMap(values.Object, "extraDeploy")
		if err != nil || !found {
			t.Fatalf("expected extraDeploy.cm: null in overlay, got %#v", values.Object)
		}
		if val, exists := extraMap["cm"]; !exists || val != nil {
			t.Fatalf("expected extraDeploy.cm: null, exists=%v val=%#v", exists, val)
		}
	})

	t.Run("unprefixed deployment without base releasePrefix falls back to releasePrefix dash", func(t *testing.T) {
		t.Parallel()
		unprefixed := readBaseline(t).DeepCopy()
		unprefixed.SetName("web")
		unprefixedYAML, err := yaml.Marshal(unprefixed.Object)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    unprefixedYAML,
			ReleaseName: testReleaseName,
		})
		if err != nil {
			t.Fatalf("expected releasePrefix '-' fallback, got %v", err)
		}
		values := decodeValues(t, out)
		if values.Object["releasePrefix"] != "-" {
			t.Fatalf("expected releasePrefix '-', got %#v", values.Object["releasePrefix"])
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			Values:      out,
			Reference:   unprefixedYAML,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("verify unprefixed fallback output failed: %v", err)
		}
	})

	t.Run("strict mode rejects unprefixed deployment when base explicitly sets releasePrefix", func(t *testing.T) {
		t.Parallel()
		unprefixed := readBaseline(t).DeepCopy()
		unprefixed.SetName("web")
		unprefixedYAML, err := yaml.Marshal(unprefixed.Object)
		if err != nil {
			t.Fatal(err)
		}
		_, err = Convert(ctx, loader, ConvertOptions{
			Manifest:    unprefixedYAML,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{[]byte("releasePrefix: prod\n")},
			Strict:      true,
		})
		if err == nil || !strings.Contains(err.Error(), `does not match effective NXS naming prefix "prod-"`) {
			t.Fatalf("expected naming mismatch error, got %v", err)
		}
	})

	t.Run("prunes inactive conditional base extraDeploy while retaining active null", func(t *testing.T) {
		t.Parallel()
		base := []byte(`defaultImage: nginx
defaultImageTag: "1.27.5"
feature:
  enabled: false
extraDeploy:
  active-cm: |
    apiVersion: v1
    kind: ConfigMap
    metadata:
      name: active-cm
      namespace: default
  inactive-cm: |
    {{- if .Values.feature.enabled }}
    apiVersion: v1
    kind: ConfigMap
    metadata:
      name: inactive-cm
      namespace: default
    {{- end }}
`)
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    baseline,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		extraMap, found, err := unstructured.NestedMap(values.Object, "extraDeploy")
		if err != nil || !found {
			t.Fatalf("expected extraDeploy in overlay, got:\n%s", valuesYAML)
		}
		if val, exists := extraMap["active-cm"]; !exists || val != nil {
			t.Fatalf("expected active-cm: null to be retained, exists=%v val=%#v", exists, val)
		}
		if _, exists := extraMap["inactive-cm"]; exists {
			t.Fatalf("expected inactive-cm to be pruned by optimizer:\n%s", valuesYAML)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      valuesYAML,
			Reference:   baseline,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("verify failed: %v", err)
		}
	})
}

func TestConvertCRPTStyleMultiResourceHelmGetAll(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()

	nxsBase := []byte(`releasePrefix: "-"
defaultImagePullPolicy: IfNotPresent

deployedBy: "ci-bot"
paasTracing:
  enabled: false

crptTemplates:
  paasTracingConfigMap: >-
    {{- printf "%s-paas-tracing" .Release.Name | trunc 63 | trimSuffix "-" -}}

generic:
  podAnnotations:
    deployed-by: "{{ .Values.deployedBy }}"
  extraVolumes:
    - name: kerberos-config
      configMap:
        name: kerberos-config
        optional: true
  volumeMounts:
    - name: kerberos-config
      mountPath: /etc/kerberos
      readOnly: true

extraDeploy:
  crpt-paas-tracing: |
    {{- if .Values.paasTracing.enabled }}
    apiVersion: v1
    kind: ConfigMap
    metadata:
      name: {{ tpl .Values.crptTemplates.paasTracingConfigMap $ | quote }}
      namespace: {{ .Release.Namespace | quote }}
    data:
      OTEL_ENABLED: "true"
    {{- end }}

deploymentsGeneral:
  annotations:
    deployed-by: "{{ .Values.deployedBy }}"
  envFrom:
    - configMapRef:
        name: '{{ tpl .Values.crptTemplates.paasTracingConfigMap $ }}'
        optional: true

hooksGeneral:
  envFrom:
    - configMapRef:
        name: '{{ tpl .Values.crptTemplates.paasTracingConfigMap $ }}'
        optional: true
`)

	helmGetAll := []byte(`NAME: prototype
LAST DEPLOYED: Thu Dec 10 12:00:00 2026
NAMESPACE: prod
STATUS: deployed
REVISION: 3
USER-SUPPLIED VALUES:
appPort: 8080

HOOKS:
---
apiVersion: batch/v1
kind: Job
metadata:
  name: prototype-migration
  labels:
    app: prototype
    helm.sh/chart: legacy-chart-1.0.0
  annotations:
    helm.sh/hook: pre-install,pre-upgrade
    helm.sh/hook-weight: "0"
    helm.sh/hook-delete-policy: before-hook-creation,hook-succeeded
spec:
  template:
    metadata:
      labels:
        app: prototype
      annotations:
        deployed-by: "ci-bot"
    spec:
      restartPolicy: Never
      initContainers:
        - name: liquibase-replica
          image: harbor.example.com/app/migration:1.2.3
          env:
            - name: DB_HOST
              value: cockroach-replica
          volumeMounts:
            - name: kerberos-config
              mountPath: /etc/kerberos
              readOnly: true
      containers:
        - name: liquibase
          image: harbor.example.com/app/migration:1.2.3
          command: ["sh", "-ec", "echo migrate"]
          volumeMounts:
            - name: kerberos-config
              mountPath: /etc/kerberos
              readOnly: true
      volumes:
        - name: kerberos-config
          configMap:
            name: kerberos-config
            optional: true

MANIFEST:
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype
  namespace: prod
  uid: "live-uid-999"
  labels:
    app: prototype
    helm.sh/chart: legacy-chart-1.0.0
  annotations:
    deployed-by: "ci-bot"
spec:
  replicas: 2
  selector:
    matchLabels:
      app: prototype
  template:
    metadata:
      labels:
        app: prototype
      annotations:
        deployed-by: "ci-bot"
    spec:
      containers:
        - name: prototype
          image: harbor.example.com/app/prototype:1.2.3
          imagePullPolicy: Always
          ports:
            - name: http
              containerPort: 8080
          env:
            - name: LOGGING_LEVEL
              value: info
          envFrom:
            - configMapRef:
                name: prototype-paas-tracing
                optional: true
          livenessProbe:
            httpGet:
              path: /actuator/health
              port: 8080
            initialDelaySeconds: 30
          resources:
            requests:
              cpu: 500m
              memory: 512Mi
          volumeMounts:
            - name: kerberos-config
              mountPath: /etc/kerberos
              readOnly: true
      volumes:
        - name: kerberos-config
          configMap:
            name: kerberos-config
            optional: true
status:
  availableReplicas: 2
---
apiVersion: v1
kind: Service
metadata:
  name: prototype
  namespace: prod
spec:
  selector:
    app: prototype
  ports:
    - name: http
      port: 80
      targetPort: 8080
---
apiVersion: v1
kind: Service
metadata:
  name: prototype-monitoring
  namespace: prod
  labels:
    app: prototype
spec:
  selector:
    app: prototype
  ports:
    - name: monitoring
      port: 8080
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: prototype-web
  namespace: prod
  annotations:
    nginx.ingress.kubernetes.io/proxy-body-size: 32m
spec:
  rules:
    - host: prototype.prod.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: prototype
                port:
                  number: 8080
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: prototype
  namespace: prod
  annotations:
    alert-expr: "{{ $labels.app }}"
spec:
  hostnames:
    - prototype.prod.example.com
---
apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: prototype
  namespace: prod
spec:
  endpoints:
    - path: /actuator/prometheus
      port: monitoring
---
apiVersion: monitoring.coreos.com/v1
kind: PodMonitor
metadata:
  name: prototype
  namespace: prod
spec:
  podMetricsEndpoints:
    - path: /actuator/prometheus
      port: monitoring
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cross-ns-cfg
  namespace: istio-system
data:
  key: val

NOTES:
Release prototype installed!
`)

	var diag bytes.Buffer
	valuesYAML, err := Convert(ctx, loader, ConvertOptions{
		Manifest:    helmGetAll,
		BaseValues:  [][]byte{nxsBase},
		Diagnostics: &diag,
	})
	if err != nil {
		t.Fatalf("CRPT-style Convert failed: %v\ndiagnostics:\n%s", err, diag.String())
	}

	if !strings.Contains(diag.String(), "inferred --release-name=prototype") {
		t.Fatalf("expected inferred release name in diagnostics, got %q", diag.String())
	}
	if !strings.Contains(diag.String(), "fallback to extraDeploy.") {
		t.Fatalf("expected extraDeploy fallback diagnostics, got %q", diag.String())
	}

	values := decodeValues(t, valuesYAML)
	for _, sec := range []string{"deployments", "services", "ingresses", "hooks", "nuc-native-gateway", "nuc-victoria-metrics", "extraDeploy", "hooksGeneral"} {
		if _, exists := values.Object[sec]; !exists {
			t.Fatalf("expected section %q in converted values:\n%s", sec, string(valuesYAML))
		}
	}
	if _, hasPrefix := values.Object["releasePrefix"]; hasPrefix {
		t.Fatalf("releasePrefix should be omitted when already '-' in base:\n%s", string(valuesYAML))
	}
	gw, _, _ := unstructured.NestedMap(values.Object, "nuc-native-gateway")
	if gw["enabled"] != true {
		t.Fatalf("expected nuc-native-gateway.enabled=true:\n%s", string(valuesYAML))
	}
	if _, found, _ := unstructured.NestedMap(values.Object, "nuc-native-gateway", "httpRoutes", "prototype"); !found {
		t.Fatalf("expected HTTPRoute mapped natively under nuc-native-gateway.httpRoutes.prototype:\n%s", string(valuesYAML))
	}
	vm, _, _ := unstructured.NestedMap(values.Object, "nuc-victoria-metrics")
	if vm["enabled"] != true {
		t.Fatalf("expected nuc-victoria-metrics.enabled=true:\n%s", string(valuesYAML))
	}
	if _, found, _ := unstructured.NestedMap(values.Object, "nuc-victoria-metrics", "vmServiceScrapes", "prototype"); !found {
		t.Fatalf("expected VMServiceScrape mapped natively under nuc-victoria-metrics.vmServiceScrapes.prototype:\n%s", string(valuesYAML))
	}
	extra := values.Object["extraDeploy"].(map[string]any)
	if _, hasInactive := extra["crpt-paas-tracing"]; hasInactive {
		t.Fatalf("inactive conditional crpt-paas-tracing must not be nullified:\n%s", string(valuesYAML))
	}
	pmMeta := extra["podmonitor-prototype"].(map[string]any)["metadata"].(map[string]any)
	if _, hasNS := pmMeta["namespace"]; hasNS {
		t.Fatalf("release-scoped PodMonitor namespace should be stripped: %#v", pmMeta)
	}
	crossCfgMeta := extra["configmap-cross-ns-cfg-istio-system"].(map[string]any)["metadata"].(map[string]any)
	if crossCfgMeta["namespace"] != "istio-system" {
		t.Fatalf("cross-namespace ConfigMap namespace must be preserved: %#v", crossCfgMeta)
	}

	// Verify converted values against the exact same helm get all dump.
	if err := VerifyValues(ctx, loader, VerifyOptions{
		BaseValues: [][]byte{nxsBase},
		Values:     valuesYAML,
		Reference:  helmGetAll,
	}); err != nil {
		t.Fatalf("VerifyValues on converted CRPT-style release failed: %v\nvalues:\n%s", err, string(valuesYAML))
	}

	// Strict mode must reject the CRDs in this release.
	if _, err := Convert(ctx, loader, ConvertOptions{
		Manifest:   helmGetAll,
		BaseValues: [][]byte{nxsBase},
		Strict:     true,
	}); err == nil {
		t.Fatal("expected --strict Convert to reject unsupported CRDs")
	}
}

func TestConvertRenderVerifiedFallbackForStatefulSetWithoutHeadlessService(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()

	// The pinned NXS chart automatically renders a headless Service for an enabled StatefulSet
	// when no matching Service exists. The convergence loop must detect the unexpected
	// Service and fall back the StatefulSet to extraDeploy.
	stsOnly := []byte(`apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: prototype-db
  namespace: default
spec:
  replicas: 1
  serviceName: prototype-db
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      labels:
        app.kubernetes.io/name: prototype
        app.kubernetes.io/instance: prototype
    spec:
      containers:
        - name: db
          image: postgres:16.4
`)

	var diag bytes.Buffer
	out, err := Convert(ctx, loader, ConvertOptions{
		Manifest:    stsOnly,
		ReleaseName: testReleaseName,
		Diagnostics: &diag,
	})
	if err != nil {
		t.Fatalf("expected convergence fallback for StatefulSet without headless Service, got %v", err)
	}
	values := decodeValues(t, out)
	if _, ok := values.Object["extraDeploy"].(map[string]any)["statefulset-prototype-db"]; !ok {
		t.Fatalf("expected StatefulSet to fall back to extraDeploy:\n%s", string(out))
	}
	if err := VerifyValues(ctx, loader, VerifyOptions{
		Values:      out,
		Reference:   stsOnly,
		ReleaseName: testReleaseName,
	}); err != nil {
		t.Fatalf("verify of StatefulSet fallback failed: %v", err)
	}

	if _, err := Convert(ctx, loader, ConvertOptions{
		Manifest:    stsOnly,
		ReleaseName: testReleaseName,
		Strict:      true,
	}); err == nil {
		t.Fatal("expected strict mode to fail on unexpected auto-generated headless Service")
	}
}

func TestConvertPreservesNestedNull(t *testing.T) {
	t.Parallel()

	const deployment = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
spec:
  replicas: 2
  selector:
    matchLabels:
      app: web
  template:
    metadata:
      labels:
        app: web
    spec:
      containers:
        - name: web
          image: nginx:1.27.5
          env:
            - name: NULL_VALUE
              value: null
            - name: EMPTY_VALUE
              value: ""
            - name: OMITTED_VALUE
`
	const customResource = `---
apiVersion: example.org/v1
kind: Widget
metadata:
  name: sample
spec:
  options:
    enabled: null
    items: [first, null, last]
`
	ctx := context.Background()
	loader := ocichart.DefaultLoader()
	for _, tc := range []struct {
		name     string
		manifest string
		strict   bool
		paths    [][]string
	}{
		{
			name:     "native Deployment in strict mode",
			manifest: deployment,
			strict:   true,
			paths:    [][]string{{"deployments", "web"}},
		},
		{
			name:     "unsupported container field forces fallback",
			manifest: deployment + "          workingDir: /app\n",
			paths:    [][]string{{"extraDeploy", "deployment-prototype-web"}},
		},
		{
			name:     "null in an integer field requires fallback",
			manifest: strings.Replace(deployment, "replicas: 2", "replicas: null", 1),
			paths:    [][]string{{"extraDeploy", "deployment-prototype-web"}},
		},
		{
			name:     "only the custom resource falls back",
			manifest: deployment + customResource,
			paths:    [][]string{{"deployments", "web"}, {"extraDeploy", "widget-sample"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte(tc.manifest)
			values, err := Convert(ctx, loader, ConvertOptions{
				Manifest:    input,
				ReleaseName: testReleaseName,
				Strict:      tc.strict,
			})
			if err != nil {
				t.Fatal(err)
			}
			obj := decodeValues(t, values).Object
			for _, path := range tc.paths {
				if _, found, err := unstructured.NestedMap(obj, path...); err != nil || !found {
					t.Fatalf("expected %s in values, got %s (err: %v)", strings.Join(path, "."), values, err)
				}
			}
			if err := VerifyValues(ctx, loader, VerifyOptions{
				Values:      values,
				Reference:   input,
				ReleaseName: testReleaseName,
			}); err != nil {
				t.Fatalf("verify against original manifest failed: %v", err)
			}
		})
	}
}

func TestConvertHTTPRouteNative(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()

	t.Run("converts full spec, v1beta1, cross-namespace, template delimiters, and bare HTTPRoute in strict mode", func(t *testing.T) {
		t.Parallel()

		input := []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: prod
spec:
  replicas: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      labels:
        app.kubernetes.io/name: prototype
        app.kubernetes.io/instance: prototype
    spec:
      containers:
        - name: app
          image: nginx:1.27.5
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: payments-api
  namespace: prod
  labels:
    app.kubernetes.io/managed-by: Helm
    team: payments
  annotations:
    expr: "{{ $labels.app }}"
spec:
  parentRefs:
    - name: main-gateway
      namespace: gateway-system
      sectionName: https
  hostnames:
    - api.example.com
  rules:
    - name: v1-payments
      matches:
        - path:
            type: PathPrefix
            value: /v1/payments
          headers:
            - type: Exact
              name: X-Env
              value: prod
          queryParams:
            - type: Exact
              name: mode
              value: live
          method: POST
      filters:
        - type: RequestHeaderModifier
          requestHeaderModifier:
            set:
              - name: X-Expr
                value: "{{ raw }}"
        - type: URLRewrite
          urlRewrite:
            path:
              type: ReplacePrefixMatch
              replacePrefixMatch: /payments
      backendRefs:
        - name: payments-svc
          port: 8080
          weight: 90
      timeouts:
        request: 10s
        backendRequest: 5s
      sessionPersistence:
        sessionName: sid
        type: Cookie
      retry:
        attempts: 3
        backoff: 200ms
---
apiVersion: gateway.networking.k8s.io/v1beta1
kind: HTTPRoute
metadata:
  name: legacy-route
  namespace: edge-gateway
spec:
  parentRefs:
    - name: gateway
      sectionName: null
  hostnames:
    - legacy.example.com
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: bare-route
  namespace: prod
`)

		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("strict HTTPRoute Convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		if _, hasPrefix := values.Object["releasePrefix"]; hasPrefix {
			t.Fatalf("HTTPRoute must not emit releasePrefix:\n%s", string(valuesYAML))
		}
		enabled, found, err := unstructured.NestedBool(values.Object, "nuc-native-gateway", "enabled")
		if err != nil || !found || !enabled {
			t.Fatalf("expected nuc-native-gateway.enabled=true:\n%s", string(valuesYAML))
		}
		legacy, found, err := unstructured.NestedMap(values.Object, "nuc-native-gateway", "httpRoutes", "legacy-route")
		if err != nil || !found || legacy["apiVersion"] != "gateway.networking.k8s.io/v1beta1" || legacy["namespace"] != "edge-gateway" {
			t.Fatalf("unexpected legacy-route mapping: %#v (err: %v)", legacy, err)
		}
		bare, found, err := unstructured.NestedMap(values.Object, "nuc-native-gateway", "httpRoutes", "bare-route")
		if err != nil || !found || len(bare) != 0 {
			t.Fatalf("expected bare-route to be empty map without disabled, got %#v (err: %v)", bare, err)
		}

		if err := VerifyValues(ctx, loader, VerifyOptions{
			Values:      valuesYAML,
			Reference:   input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v\nvalues:\n%s", err, string(valuesYAML))
		}
	})

	t.Run("routes reserved __helm_docs_example__ HTTPRoute to extraDeploy", func(t *testing.T) {
		t.Parallel()

		input := []byte(`apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: __helm_docs_example__
  namespace: prod
spec:
  hostnames:
    - docs.example.com
`)
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
		})
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		if _, hasGW := values.Object["nuc-native-gateway"]; hasGW {
			t.Fatalf("must not emit nuc-native-gateway for reserved name:\n%s", string(valuesYAML))
		}
		if _, hasExtra := values.Object["extraDeploy"]; !hasExtra {
			t.Fatalf("expected extraDeploy fallback:\n%s", string(valuesYAML))
		}
	})

	t.Run("prunes base enabled and matching route while nullifying only extraneous base route", func(t *testing.T) {
		t.Parallel()

		base := []byte(`nuc-native-gateway:
  enabled: true
  commonLabels:
    shared: "yes"
  commonAnnotations:
    shared-ann: base
  httpRoutes:
    route-a:
      spec:
        hostnames:
          - a.example.com
    route-b:
      spec:
        hostnames:
          - b.example.com
`)
		input := []byte(`apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: route-a
  namespace: prod
  labels:
    shared: "yes"
  annotations:
    shared-ann: base
spec:
  hostnames:
    - a.example.com
`)
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		gw, found, err := unstructured.NestedMap(values.Object, "nuc-native-gateway")
		if err != nil || !found {
			t.Fatalf("missing nuc-native-gateway overlay:\n%s", string(valuesYAML))
		}
		if _, hasEnabled := gw["enabled"]; hasEnabled {
			t.Fatalf("expected enabled: true to be pruned when base enables subchart:\n%s", string(valuesYAML))
		}
		routes := gw["httpRoutes"].(map[string]any)
		if _, hasA := routes["route-a"]; hasA {
			t.Fatalf("expected matching route-a to be pruned:\n%s", string(valuesYAML))
		}
		if val, exists := routes["route-b"]; !exists || val != nil {
			t.Fatalf("expected only route-b: null, got:\n%s", string(valuesYAML))
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      valuesYAML,
			Reference:   input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})

	t.Run("disables unused base nuc-native-gateway without per-route nulls", func(t *testing.T) {
		t.Parallel()

		base := []byte(`defaultImage: nginx
defaultImageTag: "1.27.5"
nuc-native-gateway:
  enabled: true
  httpRoutes:
    route-a:
      spec:
        hostnames: [a.example.com]
    route-b:
      spec:
        hostnames: [b.example.com]
`)
		input := readTestData(t, "baseline-deployment.yaml")
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		gw, found, err := unstructured.NestedMap(values.Object, "nuc-native-gateway")
		if err != nil || !found || gw["enabled"] != false || len(gw) != 1 {
			t.Fatalf("expected only nuc-native-gateway.enabled=false:\n%s", string(valuesYAML))
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      valuesYAML,
			Reference:   input,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})

	t.Run("keeps enabled true and nullifies dormant base route when awakening disabled subchart", func(t *testing.T) {
		t.Parallel()

		base := []byte(`nuc-native-gateway:
  enabled: false
  httpRoutes:
    dormant:
      spec:
        hostnames: [old.example.com]
`)
		input := []byte(`apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: active
  namespace: prod
spec:
  hostnames:
    - active.example.com
`)
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		gw, found, err := unstructured.NestedMap(values.Object, "nuc-native-gateway")
		if err != nil || !found || gw["enabled"] != true {
			t.Fatalf("expected nuc-native-gateway.enabled=true retained:\n%s", string(valuesYAML))
		}
		routes := gw["httpRoutes"].(map[string]any)
		if val, exists := routes["dormant"]; !exists || val != nil {
			t.Fatalf("expected dormant base route nullified:\n%s", string(valuesYAML))
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      valuesYAML,
			Reference:   input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})
}

func TestConvertWorkloadTemplateNamespace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()

	nativeInput := []byte(`apiVersion: batch/v1
kind: Job
metadata:
  name: prototype-migrate
  namespace: prod
  annotations:
    helm.sh/hook: pre-upgrade
    helm.sh/hook-weight: "-5"
    helm.sh/hook-delete-policy: before-hook-creation
spec:
  template:
    metadata:
      name: prototype-migrate
      namespace: prod
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: app/migrate:1.2.3
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: prod
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      namespace: prod
      labels:
        app.kubernetes.io/name: prototype
        app.kubernetes.io/instance: prototype
    spec:
      containers:
        - name: web
          image: nginx:1.27.5
`)
	valuesYAML, err := Convert(ctx, loader, ConvertOptions{Manifest: nativeInput, ReleaseName: testReleaseName, Namespace: "prod", Strict: true})
	if err != nil {
		t.Fatalf("strict Convert failed: %v", err)
	}
	if err := VerifyValues(ctx, loader, VerifyOptions{Values: valuesYAML, Reference: nativeInput, ReleaseName: testReleaseName, Namespace: "prod"}); err != nil {
		t.Fatalf("VerifyValues failed: %v", err)
	}

	mismatchInput := []byte(`apiVersion: batch/v1
kind: Job
metadata:
  name: prototype-migrate
  namespace: prod
  annotations:
    helm.sh/hook: pre-upgrade
spec:
  template:
    metadata:
      namespace: other-ns
    spec:
      restartPolicy: Never
      containers:
        - name: migrate
          image: app/migrate:1.2.3
`)
	if _, err := Convert(ctx, loader, ConvertOptions{Manifest: mismatchInput, ReleaseName: testReleaseName, Namespace: "prod", Strict: true}); err == nil {
		t.Fatal("expected strict Convert to fail on non-matching template namespace")
	}
	fbYAML, err := Convert(ctx, loader, ConvertOptions{Manifest: mismatchInput, ReleaseName: testReleaseName, Namespace: "prod"})
	if err != nil {
		t.Fatalf("Convert fallback failed: %v", err)
	}
	if _, found, _ := unstructured.NestedMap(decodeValues(t, fbYAML).Object, "extraDeploy", "job-prototype-migrate"); !found {
		t.Fatalf("expected extraDeploy fallback:\n%s", string(fbYAML))
	}
	if err := VerifyValues(ctx, loader, VerifyOptions{Values: fbYAML, Reference: mismatchInput, ReleaseName: testReleaseName, Namespace: "prod"}); err != nil {
		t.Fatalf("VerifyValues on fallback failed: %v", err)
	}
}

func TestConvertVMServiceScrapeNative(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()

	t.Run("strict round-trip with unescaped delimiters, colliding cross-namespace names, and bare scrape", func(t *testing.T) {
		t.Parallel()

		input := []byte(`apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: payments-metrics
  namespace: prod
  labels:
    team: payments
spec:
  selector:
    matchLabels:
      app: payments
  endpoints:
    - port: metrics
      metricRelabelConfigs:
        - replacement: "{{ $labels.app }}"
          targetLabel: expr
---
apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: payments-metrics
  namespace: monitoring
spec:
  endpoints:
    - port: metrics
---
apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: bare-scrape
  namespace: prod
`)
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{Manifest: input, ReleaseName: testReleaseName, Namespace: "prod", Strict: true})
		if err != nil {
			t.Fatalf("strict Convert failed: %v", err)
		}
		values := decodeValues(t, valuesYAML)
		if _, hasPrefix := values.Object["releasePrefix"]; hasPrefix {
			t.Fatalf("VMServiceScrape must not emit releasePrefix:\n%s", string(valuesYAML))
		}
		for _, key := range []string{"payments-metrics", "monitoring-payments-metrics", "bare-scrape"} {
			if _, found, _ := unstructured.NestedMap(values.Object, "nuc-victoria-metrics", "vmServiceScrapes", key); !found {
				t.Fatalf("missing vmServiceScrapes.%s:\n%s", key, string(valuesYAML))
			}
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{Values: valuesYAML, Reference: input, ReleaseName: testReleaseName, Namespace: "prod"}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})

	t.Run("base values pruning, nullification, and fallback on unrepresentable metadata", func(t *testing.T) {
		t.Parallel()

		base := []byte(`nuc-victoria-metrics:
  enabled: true
  vmServiceScrapes:
    scrape-a:
      name: scrape-a
      spec:
        endpoints:
          - port: metrics
    scrape-b:
      name: scrape-b
      spec:
        endpoints:
          - port: admin
`)
		input := []byte(`apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: scrape-a
  namespace: prod
spec:
  endpoints:
    - port: metrics
`)
		valuesYAML, err := Convert(ctx, loader, ConvertOptions{Manifest: input, ReleaseName: testReleaseName, Namespace: "prod", BaseValues: [][]byte{base}, Strict: true})
		if err != nil {
			t.Fatalf("Convert with base failed: %v", err)
		}
		vm, _, _ := unstructured.NestedMap(decodeValues(t, valuesYAML).Object, "nuc-victoria-metrics")
		scrapes := vm["vmServiceScrapes"].(map[string]any)
		if _, hasEnabled := vm["enabled"]; hasEnabled || scrapes["scrape-a"] != nil || scrapes["scrape-b"] != nil {
			t.Fatalf("expected only scrape-b: null in pruned overlay:\n%s", string(valuesYAML))
		}
		if _, hasB := scrapes["scrape-b"]; !hasB {
			t.Fatalf("expected scrape-b: null:\n%s", string(valuesYAML))
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{BaseValues: [][]byte{base}, Values: valuesYAML, Reference: input, ReleaseName: testReleaseName, Namespace: "prod"}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}

		unrepresentable := []byte(`apiVersion: operator.victoriametrics.com/v1beta1
kind: VMServiceScrape
metadata:
  name: with-finalizer
  namespace: prod
  finalizers:
    - finalizer.victoriametrics.com
spec:
  endpoints:
    - port: metrics
`)
		if _, err := Convert(ctx, loader, ConvertOptions{Manifest: unrepresentable, ReleaseName: testReleaseName, Namespace: "prod", Strict: true}); err == nil {
			t.Fatal("expected strict error for VMServiceScrape with finalizers")
		}
		fbYAML, err := Convert(ctx, loader, ConvertOptions{Manifest: unrepresentable, ReleaseName: testReleaseName, Namespace: "prod"})
		if err != nil {
			t.Fatalf("Convert fallback failed: %v", err)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{Values: fbYAML, Reference: unrepresentable, ReleaseName: testReleaseName, Namespace: "prod"}); err != nil {
			t.Fatalf("VerifyValues on fallback failed: %v", err)
		}
	})
}

func TestInternalHelmorphHasNoCUEImports(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", entry.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, imp := range file.Imports {
			if strings.Contains(imp.Path.Value, "cuelang.org/go") {
				t.Errorf("%s must not import cuelang.org/go (%s)", entry.Name(), imp.Path.Value)
			}
		}
	}
}

func TestConvertChart326FieldsAndInheritedScalars(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()

	t.Run("strict round-trip of newly supported StatefulSet and container fields", func(t *testing.T) {
		t.Parallel()

		input := []byte(`apiVersion: v1
kind: Service
metadata:
  name: prototype-db
  namespace: default
spec:
  clusterIP: None
  selector:
    app.kubernetes.io/name: prototype
    app.kubernetes.io/instance: prototype
  ports:
    - name: db
      port: 5432
      targetPort: 5432
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: prototype-db
  namespace: default
spec:
  replicas: 1
  serviceName: prototype-db
  podManagementPolicy: Parallel
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      labels:
        app.kubernetes.io/name: prototype
        app.kubernetes.io/instance: prototype
    spec:
      enableServiceLinks: false
      restartPolicy: Always
      initContainers:
        - name: sidecar
          image: busybox:1.36
          restartPolicy: Always
          terminationMessagePath: /dev/init-log
          terminationMessagePolicy: FallbackToLogsOnError
      containers:
        - name: app
          image: nginx:1.27.5
          terminationMessagePath: /dev/app-log
          terminationMessagePolicy: FallbackToLogsOnError
`)
		values, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("strict convert failed: %v", err)
		}
		obj := decodeValues(t, values).Object
		if _, found, _ := unstructured.NestedMap(obj, "extraDeploy"); found {
			t.Fatalf("expected native conversion without extraDeploy, got:\n%s", values)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			Values:      values,
			Reference:   input,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("verify failed: %v", err)
		}
	})

	t.Run("inherited family replicas fallback and HPA omission", func(t *testing.T) {
		t.Parallel()

		base := []byte("deploymentsGeneral:\n  replicas: 2\n")
		webNoReplicas := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: default
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      labels:
        app.kubernetes.io/name: prototype
        app.kubernetes.io/instance: prototype
    spec:
      containers:
        - name: app
          image: nginx:1.27.5
`
		workerWithReplicas := `---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-worker
  namespace: default
spec:
  replicas: 5
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      labels:
        app.kubernetes.io/name: prototype
        app.kubernetes.io/instance: prototype
    spec:
      containers:
        - name: app
          image: nginx:1.27.5
`
		combined := []byte(webNoReplicas + workerWithReplicas)
		var diag bytes.Buffer
		values, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    combined,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Diagnostics: &diag,
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		obj := decodeValues(t, values).Object
		if _, found, _ := unstructured.NestedMap(obj, "deployments", "worker"); !found {
			t.Fatalf("expected worker to stay native, got:\n%s", values)
		}
		if _, found, _ := unstructured.NestedMap(obj, "extraDeploy", "deployment-prototype-web"); !found {
			t.Fatalf("expected web to fall back to extraDeploy, got:\n%s", values)
		}
		if !strings.Contains(diag.String(), "spec.replicas") {
			t.Fatalf("expected spec.replicas diagnostic, got %q", diag.String())
		}
		if _, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    combined,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		}); err == nil || !strings.Contains(err.Error(), "spec.replicas") {
			t.Fatalf("expected strict error mentioning spec.replicas, got %v", err)
		}

		withHPA := []byte(webNoReplicas + `---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: prototype-web
  namespace: default
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: prototype-web
  minReplicas: 1
  maxReplicas: 4
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: 80
`)
		hpaValues, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    withHPA,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("strict convert with HPA failed: %v", err)
		}
		if _, found, _ := unstructured.NestedMap(decodeValues(t, hpaValues).Object, "extraDeploy"); found {
			t.Fatalf("expected native conversion with HPA, got:\n%s", hpaValues)
		}
	})

	t.Run("inherited generic enableServiceLinks fallback and explicit override", func(t *testing.T) {
		t.Parallel()

		base := []byte("generic:\n  enableServiceLinks: false\n")
		omitted := []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: default
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: prototype
      app.kubernetes.io/instance: prototype
  template:
    metadata:
      labels:
        app.kubernetes.io/name: prototype
        app.kubernetes.io/instance: prototype
    spec:
      containers:
        - name: app
          image: nginx:1.27.5
`)
		var diag bytes.Buffer
		values, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    omitted,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Diagnostics: &diag,
		})
		if err != nil {
			t.Fatalf("convert failed: %v", err)
		}
		if _, found, _ := unstructured.NestedMap(decodeValues(t, values).Object, "extraDeploy", "deployment-prototype-web"); !found {
			t.Fatalf("expected extraDeploy fallback, got:\n%s", values)
		}
		if !strings.Contains(diag.String(), "enableServiceLinks") {
			t.Fatalf("expected enableServiceLinks diagnostic, got %q", diag.String())
		}
		if _, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    omitted,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		}); err == nil || !strings.Contains(err.Error(), "enableServiceLinks") {
			t.Fatalf("expected strict error mentioning enableServiceLinks, got %v", err)
		}

		explicit := bytes.Replace(omitted, []byte("      containers:"), []byte("      enableServiceLinks: true\n      containers:"), 1)
		if _, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    explicit,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		}); err != nil {
			t.Fatalf("strict convert with explicit enableServiceLinks failed: %v", err)
		}
	})
}

func decodeValues(t *testing.T, data []byte) *unstructured.Unstructured {
	t.Helper()
	jsonData, err := yaml.YAMLToJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(jsonData, &object); err != nil {
		t.Fatal(err)
	}
	return &unstructured.Unstructured{Object: object}
}

func TestConvertAdoptBasePass(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	loader := ocichart.DefaultLoader()
	baseline := readTestData(t, "baseline-deployment.yaml")

	t.Run("adopts base Deployment and extraDeploy CRD in strict mode while disabling extraneous Service", func(t *testing.T) {
		t.Parallel()

		base := []byte(`deployments:
  web:
    replicas: 3
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
services:
  extra:
    ports:
      - port: 80
        targetPort: 8080
extraDeploy:
  base-pm: |
    apiVersion: monitoring.coreos.com/v1
    kind: PodMonitor
    metadata:
      name: prototype-web
      namespace: {{ .Release.Namespace | quote }}
    spec:
      podMetricsEndpoints:
        - path: /metrics
          port: http
`)
		input := append(append([]byte{}, baseline...), []byte(`---
apiVersion: monitoring.coreos.com/v1
kind: PodMonitor
metadata:
  name: prototype-web
  namespace: default
spec:
  podMetricsEndpoints:
    - path: /metrics
      port: http
`)...)

		out, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("strict Convert failed: %v", err)
		}
		values := decodeValues(t, out).Object
		if _, hasExtra := values["extraDeploy"]; hasExtra {
			t.Fatalf("adopted CRD must not appear in overlay extraDeploy:\n%s", out)
		}
		if _, hasDeps := values["deployments"]; hasDeps {
			t.Fatalf("adopted Deployment must not appear in overlay:\n%s", out)
		}
		disabled, found, err := unstructured.NestedBool(values, "services", "extra", "disabled")
		if err != nil || !found || !disabled || len(values) != 1 {
			t.Fatalf("expected only services.extra.disabled=true in overlay, got:\n%s", out)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      out,
			Reference:   input,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})

	t.Run("adopts base Deployment while natively mapping new Service and ConfigMap", func(t *testing.T) {
		t.Parallel()

		base := []byte(`deployments:
  web:
    replicas: 3
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
  old:
    replicas: 1
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
`)
		input := append(append([]byte{}, baseline...), []byte(`---
apiVersion: v1
kind: Service
metadata:
  name: prototype-web
  namespace: default
spec:
  selector:
    app.kubernetes.io/name: prototype
    app.kubernetes.io/instance: prototype
  ports:
    - name: http
      port: 80
      targetPort: 8080
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prototype-cfg
  namespace: default
data:
  LOG_LEVEL: info
`)...)

		out, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("strict Convert failed: %v", err)
		}
		values := decodeValues(t, out).Object
		if _, hasExtra := values["extraDeploy"]; hasExtra {
			t.Fatalf("unexpected extraDeploy fallback:\n%s", out)
		}
		if _, hasWeb, _ := unstructured.NestedFieldNoCopy(values, "deployments", "web"); hasWeb {
			t.Fatalf("adopted deployments.web must not be emitted in overlay:\n%s", out)
		}
		if disabled, found, _ := unstructured.NestedBool(values, "deployments", "old", "disabled"); !found || !disabled {
			t.Fatalf("expected deployments.old.disabled=true:\n%s", out)
		}
		if _, found, _ := unstructured.NestedMap(values, "services", "web"); !found {
			t.Fatalf("expected native services.web:\n%s", out)
		}
		if _, found, _ := unstructured.NestedMap(values, "configMaps", "cfg"); !found {
			t.Fatalf("expected native configMaps.cfg:\n%s", out)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      out,
			Reference:   input,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})

	t.Run("adopts one base subchart route while disabling extraneous route", func(t *testing.T) {
		t.Parallel()

		base := []byte(`nuc-native-gateway:
  enabled: true
  httpRoutes:
    route-a:
      spec:
        hostnames:
          - a.example.com
    route-b:
      spec:
        hostnames:
          - b.example.com
`)
		input := []byte(`apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: route-a
  namespace: prod
spec:
  hostnames:
    - a.example.com
`)
		out, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("strict Convert failed: %v", err)
		}
		values := decodeValues(t, out).Object
		gw, found, err := unstructured.NestedMap(values, "nuc-native-gateway")
		if err != nil || !found || len(values) != 1 {
			t.Fatalf("expected only nuc-native-gateway in overlay:\n%s", out)
		}
		if _, hasEnabled := gw["enabled"]; hasEnabled {
			t.Fatalf("expected enabled omitted when subchart stays active:\n%s", out)
		}
		routes := gw["httpRoutes"].(map[string]any)
		if _, hasA := routes["route-a"]; hasA {
			t.Fatalf("expected adopted route-a omitted:\n%s", out)
		}
		if val, hasB := routes["route-b"]; !hasB || val != nil {
			t.Fatalf("expected only route-b: null:\n%s", out)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      out,
			Reference:   input,
			ReleaseName: testReleaseName,
			Namespace:   "prod",
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})

	t.Run("recovers via full lift when unprefixed remaining resource conflicts with adopted prefixed base Deployment", func(t *testing.T) {
		t.Parallel()

		base := []byte(`deployments:
  web:
    replicas: 3
    containers:
      app:
        image: nginx
        imageTag: "1.27.5"
`)
		// Deployment/prototype-web matches prefixed base, while Service/custom-svc
		// lacks the release prefix and triggers releasePrefix: "-".
		input := append(append([]byte{}, baseline...), []byte(`---
apiVersion: v1
kind: Service
metadata:
  name: custom-svc
  namespace: default
spec:
  selector:
    app.kubernetes.io/name: prototype
    app.kubernetes.io/instance: prototype
  ports:
    - name: http
      port: 80
      targetPort: 8080
`)...)

		out, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
			Strict:      true,
		})
		if err != nil {
			t.Fatalf("strict Convert failed: %v", err)
		}
		values := decodeValues(t, out).Object
		if values["releasePrefix"] != "-" {
			t.Fatalf("expected releasePrefix '-', got:\n%s", out)
		}
		if _, found, _ := unstructured.NestedMap(values, "services", "custom-svc"); !found {
			t.Fatalf("expected native services.custom-svc:\n%s", out)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      out,
			Reference:   input,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})

	t.Run("reconciled workload stays native including extraImagePullSecrets while sibling falls back on render mismatch", func(t *testing.T) {
		t.Parallel()

		base := []byte(`generic:
  extraVolumes: [{name: kerb, emptyDir: {}}]
  volumeMounts: [{name: kerb, mountPath: /etc/kerb}]
  extraImagePullSecrets: [{name: regcred}]
deploymentsGeneral:
  replicas: 2
  envFrom: [{configMapRef: {name: shared-tracing}}]
`)
		input := []byte(`apiVersion: apps/v1
kind: Deployment
metadata: {name: prototype-web, namespace: default}
spec:
  replicas: 2
  selector: {matchLabels: {app.kubernetes.io/name: prototype, app.kubernetes.io/instance: prototype}}
  template:
    metadata: {labels: {app.kubernetes.io/name: prototype, app.kubernetes.io/instance: prototype}}
    spec:
      imagePullSecrets: [{name: regcred}]
      volumes: [{name: kerb, emptyDir: {}}]
      containers:
        - name: app
          image: nginx:1.27.5
          env: [{name: SERVICE_ENV, value: web}]
          envFrom: [{configMapRef: {name: shared-tracing}}]
          volumeMounts: [{name: kerb, mountPath: /etc/kerb}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: prototype-broken, namespace: default}
spec:
  selector: {matchLabels: {app.kubernetes.io/name: prototype, app.kubernetes.io/instance: prototype}}
  template:
    metadata: {labels: {app.kubernetes.io/name: prototype, app.kubernetes.io/instance: prototype}}
    spec:
      containers: [{name: app, image: nginx:1.27.5}]
`)

		out, err := Convert(ctx, loader, ConvertOptions{
			Manifest:    input,
			ReleaseName: testReleaseName,
			BaseValues:  [][]byte{base},
		})
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		values := decodeValues(t, out).Object
		web, found, _ := unstructured.NestedMap(values, "deployments", "web")
		appC, appFound, _ := unstructured.NestedMap(values, "deployments", "web", "containers", "app")
		_, brokenFallback, _ := unstructured.NestedMap(values, "extraDeploy", "deployment-prototype-broken")
		if !found || !appFound || !brokenFallback {
			t.Fatalf("expected native web and fallback broken:\n%s", out)
		}
		if web["extraVolumes"] != nil || web["extraImagePullSecrets"] != nil || appC["envFrom"] != nil || appC["volumeMounts"] != nil {
			t.Fatalf("expected inherited lists reconciled out of deployments.web:\n%s", out)
		}
		if err := VerifyValues(ctx, loader, VerifyOptions{
			BaseValues:  [][]byte{base},
			Values:      out,
			Reference:   input,
			ReleaseName: testReleaseName,
		}); err != nil {
			t.Fatalf("VerifyValues failed: %v", err)
		}
	})
}
