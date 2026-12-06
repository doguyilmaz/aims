package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReleaseForCLIVersion(t *testing.T) {
	var location string
	status := http.StatusFound
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.Header().Set("Location", location)
		w.WriteHeader(status)
	}))
	defer server.Close()
	for _, v := range []string{"0.8.0", "v0.8.0"} {
		if r, err := releaseFor(t.Context(), server.URL, v); err != nil || r.Version != "0.8.0" {
			t.Fatalf("%s: %+v %v", v, r, err)
		}
	}
	for _, tc := range []struct {
		cli, location string
		status        int
		want          string
	}{
		{"dev", server.URL + "/tag/v0.9.0", http.StatusFound, "0.9.0"},
		{"v0.8.0+e93a9a0.dirty", server.URL + "/tag/v0.9.0", http.StatusFound, "0.9.0"},
		{"v0.9.0-rc.1", server.URL + "/tag/v0.8.1", http.StatusFound, "0.8.1"},
		{"dev", server.URL + "/tag/v0.9.0-rc.1", http.StatusFound, ""},
		{"dev", "https://github.com/other/aims/releases/tag/v0.9.0", http.StatusFound, ""},
		{"dev", "", http.StatusOK, ""},
	} {
		location, status = tc.location, tc.status
		r, err := releaseFor(t.Context(), server.URL, tc.cli)
		if (err == nil) != (tc.want != "") || r.Version != tc.want {
			t.Errorf("%s at %q: %+v %v", tc.cli, tc.location, r, err)
		}
	}
}

func TestReleaseAssetURLs(t *testing.T) {
	r := usageRelease{releasesURL, "0.8.0"}
	if got := r.assetURL(r.dmgName()); got != "https://github.com/doguyilmaz/aims/releases/download/v0.8.0/Aims-Usage-0.8.0.dmg" {
		t.Fatal(got)
	}
}

func TestChecksumFromRelease(t *testing.T) {
	digest := strings.Repeat("a", 64)
	others := strings.Repeat("b", 64) + "  aims_0.8.0_darwin_arm64.tar.gz\n"
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"listed", others + digest + "  Aims-Usage-0.8.0.dmg\n", digest, 200},
		{"binary mode", digest + " *Aims-Usage-0.8.0.dmg\n", digest, 200},
		{"no release", "", "no packaged Aims Usage", 404},
		{"not listed", others, "no packaged Aims Usage", 200},
		{"other version", digest + "  Aims-Usage-0.7.0.dmg\n", "no packaged Aims Usage", 200},
		{"invalid digest", "xyz  Aims-Usage-0.8.0.dmg\n", "invalid checksum", 200},
		{"oversized", others + strings.Repeat(" ", 64<<10), "too large", 200},
		{"unavailable", "", "503", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/download/v0.8.0/checksums.txt" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			got, err := usageRelease{server.URL, "0.8.0"}.checksum(t.Context())
			if err != nil {
				got = err.Error()
			}
			if (err == nil && got != tc.want) || (err != nil && !strings.Contains(got, tc.want)) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDiskImageMustMatchReleaseChecksum(t *testing.T) {
	body := "disk image"
	hash := sha256.Sum256([]byte(body))
	digest := hex.EncodeToString(hash[:])
	for _, tc := range []struct {
		status int
		data   string
		want   string
	}{
		{200, body, ""}, {200, body + "changed", "SHA-256"}, {404, body, "no packaged Aims Usage"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.data)
		}))
		err := usageRelease{server.URL, "0.8.0"}.download(t.Context(), server.URL, filepath.Join(t.TempDir(), "app.dmg"), digest)
		server.Close()
		if (tc.want == "" && err != nil) || (tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want))) {
			t.Fatalf("response %d %q: %v", tc.status, tc.data, err)
		}
	}
}

