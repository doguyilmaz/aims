package ui

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/profiles"
)

func TestShortPlan(t *testing.T) {
	for in, want := range map[string]string{
		"self_serve_business_prolite": "business", "team": "team", "pro": "pro", "max": "max",
		"plus": "plus", "enterprise": "enterprise", "": "", "something_very_long": "something…",
	} {
		if got := ShortPlan(in); got != want {
			t.Errorf("ShortPlan(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVerifiedSaysWhatTheProviderReported(t *testing.T) {
	s := NewStyles(io.Discard)
	shown := ops.ProfileStatus{Email: "a@example.com"}
	cases := []struct {
		v    *ops.Verified
		want string
	}{
		{nil, ""},
		{&ops.Verified{Email: "a@example.com", Plan: "claude_max", Match: true}, "✓ Claude says a@example.com · max"},
		{&ops.Verified{Email: "a@example.com", Match: true}, "✓ Claude says a@example.com"},
		{&ops.Verified{Email: "b@example.com"}, "✗ Claude says b@example.com, not a@example.com"},
		{&ops.Verified{Error: "not logged in"}, "? not verified: not logged in"},
	}
	for _, c := range cases {
		shown.Verified = c.v
		if got := Verified(s, "Claude", shown); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.v, got, c.want)
		}
	}
}

func TestStateOnHold(t *testing.T) {
	s := NewStyles(io.Discard)
	yes := true
	for _, p := range []ops.ProfileStatus{
		{Held: true, Reasons: []string{"on hold"}, LoggedIn: &yes},
		{Held: true, Reasons: []string{"on hold", "5h at 99% for 1h"}, LoggedIn: &yes},
	} {
		if got := State(s, p); got != "on hold" {
			t.Errorf("State(%+v) = %q", p, got)
		}
	}
}

func TestSessionSaysWhereItMoves(t *testing.T) {
	s := NewStyles(io.Discard)
	web := filepath.FromSlash("/src/web")
	for _, c := range []struct {
		to   *profiles.MovingTo
		want string
	}{
		{nil, "restarting"},
		{&profiles.MovingTo{To: "personal"}, "restarting"},
		{&profiles.MovingTo{To: "work"}, "moving to work"},
		{&profiles.MovingTo{To: "personal", Dir: web}, "moving to " + web},
		{&profiles.MovingTo{To: "work", Dir: web}, "moving to work in " + web},
		{&profiles.MovingTo{Tool: "codex", To: "personal"}, "moving to Codex on personal"},
		{&profiles.MovingTo{Tool: "grok"}, "moving to Grok"},
	} {
		o := profiles.OpenSession{Profile: "personal", State: profiles.Moving, Moving: c.to}
		if got := sessionState(s, o); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.to, got, c.want)
		}
	}
}
