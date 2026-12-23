package ocichart

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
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
	helmregistry "helm.sh/helm/v4/pkg/registry"
)

var testChartConfig = fmt.Sprintf(`{"name":%q,"version":%q}`, SupportedChartName, SupportedChartVersion)

func TestParseSource(t *testing.T) {
	t.Parallel()

	tag := ":" + SupportedChartVersion
	valid := map[string]string{
		"":                                 DefaultChartSource + tag,
		DefaultChartSource:                 DefaultChartSource + tag,
		DefaultChartSource + tag:           DefaultChartSource + tag,
		"oci://registry.example.com:5000/charts/appchart": "oci://registry.example.com:5000/charts/appchart" + tag,
		"oci://registry.example.com/charts/appchart" + tag: "oci://registry.example.com/charts/appchart" + tag,
	}
	for input, expected := range valid {
		actual, err := ParseSource(input)
		if err != nil {
			t.Errorf("ParseSource(%q): %v", input, err)
		} else if actual.String() != expected {
			t.Errorf("ParseSource(%q) = %q, want %q", input, actual.String(), expected)
		}
	}

	invalid := []string{
		" ", "chart.tgz", "https://registry.example.com/charts/appchart",
		"oci://", "oci://registry.example.com", "oci://registry.example.com/app:3.2.0", "oci://registry.example.com/app:3.2.5",
		"oci://user:password@registry.example.com/app", "oci://registry.example.com/app@sha256:abc",
		"oci://registry.example.com/app?version=" + SupportedChartVersion, "oci://registry.example.com/app#tag",
		"oci://registry.example.com/app" + tag + " ", "oci://registry.example.com/app/:",
	}
	for _, input := range invalid {
		if _, err := ParseSource(input); !errors.Is(err, ErrInvalidSource) {
			t.Errorf("ParseSource(%q) = %v, want ErrInvalidSource", input, err)
		}
	}

	var decoded Source
	if err := decoded.UnmarshalText([]byte("")); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("UnmarshalText empty = %v, want ErrInvalidSource", err)
	}
	if err := decoded.UnmarshalText([]byte("oci://registry.example.com/charts/appchart")); err != nil {
		t.Fatalf("UnmarshalText valid: %v", err)
	}
	if decoded.String() != "oci://registry.example.com/charts/appchart"+tag {
		t.Fatalf("UnmarshalText = %q", decoded.String())
	}
}

