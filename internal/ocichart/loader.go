package ocichart

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/renameio/v2"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	helmregistry "helm.sh/helm/v4/pkg/registry"
	"oras.land/oras-go/v2/registry"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/retry"
)

const (
	DefaultChartSource    = "oci://registry.nixys.ru/nuc/nxs-universal-chart"
	SupportedChartName    = "nxs-universal-chart"
	SupportedChartVersion = "3.2.5"
	SupportedChartSHA256  = "c0ea105705902ee1e059cbc0dcb6144096928bf436412d401b8c23a883f8e3d5"
)

var (
	// ErrInvalidSource indicates a malformed or unsupported OCI chart source.
	ErrInvalidSource = errors.New("invalid chart source")
	// ErrChartIntegrity indicates a failed checksum or archive integrity check.
	ErrChartIntegrity = errors.New("chart integrity check failed")

	cacheLocks sync.Map // map[string]*sync.Mutex keyed by normalized cachePath
)

// Source represents a validated OCI chart reference pinned to SupportedChartVersion.
type Source struct {
	ref registry.Reference
}

// ParseSource validates an OCI repository reference and pins SupportedChartVersion when omitted.
// An empty raw string selects DefaultChartSource.
func ParseSource(raw string) (Source, error) {
	if raw == "" {
		raw = DefaultChartSource
	}
	if strings.TrimSpace(raw) != raw {
		return Source{}, fmt.Errorf("%w: chart source must not have surrounding whitespace", ErrInvalidSource)
	}
	rest, ok := strings.CutPrefix(raw, "oci://")
	if !ok || rest == "" {
		return Source{}, fmt.Errorf("%w: %q must be an OCI repository reference, for example %s", ErrInvalidSource, raw, DefaultChartSource)
	}
	if strings.Contains(rest, "@") {
		return Source{}, fmt.Errorf("%w: chart source must not contain credentials or digests", ErrInvalidSource)
	}
	if strings.ContainsAny(rest, "?#") || strings.Contains(rest, "/:") {
		return Source{}, fmt.Errorf("%w: %q is not a valid OCI repository reference", ErrInvalidSource, raw)
	}
	ref, err := registry.ParseReference(rest)
	if err != nil || ref.Registry == "" || ref.Repository == "" {
		return Source{}, fmt.Errorf("%w: %q is not a valid OCI repository reference", ErrInvalidSource, raw)
	}
	if ref.Reference == "" {
		ref.Reference = SupportedChartVersion
	} else if ref.Reference != SupportedChartVersion {
		return Source{}, fmt.Errorf("%w: unsupported chart version %q, expected %q", ErrInvalidSource, ref.Reference, SupportedChartVersion)
	}
	return Source{ref: ref}, nil
}

// UnmarshalText decodes an explicit CLI flag value, rejecting empty strings.
func (s *Source) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		return fmt.Errorf("%w: chart source must not be empty", ErrInvalidSource)
	}
	parsed, err := ParseSource(string(text))
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

// Reference returns the resolved registry/repository:tag reference without the oci:// scheme.
func (s Source) Reference() string {
	if s.ref == (registry.Reference{}) {
		def, _ := ParseSource("")
		return def.ref.String()
	}
	return s.ref.String()
}

// String returns the full oci:// reference string.
func (s Source) String() string { return "oci://" + s.Reference() }

// CacheKey returns the deterministic cache key for this resolved OCI reference.
func (s Source) CacheKey() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.Reference())))
}

// Loader resolves, verifies, and caches OCI chart archives.
type Loader struct {
	CacheDir       string
	HTTPClient     *http.Client
	VerifyChecksum func(archive []byte, reference string) error
}

// DefaultLoader returns a Loader configured with the per-user cache directory and default HTTP client.
func DefaultLoader() *Loader {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = filepath.Join(os.TempDir(), "helmorph-cache")
	} else {
		dir = filepath.Join(dir, "helmorph", "charts")
	}
	return &Loader{
		CacheDir:       dir,
		HTTPClient:     defaultHTTPClient(),
		VerifyChecksum: VerifyChecksum,
	}
}

