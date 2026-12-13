package schedule

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRejectedKeepaliveReplacement(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		existing, loaded, disabled bool
		want                       []string
	}{
		{"first install", false, false, false, []string{"bootstrap"}},
		{"active", true, true, false, []string{"print", "bootout", "bootstrap", "reload"}},
		{"unloaded", true, false, false, []string{"print", "bootstrap"}},
		{"disabled", true, false, true, []string{"print", "enable", "bootstrap", "disable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			j := Job{Name: "keepalive", Command: []string{"/new/aims", "keepalive"}, Every: time.Hour}
			path := plistPath(j)
			const old = "existing launch agent"
			if tc.existing {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var calls []string
			run := func(args ...string) error {
				calls = append(calls, args[0])
				if args[0] == "print" && !tc.loaded {
					return errors.New("not loaded")
				}
				return nil
			}
			rejected := errors.New("bootstrap rejected")
			load := func(path string) error {
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if string(b) == old {
					calls = append(calls, "reload")
					return nil
				}
				calls = append(calls, "bootstrap")
				return rejected
			}
			if err := replaceJob(j, tc.disabled, run, load); !errors.Is(err, rejected) {
				t.Fatalf("lost bootstrap error: %v", err)
			}
			if !slices.Equal(calls, tc.want) {
				t.Fatalf("launchctl calls: %v, want %v", calls, tc.want)
			}
			b, err := os.ReadFile(path)
			if tc.existing && (err != nil || string(b) != old) || !tc.existing && !os.IsNotExist(err) {
				t.Fatalf("unexpected launch agent after failure: %q, %v", b, err)
			}
		})
	}
}

func TestKeepaliveLeavesLinkedDefinitionAlone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	j := Job{Name: "keepalive", Command: []string{"/new/aims", "keepalive"}, Every: time.Hour}
	path := plistPath(j)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "custom.plist")
	if err := os.WriteFile(target, []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Heal(j); err == nil {
		t.Fatal("automatic repair accepted a symbolic link")
	}
	if _, err := Install(j); err == nil {
		t.Fatal("install accepted a symbolic link")
	}
	if dest, err := os.Readlink(path); err != nil || dest != target {
		t.Fatalf("changed link: %q, %v", dest, err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "custom" {
		t.Fatalf("changed target: %q, %v", b, err)
	}
}

func TestPlist(t *testing.T) {
	j := Job{Name: "keepalive", Command: []string{"/Applications/aims.app/Contents/MacOS/aims", "keepalive"}, Every: time.Hour, Env: map[string]string{"PATH": "/a:/b"}}
	if strings.Contains(plist(j), "AssociatedBundleIdentifiers") {
		t.Fatal("a job outside an app names none")
	}
	j.App = "com.doguyilmaz.aims"
	if !strings.Contains(plist(j), "<key>AssociatedBundleIdentifiers</key>\n\t<array>\n\t\t<string>com.doguyilmaz.aims</string>") {
		t.Fatalf("app: %s", plist(j))
	}
	// Another shell's PATH is no reason to set the job up again.
	other := j
	other.Env = map[string]string{"PATH": "/c"}
	if envBlock.ReplaceAllString(plist(j), "") != envBlock.ReplaceAllString(plist(other), "") {
		t.Fatal("the environment counts as a change")
	}
	other.Command = []string{"/opt/homebrew/bin/aims", "keepalive"}
	if envBlock.ReplaceAllString(plist(j), "") == envBlock.ReplaceAllString(plist(other), "") {
		t.Fatal("a new program must count as a change")
	}
}

func TestHeal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	j := Job{Name: "keepalive", Command: []string{"/Applications/aims.app/Contents/MacOS/aims", "keepalive"}, Every: time.Hour, Env: map[string]string{"PATH": "/a"}}
	if healed, err := Heal(j); !healed || err != nil {
		t.Fatalf("a job Homebrew removed comes back: %v %v", healed, err)
	}
	j.Env = map[string]string{"PATH": "/b"}
	if healed, _ := Heal(j); healed {
		t.Fatal("another PATH is no reason to set it up again")
	}
	j.App = "com.doguyilmaz.aims"
	if healed, _ := Heal(j); !healed {
		t.Fatal("a job that moved into the app is set up again")
	}
	if b, _ := os.ReadFile(plistPath(j)); !strings.Contains(string(b), "AssociatedBundleIdentifiers") {
		t.Fatalf("plist: %s", b)
	}
}
