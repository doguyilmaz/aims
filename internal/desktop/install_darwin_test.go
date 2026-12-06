package desktop

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBinaryBundleMetadata(t *testing.T) {
	bundle := fakeBundle(t, t.TempDir())
	path := filepath.Join(bundle, "Contents", "Info.plist")
	if err := exec.Command("/usr/bin/plutil", "-convert", "binary1", path).Run(); err != nil {
		t.Fatal(err)
	}
	if version, err := readBundle(bundle); err != nil || version.Marketing != "0.3.0" {
		t.Fatalf("binary metadata not recognized: %+v %v", version, err)
	}
}

func TestInvalidSignatureLeavesNoAppOrStagingFiles(t *testing.T) {
	source := fakeBundle(t, t.TempDir())
	dir := t.TempDir()
	if _, err := installBundle(context.Background(), source, filepath.Join(dir, "Aims Usage.app"), "", false); err == nil {
		t.Fatal("accepted unsigned fixture")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial installation left behind: %v %v", entries, err)
	}
}

func TestLocalInstallKeepsExistingAppAndLinks(t *testing.T) {
	from := fakeBundle(t, t.TempDir())
	for _, link := range []bool{false, true} {
		dir := t.TempDir()
		dest := filepath.Join(dir, "Aims Usage.app")
		kept := filepath.Join(dir, "original")
		if err := os.MkdirAll(kept, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kept, "keep"), []byte("original data"), 0600); err != nil {
			t.Fatal(err)
		}
		var err error
		if link {
			err = os.Symlink(kept, dest)
		} else {
			err = os.Rename(kept, dest)
			kept = dest
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := installBundle(context.Background(), from, dest, "", false); err == nil {
			t.Fatal("replaced existing app")
		}
		data, _ := os.ReadFile(filepath.Join(kept, "keep"))
		if string(data) != "original data" {
			t.Fatal("existing data changed")
		}
	}
}

func TestMissingLocalBundleExplainsSourceInstall(t *testing.T) {
	err := Install(t.Context(), "0.3.0", filepath.Join(t.TempDir(), "missing.app"), false, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "aims app install") {
		t.Fatalf("missing bundle: %v", err)
	}
}

func TestExplicitBuildWithoutToolchain(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	err := Install(t.Context(), "0.3.0", "", true, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "Swift 6.2.0") {
		t.Fatalf("missing toolchain: %v", err)
	}
}