func TestReleaseRejectsMismatchedMetadataAndAdHocSignatures(t *testing.T) {
	// A real image and app; only the image's Developer ID and ticket are faked.
	fakeTools(t, map[string]string{
		"codesign": `case "$*" in *.dmg) exit 0;; esac; exec /usr/bin/codesign "$@"`,
		"hdiutil":  `exec /usr/bin/hdiutil "$@"`,
		"spctl":    `case "$*" in *.dmg) exit 0;; esac; exec /usr/sbin/spctl "$@"`,
	})
	bundle := fakeBundle(t, t.TempDir())
	plist := filepath.Join(bundle, "Contents", "Info.plist")
	if err := exec.Command("/usr/bin/plutil", "-insert", "CFBundleVersion", "-string", "0.3.0", plist).Run(); err != nil {
		t.Fatal(err)
	}
	testBinary, err := os.ReadFile("/usr/bin/true")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "Contents", "MacOS", "AimsUsage"), testBinary, 0700); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", bundle).CombinedOutput(); err != nil {
		t.Fatalf("sign test app: %s: %v", output, err)
	}
	image := filepath.Join(t.TempDir(), "app.dmg")
	if output, err := exec.Command("/usr/bin/hdiutil", "create", "-quiet", "-size", "2m", "-fs", "HFS+", "-layout", "NONE", "-volname", "Aims Usage", image).CombinedOutput(); err != nil {
		t.Fatalf("create test image: %s: %v", output, err)
	}
	mount := t.TempDir()
	if output, err := exec.Command("/usr/bin/hdiutil", "attach", "-quiet", "-nobrowse", "-noautoopen", "-mountpoint", mount, image).CombinedOutput(); err != nil {
		t.Fatalf("attach test image: %s: %v", output, err)
	}
	copied, copyErr := exec.Command("/usr/bin/ditto", bundle, filepath.Join(mount, filepath.Base(bundle))).CombinedOutput()
	if output, err := exec.Command("/usr/bin/hdiutil", "detach", "-quiet", mount).CombinedOutput(); err != nil {
		t.Fatalf("detach test image: %s: %v", output, err)
	}
	if copyErr != nil {
		t.Fatalf("fill test image: %s: %v", copied, copyErr)
	}
	contents, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(contents)
	for _, tc := range []struct{ version, want string }{{"0.3.1", "metadata does not match"}, {"0.3.0", "Developer ID"}} {
		name := "Aims-Usage-" + tc.version + ".dmg"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/download/v" + tc.version + "/checksums.txt":
				io.WriteString(w, hex.EncodeToString(hash[:])+"  "+name+"\n")
			case "/download/v" + tc.version + "/" + name:
				w.Write(contents)
			default:
				http.NotFound(w, r)
			}
		}))
		dest := filepath.Join(t.TempDir(), "Aims Usage.app")
		_, err := usageRelease{server.URL, tc.version}.install(t.Context(), dest, io.Discard, false)
		server.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("version %s: %v", tc.version, err)
		}
		if _, err := os.Lstat(dest); !os.IsNotExist(err) {
			t.Fatalf("unexpected destination: %v", err)
		}
	}
	if output, _ := exec.Command("/usr/bin/hdiutil", "info").Output(); strings.Contains(string(output), "aims-app-release-") {
		t.Fatalf("disk image left mounted:\n%s", output)
	}
}

// fakeTools replaces the system tools with shell scripts that log each call
// as "<tool> <args>" and then run their body. It returns the log path.
func fakeTools(t *testing.T, bodies map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")
	t.Setenv("FAKE_LOG", log)
	for name, target := range map[string]*string{"codesign": &codesignTool, "hdiutil": &hdiutilTool, "spctl": &spctlTool} {
		path := filepath.Join(dir, name)
		script := "#!/bin/sh\nprintf '%s\\n' \"" + name + " $*\" >> \"$FAKE_LOG\"\n" + bodies[name] + "\n"
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		saved := *target
		*target = path
		t.Cleanup(func() { *target = saved })
	}
	return log
}

