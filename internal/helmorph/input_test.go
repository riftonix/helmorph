package helmorph

import (
	"strings"
	"testing"
)

func TestParseInputHelmGetAll(t *testing.T) {
	t.Parallel()

	dump := `NAME: prototype
LAST DEPLOYED: Wed Dec  9 12:00:00 2026
NAMESPACE: prod
STATUS: deployed
REVISION: 4
CHART: legacy-chart
VERSION: 1.2.3
USER-SUPPLIED VALUES:
image:
  tag: "1.2.3"

COMPUTED VALUES:
replicaCount: 2

HOOKS:
---
# Source: legacy/templates/migration-job.yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: prototype-migration
  annotations:
    helm.sh/hook: pre-upgrade
spec:
  template:
    spec:
      containers:
        - name: migrate
          image: busybox:1.36

MANIFEST:
---
# Source: legacy/templates/deployment.yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
  namespace: prod
spec:
  replicas: 2
---
# Source: legacy/templates/service.yaml
apiVersion: v1
kind: Service
metadata:
  name: prototype-web
  namespace: prod
spec:
  ports:
    - port: 80

NOTES:
Release prototype deployed!
Not valid YAML: [unclosed
`

	parsed, err := ParseInput([]byte(dump))
	if err != nil {
		t.Fatalf("ParseInput failed: %v", err)
	}
	if !parsed.IsHelmGetAll {
		t.Fatalf("expected IsHelmGetAll=true")
	}
	if parsed.ReleaseName != "prototype" {
		t.Fatalf("expected ReleaseName=prototype, got %q", parsed.ReleaseName)
	}
	if parsed.Namespace != "prod" {
		t.Fatalf("expected Namespace=prod, got %q", parsed.Namespace)
	}
	if len(parsed.Resources) != 3 {
		t.Fatalf("expected 3 resources (1 hook + 2 manifests), got %d", len(parsed.Resources))
	}
	if parsed.Resources[0].GetKind() != "Job" || parsed.Resources[0].GetName() != "prototype-migration" {
		t.Fatalf("unexpected first resource: %s/%s", parsed.Resources[0].GetKind(), parsed.Resources[0].GetName())
	}
	if parsed.Resources[1].GetKind() != "Deployment" || parsed.Resources[2].GetKind() != "Service" {
		t.Fatalf("unexpected manifest resources: %s, %s", parsed.Resources[1].GetKind(), parsed.Resources[2].GetKind())
	}
}

func TestParseInputHelmGetAllManifestOnlyAndBOM(t *testing.T) {
	t.Parallel()

	dump := "\xef\xbb\xbfNAME: demo\r\nSTATUS: deployed\r\nMANIFEST:\r\napiVersion: v1\r\nkind: ConfigMap\r\nmetadata:\r\n  name: demo-cfg\r\ndata:\r\n  note: |\r\n    NOTES:\r\n    still inside configmap\r\nNOTES:\r\nDone\r\n"
	parsed, err := ParseInput([]byte(dump))
	if err != nil {
		t.Fatalf("ParseInput failed: %v", err)
	}
	if !parsed.IsHelmGetAll || parsed.ReleaseName != "demo" || parsed.Namespace != "" {
		t.Fatalf("unexpected metadata: %+v", parsed)
	}
	if len(parsed.Resources) != 1 {
		t.Fatalf("expected 1 resource, got %d", len(parsed.Resources))
	}
	data, ok := parsed.Resources[0].Object["data"].(map[string]any)
	if !ok || !strings.Contains(data["note"].(string), "NOTES:") {
		t.Fatalf("expected indented NOTES: inside ConfigMap to be preserved, got %#v", parsed.Resources[0].Object)
	}
}

func TestParseInputPlainMultiDocumentYAML(t *testing.T) {
	t.Parallel()

	yamlInput := `---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: prototype-web
---
apiVersion: v1
kind: Service
metadata:
  name: prototype-web
`
	parsed, err := ParseInput([]byte(yamlInput))
	if err != nil {
		t.Fatalf("ParseInput failed: %v", err)
	}
	if parsed.IsHelmGetAll {
		t.Fatalf("expected IsHelmGetAll=false")
	}
	if len(parsed.Resources) != 2 {
		t.Fatalf("expected 2 resources, got %d", len(parsed.Resources))
	}
}

func TestParseInputErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: "contains no resources"},
		{name: "helm get all without resources", input: "NAME: empty\nHOOKS:\nMANIFEST:\nNOTES:\nhi\n", want: "contains no resources"},
		{name: "malformed yaml", input: "apiVersion: [unclosed\n", want: "decode YAML"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseInput([]byte(tc.input))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestResolveReleaseName(t *testing.T) {
	t.Parallel()

	t.Run("explicit overrides helm get all", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte("NAME: old\nMANIFEST:\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n"))
		if err != nil {
			t.Fatal(err)
		}
		name, inferred, err := ResolveReleaseName("new", parsed)
		if err != nil || name != "new" || inferred {
			t.Fatalf("got (%q, %v, %v), want (new, false, nil)", name, inferred, err)
		}
	})

	t.Run("from helm get all NAME header", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte("NAME: prototype\nMANIFEST:\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n"))
		if err != nil {
			t.Fatal(err)
		}
		name, inferred, err := ResolveReleaseName("", parsed)
		if err != nil || name != "prototype" || !inferred {
			t.Fatalf("got (%q, %v, %v), want (prototype, true, nil)", name, inferred, err)
		}
	})

	t.Run("annotation takes precedence over instance label", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg
  annotations:
    meta.helm.sh/release-name: from-annotation
  labels:
    app.kubernetes.io/instance: from-label
`))
		if err != nil {
			t.Fatal(err)
		}
		name, inferred, err := ResolveReleaseName("", parsed)
		if err != nil || name != "from-annotation" || !inferred {
			t.Fatalf("got (%q, %v, %v), want (from-annotation, true, nil)", name, inferred, err)
		}
	})

	t.Run("fallback to unambiguous app.kubernetes.io/instance label", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg1
  labels:
    app.kubernetes.io/instance: billing
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg2
`))
		if err != nil {
			t.Fatal(err)
		}
		name, inferred, err := ResolveReleaseName("", parsed)
		if err != nil || name != "billing" || !inferred {
			t.Fatalf("got (%q, %v, %v), want (billing, true, nil)", name, inferred, err)
		}
	})

	t.Run("conflicting release-name annotations fail", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg1
  annotations:
    meta.helm.sh/release-name: rel-a
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg2
  annotations:
    meta.helm.sh/release-name: rel-b
`))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ResolveReleaseName("", parsed); err == nil || !strings.Contains(err.Error(), "conflicting") {
			t.Fatalf("expected conflict error, got %v", err)
		}
	})

	t.Run("conflicting instance labels fail", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg1
  labels:
    app.kubernetes.io/instance: rel-a
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg2
  labels:
    app.kubernetes.io/instance: rel-b
`))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ResolveReleaseName("", parsed); err == nil || !strings.Contains(err.Error(), "conflicting") {
			t.Fatalf("expected conflict error, got %v", err)
		}
	})

	t.Run("missing metadata fails", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ResolveReleaseName("", parsed); err == nil || !strings.Contains(err.Error(), "--release-name") {
			t.Fatalf("expected missing release name error, got %v", err)
		}
	})
}

func TestResolveRenderNamespace(t *testing.T) {
	t.Parallel()

	t.Run("explicit overrides all", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte("NAME: p\nNAMESPACE: prod\nMANIFEST:\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n  namespace: dev\n"))
		if err != nil {
			t.Fatal(err)
		}
		ns, err := ResolveRenderNamespace("qa03", parsed)
		if err != nil || ns != "qa03" {
			t.Fatalf("got (%q, %v), want (qa03, nil)", ns, err)
		}
	})

	t.Run("helm get all NAMESPACE header", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte("NAME: p\nNAMESPACE: prod\nMANIFEST:\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n"))
		if err != nil {
			t.Fatal(err)
		}
		ns, err := ResolveRenderNamespace("", parsed)
		if err != nil || ns != "prod" {
			t.Fatalf("got (%q, %v), want (prod, nil)", ns, err)
		}
	})

	t.Run("release-namespace annotation beats resource namespace", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg1
  namespace: istio-system
  annotations:
    meta.helm.sh/release-namespace: prod
`))
		if err != nil {
			t.Fatal(err)
		}
		ns, err := ResolveRenderNamespace("", parsed)
		if err != nil || ns != "prod" {
			t.Fatalf("got (%q, %v), want (prod, nil)", ns, err)
		}
	})

	t.Run("unambiguous resource metadata.namespace", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg1
  namespace: staging
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg2
`))
		if err != nil {
			t.Fatal(err)
		}
		ns, err := ResolveRenderNamespace("", parsed)
		if err != nil || ns != "staging" {
			t.Fatalf("got (%q, %v), want (staging, nil)", ns, err)
		}
	})

	t.Run("defaults to default when absent or ambiguous", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte(`apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg1
  namespace: ns-a
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg2
  namespace: ns-b
`))
		if err != nil {
			t.Fatal(err)
		}
		ns, err := ResolveRenderNamespace("", parsed)
		if err != nil || ns != "default" {
			t.Fatalf("got (%q, %v), want (default, nil)", ns, err)
		}
	})

	t.Run("rejects non-string metadata.namespace", func(t *testing.T) {
		t.Parallel()
		parsed, err := ParseInput([]byte("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n  namespace: 123\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveRenderNamespace("", parsed); err == nil || !strings.Contains(err.Error(), "must be a string") {
			t.Fatalf("expected non-string namespace error, got %v", err)
		}
	})
}
