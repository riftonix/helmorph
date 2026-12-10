package helmorph

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestReadSingleDeploymentRejectsUnsupportedInput(t *testing.T) {
	t.Parallel()

	service := []byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n")
	tests := []struct {
		name     string
		manifest []byte
		contains string
	}{
		{name: "different kind", manifest: service, contains: "expected apps/v1 Deployment"},
		{name: "multiple resources", manifest: append(readTestData(t, "baseline-deployment.yaml"), append([]byte("---\n"), service...)...), contains: "exactly one resource"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := ReadSingleDeployment(test.manifest)
			if err == nil || !strings.Contains(err.Error(), test.contains) {
				t.Fatalf("expected error containing %q, got %v", test.contains, err)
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
			}); err == nil {
				t.Fatalf("expected Convert to reject %s", test.name)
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
	})
	if err == nil || !strings.Contains(err.Error(), "spec.selector.matchLabels.app.kubernetes.io/name") {
		t.Fatalf("expected selector field path, got %v", err)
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
		t.Fatalf("renderMap against NXS 3.2.5 failed: %v\noverlay: %#v", err, mapped.Overlay)
	}
	rendered, err := manifest.Decode(renderedYAML)
	if err != nil {
		t.Fatalf("decode rendered YAML: %v", err)
	}

	report := manifest.VerifySet(resources, rendered, "prod")
	if !report.OK() {
		t.Fatalf("round-trip NXS 3.2.5 render mismatch: %v", report.Err())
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

	t.Run("rejects unprefixed deployment without base releasePrefix", func(t *testing.T) {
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
		})
		if err == nil || !strings.Contains(err.Error(), `does not match effective NXS naming prefix "prototype-"`) {
			t.Fatalf("expected naming mismatch error, got %v", err)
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
