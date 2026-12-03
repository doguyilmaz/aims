package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUsageReleaseChannels(t *testing.T) {
	digest := strings.Repeat("a", 64)
	record := fmt.Sprintf(`{"version":"0.3.0","build":"2","sha256":"%s"}`, digest)
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		wantErr bool
	}{
		{"released", 200, record, false},
		{"package not published", 404, "", true},
		{"unavailable", 503, "", true},
		{"malformed", 200, "{", true},
		{"oversized", 200, record + strings.Repeat(" ", 4096), true},
		{"invalid digest", 200, strings.ReplaceAll(record, digest, "x"), true},
		{"invalid version", 200, strings.ReplaceAll(record, "0.3.0", "0.3"), true},
		{"invalid build", 200, strings.ReplaceAll(record, "\"2\"", "\"../2\""), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			release, err := readUsageRelease(t.Context(), server.URL)
			if (err != nil) != tc.wantErr {
				t.Fatalf("release: %+v, error: %v", release, err)
			}
			if tc.status == 200 && !tc.wantErr {
				if release == nil || release.archiveURL() != "https://github.com/doguyilmaz/aims/releases/download/usage-v0.3.0-2/Aims-Usage-0.3.0-2-universal.zip" {
					t.Fatalf("wrong archive: %+v", release)
				}
			} else if release != nil {
				t.Fatalf("unexpected release %+v", release)
			}
		})
	}
}

func TestArchiveMustMatchTapChecksum(t *testing.T) {
	body := "prepared archive"
	hash := sha256.Sum256([]byte(body))
	release := usageRelease{SHA256: hex.EncodeToString(hash[:])}
	for _, tc := range []struct {
		status  int
		data    string
		wantErr bool
	}{
		{200, body, false}, {200, body + "changed", true}, {404, body, true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.data)
		}))
		err := release.download(t.Context(), server.URL, filepath.Join(t.TempDir(), "release.zip"))
		server.Close()
		if (err != nil) != tc.wantErr {
			t.Fatalf("response %d %q: %v", tc.status, tc.data, err)
		}
	}
}

func TestReleaseRejectsMismatchedMetadataAndAdHocSignatures(t *testing.T) {
	bundle := fakeBundle(t, t.TempDir())
	plist := filepath.Join(bundle, "Contents", "Info.plist")
	cmd := exec.Command("/usr/bin/plutil", "-insert", "CFBundleVersion", "-string", "2", plist)
	if err := cmd.Run(); err != nil {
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
	zip := filepath.Join(t.TempDir(), "app.zip")
	if err := exec.Command("/usr/bin/ditto", "-c", "-k", "--keepParent", bundle, zip).Run(); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(zip)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(contents) }))
	defer server.Close()
	hash := sha256.Sum256(contents)
	for _, tc := range []struct{ build, want string }{{"3", "metadata does not match"}, {"2", "Developer ID"}} {
		dest := filepath.Join(t.TempDir(), "Aims Usage.app")
		r := usageRelease{Version: "0.3.0", Build: tc.build, SHA256: hex.EncodeToString(hash[:])}
		err := r.install(t.Context(), server.URL, dest)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("build %s: %v", tc.build, err)
		}
		if _, err := os.Lstat(dest); !os.IsNotExist(err) {
			t.Fatalf("unexpected destination: %v", err)
		}
	}
}
