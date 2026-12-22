package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/mod/semver"

	"github.com/doguyilmaz/aims/internal/bridge"
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/shell"
	"github.com/doguyilmaz/aims/internal/tools"
)

type doctorProviderUpdate struct {
	Current    string   `json:"current"`
	Latest     string   `json:"latest,omitempty"`
	Executable string   `json:"executable"`
	Arguments  []string `json:"arguments"`
}

type providerInstallation struct {
	executable string
	arguments  []string
	source     string
}

func doctorProviderBinaries() map[string]string {
	bins := make(map[string]string)
	root := bridge.LauncherRoot()
	manifest, _ := bridge.ReadLaunchers(root)
	self, _ := os.Executable()
	for _, provider := range tools.All() {
		bin := profiles.Bin(provider)
		launcher, _, _ := bridge.LauncherInvocation(bin)
		if bin == "" || launcher != "" || fsx.Within(bin, root) {
			bin, _ = bridge.NativeBinary(provider, root, self, manifest)
		}
		bins[string(provider.ID())] = bin
	}
	for _, provider := range meter.All() {
		bins[provider.ID()] = meter.BinPath(provider)
	}
	return bins
}

// installedVersionTimeout is how long one installed CLI may take to print its version.
var installedVersionTimeout = 3 * time.Second

func doctorProviderVersions(ctx context.Context, bins map[string]string) map[string]string {
	var work sync.WaitGroup
	var lock sync.Mutex
	versions := make(map[string]string)
	for id, bin := range bins {
		if bin == "" {
			continue
		}
		work.Go(func() {
			version := probeToolVersion(ctx, id, bin, installedVersionTimeout)
			lock.Lock()
			versions[id] = version
			lock.Unlock()
		})
	}
	work.Wait()
	return versions
}

