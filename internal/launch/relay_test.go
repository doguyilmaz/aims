package launch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/handoff"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/testutil/fake"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/codex"
	"github.com/doguyilmaz/aims/internal/tools"
)

// relaySetup adds Claude Code's account x to setup's codex ones and lets
// conversations go on in the tools of list. x trusts the folder of the
// session.
func relaySetup(t *testing.T, list ...string) (Options, *config.Config) {
	t.Helper()
	o := setup(t)
	testutil.Fakes(t)
	o.Dir = fsx.Real(t.TempDir())
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["claude"].Profiles["x"] = &config.Profile{}
		c.Tools["claude"].Order, c.Tools["claude"].Active = []string{"x"}, "x"
		c.Failover.Tools = list
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	home := cfg.Dir("claude", "x")
	testutil.Write(t, filepath.Join(home, ".credentials.json"), `{"claudeAiOauth":{"accessToken":"a","refreshToken":"r"}}`)
	testutil.Write(t, filepath.Join(home, ".claude.json"), fmt.Sprintf(`{"projects":{%q:{"hasTrustDialogAccepted":true}}}`, o.Dir))
	// A reading this new keeps aims from asking the provider.
	if err := config.UpdateState("claude", "x", func(ps *config.ProfileState) { ps.UsageReadAt = now }); err != nil {
		t.Fatal(err)
	}
	for _, id := range []tool.ID{"codex", "claude"} {
		for _, n := range cfg.Tools[id].Order {
			profiles.Sync(cfg, tools.Get(id), n, false)
		}
	}
	return o, cfg
}

// spoke saves a conversation of a tool's account: what the user and the tool
// said in turns, a minute apart.
func spoke(t *testing.T, cfg *config.Config, id tool.ID, account, session string, from time.Time, said ...string) (path string) {
	t.Helper()
	var lines strings.Builder
	path = filepath.Join(cfg.Dir(id, account), "projects", "shop", session+".jsonl")
	if id == "codex" {
		path = filepath.Join(cfg.Dir(id, account), "sessions", "2026", "06", "01", "rollout-2026-06-01T12-00-00-"+session+".jsonl")
		fmt.Fprintf(&lines, `{"type":"session_meta","payload":{"id":%q,"originator":"codex-tui","thread_source":"user"}}`+"\n", session)
	}
	for i, text := range said {
		at := from.Add(time.Duration(i) * time.Minute)
		words := []any{map[string]any{"type": "text", "text": text}}
		line := fake.CodexEvent(at, map[string]any{"type": "item_completed", "item": map[string]any{"type": []string{"UserMessage", "AgentMessage"}[i%2], "content": words}})
		if id == "claude" {
			line, _ = json.Marshal(map[string]any{
				"timestamp": at.Format(time.RFC3339), "type": []string{"user", "assistant"}[i%2], "sessionId": session,
				"uuid": fmt.Sprint(i + 1), "parentUuid": fmt.Sprint(i), "message": map[string]any{"content": words},
			})
		}
		lines.Write(append(line, '\n'))
	}
	testutil.Write(t, path, lines.String())
	return path
}

// part is the leg of a conversation with tool id.
func part(o Options, id tool.ID, account, session, transcript string, cut bool) leg {
	o.Tool = tools.Get(id)
	return leg{o: o, profile: account, session: session, transcript: transcript, dir: o.Dir, left: now, cut: cut}
}

var toX = Onward{ID: "claude", Title: "Claude Code", Account: "x", Installed: true, Usable: true}

func briefOf(t *testing.T, n *onward) string {
	t.Helper()
	if n.brief == "" {
		t.Fatalf("no brief: prompt %q", n.prompt)
	}
	return testutil.Read(t, filepath.Join(n.brief, "brief.md"))
}

// printed returns what the fake tools print during run.
func printed(t *testing.T, run func() (Result, error)) (string, Result, error) {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdout := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = stdout }()
	res, err := run()
	return testutil.Read(t, out.Name()), res, err
}

// startOf runs what n got ready with the fake tools and returns what they
// printed.
func startOf(t *testing.T, n *onward) string {
	t.Helper()
	out, res, err := printed(t, func() (Result, error) { return n.start(t.Context()) })
	if err != nil || res.Code != 0 || res.next != nil {
		t.Fatalf("%+v %v", res, err)
	}
	return out
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("no %q in:\n%s", p, text)
		}
	}
}

func hasNot(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(text, p) {
			t.Errorf("%q is in:\n%s", p, text)
		}
	}
}

