package convert

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"helm.sh/helm/v3/pkg/registry"
)

const testChartConfig = `{"name":"nxs-universal-chart","version":"3.2.5"}`

func TestParseChartSource(t *testing.T) {
	valid := map[string]string{
		"":                            "oci://registry.nixys.ru/nuc/nxs-universal-chart:3.2.5",
		defaultChartSource:            defaultChartSource + ":3.2.5",
		defaultChartSource + ":3.2.5": defaultChartSource + ":3.2.5",
		"oci://registry.example.com:5000/charts/appchart":  "oci://registry.example.com:5000/charts/appchart:3.2.5",
		"oci://registry.example.com/charts/appchart:3.2.5": "oci://registry.example.com/charts/appchart:3.2.5",
	}
	for input, expected := range valid {
		actual, err := ParseChartSource(input)
		if err != nil {
			t.Errorf("ParseChartSource(%q): %v", input, err)
		} else if actual != expected {
			t.Errorf("ParseChartSource(%q) = %q, want %q", input, actual, expected)
		}
	}
	invalid := []string{
		" ", "chart.tgz", "https://registry.example.com/charts/appchart",
		"oci://", "oci://registry.example.com", "oci://registry.example.com/app:3.2.0",
		"oci://user:password@registry.example.com/app", "oci://registry.example.com/app@sha256:abc",
		"oci://registry.example.com/app?version=3.2.5", "oci://registry.example.com/app#tag",
		"oci://registry.example.com/app:3.2.5 ",
	}
	for _, input := range invalid {
		if _, err := ParseChartSource(input); err == nil {
			t.Errorf("ParseChartSource(%q) unexpectedly succeeded", input)
		}
	}
}

func TestLoadChartFetchesAnonymousAndCachesBySource(t *testing.T) {
	registryServer := newTestChartRegistry(t)
	server := httptest.NewTLSServer(registryServer)
	registryServer.tokenURL = server.URL + "/token"
	t.Cleanup(server.Close)
	restore := useTestChartCache(t)
	t.Cleanup(restore)
	originalVerify := verifyChartChecksum
	verifyChartChecksum = func(archive []byte, reference string) error {
		actual := fmt.Sprintf("%x", sha256.Sum256(archive))
		expected := fmt.Sprintf("%x", sha256.Sum256(minimalChartArchive(t)))
		if actual != expected {
			return fmt.Errorf("test chart integrity check failed for %q", reference)
		}
		return nil
	}
	t.Cleanup(func() { verifyChartChecksum = originalVerify })
	pullChart = func(reference string) ([]byte, error) {
		httpClient := server.Client()
		httpClient.Timeout = 0
		return pullChartWithClient(reference, httpClient)
	}

	source := "oci://" + strings.TrimPrefix(server.URL, "https://") + "/charts/nxs-universal-chart"
	loaded, err := LoadChart(source)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}
	if loaded.Metadata.Name != supportedChartName || loaded.Metadata.Version != supportedChartVersion {
		t.Fatalf("unexpected chart metadata: %#v", loaded.Metadata)
	}
	if calls := registryServer.pulls.Load(); calls != 1 {
		t.Fatalf("expected one fetch, got %d", calls)
	}
	registryServer.authorizationsMu.Lock()
	authorizations := append([]string(nil), registryServer.authorizations...)
	registryServer.authorizationsMu.Unlock()
	if registryServer.tokenRequests.Load() == 0 {
		t.Fatal("anonymous bearer challenge did not request a token")
	}
	for _, authorization := range authorizations {
		if !strings.HasPrefix(authorization, "Bearer ") {
			t.Fatalf("registry received non-bearer authorization: %q", authorization)
		}
	}
	entries, err := os.ReadDir(chartCacheDir())
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one cached archive, got %d, err %v", len(entries), err)
	}

	if _, err := LoadChart(source + ":3.2.5"); err != nil {
		t.Fatalf("load explicitly tagged source: %v", err)
	}
	if calls := registryServer.pulls.Load(); calls != 1 {
		t.Fatalf("tagged source fetched a second time, calls %d", calls)
	}
	registryServer.closed = true
	if _, err := LoadChart(source); err != nil {
		t.Fatalf("warm cache should work without the registry: %v", err)
	}
	otherSource := strings.Replace(source, "/charts/", "/mirror/", 1)
	if _, err := LoadChart(otherSource); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("another source must not use the first source's cache: %v", err)
	}
	entries, err = os.ReadDir(chartCacheDir())
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected cached entries after failed fetch: %d, err %v", len(entries), err)
	}
}