func detectProviderInstallation(id, bin string) *providerInstallation {
	if bin == "" {
		return nil
	}
	bin = fsx.Abs(bin)
	real, err := filepath.EvalSymlinks(bin)
	if err != nil {
		return nil
	}
	path := filepath.ToSlash(real)
	for _, marker := range []string{"Cellar", "Caskroom"} {
		prefix, rest, found := strings.Cut(path, "/"+marker+"/")
		if !found {
			continue
		}
		name, versionPath, _ := strings.Cut(rest, "/")
		if name == "" || !strings.Contains(versionPath, "/") {
			return nil
		}
		brew, err := exec.LookPath(filepath.Join(prefix, "bin", "brew"))
		if err != nil {
			return nil
		}
		kind := "formula"
		if marker == "Caskroom" {
			kind = "cask"
		}
		source := "brew:" + kind + "/" + name
		if kind == "formula" {
			keg, _, _ := strings.Cut(versionPath, "/")
			var receipt struct {
				Source struct{ Tap string } `json:"source"`
			}
			if fsx.ReadJSONLenient(filepath.Join(prefix, marker, name, keg, "INSTALL_RECEIPT.json"), &receipt) &&
				receipt.Source.Tap != "" && receipt.Source.Tap != "homebrew/core" {
				name = receipt.Source.Tap + "/" + name
				source = "brew-outdated:" + name
			}
		}
		args := []string{"upgrade", "--no-ask", "--" + kind}
		if kind == "cask" {
			args = append(args, "--no-quit", "--greedy-auto-updates")
		}
		return &providerInstallation{brew, append(args, name), source}
	}
	if prefix, pkg, found := strings.Cut(path, "/node_modules/"); found {
		packages := map[string][]string{
			"claude":   {"@anthropic-ai/claude-code"},
			"codex":    {"@openai/codex"},
			"opencode": {"opencode-ai", "@opencode/cli"},
		}
		for _, name := range packages[id] {
			if !strings.HasPrefix(pkg, name+"/") {
				continue
			}
			if strings.HasSuffix(prefix, "/global") {
				bunDir := os.Getenv("BUN_INSTALL")
				if bunDir == "" {
					home, _ := os.UserHomeDir()
					bunDir = filepath.Join(home, ".bun")
				}
				if fsx.Real(filepath.Join(bunDir, "install", "global")) == filepath.FromSlash(prefix) {
					if bun, err := exec.LookPath(filepath.Join(bunDir, "bin", "bun")); err == nil {
						args := []string{"add", "--global"}
						if name == "@opencode/cli" {
							args = append(args, "--trust")
						}
						return &providerInstallation{bun, append(args, name+"@latest"), "npm:" + name}
					}
				}
			}
			if base, global := strings.CutSuffix(prefix, "/lib"); global {
				globalPrefix := filepath.FromSlash(base)
				npm, err := exec.LookPath(filepath.Join(globalPrefix, "bin", "npm"))
				if err != nil {
					npm, err = exec.LookPath("npm")
				}
				if err == nil {
					return &providerInstallation{fsx.Abs(npm), []string{"install", "--global", "--prefix", globalPrefix, name + "@latest"}, "npm:" + name}
				}
			}
		}
		return nil
	}

	home, _ := os.UserHomeDir()
	localBin := fsx.Real(filepath.Join(home, ".local", "bin"))
	inHome := func(parts ...string) bool {
		return fsx.Within(real, fsx.Real(filepath.Join(append([]string{home}, parts...)...)))
	}
	switch id {
	case "claude":
		if inHome(".local", "share", "claude", "versions") {
			return &providerInstallation{bin, []string{"update"}, "npm:@anthropic-ai/claude-code"}
		}
	case "codex":
		if inHome(".codex", "packages", "standalone", "releases") {
			return &providerInstallation{bin, []string{"update"}, "npm:@openai/codex"}
		}
	case "agy":
		if filepath.Dir(real) == localBin || inHome("AppData", "Local", "agy", "bin") {
			return &providerInstallation{bin, []string{"update"}, ""}
		}
	case "kiro":
		if filepath.Dir(real) == localBin || inHome(".kiro", "bin") || inHome("AppData", "Local", "Programs", "kiro-cli") {
			return &providerInstallation{bin, []string{"update"}, "kiro"}
		}
	case "grok":
		if inHome(".grok") {
			return &providerInstallation{bin, []string{"update"}, "grok"}
		}
	case "opencode":
		if inHome(".opencode", "bin") || os.Getenv("OPENCODE_INSTALL_DIR") != "" &&
			filepath.Dir(real) == fsx.Real(os.Getenv("OPENCODE_INSTALL_DIR")) {
			return &providerInstallation{bin, []string{"upgrade", "--method", "curl"}, "npm:@opencode/cli"}
		}
	}
	return nil
}

func parseProviderVersion(value string) string {
	for _, field := range strings.Fields(value) {
		version := strings.TrimPrefix(strings.Trim(field, "()[],"), "v")
		core := version[:strings.IndexAny(version+"-", "-+")]
		if strings.Count(core, ".") == 2 && semver.IsValid("v"+version) {
			return version
		}
	}
	return ""
}

func printProviderUpdate(out io.Writer, update *doctorProviderUpdate) {
	if update == nil || update.Latest == "" || semver.Compare("v"+update.Latest, "v"+update.Current) <= 0 {
		return
	}
	sh := shell.Detect()
	parts := make([]string, 0, len(update.Arguments)+1)
	for _, word := range append([]string{update.Executable}, update.Arguments...) {
		parts = append(parts, shell.Quote(sh, word))
	}
	command := strings.Join(parts, " ")
	if sh == shell.PowerShell {
		command = "& " + command
	}
	fmt.Fprintf(out, "  update available %s → %s\n  → %s\n", update.Current, update.Latest, command)
}

type providerVersionCache struct {
	Source  string    `json:"source"`
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest,omitempty"`
}

func providerVersionPath(id string) string {
	return filepath.Join(config.Home(), "provider-versions", id+".json")
}

func cachedProviderVersion(id, source string, now time.Time) (latest string, due bool) {
	if source == "" {
		return "", false
	}
	var cached providerVersionCache
	fsx.ReadJSONLenient(providerVersionPath(id), &cached)
	if now.Sub(cached.Checked) < 24*time.Hour {
		if cached.Source == source {
			return parseProviderVersion(cached.Latest), false
		}
		return "", false
	}
	return "", true
}