func TestCheckOnward(t *testing.T) {
	_, cfg := relaySetup(t)
	check := func() Onward {
		t.Helper()
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		to, ok := CheckOnward(t.Context(), cfg, "claude", nil, true)
		if !ok {
			t.Fatal("claude is not known")
		}
		return to
	}
	if to := check(); to != toX || to.String() != "Claude Code on x" {
		t.Errorf("usable: %+v", to)
	}
	if err := profiles.MarkLimited(cfg, "claude", "x", profiles.Limit{ResetsAt: now.Add(time.Hour), Window: "5h"}); err != nil {
		t.Fatal(err)
	}
	if to := check(); to.Usable || !strings.HasPrefix(to.Why, "x is at its limit (") {
		t.Errorf("limited: %+v", to)
	}
	_ = profiles.Clear("claude", "x")
	hold := func(on bool) {
		if _, err := config.Update(func(c *config.Config) error { c.Tools["claude"].Profiles["x"].Held = on; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	hold(true)
	if to := check(); to.Usable || to.Why != "x is on hold" {
		t.Errorf("held: %+v", to)
	}
	hold(false)
	if _, err := config.Update(func(c *config.Config) error {
		c.Tools["claude"].Profiles, c.Tools["claude"].Order = map[string]*config.Profile{}, nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if to := check(); to.Usable || to.Why != "aims has no account of it (aims login claude <name>)" {
		t.Errorf("no account: %+v", to)
	}
	t.Setenv("AIMS_CLAUDE_BIN", "aims-test-no-claude")
	if to := check(); to.Usable || to.Why != "not installed" {
		t.Errorf("no tool: %+v", to)
	}
	if _, ok := CheckOnward(t.Context(), cfg, "nope", nil, false); ok {
		t.Error("knows a tool that does not exist")
	}
	if ids := OnwardIDs(); !slices.Contains(ids, "codex") || !slices.Contains(ids, "grok") || OnwardTitle("grok") != "Grok" || OnwardTitle("nope") != "" {
		t.Errorf("tools: %q", ids)
	}
}

// grokReports puts a Grok on this machine that aims last read as in.
func grokReports(t *testing.T, readings map[string]meter.Reading) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "grok")
	testutil.Write(t, bin, "#!/bin/sh\nprintf '%s\\n' \"grok in $PWD\" \"$@\"\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIMS_GROK_BIN", bin)
	if err := fsx.WriteJSON(filepath.Join(config.Home(), "meters.json"), readings, 0o600); err != nil {
		t.Fatal(err)
	}
}

func reading(w ...tool.Window) meter.Reading {
	return meter.Reading{At: now, Rows: []meter.Row{{Windows: w}}}
}

func TestCheckMeter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake grok is a shell script")
	}
	_, cfg := relaySetup(t)
	for name, c := range map[string]struct {
		read meter.Reading
		why  string
	}{
		"room":        {reading(tool.Window{Label: "7d", Percent: 40}), ""},
		"no limits":   {reading(), ""},
		"at a limit":  {reading(tool.Window{Label: "5h", Percent: 3}, tool.Window{Label: "7d", Percent: 99, ResetsAt: now.Add(2 * time.Hour)}), "7d at 99% for 2h"},
		"never read":  {meter.Reading{}, "its usage is not known"},
		"not known":   {reading(tool.Window{Label: "7d", PercentUnknown: true}), "its usage is not known"},
		"some models": {meter.Reading{At: now, Rows: []meter.Row{{SomeModels: true, Windows: []tool.Window{{Label: "budget", PercentUnknown: true, Limited: true}}}}}, ""},
		"not working": {meter.Reading{At: now, Error: "boom"}, "Usage refresh failed; the previous reading is retained. Check the provider CLI."},
	} {
		grokReports(t, map[string]meter.Reading{"grok": c.read})
		to, _ := CheckOnward(t.Context(), cfg, "grok", nil, false)
		if to.Usable != (c.why == "") || to.Why != c.why || to.String() != "Grok" {
			t.Errorf("%s: %v, usable %v: %q", name, to, to.Usable, to.Why)
		}
	}
	t.Setenv("AIMS_GROK_BIN", "aims-test-no-grok")
	if to, _ := CheckOnward(t.Context(), cfg, "grok", nil, false); to.Why != "not installed" {
		t.Errorf("no tool: %+v", to)
	}
}

func TestTakeoverTriesToolsInOrder(t *testing.T) {
	o, cfg := relaySetup(t)
	path := spoke(t, cfg, "codex", "a", "c-1", now, "Add a cart total", "Added it.", "And the tax?")
	l := part(o, "codex", "a", "c-1", path, true)
	from := part(o, "claude", "x", "s-1", spoke(t, cfg, "claude", "x", "s-1", now.Add(-time.Hour), "Hello", "Hi."), true)
	look := func(trail []leg, list ...string) (string, []string) {
		t.Helper()
		cfg.Failover.Tools = list
		h := &halt{failed: map[string]Onward{}}
		n := l.takeover(t.Context(), cfg, trail, h, false)
		var refused []string
		for _, r := range h.refused {
			refused = append(refused, r.cannot())
		}
		if n == nil {
			return "", refused
		}
		n.drop()
		return n.to.String(), refused
	}
	if to, refused := look(nil, "grok", "codex", "claude", "claude", "nope"); to != "Claude Code on x" || !slices.Equal(refused, []string{"Grok can't take it: not installed"}) {
		t.Errorf("in order: %q %q", to, refused)
	}
	if to, refused := look(nil, "nope", "codex", "kiro"); to != "" || !slices.Equal(refused, []string{"Kiro can't take it: not installed"}) {
		t.Errorf("none: %q %q", to, refused)
	}
	if to, refused := look([]leg{from}, "codex", "kiro"); to != "Claude Code on x" || refused != nil {
		t.Errorf("the tool it came from is first: %q %q", to, refused)
	}
	if to, refused := look([]leg{from}, "kiro", "claude"); to != "Claude Code on x" || len(refused) != 1 {
		t.Errorf("unless the user's list says otherwise: %q %q", to, refused)
	}
	if to, refused := look([]leg{from}); to != "" || refused != nil {
		t.Errorf("off: %q %q", to, refused)
	}
	cfg.Failover.Auto = false
	if to, refused := look([]leg{from}, "claude"); to != "" || refused != nil {
		t.Errorf("auto is off: %q %q", to, refused)
	}
}

// Nobody may be there to answer what a tool asks at start, unless the user
// asked for the move.
func TestTakeoverAvoidsQuestions(t *testing.T) {
	o, cfg := relaySetup(t, "claude")
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg) }
	testutil.Write(t, filepath.Join(cfg.Dir("claude", "x"), ".claude.json"), "{}")
	l := part(o, "codex", "a", "c-1", spoke(t, cfg, "codex", "a", "c-1", now, "Add a cart total"), true)
	h := &halt{why: "a hit its usage limit", failed: map[string]Onward{}}
	if n := l.takeover(t.Context(), cfg, nil, h, false); n != nil || len(h.refused) != 1 || h.refused[0].Usable {
		t.Fatalf("went to a tool that asks: %+v %+v", n, h.refused)
	}
	h.tell(o)
	n, err := l.onto(t.Context(), cfg, "claude", nil)
	if err != nil {
		t.Fatal(err)
	}
	n.drop()
	if want := []string{
		"codex: a hit its usage limit and no other account can go on. Claude Code can't take it: Claude Code asks whether to trust the folder",
		"claude: Claude Code asks whether to trust the folder",
	}; !slices.Equal(said, want) {
		t.Errorf("said %q", said)
	}
	if _, err := l.onto(t.Context(), cfg, "nope", nil); err == nil || err.Error() != `aims does not know the tool "nope"` {
		t.Errorf("unknown tool: %v", err)
	}
	if _, err := l.onto(t.Context(), cfg, "kiro", nil); err == nil || err.Error() != "Kiro can't take it: not installed" {
		t.Errorf("missing tool: %v", err)
	}
	l.transcript = ""
	if _, err := l.onto(t.Context(), cfg, "claude", nil); err == nil || err.Error() != "Claude Code can't take it: nothing was said in it yet" {
		t.Errorf("empty conversation: %v", err)
	}
}

