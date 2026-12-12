package schedule

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
)

func plistPath(j Job) string {
	return filepath.Join(fsx.Home(), "Library", "LaunchAgents", j.label()+".plist")
}

// plist is the launchd job for j.
func plist(j Job) string {
	var args strings.Builder
	for _, a := range j.Command {
		args.WriteString("\t\t<string>")
		_ = xml.EscapeText(&args, []byte(a))
		args.WriteString("</string>\n")
	}
	var env strings.Builder
	for _, k := range slices.Sorted(maps.Keys(j.Env)) {
		env.WriteString("\t\t<key>")
		_ = xml.EscapeText(&env, []byte(k))
		env.WriteString("</key>\n\t\t<string>")
		_ = xml.EscapeText(&env, []byte(j.Env[k]))
		env.WriteString("</string>\n")
	}
	var app string
	if j.App != "" {
		app = "\t<key>AssociatedBundleIdentifiers</key>\n\t<array>\n\t\t<string>" + xmlText(j.App) + "</string>\n\t</array>\n"
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%[1]s</string>
%[6]s	<key>ProgramArguments</key>
	<array>
%[2]s	</array>
	<key>EnvironmentVariables</key>
	<dict>
%[3]s	</dict>
	<key>StartInterval</key>
	<integer>%[4]d</integer>
	<key>RunAtLoad</key>
	<true/>
	<key>StandardOutPath</key>
	<string>%[5]s</string>
	<key>StandardErrorPath</key>
	<string>%[5]s</string>
</dict>
</plist>
`, j.label(), args.String(), env.String(), int(j.Every.Seconds()), xmlText(cmp.Or(j.Log, "/dev/null")), app)
}

func install(j Job) (string, error) {
	path := plistPath(j)
	err := fsx.WithLock(path, func() error {
		off, err := disabled(j)
		if err != nil {
			return err
		}
		return registerJob(j, off)
	})
	return path, err
}

func registerJob(j Job, wasDisabled bool) error {
	if testing.Testing() {
		return fsx.WritePrivateFile(plistPath(j), []byte(plist(j)))
	}
	return replaceJob(j, wasDisabled, launchctl, bootstrap)
}

// Keep the old definition and loaded state until the replacement is ready.
// A rejected update must not silently remove next login's keepalive.
func replaceJob(j Job, wasDisabled bool, run func(...string) error, load func(string) error) error {
	path, target := plistPath(j), domain()+"/"+j.label()
	previous, err := readJob(path)
	if err != nil {
		return err
	}
	loaded := previous != nil && run("print", target) == nil
	if err := fsx.WritePrivateFile(path, []byte(plist(j))); err != nil {
		return err
	}
	restore := func() error {
		if previous == nil {
			return os.Remove(path)
		}
		return fsx.WritePrivateFile(path, previous)
	}
	if loaded {
		if err := run("bootout", target); err != nil {
			return errors.Join(err, restore())
		}
	}
	if wasDisabled {
		if err := run("enable", target); err != nil {
			return errors.Join(err, restore())
		}
	}
	if err := load(path); err != nil {
		restoreErr := restore()
		if wasDisabled {
			return errors.Join(err, restoreErr, run("disable", target))
		}
		if loaded && restoreErr == nil {
			return errors.Join(err, load(path))
		}
		return errors.Join(err, restoreErr)
	}
	return nil
}

func bootstrap(path string) error {
	// launchd finishes removing the old job in the background: a bootstrap
	// right after it can fail for a moment.
	var err error
	for range 20 {
		if err = launchctl("bootstrap", domain(), path); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

func uninstall(j Job) (string, bool, error) {
	path := plistPath(j)
	found := false
	err := fsx.WithLock(path, func() error {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
		found = true
		if !testing.Testing() {
			target := domain() + "/" + j.label()
			if err := launchctl("bootout", target); err != nil && launchctl("print", target) == nil {
				return err
			}
		}
		return os.Remove(path)
	})
	return path, found, err
}

// installed asks launchd, not the file: a job whose bootstrap failed is not
// on.
func installed(j Job) (string, bool) {
	path := plistPath(j)
	if _, err := os.Stat(path); err != nil {
		return path, false
	}
	return path, testing.Testing() || launchctl("print", domain()+"/"+j.label()) == nil
}

// envBlock is a plist's environment, which differs from shell to shell
// (PATH) without the job needing to change.
var envBlock = regexp.MustCompile(`(?s)\t<key>EnvironmentVariables</key>\n\t<dict>\n.*?\t</dict>\n`)

func readJob(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular launch agent at %s", path)
	}
	return os.ReadFile(path)
}

func checkJob(j Job) (matching, loaded bool, err error) {
	b, err := readJob(plistPath(j))
	if err != nil || b == nil {
		return false, false, err
	}
	matching = envBlock.ReplaceAllString(string(b), "") == envBlock.ReplaceAllString(plist(j), "")
	if matching {
		_, loaded = installed(j)
	}
	return matching, loaded, nil
}

func heal(j Job) (bool, error) {
	// The usual case is a healthy job. Avoid writing a lock on every CLI start.
	if _, loaded, err := checkJob(j); err != nil || loaded {
		return false, err
	}
	path := plistPath(j)
	healed := false
	err := fsx.WithLock(path, func() error {
		matching, loaded, err := checkJob(j)
		if err != nil || loaded {
			return err
		}
		off, err := disabled(j)
		if err != nil || off {
			return err
		}
		if matching {
			err = bootstrap(path)
		} else {
			err = registerJob(j, false)
		}
		healed = err == nil
		return err
	})
	return healed, err
}

// disabled reports whether the person turned the job off in Login Items,
// which launchd records as disabled ("true" on older macOS). It outlives the
// plist.
func disabled(j Job) (bool, error) {
	if testing.Testing() {
		return false, nil
	}
	out, code, err := proc.Output("launchctl", []string{"print-disabled", domain()}, nil, defaultTimeout)
	if err != nil {
		return false, err
	}
	if code != 0 {
		return false, fmt.Errorf("could not read launchd Login Items status (exit %d)", code)
	}
	re := regexp.MustCompile(`(?m)^\s*"` + regexp.QuoteMeta(j.label()) + `"\s*=>\s*(disabled|true)\s*$`)
	return re.MatchString(out), nil
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func launchctl(args ...string) error {
	out, code, err := proc.CombinedOutput("launchctl", args, nil, defaultTimeout)
	if err == nil && code != 0 {
		err = fmt.Errorf("launchctl %s: %s", args[0], strings.TrimSpace(out))
	}
	return err
}