func TestLoadFetchesAnonymousAndCachesBySource(t *testing.T) {
	t.Parallel()

	registryServer := newTestChartRegistry(t)
	server := httptest.NewTLSServer(registryServer)
	registryServer.tokenURL = server.URL + "/token"
	t.Cleanup(server.Close)

	archive := minimalChartArchive(t)
	expectedDigest := fmt.Sprintf("%x", sha256.Sum256(archive))
	cacheDir := filepath.Join(t.TempDir(), "charts")
	loader := &Loader{
		CacheDir:   cacheDir,
		HTTPClient: server.Client(),
		VerifyChecksum: func(data []byte, reference string) error {
			if fmt.Sprintf("%x", sha256.Sum256(data)) != expectedDigest {
				return fmt.Errorf("%w for %q", ErrChartIntegrity, reference)
			}
			return nil
		},
	}

	rawSource := "oci://" + strings.TrimPrefix(server.URL, "https://") + "/charts/nxs-universal-chart"
	source, err := ParseSource(rawSource)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	loaded, err := loader.Load(ctx, source)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}
	if loaded.Metadata.Name != SupportedChartName || loaded.Metadata.Version != SupportedChartVersion {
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
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one cached archive, got %d, err %v", len(entries), err)
	}

	taggedSource, err := ParseSource(rawSource + ":" + SupportedChartVersion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loader.Load(ctx, taggedSource); err != nil {
		t.Fatalf("load explicitly tagged source: %v", err)
	}
	if calls := registryServer.pulls.Load(); calls != 1 {
		t.Fatalf("tagged source fetched a second time, calls %d", calls)
	}

	registryServer.closed.Store(true)
	if _, err := loader.Load(ctx, source); err != nil {
		t.Fatalf("warm cache should work without the registry: %v", err)
	}

	otherSource, err := ParseSource(strings.Replace(rawSource, "/charts/", "/mirror/", 1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loader.Load(ctx, otherSource); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("another source must not use the first source's cache: %v", err)
	}
	entries, err = os.ReadDir(cacheDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected cached entries after failed fetch: %d, err %v", len(entries), err)
	}
}

func TestLoadRecoversFromInvalidCache(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		invalid func([]byte) []byte
	}{
		{name: "corrupt", invalid: func([]byte) []byte { return []byte("broken") }},
		{name: "incomplete", invalid: func(archive []byte) []byte { return archive[:len(archive)/2] }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			registryServer := newTestChartRegistry(t)
			server := httptest.NewTLSServer(registryServer)
			registryServer.tokenURL = server.URL + "/token"
			t.Cleanup(server.Close)

			cacheDir := filepath.Join(t.TempDir(), "charts")
			if err := os.MkdirAll(cacheDir, 0o755); err != nil {
				t.Fatal(err)
			}
			rawSource := "oci://" + strings.TrimPrefix(server.URL, "https://") + "/charts/nxs-universal-chart"
			source, err := ParseSource(rawSource)
			if err != nil {
				t.Fatal(err)
			}
			archive := minimalChartArchive(t)
			expectedDigest := fmt.Sprintf("%x", sha256.Sum256(archive))
			path := filepath.Join(cacheDir, source.CacheKey()+".tgz")
			if err := os.WriteFile(path, test.invalid(archive), 0o600); err != nil {
				t.Fatal(err)
			}

			loader := &Loader{
				CacheDir:   cacheDir,
				HTTPClient: server.Client(),
				VerifyChecksum: func(data []byte, reference string) error {
					if fmt.Sprintf("%x", sha256.Sum256(data)) != expectedDigest {
						return fmt.Errorf("%w for %q", ErrChartIntegrity, reference)
					}
					return nil
				},
			}

			ctx := context.Background()
			if _, err := loader.Load(ctx, source); err != nil {
				t.Fatal(err)
			}
			if calls := registryServer.pulls.Load(); calls != 1 {
				t.Fatalf("expected one replacement download, got %d", calls)
			}
			if _, err := loader.Load(ctx, source); err != nil {
				t.Fatal(err)
			}
			if calls := registryServer.pulls.Load(); calls != 1 {
				t.Fatalf("valid replacement was not cached, calls %d", calls)
			}
		})
	}
}

func TestLoadRejectsUnexpectedArchive(t *testing.T) {
	t.Parallel()

	registryServer := newTestChartRegistry(t)
	server := httptest.NewTLSServer(registryServer)
	registryServer.tokenURL = server.URL + "/token"
	t.Cleanup(server.Close)

	cacheDir := filepath.Join(t.TempDir(), "charts")
	loader := &Loader{
		CacheDir:   cacheDir,
		HTTPClient: server.Client(),
	}
	source, err := ParseSource("oci://" + strings.TrimPrefix(server.URL, "https://") + "/charts/nxs-universal-chart")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loader.Load(context.Background(), source); !errors.Is(err, ErrChartIntegrity) {
		t.Fatalf("expected ErrChartIntegrity, got %v", err)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("unexpected cache entries: %d", len(entries))
	}

	wrongVersion := minimalChartArchiveWith(t, SupportedChartName, "3.2.5")
	if _, err := (&Loader{VerifyChecksum: func([]byte, string) error { return nil }}).validate(wrongVersion, source.Reference()); err == nil || !strings.Contains(err.Error(), "unsupported chart version") {
		t.Fatalf("expected version metadata error, got %v", err)
	}
}

