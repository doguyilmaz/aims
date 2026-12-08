package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestPickMeterProfile(t *testing.T) {
	ready := func(n string) meterProfileStatus {
		return meterProfileStatus{Name: n, LoggedIn: tool.Known(true), Usable: true}
	}
	limited := func(n string) meterProfileStatus {
		return meterProfileStatus{Name: n, LoggedIn: tool.Known(true), Reasons: []string{"7d at 100% for 2h"}}
	}
	held := func(n string) meterProfileStatus {
		return meterProfileStatus{Name: n, LoggedIn: tool.Known(true), Held: true, Reasons: []string{profiles.OnHold}}
	}
	out := func(n string) meterProfileStatus {
		return meterProfileStatus{Name: n, LoggedIn: tool.Known(false), Reasons: []string{"not logged in"}}
	}
	unknown := func(n string) meterProfileStatus { return meterProfileStatus{Name: n} }
	cases := []struct {
		name     string
		active   string
		profiles []meterProfileStatus
		want     string
		note     string
		warn     bool
	}{
		{"none", "", nil, "", "", false},
		{"active usable", "b", []meterProfileStatus{ready("a"), ready("b")}, "b", "", false},
		{"active limited takes the next", "a", []meterProfileStatus{limited("a"), ready("b")}, "b", "grok: a is 7d at 100% for 2h, so this session uses b", false},
		{"first usable in order", "b", []meterProfileStatus{ready("a"), limited("b"), ready("c")}, "a", "uses a", false},
		{"held skipped", "a", []meterProfileStatus{limited("a"), held("b"), ready("c")}, "c", "uses c", false},
		{"logged out skipped", "a", []meterProfileStatus{limited("a"), out("b"), unknown("c"), ready("d")}, "d", "uses d", false},
		{"active held", "a", []meterProfileStatus{held("a"), ready("b")}, "b", "a is on hold", false},
		{"none usable starts on active", "b", []meterProfileStatus{out("a"), limited("b")}, "b", "grok: no account looks usable; b is 7d at 100% for 2h, starting on it anyway", true},
		{"unknown active warns logged out", "a", []meterProfileStatus{unknown("a")}, "a", "a is not logged in", true},
		{"no active set uses the first", "", []meterProfileStatus{limited("a"), ready("b")}, "b", "uses b", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, note, warn := pickMeterProfile(meterToolStatus{ID: "grok", Active: c.active, Profiles: c.profiles})
			if got != c.want || warn != c.warn || !strings.Contains(note, c.note) || (c.note == "") != (note == "") {
				t.Fatalf("pick = %q, %q, %v; want %q, %q, %v", got, note, warn, c.want, c.note, c.warn)
			}
		})
	}
}

// A pinned launch runs on that profile even when it is held, without reading
// usage; an unknown one is an error.
func TestRunGrokPinned(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake grok is a shell script")
	}
	home := testutil.Sandbox(t)
	t.Setenv("GROK_HOME", "")
	bin := filepath.Join(home, "fake-grok")
	calls := filepath.Join(home, "calls")
	testutil.Write(t, bin, "#!/bin/sh\necho \"$* home=$GROK_HOME\" >> \""+calls+"\"\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIMS_GROK_BIN", bin)
	m, _ := meter.ProfiledMeter(grokID)
	for _, n := range []string{"personal", "work"} {
		if _, err := meter.AddProfile(m, n, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := meter.Hold(m, "work", true); err != nil {
		t.Fatal(err)
	}
	if err := runGrok(t.Context(), "work", []string{"-p", "hi"}); err != nil {
		t.Fatal(err)
	}
	want := "-p hi home=" + filepath.Join(home, ".aims", "profiles", "grok", "work") + "\n"
	if got := testutil.Read(t, calls); got != want {
		t.Fatalf("calls = %q, want %q", got, want)
	}
	if err := runGrok(t.Context(), "nope", nil); err != (exitError{2}) {
		t.Fatalf("unknown profile: %v, want exit status 2", err)
	}
}
