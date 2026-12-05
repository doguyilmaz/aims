package desktop

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// The tapster hub publishes the signed, notarized DMG and checksums.txt on the
// CLI's own release. URLs are derived here from the version, so nothing read
// from the network can point installation at another repository.
const releasesURL = "https://github.com/doguyilmaz/aims/releases"

// Code signed with the owner's Developer ID Application certificate, the one
// tapster signs with. Any other team's Developer ID is refused.
const developerIDTeam = `anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "5MYT4VYJFC"`

// releaseApp is the requirement every packaged Aims Usage must satisfy.
const releaseApp = developerIDTeam + ` and identifier "` + BundleID + `"`

var appVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type usageRelease struct {
	base    string // releasesURL, or a test server
	Version string
}

func (r usageRelease) dmgName() string { return "Aims-Usage-" + r.Version + ".dmg" }

func (r usageRelease) assetURL(name string) string {
	return r.base + "/download/v" + r.Version + "/" + name
}

func (r usageRelease) missing() error {
	return fmt.Errorf("no packaged Aims Usage for aims %s; build it from source with aims app install --build", r.Version)
}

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

// releaseFor picks the app published with this CLI's release. A development
// CLI has none of its own and takes the latest release.
func releaseFor(ctx context.Context, base, cliVersion string) (usageRelease, error) {
	if v := strings.TrimPrefix(cliVersion, "v"); appVersion.MatchString(v) {
		return usageRelease{base, v}, nil
	}
	v, err := latestVersion(ctx, base)
	if err != nil {
		return usageRelease{}, fmt.Errorf("finding the latest aims release: %w", err)
	}
	return usageRelease{base, v}, nil
}

// latestVersion reads the redirect of /releases/latest without following it.
func latestVersion(ctx context.Context, base string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/latest", nil)
	if err != nil {
		return "", err
	}
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return "", fmt.Errorf("github returned %s", resp.Status)
	}
	tag, ok := strings.CutPrefix(resp.Header.Get("Location"), base+"/tag/v")
	if !ok || !appVersion.MatchString(tag) {
		return "", fmt.Errorf("unexpected release location %q", resp.Header.Get("Location"))
	}
	return tag, nil
}

// checksum returns the DMG's SHA-256 from the release's checksums.txt.
func (r usageRelease) checksum(ctx context.Context) (string, error) {
	resp, err := fetch(ctx, r.assetURL("checksums.txt"), 15*time.Second)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return "", r.missing()
	case http.StatusOK:
	default:
		return "", fmt.Errorf("release checksums returned %s", resp.Status)
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", err
	}
	if len(data) > limit {
		return "", fmt.Errorf("release checksums are too large")
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != r.dmgName() {
			continue
		}
		if digest, err := hex.DecodeString(fields[0]); err != nil || len(digest) != sha256.Size {
			return "", fmt.Errorf("invalid checksum for %s", r.dmgName())
		}
		return strings.ToLower(fields[0]), nil
	}
	return "", r.missing()
}

func (r usageRelease) download(ctx context.Context, url, path, digest string) error {
	resp, err := fetch(ctx, url, 5*time.Minute)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return r.missing()
	case http.StatusOK:
	default:
		return fmt.Errorf("release download returned %s", resp.Status)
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
	if n > limit || hex.EncodeToString(hash.Sum(nil)) != digest {
		return fmt.Errorf("downloaded Aims Usage disk image failed size or SHA-256 verification")
	}
	return nil
}

func (r usageRelease) install(ctx context.Context, destination string, progress io.Writer) error {
	digest, err := r.checksum(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(progress, "Downloading Aims Usage %s…\n", r.Version)
	dir, err := os.MkdirTemp("", "aims-app-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	image := filepath.Join(dir, r.dmgName())
	if err := r.download(ctx, r.assetURL(r.dmgName()), image, digest); err != nil {
		return err
	}
	// tapster notarizes and staples the disk image, not the app inside it, and
	// hdiutil attach does not read the image's ticket. Assessing the image
	// validates its stapled ticket and records it with the system, so the
	// app's assessment below need not reach Apple's servers.
	if err := exec.CommandContext(ctx, codesignTool, "--verify", "--strict", "-R", "="+developerIDTeam, image).Run(); err != nil {
		return fmt.Errorf("release disk image requires the Aims Usage Developer ID signature: %w", err)
	}
	if err := exec.CommandContext(ctx, spctlTool, "--assess", "--type", "open", "--context", "context:primary-signature", image).Run(); err != nil {
		return fmt.Errorf("release disk image failed Gatekeeper verification: %w", err)
	}
	mount := filepath.Join(dir, "volume")
	if err := os.Mkdir(mount, 0700); err != nil {
		return err
	}
	attachCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if output, err := exec.CommandContext(attachCtx, hdiutilTool, "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", mount, image).CombinedOutput(); err != nil {
		return fmt.Errorf("mounting the Aims Usage disk image: %s: %w", bytes.TrimSpace(output), err)
	}
	defer func() {
		if err := detach(mount); err != nil {
			fmt.Fprintf(progress, "warning: %v\n", err)
		}
	}()
	bundle := filepath.Join(mount, "Aims Usage.app")
	version, err := readBundle(bundle)
	if err != nil {
		return err
	}
	if version.Marketing != r.Version || version.Build != r.Version {
		return fmt.Errorf("disk image metadata does not match Aims Usage %s", r.Version)
	}
	if err := exec.CommandContext(ctx, codesignTool, "--verify", "--strict", "-R", "="+releaseApp, bundle).Run(); err != nil {
		return fmt.Errorf("release app requires the Aims Usage Developer ID Application signature: %w", err)
	}
	if err := exec.CommandContext(ctx, spctlTool, "--assess", "--type", "execute", bundle).Run(); err != nil {
		return fmt.Errorf("release app failed Gatekeeper verification: %w", err)
	}
	return installBundle(ctx, bundle, destination, releaseApp)
}

var detachTimeout = time.Minute

// detach always runs, even after the caller's context ends, and forces the
// volume out if a process still holds it. Each attempt gets its own timeout.
func detach(mount string) error {
	if hdiutilDetach(mount) == nil {
		return nil
	}
	if err := hdiutilDetach(mount, "-force"); err != nil {
		return fmt.Errorf("could not unmount the Aims Usage disk image at %s; run hdiutil detach -force on it: %w", mount, err)
	}
	return nil
}

func hdiutilDetach(mount string, flags ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), detachTimeout)
	defer cancel()
	args := append(append([]string{"detach", "-quiet"}, flags...), mount)
	return exec.CommandContext(ctx, hdiutilTool, args...).Run()
}
