package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The tap publishes this record with its reviewed cask. Derive the asset URL
// locally so a manifest cannot redirect installation to another repository.
const usageManifestURL = "https://raw.githubusercontent.com/doguyilmaz/homebrew-tap/main/manifests/aims-usage.json"

type usageRelease struct {
	Version string `json:"version"`
	Build   string `json:"build"`
	SHA256  string `json:"sha256"`
}

var (
	appVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	appBuild   = regexp.MustCompile(`^[1-9][0-9]*$`)
)

func fetch(ctx context.Context, url string, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return fmt.Errorf("invalid release download redirect")
		}
		return nil
	}}
	return client.Do(req)
}

// A missing manifest means no packaged app is available through the tap yet.
func readUsageRelease(ctx context.Context, url string) (*usageRelease, error) {
	resp, err := fetch(ctx, url, 15*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, fmt.Errorf("no packaged Aims Usage release is published in the tap yet; use --from if you already have the app bundle")
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("tap returned %s", resp.Status)
	}
	const limit = 4096
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	var release usageRelease
	if len(data) > limit || json.Unmarshal(data, &release) != nil || !appVersion.MatchString(release.Version) || !appBuild.MatchString(release.Build) {
		return nil, fmt.Errorf("invalid Aims Usage release metadata in the tap")
	}
	if digest, err := hex.DecodeString(release.SHA256); err != nil || len(digest) != sha256.Size {
		return nil, fmt.Errorf("invalid Aims Usage release checksum")
	}
	return &release, nil
}

func (r usageRelease) archiveURL() string {
	stamp := r.Version + "-" + r.Build
	return "https://github.com/doguyilmaz/aims/releases/download/usage-v" + stamp + "/Aims-Usage-" + stamp + "-universal.zip"
}

func (r usageRelease) download(ctx context.Context, url, path string) error {
	resp, err := fetch(ctx, url, 5*time.Minute)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release archive returned %s", resp.Status)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	const limit = 256 << 20
	n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(resp.Body, limit+1))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > limit || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), r.SHA256) {
		return fmt.Errorf("downloaded Aims Usage archive failed size or SHA-256 verification")
	}
	return nil
}

func (r usageRelease) install(ctx context.Context, url, destination string) error {
	dir, err := os.MkdirTemp("", "aims-app-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	archive := filepath.Join(dir, "release.zip")
	if err := r.download(ctx, url, archive); err != nil {
		return err
	}
	if err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", archive, dir).Run(); err != nil {
		return fmt.Errorf("unpacking Aims Usage: %w", err)
	}
	bundle := filepath.Join(dir, "Aims Usage.app")
	version, err := readBundle(bundle)
	if err != nil {
		return err
	}
	if version.Marketing != r.Version || version.Build != r.Build {
		return fmt.Errorf("archive metadata does not match Aims Usage %s build %s", r.Version, r.Build)
	}
	const developerID = "=anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists"
	if err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "-R", developerID, bundle).Run(); err != nil {
		return fmt.Errorf("release app requires a Developer ID Application signature: %w", err)
	}
	if err := exec.CommandContext(ctx, "/usr/sbin/spctl", "--assess", "--type", "execute", bundle).Run(); err != nil {
		return fmt.Errorf("release app failed Gatekeeper verification: %w", err)
	}
	return installBundle(ctx, bundle, destination)
}
