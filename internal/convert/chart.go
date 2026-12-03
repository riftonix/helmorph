package convert

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/registry"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/retry"
)

var errChartIntegrity = errors.New("chart integrity check failed")

const (
	defaultChartSource    = "oci://registry.nixys.ru/nuc/nxs-universal-chart"
	supportedChartName    = "nxs-universal-chart"
	supportedChartVersion = "3.2.5"
	supportedChartSHA256  = "c0ea105705902ee1e059cbc0dcb6144096928bf436412d401b8c23a883f8e3d5"
)

var (
	chartCacheDir       = defaultChartCacheDir
	pullChart           = pullChartArchive
	verifyChartChecksum = verifyChartChecksumWithDigest
)

type chartSource struct {
	host string
	path string
	tag  string
}

func (source chartSource) reference() string {
	return fmt.Sprintf("%s/%s:%s", source.host, source.path, source.tag)
}

func (source chartSource) cacheKey() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(source.reference())))
}

// ParseChartSource validates an OCI source and adds the supported version tag when omitted.
func ParseChartSource(raw string) (string, error) {
	source, err := parseChartSource(raw)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("oci://%s", source.reference()), nil
}

func parseChartSource(raw string) (chartSource, error) {
	if raw == "" {
		raw = defaultChartSource
	}
	if strings.TrimSpace(raw) != raw {
		return chartSource{}, fmt.Errorf("chart source must not have surrounding whitespace")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "oci" || parsed.Host == "" || parsed.Opaque != "" {
		return chartSource{}, fmt.Errorf("chart source %q must be an OCI repository reference, for example %s", raw, defaultChartSource)
	}
	if parsed.User != nil || strings.Contains(raw, "@") {
		return chartSource{}, fmt.Errorf("chart source must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || strings.Contains(parsed.Path, "/:") || !strings.HasPrefix(parsed.Path, "/") {
		return chartSource{}, fmt.Errorf("chart source %q is not a valid OCI repository reference", raw)
	}
	source := chartSource{host: parsed.Host, path: strings.TrimPrefix(parsed.Path, "/"), tag: supportedChartVersion}
	if colon := strings.LastIndex(source.path, ":"); colon >= 0 {
		source.tag = source.path[colon+1:]
		source.path = source.path[:colon]
		if source.tag != supportedChartVersion {
			return chartSource{}, fmt.Errorf("unsupported chart version %q, expected %q", source.tag, supportedChartVersion)
		}
	}
	if source.path == "" {
		return chartSource{}, fmt.Errorf("chart source %q has no repository path", raw)
	}
	return source, nil
}

// LoadChart resolves the pinned chart through the persistent cache.
func LoadChart(rawSource string) (*chart.Chart, error) {
	source, err := parseChartSource(rawSource)
	if err != nil {
		return nil, err
	}
	archive, err := cachedChart(source)
	if err == nil {
		return validateChart(archive, source.reference())
	}
	if !os.IsNotExist(err) && !isChartIntegrityError(err) {
		return nil, err
	}
	archive, err = pullChart(source.reference())
	if err != nil {
		return nil, fmt.Errorf("retrieve chart from %q: %w", source.reference(), err)
	}
	loaded, err := validateChart(archive, source.reference())
	if err != nil {
		return nil, err
	}
	if err := writeChartCache(source, archive); err != nil {
		return nil, fmt.Errorf("cache chart from %q: %w", source.reference(), err)
	}
	return loaded, nil
}

func cachedChart(source chartSource) ([]byte, error) {
	archive, err := os.ReadFile(filepath.Join(chartCacheDir(), source.cacheKey()+".tgz"))
	if err != nil {
		return nil, err
	}
	if err := verifyChartChecksum(archive, source.reference()); err != nil {
		return nil, fmt.Errorf("cached archive: %w", err)
	}
	if _, err := loader.LoadArchive(bytes.NewReader(archive)); err != nil {
		return nil, fmt.Errorf("cached archive: %w: %w", errChartIntegrity, err)
	}
	return archive, nil
}

func writeChartCache(source chartSource, archive []byte) error {
	directory := chartCacheDir()
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create cache directory: %w", err)
	}
	temporary, err := os.CreateTemp(directory, ".chart-*.tgz")
	if err != nil {
		return fmt.Errorf("create temporary archive: %w", err)
	}
	path := temporary.Name()
	saved := false
	defer func() {
		if !saved {
			_ = os.Remove(path)
		}
	}()
	if _, err := temporary.Write(archive); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write temporary archive: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary archive: %w", err)
	}
	if err := os.Rename(path, filepath.Join(directory, source.cacheKey()+".tgz")); err != nil {
		return fmt.Errorf("save archive: %w", err)
	}
	saved = true
	return nil
}

func validateChart(archive []byte, reference string) (*chart.Chart, error) {
	if err := verifyChartChecksum(archive, reference); err != nil {
		return nil, err
	}
	loaded, err := loader.LoadArchive(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("load chart %q: %w: %w", reference, errChartIntegrity, err)
	}
	if loaded.Metadata == nil {
		return nil, fmt.Errorf("chart %q has no metadata", reference)
	}
	if loaded.Metadata.Name != supportedChartName {
		return nil, fmt.Errorf("unsupported chart name %q, expected %q", loaded.Metadata.Name, supportedChartName)
	}
	if loaded.Metadata.Version != supportedChartVersion {
		return nil, fmt.Errorf("unsupported chart version %q, expected %q", loaded.Metadata.Version, supportedChartVersion)
	}
	return loaded, nil
}

func verifyChartChecksumWithDigest(archive []byte, reference string) error {
	actual := fmt.Sprintf("%x", sha256.Sum256(archive))
	if actual != supportedChartSHA256 {
		return fmt.Errorf("%w for %q: got SHA-256 %s", errChartIntegrity, reference, actual)
	}
	return nil
}

func pullChartArchive(reference string) ([]byte, error) {
	return pullChartWithClient(reference, &http.Client{Transport: retry.NewTransport(nil), Timeout: 30 * time.Second})
}

func pullChartWithClient(reference string, httpClient *http.Client) ([]byte, error) {
	authorizer := &auth.Client{
		Client: httpClient,
		Credential: func(context.Context, string) (auth.Credential, error) {
			return auth.EmptyCredential, nil
		},
	}
	client, err := registry.NewClient(registry.ClientOptAuthorizer(*authorizer))
	if err != nil {
		return nil, fmt.Errorf("initialize anonymous OCI client: %w", err)
	}
	result, err := client.Pull(reference)
	if err != nil {
		return nil, err
	}
	if result.Chart == nil || len(result.Chart.Data) == 0 {
		return nil, fmt.Errorf("registry returned no chart archive")
	}
	return result.Chart.Data, nil
}

func defaultChartCacheDir() string {
	directory, err := os.UserCacheDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "helmorph-cache")
	}
	return filepath.Join(directory, "helmorph", "charts")
}

func isChartIntegrityError(err error) bool {
	return errors.Is(err, errChartIntegrity) || errors.Is(err, gzip.ErrHeader) || errors.Is(err, io.ErrUnexpectedEOF)
}