const (
	providerVersionRefreshFlag   = "refresh-provider-versions"
	providerVersionLookupTimeout = 15 * time.Second
)

func startProviderVersionRefresh() bool {
	if os.Getenv("AIMS_NO_PROVIDER_UPDATE_CHECK") != "" {
		return false
	}
	self, err := os.Executable()
	if err != nil {
		return false
	}
	cmd := exec.Command(self, "doctor", "--"+providerVersionRefreshFlag)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return false
	}
	_ = cmd.Process.Release()
	return true
}

func refreshProviderVersions(ctx context.Context, bins map[string]string, lookup func(context.Context, providerInstallation) string) {
	if os.Getenv("AIMS_NO_PROVIDER_UPDATE_CHECK") != "" {
		return
	}
	var work sync.WaitGroup
	for id, bin := range bins {
		installation := detectProviderInstallation(id, bin)
		if installation == nil || installation.source == "" {
			continue
		}
		if _, due := cachedProviderVersion(id, installation.source, time.Now()); !due {
			continue
		}
		work.Go(func() {
			path := providerVersionPath(id)
			unlock, owned, err := fsx.Lock(path, 0)
			if err != nil || !owned {
				return
			}
			defer unlock()
			now := time.Now()
			if _, due := cachedProviderVersion(id, installation.source, now); !due {
				return
			}
			cache := providerVersionCache{Source: installation.source, Checked: now}
			request, cancel := context.WithTimeout(ctx, providerVersionLookupTimeout)
			defer cancel()
			cache.Latest = parseProviderVersion(lookup(request, *installation))
			_ = fsx.WriteJSON(path, cache, 0o600)
		})
	}
	work.Wait()
}

var nativeUpdateVersions = regexp.MustCompile(`(?im)(?:update (?:available|found))\s*:\s*\S+\s*(?:->|→)\s*v?([\w.+-]+)|(?:already up to date|on the current version)\s*\(v?([\w.+-]+)\)`)

func lookUpProviderVersion(ctx context.Context, installation providerInstallation) string {
	switch kind, name, _ := strings.Cut(installation.source, ":"); kind {
	case "npm":
		var metadata struct{ Version string }
		if providerVersionJSON(ctx, "https://registry.npmjs.org/"+url.PathEscape(name)+"/latest", &metadata) {
			return metadata.Version
		}
	case "brew":
		category, token, _ := strings.Cut(name, "/")
		var metadata struct {
			Version  string
			Versions struct{ Stable string }
		}
		if providerVersionJSON(ctx, "https://formulae.brew.sh/api/"+category+"/"+url.PathEscape(token)+".json", &metadata) {
			if category == "formula" {
				return metadata.Versions.Stable
			}
			version, _, _ := strings.Cut(metadata.Version, ",")
			return version
		}
	case "brew-outdated":
		env := append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1")
		out, status, err := proc.OutputContext(ctx, installation.executable, []string{"outdated", "--json=v2", "--formula", name}, env, providerVersionLookupTimeout)
		var metadata struct {
			Formulae []struct {
				CurrentVersion string `json:"current_version"`
			}
		}
		if err == nil && status == 0 && json.Unmarshal([]byte(out), &metadata) == nil && len(metadata.Formulae) == 1 {
			return metadata.Formulae[0].CurrentVersion
		}
	case "grok":
		out, status, err := proc.OutputContext(ctx, installation.executable, []string{"update", "--check", "--json"}, os.Environ(), providerVersionLookupTimeout)
		var metadata struct{ LatestVersion, Error string }
		if err == nil && status == 0 && json.Unmarshal([]byte(out), &metadata) == nil && metadata.Error == "" {
			return metadata.LatestVersion
		}
	case "kiro":
		out, _, err := proc.CombinedOutputContext(ctx, installation.executable, []string{"update", "--check"},
			append(os.Environ(), "NO_COLOR=1"), providerVersionLookupTimeout)
		if err == nil {
			if match := nativeUpdateVersions.FindStringSubmatch(ansi.Strip(out)); match != nil {
				return match[1] + match[2]
			}
		}
	}
	return ""
}

func providerVersionJSON(ctx context.Context, endpoint string, target any) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(target) == nil
}