// A tool the conversation cannot be handed to is not tried again and again.
func TestTakeoverRemembersFailures(t *testing.T) {
	o, cfg := relaySetup(t, "claude")
	l := part(o, "codex", "a", "c-1", spoke(t, cfg, "codex", "a", "c-1", now), true)
	h := &halt{failed: map[string]Onward{}}
	for range 2 {
		if n := l.takeover(t.Context(), cfg, nil, h, false); n != nil || len(h.refused) != 1 || h.refused[0].Why != "it has no messages yet" {
			t.Fatalf("%+v %+v", n, h.refused)
		}
		// Only a look at the record would find these.
		spoke(t, cfg, "codex", "a", "c-1", now, "Add a cart total")
	}
}

func TestHandOverStartsAConversation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude runs hooks with sh")
	}
	o, cfg := relaySetup(t)
	testutil.Write(t, filepath.Join(o.Dir, "AGENTS.md"), "rules")
	o.Args = []string{"-m", "gpt-5", "--", "Add a cart total"}
	l := part(o, "codex", "a", "c-1", spoke(t, cfg, "codex", "a", "c-1", now, "Add a cart total", "Added it.", "And the tax?"), true)
	n, err := l.handOver(cfg, toX, nil)
	if err != nil {
		t.Fatal(err)
	}
	brief := briefOf(t, n)
	has(t, brief, "# Handoff from Codex\n", "worked in `"+o.Dir+"`", "`"+l.transcript+"`", "> Add a cart total", "> Added it.", "> And the tax?",
		"the instructions in `"+filepath.Join(o.Dir, "AGENTS.md")+"`", "last request is not finished")
	if n.back != nil || len(n.trail) != 1 || n.trail[0].session != "c-1" || !slices.Equal(n.reads, []string{n.brief}) {
		t.Errorf("%+v", n)
	}
	out := startOf(t, n)
	has(t, out, `claude interactive as x args=["--" "aims brought this conversation here from Codex.`, filepath.Join(n.brief, "brief.md"), fmt.Sprintf(`claude opens as x [%q]`, n.brief))
	hasNot(t, out, "gpt-5", "cart")
	n.drop()
	if fsx.Stat(n.brief) != nil {
		t.Error("a move called off leaves its brief")
	}
}