func TestLoadChartRecoversFromInvalidCache(t *testing.T) {
	for _, test := range []struct {
		name    string
		invalid func([]byte) []byte
	}{
		{name: "corrupt", invalid: func([]byte) []byte { return []byte("broken") }},
		{name: "incomplete", invalid: func(archive []byte) []byte { return archive[:len(archive)/2] }},
	} {
		t.Run(test.name, func(t *testing.T) {
			restore := useTestChartCache(t)
			t.Cleanup(restore)
			originalVerify := verifyChartChecksum
			verifyChartChecksum = func([]byte, string) error { return nil }
			t.Cleanup(func() { verifyChartChecksum = originalVerify })
			calls := 0
			pullChart = func(string) ([]byte, error) {
				calls++
				return minimalChartArchive(t), nil
			}
			source, err := parseChartSource("")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(chartCacheDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(chartCacheDir(), source.cacheKey()+".tgz")
			if err := os.WriteFile(path, test.invalid(minimalChartArchive(t)), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadChart(""); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("expected one replacement download, got %d", calls)
			}
			if _, err := LoadChart(""); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("valid replacement was not cached, calls %d", calls)
			}
		})
	}
}

func TestLoadChartRejectsUnexpectedArchive(t *testing.T) {
	restore := useTestChartCache(t)
	t.Cleanup(restore)
	pullChart = func(string) ([]byte, error) { return []byte("unexpected"), nil }
	if _, err := LoadChart(""); err == nil || !strings.Contains(err.Error(), "chart integrity check failed") {
		t.Fatalf("expected an integrity error, got %v", err)
	}
	entries, err := os.ReadDir(chartCacheDir())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("unexpected cache entries: %d", len(entries))
	}
}

func TestLoadChartPullFailure(t *testing.T) {
	restore := useTestChartCache(t)
	t.Cleanup(restore)
	expected := errors.New("anonymous access denied")
	pullChart = func(string) ([]byte, error) { return nil, expected }
	if _, err := LoadChart(""); !errors.Is(err, expected) {
		t.Fatalf("expected retrieval error, got %v", err)
	}
}

func useTestChartCache(t *testing.T) func() {
	t.Helper()
	originalCacheDir := chartCacheDir
	originalPull := pullChart
	directory := filepath.Join(t.TempDir(), "charts")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	chartCacheDir = func() string { return directory }
	return func() {
		chartCacheDir = originalCacheDir
		pullChart = originalPull
	}
}

type testRegistry struct {
	handler          http.Handler
	tokenURL         string
	pulls            atomic.Int32
	tokenRequests    atomic.Int32
	authorizationsMu sync.Mutex
	authorizations   []string
	closed           bool
}

var errTestRegistryClosed = errors.New("test registry is unavailable")

func newTestChartRegistry(t *testing.T) *testRegistry {
	t.Helper()
	registryServer := &testRegistry{}
	archive := minimalChartArchive(t)
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(archive))
	configDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(testChartConfig)))
	manifest := fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"%s","digest":"%s","size":%d},"layers":[{"mediaType":"%s","digest":"%s","size":%d}]}`,
		registry.ConfigMediaType, configDigest, len(testChartConfig), registry.ChartLayerMediaType, digest, len(archive))
	registryServer.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if registryServer.closed {
			http.Error(w, errTestRegistryClosed.Error(), http.StatusServiceUnavailable)
			return
		}
		authorization := r.Header.Get("Authorization")
		if authorization != "" {
			registryServer.authorizationsMu.Lock()
			registryServer.authorizations = append(registryServer.authorizations, authorization)
			registryServer.authorizationsMu.Unlock()
		}
		if r.URL.Path == "/token" {
			registryServer.tokenRequests.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"anonymous-token"}`))
			return
		}
		if authorization != "Bearer anonymous-token" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm=%q,service="test-registry",scope="repository:charts/nxs-universal-chart:pull"`, registryServer.tokenURL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/manifests/3.2.5"):
			registryServer.pulls.Add(1)
			w.Header().Set("Content-Type", ocispec.MediaTypeImageManifest)
			_, _ = w.Write([]byte(manifest))
		case r.URL.Path == "/v2/charts/nxs-universal-chart/blobs/"+digest:
			_, _ = w.Write(archive)
		case r.URL.Path == "/v2/charts/nxs-universal-chart/blobs/"+configDigest:
			_, _ = w.Write([]byte(testChartConfig))
		default:
			http.NotFound(w, r)
		}
	})
	return registryServer
}

func (r *testRegistry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.handler.ServeHTTP(w, req)
}

func minimalChartArchive(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	gzipWriter := gzip.NewWriter(&output)
	tarWriter := tar.NewWriter(gzipWriter)
	content := []byte("apiVersion: v2\nname: nxs-universal-chart\nversion: 3.2.5\n")
	if err := tarWriter.WriteHeader(&tar.Header{Name: "nxs-universal-chart/Chart.yaml", Mode: 0o600, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}
