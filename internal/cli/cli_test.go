package cli

import (
	"strings"
	"testing"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/ops"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestRewrite(t *testing.T) {
	cases := map[string]string{
		"claude@work -p hi": "run claude@work -p hi",
		"codex:personal":    "run codex:personal",
		"grok@work -p hi":   "run grok@work -p hi",
		"opencode@work":     "opencode@work",
		"status":            "status",
		"gemini@work":       "gemini@work",
		"claude@-x":         "claude@-x",
		"":                  "",
	}
	for in, want := range cases {
		if got := strings.Join(rewrite(strings.Fields(in)), " "); got != want {
			t.Errorf("rewrite(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReleaseTag(t *testing.T) {
	for v, want := range map[string]bool{
		"v1.2.3": true, "v0.1.0-rc.1": true, "v1.2.3-beta": true,
		"v0.0.0-20260101000000-abcdef123456": false, "v1.2.3+dirty": false, "(devel)": false,
	} {
		if releaseTag.MatchString(v) != want {
			t.Errorf("releaseTag(%q) = %v", v, !want)
		}
	}
}

func TestLocalVersion(t *testing.T) {
	for in, want := range map[string]string{
		"v0.1.4-0.20261009081856-e93a9a0fe529":       "v0.1.3+e93a9a0",
		"v0.1.4-0.20261009081856-e93a9a0fe529+dirty": "v0.1.3+e93a9a0.dirty",
		"v0.2.0-rc.1.0.20261009081856-e93a9a0fe529":  "v0.2.0-rc.1+e93a9a0",
		"v0.0.0-20261009081856-e93a9a0fe529":         "dev+e93a9a0",
		"v0.1.3":                                     "v0.1.3",
		"v0.1.3+dirty":                               "v0.1.3+dirty",
	} {
		if got := localVersion(in); got != want {
			t.Errorf("localVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	root := newRoot("v1.0.0")
	var b strings.Builder
	renderHelp(&b, root)
	for _, c := range root.Commands() {
		if c.IsAvailableCommand() && !strings.Contains(b.String(), c.Name()) {
			t.Errorf("help is missing %s", c.Name())
		}
		if c.Short == "" {
			t.Errorf("%s has no description", c.Name())
		}
	}
	if strings.Contains(b.String(), "statusline") {
		t.Error("hidden command listed")
	}
}

func TestOrderLines(t *testing.T) {
	order := []string{"personal", "work", "client"}
	got := strings.Join(orderLines(order), "\n")
	want := "1. personal  new sessions use it\n" +
		"2. work      while personal is limited or logged out\n" +
		"3. client    while the ones above are limited or logged out\n" +
		"When personal works again, sessions go back to it.\n" +
		"When every account is limited, sessions wait on the one that resets first."
	if got != want {
		t.Errorf("orderLines:\n%s\nwant:\n%s", got, want)
	}
	if got := orderLines([]string{"solo"}); len(got) != 1 {
		t.Errorf("one account: %q", got)
	}
}

// The setup started from bare `aims` or a command uses these as they are.
func TestDefaultInitIsValid(t *testing.T) {
	o := defaultInit("v1")
	if !config.ValidName(o.current) || !config.ValidName(o.second) || o.current == o.second || !config.ValidShare(o.share) {
		t.Fatalf("defaults: %+v", o)
	}
	if _, err := parseIntegrations(o.integrations); err != nil {
		t.Fatal(err)
	}
}

func TestUnoffered(t *testing.T) {
	cfg := &config.Config{Tools: map[tool.ID]*config.Tool{"claude": {Hub: "/h"}, "codex": {}}}
	got := unoffered(cfg, ops.Integrations{MCP: true, Skill: true}, true)
	if len(got) != 3 || !strings.Contains(got[2], "logins kept alive") {
		t.Fatalf("all but what is set up: %q", got)
	}
	cfg.Offered = []string{"mcp", "statusline", "shell"}
	if got := unoffered(cfg, ops.Integrations{}, false); len(got) != 1 || !strings.Contains(got[0], "logins kept alive") {
		t.Fatalf("only what was never offered: %q", got)
	}
	cfg.Offered = append(cfg.Offered, "keepalive")
	if got := unoffered(cfg, ops.Integrations{}, true); len(got) != 0 {
		t.Fatalf("offered once: %q", got)
	}
	cfg.Tools["codex"].Hub = "/c"
	if got := unoffered(cfg, ops.Integrations{}, true); len(got) != 1 || !strings.Contains(got[0], "Codex sessions") {
		t.Fatalf("Codex hooks once Codex is set up: %q", got)
	}
	cfg = &config.Config{Tools: map[tool.ID]*config.Tool{"claude": {}}}
	if got := unoffered(cfg, ops.Integrations{}, false); len(got) != 2 {
		t.Fatalf("no status line without Claude Code, no shell without an rc file: %q", got)
	}
}