// A conversation that goes back to a tool goes on in the one it was in, with
// only what happened since.
func TestHandOverGoesBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude runs hooks with sh")
	}
	o, cfg := relaySetup(t)
	earlier := part(o, "claude", "x", "s-1", spoke(t, cfg, "claude", "x", "s-1", now.Add(-time.Hour), "Add a cart total", "On it."), true)
	earlier.o.Args, earlier.mode = []string{"--model", "opus", "--", "Add a cart total"}, "plan"
	first := handoff.Brief{From: "Claude Code", Dir: o.Dir, To: "Codex", Recall: tool.Recall{Goal: "x"}}
	path, lines, err := first.Save()
	if err != nil {
		t.Fatal(err)
	}
	prompt := first.Prompt(path, lines)
	record := func(said ...string) leg {
		return part(o, "codex", "a", "c-1", spoke(t, cfg, "codex", "a", "c-1", now.Add(time.Minute), append([]string{prompt}, said...)...), true)
	}

	l := record("The total is in.", "And the tax?")
	n, err := l.handOver(cfg, toX, []leg{earlier})
	if err != nil {
		t.Fatal(err)
	}
	brief := briefOf(t, n)
	has(t, brief, "# What happened in Codex since ", "> The total is in.", "> And the tax?", "last request is not finished")
	hasNot(t, brief, path, "instructions")
	if n.back == nil || len(n.trail) != 1 || n.trail[0].session != "c-1" {
		t.Errorf("%+v", n)
	}
	out := startOf(t, n)
	has(t, out, `claude interactive as x args=["--model" "opus"`, `"--resume" "s-1" "--" "aims brought this conversation here from Codex.`, fmt.Sprintf(`claude opens as x [%q]`, n.brief))
	hasNot(t, out, "cart")

	// With nothing new, it only has to go on, if there is something to finish.
	for _, cut := range []bool{true, false} {
		earlier.cut = cut
		n, err := record().handOver(cfg, toX, []leg{earlier})
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]string{true: handoff.ContinuePrompt}[cut]; n.brief != "" || n.prompt != want || n.back == nil {
			t.Errorf("nothing new, cut %v: %+v", cut, n)
		}
	}

	// In another folder it starts again, and is told all there is.
	l = record("The total is in.")
	l.dir = fsx.Real(t.TempDir())
	if n, err = l.handOver(cfg, toX, []leg{earlier}); err != nil {
		t.Fatal(err)
	}
	has(t, briefOf(t, n), "# Handoff from Codex\n", "What was said there is in `"+path+"`")
	if n.back != nil || len(n.trail) != 1 || !slices.Equal(n.reads, []string{n.brief, filepath.Dir(path)}) {
		t.Errorf("%+v", n)
	}
	if err := os.Remove(earlier.transcript); err != nil {
		t.Fatal(err)
	}
	if n, err = record("The total is in.").handOver(cfg, toX, []leg{earlier}); err != nil || n.back != nil {
		t.Errorf("its record is gone: %+v %v", n, err)
	}
}

// A last stop gets the brief and is left alone.
func TestHandOverToALastStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake grok is a shell script")
	}
	o, cfg := relaySetup(t)
	grokReports(t, map[string]meter.Reading{"grok": reading()})
	l := part(o, "codex", "a", "c-1", spoke(t, cfg, "codex", "a", "c-1", now, "Add a cart total"), true)
	n, err := l.handOver(cfg, Onward{ID: "grok", Title: "Grok", Usable: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	profiles.Track(profiles.OpenSession{Tool: "codex", Profile: "a", Mode: profiles.Watched, State: profiles.Moving, Moving: &profiles.MovingTo{Tool: "grok"}})
	t.Cleanup(profiles.Untrack)
	if s := profiles.OpenSessions(); len(s) != 1 {
		t.Fatalf("on its way: %+v", s)
	}
	has(t, startOf(t, n), "grok in "+o.Dir+"\n--add-dir\n"+n.brief+"\n--\naims brought this conversation here from Codex. ", filepath.Join(n.brief, "brief.md"))
	if s := profiles.OpenSessions(); len(s) != 0 {
		t.Errorf("listed in a last stop: %+v", s)
	}
}

// limitAll marks codex's accounts but the first as limited for d and makes the
// first hit its limit in the session's turn.
func limitAll(t *testing.T, cfg *config.Config, d time.Duration) {
	t.Helper()
	for _, n := range []string{"a", "b", "c"} {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "LIMITED"), "")
		if n != "a" {
			limit(t, n, d)
		}
	}
}

// session runs codex on account a until it ends or its conversation goes to
// another tool, and returns what aims said.
func session(t *testing.T, o Options, sv tool.Supervisor, told func(msg string)) (Result, []string) {
	t.Helper()
	var said []string
	o.Notify = func(_ Level, msg string) {
		said = append(said, msg)
		if told != nil {
			told(msg)
		}
	}
	res, err := supervise(t.Context(), o, sv, profiles.Bin(o.Tool), "a")
	if err != nil {
		t.Fatalf("%v: %q", err, said)
	}
	return res, said
}

func TestLimitGoesOnInAnotherTool(t *testing.T) {
	o, cfg := relaySetup(t, "grok", "claude")
	waitQuickly(t)
	limitAll(t, cfg, 3*time.Hour)
	var moving *profiles.MovingTo
	res, said := session(t, o, o.Tool.(tool.Supervisor), func(string) {
		if s := profiles.OpenSessions(); len(s) == 1 {
			moving = s[0].Moving
		}
	})
	if !slices.Equal(said, []string{"codex: a hit its usage limit; this conversation goes on in Claude Code on x"}) || res.next == nil {
		t.Fatalf("%+v: %q", res, said)
	}
	if moving == nil || *moving != (profiles.MovingTo{To: "x", Tool: "claude", Why: profiles.MoveLimit}) {
		t.Errorf("published %+v", moving)
	}
	if l := res.next.trail[0]; l.session != "c-a" || l.profile != "a" || !l.cut {
		t.Errorf("comes from %+v", l)
	}
	has(t, briefOf(t, res.next), "> a prompt\n", "last request is not finished")
}