func defaultHTTPClient() *http.Client {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.DialContext = (&net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{
		Transport: retry.NewTransport(transport),
		Timeout:   90 * time.Second,
	}
}

// VerifyChecksum checks that archive matches SupportedChartSHA256.
func VerifyChecksum(archive []byte, reference string) error {
	if actual := fmt.Sprintf("%x", sha256.Sum256(archive)); actual != SupportedChartSHA256 {
		return fmt.Errorf("%w for %q: got SHA-256 %s", ErrChartIntegrity, reference, actual)
	}
	return nil
}

// Load resolves the pinned chart through the persistent cache, pulling anonymously on miss.
func (l *Loader) Load(ctx context.Context, source Source) (*chart.Chart, error) {
	if l == nil {
		l = DefaultLoader()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ref := source.Reference()
	cacheDir := l.CacheDir
	if cacheDir == "" {
		cacheDir = DefaultLoader().CacheDir
	}
	cachePath := filepath.Join(cacheDir, source.CacheKey()+".tgz")
	if loaded, ok, err := l.loadCached(cachePath, ref); err != nil {
		return nil, err
	} else if ok {
		return loaded, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("retrieve chart from %q: %w", ref, err)
	}

	lockKey := normalizeLockKey(cachePath)
	mu := cacheMutexFor(lockKey)
	mu.Lock()
	defer mu.Unlock()

	if loaded, ok, err := l.loadCached(cachePath, ref); err != nil {
		return nil, err
	} else if ok {
		return loaded, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("retrieve chart from %q: %w", ref, err)
	}

	unlockFile, err := acquireFileLock(lockKey)
	if err != nil {
		return nil, fmt.Errorf("cache chart from %q: %w", ref, err)
	}
	defer unlockFile()

	if loaded, ok, err := l.loadCached(cachePath, ref); err != nil {
		return nil, err
	} else if ok {
		return loaded, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("retrieve chart from %q: %w", ref, err)
	}

	archive, err := l.pull(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("retrieve chart from %q: %w", ref, err)
	}
	loaded, err := l.validate(archive, ref)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, fmt.Errorf("cache chart from %q: create cache directory: %w", ref, err)
	}
	if err := renameio.WriteFile(cachePath, archive, 0o600); err != nil {
		return nil, fmt.Errorf("cache chart from %q: %w", ref, err)
	}
	return loaded, nil
}

func (l *Loader) loadCached(cachePath, ref string) (*chart.Chart, bool, error) {
	archive, err := os.ReadFile(cachePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	loaded, validateErr := l.validate(archive, ref)
	if validateErr == nil {
		return loaded, true, nil
	}
	if isChartIntegrityError(validateErr) {
		return nil, false, nil
	}
	return nil, false, validateErr
}

func normalizeLockKey(cachePath string) string {
	if abs, err := filepath.Abs(cachePath); err == nil {
		return abs
	}
	return filepath.Clean(cachePath)
}

func cacheMutexFor(key string) *sync.Mutex {
	muAny, _ := cacheLocks.LoadOrStore(key, &sync.Mutex{})
	return muAny.(*sync.Mutex)
}

func (l *Loader) validate(archive []byte, reference string) (*chart.Chart, error) {
	verify := l.VerifyChecksum
	if verify == nil {
		verify = VerifyChecksum
	}
	if err := verify(archive, reference); err != nil {
		return nil, err
	}
	loaded, err := loader.LoadArchive(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("load chart %q: %w: %w", reference, ErrChartIntegrity, err)
	}
	if loaded.Metadata == nil {
		return nil, fmt.Errorf("chart %q has no metadata", reference)
	}
	if loaded.Metadata.Name != SupportedChartName {
		return nil, fmt.Errorf("unsupported chart name %q, expected %q", loaded.Metadata.Name, SupportedChartName)
	}
	if loaded.Metadata.Version != SupportedChartVersion {
		return nil, fmt.Errorf("unsupported chart version %q, expected %q", loaded.Metadata.Version, SupportedChartVersion)
	}
	return loaded, nil
}

func (l *Loader) pull(ctx context.Context, reference string) ([]byte, error) {
	baseClient := l.HTTPClient
	if baseClient == nil {
		baseClient = DefaultLoader().HTTPClient
	}
	httpClient := *baseClient
	httpClient.Transport = contextRoundTripper{ctx: ctx, base: baseClient.Transport}

	authorizer := auth.Client{
		Client:     &httpClient,
		Credential: func(context.Context, string) (auth.Credential, error) { return auth.EmptyCredential, nil },
	}
	client, err := helmregistry.NewClient(helmregistry.ClientOptAuthorizer(authorizer), helmregistry.ClientOptHTTPClient(&httpClient))
	if err != nil {
		return nil, fmt.Errorf("initialize anonymous OCI client: %w", err)
	}
	result, err := client.Pull(reference)
	if err != nil {
		return nil, err
	}
	if result.Chart == nil || len(result.Chart.Data) == 0 {
		return nil, errors.New("registry returned no chart archive")
	}
	return result.Chart.Data, nil
}

type contextRoundTripper struct {
	ctx  context.Context
	base http.RoundTripper
}

func (t contextRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req.WithContext(t.ctx))
}

func isChartIntegrityError(err error) bool {
	return errors.Is(err, ErrChartIntegrity) || errors.Is(err, gzip.ErrHeader) || errors.Is(err, io.ErrUnexpectedEOF)
}
