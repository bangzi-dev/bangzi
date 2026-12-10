package market

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxTarballBytes bounds an artifact download.
const maxTarballBytes = 64 << 20

// Artifact is a downloaded and integrity-verified plugin tarball.
type Artifact struct {
	Package   string
	Version   string
	Integrity string
	// Tarball is the raw gzipped tar, already verified.
	Tarball []byte
}

// npmMetadata is the subset of the registry document the host needs.
type npmMetadata struct {
	Name     string                `json:"name"`
	DistTags map[string]string     `json:"dist-tags"`
	Versions map[string]npmVersion `json:"versions"`
}

type npmVersion struct {
	Version string `json:"version"`
	Dist    struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity"`
		Shasum    string `json:"shasum"`
	} `json:"dist"`
}

// NPMClient talks to an npm-compatible registry.
type NPMClient struct {
	http     *http.Client
	registry string
}

// NewNPMClient builds a client for a registry base URL.
func NewNPMClient(httpClient *http.Client, registry string) *NPMClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	return &NPMClient{http: httpClient, registry: strings.TrimRight(registry, "/")}
}

// Fetch downloads the requested version, or the latest one when version is
// empty, and verifies its integrity before returning it.
func (c *NPMClient) Fetch(ctx context.Context, pkg, version string) (Artifact, error) {
	meta, err := c.metadata(ctx, pkg)
	if err != nil {
		return Artifact{}, err
	}
	if version == "" {
		version = meta.DistTags["latest"]
	}
	if version == "" {
		return Artifact{}, fmt.Errorf("package %s has no latest dist-tag", pkg)
	}

	entry, ok := meta.Versions[version]
	if !ok {
		return Artifact{}, fmt.Errorf("package %s has no version %s", pkg, version)
	}
	if entry.Dist.Tarball == "" {
		return Artifact{}, fmt.Errorf("package %s@%s has no tarball URL", pkg, version)
	}
	if entry.Dist.Integrity == "" {
		return Artifact{}, fmt.Errorf("package %s@%s has no integrity hash; refusing to install it", pkg, version)
	}

	payload, err := c.download(ctx, entry.Dist.Tarball)
	if err != nil {
		return Artifact{}, err
	}
	if err := verifyIntegrity(payload, entry.Dist.Integrity); err != nil {
		return Artifact{}, fmt.Errorf("package %s@%s: %w", pkg, version, err)
	}

	return Artifact{
		Package:   pkg,
		Version:   version,
		Integrity: entry.Dist.Integrity,
		Tarball:   payload,
	}, nil
}

func (c *NPMClient) metadata(ctx context.Context, pkg string) (npmMetadata, error) {
	if c.registry == "" {
		return npmMetadata{}, fmt.Errorf("no npm registry is configured")
	}
	endpoint := c.registry + "/" + url.PathEscape(pkg)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return npmMetadata{}, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return npmMetadata{}, fmt.Errorf("fetch metadata for %s: %w", pkg, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return npmMetadata{}, fmt.Errorf("fetch metadata for %s: status %d", pkg, resp.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes))
	if err != nil {
		return npmMetadata{}, fmt.Errorf("read metadata for %s: %w", pkg, err)
	}

	var meta npmMetadata
	if err := json.Unmarshal(payload, &meta); err != nil {
		return npmMetadata{}, fmt.Errorf("parse metadata for %s: %w", pkg, err)
	}
	return meta, nil
}

func (c *NPMClient) download(ctx context.Context, tarballURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tarballURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download tarball: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download tarball: status %d", resp.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxTarballBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read tarball: %w", err)
	}
	if len(payload) > maxTarballBytes {
		return nil, fmt.Errorf("tarball exceeds the %d byte limit", int64(maxTarballBytes))
	}
	return payload, nil
}

// verifyIntegrity checks a Subresource Integrity string such as
// "sha512-<base64>" against the payload. Only sha512 is accepted; a registry
// that offers nothing stronger is not trusted to protect the install path.
func verifyIntegrity(payload []byte, integrity string) error {
	for _, candidate := range strings.Fields(integrity) {
		algorithm, digest, ok := strings.Cut(candidate, "-")
		if !ok || algorithm != "sha512" {
			continue
		}
		sum := sha512.Sum512(payload)
		if bytes.Equal([]byte(base64.StdEncoding.EncodeToString(sum[:])), []byte(digest)) {
			return nil
		}
		return fmt.Errorf("integrity mismatch: the downloaded tarball does not match %s", algorithm)
	}
	return fmt.Errorf("no sha512 integrity hash is available")
}

// verifySHA256 checks the index's own pin, "sha256:<hex>", against the artifact.
//
// A malformed value is an error rather than a skipped check: an operator who
// typed a digest expects it to be enforced, and silently ignoring it would make
// the field look like protection it is not.
func verifySHA256(payload []byte, integrity string) error {
	algorithm, digest, ok := strings.Cut(strings.TrimSpace(integrity), ":")
	if !ok || algorithm != "sha256" {
		return fmt.Errorf("integrity value %q is not sha256:<hex>", integrity)
	}
	if len(digest) != 64 {
		return fmt.Errorf("integrity value %q is not a sha256 digest", integrity)
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return fmt.Errorf("integrity value %q is not a sha256 digest", integrity)
	}
	sum := sha256.Sum256(payload)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), digest) {
		return fmt.Errorf("integrity mismatch: the downloaded artifact does not match the index's sha256")
	}
	return nil
}