// Soon after the limit an account works again: that is worth the wait.
func TestLimitWaitsForAResetNearby(t *testing.T) {
	o, cfg := relaySetup(t, "claude")
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "500ms")
	limitAll(t, cfg, 10*time.Minute)
	for _, n := range []string{"b", "c"} {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "USAGE"), fmt.Sprint("100 ", now.Add(10*time.Minute).Unix()))
	}
	res, said := session(t, o, o.Tool.(tool.Supervisor), nil)
	if res.next != nil || len(said) != 1 || !strings.HasPrefix(said[0], "codex: every account is limited; this conversation continues on ") || strings.Contains(said[0], "Claude") {
		t.Fatalf("%+v: %q", res, said)
	}
}

// While it waits, the conversation goes on in the first tool that can take it.
func TestWaitingGoesOnInAToolThatCanAgain(t *testing.T) {
	o, cfg := relaySetup(t, "claude")
	waitQuickly(t)
	limitAll(t, cfg, 3*time.Hour)
	if err := profiles.MarkLimited(cfg, "claude", "x", profiles.Limit{ResetsAt: now.Add(time.Hour), Window: "5h"}); err != nil {
		t.Fatal(err)
	}
	res, said := session(t, o, o.Tool.(tool.Supervisor), func(msg string) {
		if strings.Contains(msg, "every account is limited") {
			_ = profiles.Clear("claude", "x")
		}
	})
	if res.next == nil || len(said) != 2 || !strings.Contains(said[0], ". Claude Code can't take it: x is at its limit (") || said[1] != "codex: a hit its usage limit; this conversation goes on in Claude Code on x" {
		t.Fatalf("%+v: %q", res, said)
	}
}

// A login that died while no other account has one is waited for too.
func TestDeadLoginGoesOnOnceItWorks(t *testing.T) {
	o, cfg := relaySetup(t)
	moved := waitQuickly(t)
	for _, n := range []string{"a", "b", "c"} {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "EXPIRED"), "")
		if err := config.UpdateState("codex", n, func(ps *config.ProfileState) { ps.NeedsLogin = n != "a" }); err != nil {
			t.Fatal(err)
		}
	}
	time.AfterFunc(time.Second, func() {
		_ = os.Remove(filepath.Join(cfg.Dir("codex", "a"), "EXPIRED"))
		_ = profiles.Clear("codex", "a")
	})
	res, said := session(t, o, o.Tool.(tool.Supervisor), moved)
	if res.Profile != "a" || !slices.Equal(said, []string{"codex: a works again; continuing this conversation on a"}) {
		t.Fatalf("%+v: %q", res, said)
	}
}

// step is what a script does at a poll: report an event, or something else.
type step struct {
	event tool.SessionEvent
	do    func()
}

// stepped plays a script, one step a poll, in place of the tool's events. The
// conversation is the one the fake codex saves.
type stepped struct {
	tool.Supervisor
	steps []step
}

func (s *stepped) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	args, _, err := s.Supervisor.Watch(w)
	return args, func() []tool.SessionEvent {
		found, _ := filepath.Glob(filepath.Join(w.Home.Dir, "sessions", "*", "*", "*", "rollout-*-c-a.jsonl"))
		if len(s.steps) == 0 || len(found) == 0 {
			return nil
		}
		now := s.steps[0]
		s.steps = s.steps[1:]
		if now.do != nil {
			now.do()
			return nil
		}
		now.event.Session, now.event.Transcript = "c-a", found[0]
		return []tool.SessionEvent{now.event}
	}, err
}

// A turn the tool lets wind down past the limit is waited for, and what it was
// asked for stays open.
func TestGraceTurnEndsFirst(t *testing.T) {
	o, cfg := relaySetup(t, "claude")
	waitQuickly(t)
	limitAll(t, cfg, 3*time.Hour)
	var early bool
	var said []string
	sv := &stepped{Supervisor: o.Tool.(tool.Supervisor), steps: []step{
		{event: tool.SessionEvent{Started: true}},
		{event: tool.SessionEvent{Failure: tool.FailLimit, Text: "You've hit your usage limit", Grace: true}},
		{do: func() { time.Sleep(100 * time.Millisecond) }},
		{do: func() { early = len(said) > 0 }},
		{event: tool.SessionEvent{}},
	}}
	res, _ := session(t, o, sv, func(msg string) { said = append(said, msg) })
	if early || res.next == nil || !res.next.trail[0].cut || len(sv.steps) != 0 {
		t.Fatalf("early %v, %d steps left, %+v: %q", early, len(sv.steps), res, said)
	}
}

