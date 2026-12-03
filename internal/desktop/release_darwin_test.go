package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
	if output, err := exec.Command("/usr/bin/hdiutil", "create", "-quiet", "-fs", "HFS+", "-volname", "Aims Usage", "-srcfolder", filepath.Dir(bundle), image).CombinedOutput(); err != nil {
		t.Fatalf("create test image: %s: %v", output, err)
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
		err := usageRelease{server.URL, tc.version}.install(t.Context(), dest, io.Discard)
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