func TestLoadPullFailureAndCancellation(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusUnauthorized)
	}))
	server.Close()

	loader := &Loader{
		CacheDir:   filepath.Join(t.TempDir(), "charts"),
		HTTPClient: server.Client(),
	}
	source, err := ParseSource("oci://" + strings.TrimPrefix(server.URL, "https://") + "/charts/nxs-universal-chart")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loader.Load(context.Background(), source); err == nil || !strings.Contains(err.Error(), "retrieve chart") {
		t.Fatalf("expected retrieval error, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := loader.Load(ctx, source); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestLoadDeduplicatesConcurrentFetches(t *testing.T) {
	t.Parallel()

	registryServer := newTestChartRegistry(t)
	server := httptest.NewTLSServer(registryServer)
	registryServer.tokenURL = server.URL + "/token"
	t.Cleanup(server.Close)

	archive := minimalChartArchive(t)
	expectedDigest := fmt.Sprintf("%x", sha256.Sum256(archive))
	verify := func(data []byte, reference string) error {
		if fmt.Sprintf("%x", sha256.Sum256(data)) != expectedDigest {
			return fmt.Errorf("%w for %q", ErrChartIntegrity, reference)
		}
		return nil
	}

	cacheDir := filepath.Join(t.TempDir(), "charts")
	source, err := ParseSource("oci://" + strings.TrimPrefix(server.URL, "https://") + "/charts/nxs-universal-chart")
	if err != nil {
		t.Fatal(err)
	}

	const workers = 12
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// Use a distinct *Loader per caller, matching ocichart.DefaultLoader().
			loader := &Loader{
				CacheDir:       cacheDir,
				HTTPClient:     server.Client(),
				VerifyChecksum: verify,
			}
			loaded, loadErr := loader.Load(context.Background(), source)
			if loadErr != nil {
				errs <- loadErr
				return
			}
			if loaded.Metadata.Name != SupportedChartName || loaded.Metadata.Version != SupportedChartVersion {
				errs <- fmt.Errorf("unexpected chart metadata: %#v", loaded.Metadata)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	for loadErr := range errs {
		t.Fatalf("concurrent Load failed: %v", loadErr)
	}
	if calls := registryServer.pulls.Load(); calls != 1 {
		t.Fatalf("expected exactly 1 registry pull across %d concurrent callers, got %d", workers, calls)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one cached archive in cacheDir, got %d, err %v", len(entries), err)
	}
}

type testRegistry struct {
	handler          http.Handler
	tokenURL         string
	pulls            atomic.Int32
	tokenRequests    atomic.Int32
	authorizationsMu sync.Mutex
	authorizations   []string
	closed           atomic.Bool
}

var errTestRegistryClosed = errors.New("test registry is unavailable")

func newTestChartRegistry(t *testing.T) *testRegistry {
	t.Helper()
	registryServer := &testRegistry{}
	archive := minimalChartArchive(t)
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(archive))
	configDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(testChartConfig)))
	manifest := fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"%s","digest":"%s","size":%d},"layers":[{"mediaType":"%s","digest":"%s","size":%d}]}`,
		helmregistry.ConfigMediaType, configDigest, len(testChartConfig), helmregistry.ChartLayerMediaType, digest, len(archive))
	registryServer.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if registryServer.closed.Load() {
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
		case strings.HasSuffix(r.URL.Path, "/manifests/"+SupportedChartVersion):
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
	return minimalChartArchiveWith(t, SupportedChartName, SupportedChartVersion)
}

func minimalChartArchiveWith(t *testing.T, name, version string) []byte {
	t.Helper()
	var output bytes.Buffer
	gzipWriter := gzip.NewWriter(&output)
	tarWriter := tar.NewWriter(gzipWriter)
	content := []byte(fmt.Sprintf("apiVersion: v2\nname: %s\nversion: %s\n", name, version))
	if err := tarWriter.WriteHeader(&tar.Header{Name: name + "/Chart.yaml", Mode: 0o600, Size: int64(len(content))}); err != nil {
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