// A prompt the user sends while aims prepares the move comes first.
func TestMoveIsCalledOffByAPrompt(t *testing.T) {
	o, cfg := relaySetup(t, "claude")
	waitQuickly(t)
	limitAll(t, cfg, 3*time.Hour)
	sv := &stepped{Supervisor: o.Tool.(tool.Supervisor), steps: []step{
		{event: tool.SessionEvent{Failure: tool.FailLimit, Text: "You've hit your usage limit"}},
		{event: tool.SessionEvent{Started: true}},
		{do: func() {
			if left, _ := os.ReadDir(handoff.BriefsDir()); len(left) != 0 {
				t.Errorf("the brief stays: %v", left)
			}
		}},
		{event: tool.SessionEvent{Failure: tool.FailLimit, Text: "You've hit your usage limit"}},
	}}
	res, said := session(t, o, sv, nil)
	if res.next == nil || len(said) != 1 || len(sv.steps) != 0 {
		t.Fatalf("%d steps left, %+v: %q", len(sv.steps), res, said)
	}
}

func TestMoveToAToolAsAsked(t *testing.T) {
	ask := func(t *testing.T, sv *stepped, to string) step {
		return step{do: func() {
			for _, s := range profiles.OpenSessions() {
				testutil.Write(t, filepath.Join(s.RunDir, ToolFile), to+"\n")
			}
		}}
	}
	failure := tool.SessionEvent{Failure: tool.FailLimit, Text: "You've hit your usage limit"}
	for name, c := range map[string]struct {
		to     string
		before tool.SessionEvent
		// after ends the turn before starts, if it does.
		after *tool.SessionEvent
		cut   bool
		said  string
	}{
		"idle":              {to: "claude", before: tool.SessionEvent{Succeeded: true}, said: "codex: moving this conversation to Claude Code on x, as asked"},
		"in a turn":         {to: "claude", before: tool.SessionEvent{Started: true}, after: &tool.SessionEvent{Succeeded: true}, said: "codex: moving this conversation to Claude Code on x, as asked"},
		"before a limit":    {to: "claude", before: tool.SessionEvent{Started: true}, after: &failure, cut: true, said: "codex: moving this conversation to Claude Code on x, as asked"},
		"to a missing tool": {to: "kiro", before: tool.SessionEvent{Succeeded: true}, said: "codex: move cancelled; Kiro can't take it: not installed"},
		"to itself":         {to: "codex", before: tool.SessionEvent{Succeeded: true}},
	} {
		t.Run(name, func(t *testing.T) {
			o, _ := relaySetup(t)
			waitQuickly(t)
			// A move stops the session; without one it has to end by itself.
			t.Setenv("FAKE_LINGER", "700ms")
			if strings.HasSuffix(c.said, "as asked") {
				t.Setenv("FAKE_LINGER", "20s")
			}
			sv := &stepped{Supervisor: o.Tool.(tool.Supervisor)}
			sv.steps = []step{{event: c.before}, ask(t, sv, c.to)}
			if c.after != nil {
				sv.steps = append(sv.steps, step{event: *c.after})
			}
			res, said := session(t, o, sv, nil)
			if strings.Join(said, "\n") != c.said || len(sv.steps) != 0 {
				t.Errorf("%d steps left, said %q", len(sv.steps), said)
			}
			if moves := strings.HasSuffix(c.said, "as asked"); (res.next != nil) != moves || moves && res.next.trail[0].cut != c.cut {
				t.Errorf("%+v", res.next)
			}
		})
	}
}

// The conversation stays on an account the user named, also while the tool's
// first one works.
func TestMoveToAToolKeepsTheNamedAccount(t *testing.T) {
	o, cfg := relaySetup(t)
	waitQuickly(t)
	idle := settle
	settle = 50 * time.Millisecond
	t.Cleanup(func() { settle = idle })
	config.MarkGuided()
	for to, want := range map[string][]string{
		"codex":   {"codex: b (auto, back to a)", "codex: a works again; this conversation goes back to it"},
		"codex@b": {"codex: b (auto → a, c)"},
	} {
		limit(t, "a", time.Hour)
		// Open until the move back is seen, however slow the machine is.
		os.Setenv("FAKE_LINGER", "30s")
		var said []string
		o.Notify = func(_ Level, msg string) {
			if said = append(said, msg); len(said) == len(want) {
				os.Setenv("FAKE_LINGER", "700ms")
			}
			_ = profiles.Clear("codex", "a")
		}
		l := part(o, "claude", "x", "s-1", spoke(t, cfg, "claude", "x", "s-1", now, "Add a cart total", "On it."), false)
		n, err := l.onto(t.Context(), cfg, to, nil)
		if err != nil {
			t.Fatal(err)
		}
		startOf(t, n)
		if !slices.Equal(said, want) {
			t.Errorf("%s: said %q", to, said)
		}
	}
}

// A move asked for is not kept for a conversation nobody named.
func TestMoveToAToolNeedsTheConversation(t *testing.T) {
	o, _ := relaySetup(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "700ms")
	sv := &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{{Lost: true}}}
	_, said := session(t, o, sv, func(msg string) {
		for _, s := range profiles.OpenSessions() {
			if strings.Contains(msg, "does not move at a limit") {
				testutil.Write(t, filepath.Join(s.RunDir, ToolFile), "claude\n")
			}
		}
	})
	if len(said) != 2 || said[1] != "codex: move cancelled; cannot identify the conversation" {
		t.Fatalf("said %q", said)
	}
}