// fakeAttach mounts by copying $FAKE_BUNDLE to the -mountpoint argument.
const fakeAttach = `if [ "$1" = attach ]; then
  while [ $# -gt 0 ]; do [ "$1" = -mountpoint ] && mount=$2; shift; done
  cp -R "$FAKE_BUNDLE" "$mount/"
fi`

// fakeRelease serves a disk image (its bytes do not matter to fake tools) and
// returns a release for it and a bundle for fakeAttach to mount.
func fakeRelease(t *testing.T) (usageRelease, string) {
	t.Helper()
	bundle := fakeBundle(t, t.TempDir())
	if err := exec.Command("/usr/bin/plutil", "-insert", "CFBundleVersion", "-string", "0.3.0", filepath.Join(bundle, "Contents", "Info.plist")).Run(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_BUNDLE", bundle)
	image := []byte("disk image")
	hash := sha256.Sum256(image)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/v0.3.0/checksums.txt":
			io.WriteString(w, hex.EncodeToString(hash[:])+"  Aims-Usage-0.3.0.dmg\n")
		case "/download/v0.3.0/Aims-Usage-0.3.0.dmg":
			w.Write(image)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return usageRelease{server.URL, "0.3.0"}, bundle
}

// expectCalls matches each logged call against a pattern in which * stands
// for any text.
func expectCalls(t *testing.T, log string, patterns ...string) {
	t.Helper()
	data, _ := os.ReadFile(log)
	calls := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(calls) != len(patterns) {
		t.Fatalf("got %d calls, want %d:\n%s", len(calls), len(patterns), data)
	}
	for i, pattern := range patterns {
		re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$")
		if !re.MatchString(calls[i]) {
			t.Fatalf("call %d is %q, want %q", i, calls[i], pattern)
		}
	}
}

func TestReleasePinsTheTeamOnTheImageAndTheStagedCopy(t *testing.T) {
	log := fakeTools(t, map[string]string{"hdiutil": fakeAttach})
	release, _ := fakeRelease(t)
	dest := filepath.Join(t.TempDir(), "Aims Usage.app")
	if _, err := release.install(t.Context(), dest, io.Discard, false); err != nil {
		t.Fatal(err)
	}
	if _, err := readBundle(dest); err != nil {
		t.Fatalf("not installed: %v", err)
	}
	expectCalls(t, log,
		"codesign --verify --strict -R ="+developerIDTeam+" /*/aims-app-release-*/Aims-Usage-0.3.0.dmg",
		"spctl --assess --type open --context context:primary-signature /*/aims-app-release-*/Aims-Usage-0.3.0.dmg",
		"hdiutil attach * /*/aims-app-release-*/Aims-Usage-0.3.0.dmg",
		"codesign --verify --strict -R ="+releaseApp+" /*/aims-app-release-*/volume/Aims Usage.app",
		"spctl --assess --type execute /*/aims-app-release-*/volume/Aims Usage.app",
		"codesign --verify --deep --strict -R ="+releaseApp+" "+filepath.Dir(dest)+"/.aims-usage-install-*/Aims Usage.app",
		"hdiutil detach -quiet /*/aims-app-release-*/volume",
	)
	if !strings.Contains(releaseApp, `certificate leaf[subject.OU] = "5MYT4VYJFC"`) || !strings.HasSuffix(releaseApp, ` and identifier "com.doguyilmaz.aims.usage"`) {
		t.Fatalf("requirement does not pin the team and app: %s", releaseApp)
	}
}

func TestReleaseInstallsNothingWhenTheStagedCopyFailsTheRequirement(t *testing.T) {
	log := fakeTools(t, map[string]string{
		"hdiutil":  fakeAttach,
		"codesign": `case "$*" in *.aims-usage-install-*) exit 1;; esac`,
	})
	release, _ := fakeRelease(t)
	dir := t.TempDir()
	if _, err := release.install(t.Context(), filepath.Join(dir, "Aims Usage.app"), io.Discard, false); err == nil || !strings.Contains(err.Error(), "nothing installed") {
		t.Fatalf("installed a copy that fails the requirement: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("partial installation left behind: %v %v", entries, err)
	}
	if data, _ := os.ReadFile(log); !strings.Contains(string(data), "hdiutil detach") {
		t.Fatalf("image not detached:\n%s", data)
	}
}

func TestReleaseChecksTheImageBeforeMountingIt(t *testing.T) {
	for _, tc := range []struct{ tool, want string }{
		{"codesign", "disk image requires the Aims Usage Developer ID"},
		{"spctl", "disk image failed Gatekeeper"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			log := fakeTools(t, map[string]string{"hdiutil": fakeAttach, tc.tool: `case "$*" in *.dmg) exit 1;; esac`})
			release, _ := fakeRelease(t)
			dest := filepath.Join(t.TempDir(), "Aims Usage.app")
			if _, err := release.install(t.Context(), dest, io.Discard, false); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if data, _ := os.ReadFile(log); strings.Contains(string(data), "hdiutil") {
				t.Fatalf("mounted an image that failed its checks:\n%s", data)
			}
		})
	}
	if !strings.Contains(developerIDTeam, `certificate leaf[subject.OU] = "5MYT4VYJFC"`) || strings.Contains(developerIDTeam, "identifier") {
		t.Fatalf("image requirement must pin the team and no identifier: %s", developerIDTeam)
	}
}

func TestForcedDetachGetsItsOwnTimeout(t *testing.T) {
	log := fakeTools(t, map[string]string{"hdiutil": `case "$*" in *-force*) exit 0;; esac; exec sleep 30`})
	saved := detachTimeout
	detachTimeout = 2 * time.Second
	t.Cleanup(func() { detachTimeout = saved })
	if err := detach("/Volumes/fake"); err != nil {
		t.Fatalf("forced detach did not get a fresh timeout: %v", err)
	}
	expectCalls(t, log, "hdiutil detach -quiet /Volumes/fake", "hdiutil detach -quiet -force /Volumes/fake")
}

func TestReleaseWarnsWhenTheImageStaysMounted(t *testing.T) {
	fakeTools(t, map[string]string{"hdiutil": fakeAttach + "\n[ \"$1\" = detach ] && exit 1\nexit 0"})
	release, _ := fakeRelease(t)
	var progress strings.Builder
	if _, err := release.install(t.Context(), filepath.Join(t.TempDir(), "Aims Usage.app"), &progress, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(progress.String(), "warning: could not unmount") || !strings.Contains(progress.String(), "aims-app-release-") {
		t.Fatalf("no unmount warning:\n%s", progress.String())
	}
}

func TestCancelledReleaseInstallStillDetaches(t *testing.T) {
	// The fake spctl reports through a FIFO once the image is mounted, and the
	// install is cancelled (as Ctrl-C does) while it hangs.
	ready := filepath.Join(t.TempDir(), "ready")
	if err := syscall.Mkfifo(ready, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_READY", ready)
	log := fakeTools(t, map[string]string{"hdiutil": fakeAttach, "spctl": `case "$*" in *execute*) echo > "$FAKE_READY"; exec sleep 30;; esac`})
	release, _ := fakeRelease(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		if data, err := os.ReadFile(ready); err == nil && len(data) > 0 {
			cancel()
		}
	}()
	dest := filepath.Join(t.TempDir(), "Aims Usage.app")
	if _, err := release.install(ctx, dest, io.Discard, false); err == nil {
		t.Fatal("cancelled install succeeded")
	}
	if data, _ := os.ReadFile(log); !strings.Contains(string(data), "hdiutil detach") {
		t.Fatalf("cancelled install left the image mounted:\n%s", data)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatalf("cancelled install left an app: %v", err)
	}
}