// The whole way: codex runs out, Claude Code goes on, and once that runs out
// too, the conversation goes back to where it was in codex.
func TestConversationGoesThereAndBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude runs hooks with sh")
	}
	o, cfg := relaySetup(t, "claude")
	waitQuickly(t)
	limitAll(t, cfg, 3*time.Hour)
	testutil.Write(t, filepath.Join(cfg.Dir("claude", "x"), "LIMITED"), "")
	config.MarkGuided()
	var said, listed []string
	var started time.Time
	o.Notify = func(_ Level, msg string) {
		said = append(said, msg)
		for _, s := range profiles.OpenSessions() {
			at := string(s.Tool)
			if s.Moving != nil {
				at += " to " + s.Moving.Tool
			}
			listed = append(listed, at)
			if started.IsZero() {
				started = s.Started
			}
			if !s.Started.Equal(started) {
				t.Errorf("%s: started again", at)
			}
		}
		switch {
		case strings.Contains(msg, "goes on in Claude Code"):
			for _, n := range []string{"a", "b", "c"} {
				_ = os.Remove(filepath.Join(cfg.Dir("codex", n), "LIMITED"))
				_ = profiles.Clear("codex", n)
			}
		case strings.Contains(msg, "goes back to"):
			os.Setenv("FAKE_LINGER", "300ms")
		}
	}
	out, res, err := printed(t, func() (Result, error) { return Run(context.Background(), o) })
	if err != nil || res.Code != 0 || res.Profile != "a" {
		t.Fatalf("%+v %v: %q", res, err, said)
	}
	want := []string{
		"codex: a (auto → b, c, then Claude Code)",
		"codex: a hit its usage limit; this conversation goes on in Claude Code on x",
		"claude: x (auto)",
		"claude: x hit its usage limit; this conversation goes back to Codex on a",
		"codex: a (auto → b, c, then Claude Code)",
	}
	if len(said) < len(want)+1 || !slices.Equal(said[:len(want)], want) || !strings.HasPrefix(said[len(said)-1], "Claude Code's part of this conversation: ") || !strings.Contains(said[len(said)-1], "claude --resume s-x") {
		t.Errorf("said:\n%s", strings.Join(said, "\n"))
	}
	// It is listed all the way, also while the next tool starts.
	if want := []string{"codex to claude", "codex to claude", "claude to codex", "claude to codex"}; !slices.Equal(listed, want) || started.IsZero() {
		t.Errorf("listed as %q", listed)
	}
	if s := profiles.OpenSessions(); len(s) != 0 {
		t.Errorf("still listed: %+v", s)
	}
	has(t, out, "codex stopped as a\n", "claude interactive as x args=[\"--\"", "claude opens as x [", "claude stopped as x\n", `"resume" "c-a" "--" "continue. This session just restarted`)
}

// idleCodex plays no turn when a conversation is resumed without a prompt.
type idleCodex struct{ *codex.Adapter }

func (c idleCodex) Watch(w tool.Watch) ([]string, func() []tool.SessionEvent, error) {
	return idleResume{c.Adapter}.Watch(w)
}

// A tool that cannot start gives the conversation back. It waits where it was,
// and does not try that tool again.
func TestConversationComesBackWhenAToolCannotStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake grok is a shell script")
	}
	o, cfg := relaySetup(t, "grok")
	moved := waitQuickly(t)
	limitAll(t, cfg, 3*time.Hour)
	room := reading()
	room.AttemptedAt = now
	grokReports(t, map[string]meter.Reading{"grok": room})
	starts := filepath.Join(t.TempDir(), "starts")
	testutil.Write(t, os.Getenv("AIMS_GROK_BIN"), "#!/bin/sh\necho started >> '"+starts+"'\nexit 2\n")
	config.MarkGuided()
	o.Tool = idleCodex{o.Tool.(*codex.Adapter)}
	var said []string
	o.Notify = func(_ Level, msg string) {
		said = append(said, msg)
		moved(msg)
		if strings.Contains(msg, "every account is limited") {
			time.AfterFunc(5*recheck, func() {
				_ = os.Remove(filepath.Join(cfg.Dir("codex", "c"), "LIMITED"))
				_ = profiles.RecordUsage("codex", "c", []tool.Window{{Label: "5h", Percent: 3}}, "live")
				_ = profiles.Clear("codex", "c")
			})
		}
	}
	out, res, err := printed(t, func() (Result, error) { return Run(context.Background(), o) })
	if err != nil || res.Code != 0 || res.Profile != "c" {
		t.Fatalf("%+v %v: %q", res, err, said)
	}
	const cannot = "Grok can't take it: it ended right at its start (exit code 2)"
	want := []string{
		"codex: a (auto → b, c, then Grok)",
		"codex: a hit its usage limit; this conversation goes on in Grok",
		"codex: " + cannot + "; this conversation goes back to Codex on a",
		"codex: a (auto → b, c, then Grok)",
		"codex: every account is limited; this conversation continues on ",
		"codex: c works again; continuing this conversation on c",
	}
	if len(said) != len(want) || !strings.HasPrefix(said[4], want[4]) || !strings.HasSuffix(said[4], ". "+cannot) {
		t.Fatalf("said:\n%s", strings.Join(said, "\n"))
	}
	if want[4] = said[4]; !slices.Equal(said, want) {
		t.Errorf("said:\n%s", strings.Join(said, "\n"))
	}
	has(t, out, `codex interactive as a args=["resume" "c-a"]`, `codex interactive as c args=["resume" "c-a" "--" "continue.`)
	if n := strings.Count(testutil.Read(t, starts), "started"); n != 1 {
		t.Errorf("grok was started %d times", n)
	}
	if left, _ := os.ReadDir(handoff.BriefsDir()); len(left) != 0 {
		t.Errorf("its brief stays: %v", left)
	}
}

func TestUndo(t *testing.T) {
	o, cfg := relaySetup(t)
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg) }
	earlier := []leg{part(o, "claude", "x", "s-1", spoke(t, cfg, "claude", "x", "s-1", now.Add(-time.Hour), "Hello", "Hi."), true)}
	failed := Result{Code: 1}
	for name, c := range map[string]struct {
		res Result
		err error
		ran time.Duration
		// cut: the move was in the middle of a turn, waits: for an account.
		cut, waits, gone bool
		stays            bool
		prompt, why      string
	}{
		"quit":                  {stays: true},
		"stopped":               {res: Result{Code: 130}, stays: true},
		"went on elsewhere":     {res: Result{Code: 1, next: &onward{}}, stays: true},
		"ended later":           {res: failed, ran: startGrace, stays: true},
		"its record is gone":    {res: failed, gone: true, stays: true},
		"from an idle one":      {res: failed, why: "it ended right at its start (exit code 1)"},
		"killed":                {res: Result{Code: 137}, why: "it ended right at its start (exit code 137)"},
		"from one cut short":    {res: failed, cut: true, prompt: handoff.ContinuePrompt, why: "it ended right at its start (exit code 1)"},
		"from one that waits":   {res: failed, cut: true, waits: true, why: "it ended right at its start (exit code 1)"},
		"with an error to tell": {res: Result{Code: 127}, err: errors.New("claude: no such option"), why: "no such option"},
	} {
		t.Run(name, func(t *testing.T) {
			said = nil
			l := part(o, "codex", "a", "c-1", spoke(t, cfg, "codex", "a", "c-1", now, "Add a cart total", "Added it."), c.cut)
			l.held = true
			n, err := l.handOver(cfg, toX, earlier)
			if err != nil {
				t.Fatal(err)
			}
			if c.waits {
				n.halt = &halt{told: true, refused: []Onward{toX}, failed: map[string]Onward{}}
			}
			if c.gone {
				_ = os.Remove(l.transcript)
			}
			back := n.undo(c.res, c.err, c.ran)
			if c.stays {
				if back != nil || len(said) != 0 {
					t.Errorf("goes back: %+v %q", back, said)
				}
				return
			}
			if back == nil || back.to.String() != "Codex on a" || !back.to.named || back.prompt != c.prompt || len(back.trail) != 1 || back.trail[0].session != "s-1" {
				t.Fatalf("%+v", back)
			}
			if want := []string{"codex: Claude Code can't take it: " + c.why + "; this conversation goes back to Codex on a"}; !slices.Equal(said, want) {
				t.Errorf("said %q", said)
			}
			if h := n.halt; h != nil && (h.told || h.failed["claude"].Why != c.why || len(h.refused) != 1 || h.refused[0].Why != c.why) {
				t.Errorf("remembers %+v", h)
			}
			if fsx.Stat(n.brief) != nil {
				t.Error("leaves its brief")
			}
		})
	}
}

// Whatever the setting says, the user reviews what a folder's own hooks do
// before they first run in Codex.
func TestMoveKeepsTheReviewOfAFoldersHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stands in for codex with a shell script")
	}
	o, cfg := relaySetup(t)
	cfg.Failover.TrustHooks = true
	const skip = "--dangerously-bypass-hook-trust"
	bin := filepath.Join(t.TempDir(), "codex")
	testutil.Write(t, bin, fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *--help*) echo '  --no-daemon'; echo '  %s';; *) exec '%s' \"$@\";; esac\n", skip, os.Getenv("AIMS_CODEX_BIN")))
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIMS_CODEX_BIN", bin)
	l := part(o, "claude", "x", "s-1", spoke(t, cfg, "claude", "x", "s-1", now, "Add a cart total", "On it."), false)
	reviews := func(trail ...leg) bool {
		t.Helper()
		n, err := l.handOver(cfg, Onward{ID: "codex", Title: "Codex", Account: "a", Usable: true}, trail)
		if err != nil || (n.back != nil) != (len(trail) > 0) {
			t.Fatalf("%+v %v", n, err)
		}
		return !strings.Contains(startOf(t, n), skip)
	}
	if reviews() {
		t.Error("reviews the user's own hooks")
	}
	testutil.Write(t, filepath.Join(o.Dir, ".codex", "hooks.json"), "{}")
	if !reviews() {
		t.Error("runs a folder's hooks without a review")
	}
	if reviews(part(o, "codex", "a", "c-1", spoke(t, cfg, "codex", "a", "c-1", now.Add(-time.Hour), "Hello", "Hi."), true)) {
		t.Error("reviews hooks again where codex ran before")
	}
}
