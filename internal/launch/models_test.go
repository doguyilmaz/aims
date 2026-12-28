package launch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

const spark = "gpt-5.3-codex-spark"

var sparkLimited = tool.SessionEvent{Session: "s", Failure: tool.FailLimit, Text: "You've hit your usage limit for GPT-5.3-Codex-Spark. Switch to another model now, or try again in 3 hours."}

// limitSpark marks accounts with the limit of one model.
func limitSpark(t *testing.T, d time.Duration, names ...string) {
	t.Helper()
	cfg, _ := config.Load()
	for _, n := range names {
		if err := profiles.MarkLimited(cfg, "codex", n, profiles.Limit{ResetsAt: now.Add(d), By: "a session", Detail: sparkLimited.Text}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOnFailureOfOneModel(t *testing.T) {
	o := setup(t)
	cfg, _ := config.Load()
	limitSpark(t, time.Hour, "b")
	next, _, why, halted := onFailure(t.Context(), o, cfg, "a", sparkLimited, unmarked{}, spark)
	if next != "c" || why != "a hit its "+spark+" limit; continuing this conversation on c" {
		t.Fatalf("%q %q %+v", next, why, halted)
	}
	if ps := config.LoadState().Get("codex", "a"); !ps.Until.IsZero() || !ps.Models[spark].Until.Equal(now.Add(3*time.Hour)) {
		t.Fatalf("marked the account: %+v", ps)
	}

	// With no room for it anywhere, the conversation stays where another model
	// goes on, and no other tool takes it over.
	limitSpark(t, 5*time.Hour, "c")
	next, _, _, halted = onFailure(t.Context(), o, cfg, "a", sparkLimited, unmarked{}, spark)
	if next != "" || halted == nil || halted.model != spark || halted.wake == nil || halted.wake.Soonest != "b" {
		t.Fatalf("%q %+v", next, halted)
	}
	halted.at, halted.wake.ReadyAt = time.Time{}, now.Add(100*time.Hour)
	if halted.due() {
		t.Error("looks for another tool")
	}
	halted.model = ""
	if !halted.due() {
		t.Error("the account's own limit no longer looks for another tool")
	}

	// The same when the account is out and the others lack only the model.
	next, _, _, halted = onFailure(t.Context(), o, cfg, "a", limited, unmarked{}, spark)
	if next != "" || halted == nil || halted.model != spark {
		t.Errorf("%q %+v", next, halted)
	}
}

func TestOnStopOfOneModel(t *testing.T) {
	o := setup(t)
	limitSpark(t, time.Hour, "a")
	if next, why := onStop(t.Context(), o, "a", "", nil, spark); next != "b" || why != "a is about to run out of "+spark+"; this conversation moves to b" {
		t.Errorf("leaves: %q %q", next, why)
	}
	if next, _ := onStop(t.Context(), o, "a", "", nil, "gpt-5.4"); next != "" {
		t.Errorf("another model left for %q", next)
	}
	if next, _ := onStop(t.Context(), o, "b", "", nil, spark); next != "" {
		t.Errorf("went back to %q, which has no room", next)
	}
	if next, _ := onStop(t.Context(), o, "b", "", nil, "gpt-5.4"); next != "a" {
		t.Errorf("another model went to %q, not back to a", next)
	}
	limitSpark(t, time.Hour, "b", "c")
	if next, _ := onStop(t.Context(), o, "a", "", nil, spark); next != "" {
		t.Errorf("moved to %q, which has no room either", next)
	}
}

func TestModelNeeds(t *testing.T) {
	a := tools.Get("claude")
	path := filepath.Join(t.TempDir(), "t.jsonl")
	on := func(model string) {
		testutil.Write(t, path, `{"type":"assistant","requestedModel":"claude-`+model+`-5-5"}`+"\n")
	}
	hit := func(text string) tool.SessionEvent {
		return tool.SessionEvent{Failure: tool.FailLimit, Text: text}
	}
	const fable, session = "You've hit your Fable limit", "You've hit your session limit"
	check := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}

	n := &modelNeeds{}
	testutil.Write(t, path, "")
	check("nothing said", n.now(a, path))
	check("the account's limit", n.after(a, path, hit(session)))
	on("opus")
	check("an answer", n.now(a, path), "Opus")
	check("an agent on another model", n.after(a, path, hit(fable)), "Opus", "Fable")
	check("still", n.now(a, path), "Opus", "Fable")
	on("haiku")
	check("another model picked", n.now(a, path), "Haiku")

	// The first turn can end at the limit.
	n = &modelNeeds{}
	testutil.Write(t, path, "")
	check("cut before an answer", n.after(a, path, hit(fable)), "Fable")
	on("opus")
	check("another picked after it", n.now(a, path), "Opus")
	on("gateway")
	check("a model without a name here", n.now(a, path), "claude-gateway-5-5")
	n = &modelNeeds{on: "Fable"}
	testutil.Write(t, path, "")
	check("before the first answer", n.after(a, path, hit(session)), "Fable")
	check("a tool without its own limits by model", (&modelNeeds{}).now(tools.Get("grok"), path))
}

// A session starts where its model has room. With none, any account that
// works will do: the user can pick another model there.
func TestChooseForAModel(t *testing.T) {
	o := setup(t)
	testutil.Fakes(t)
	var said []string
	o.Notify = func(l Level, msg string) {
		if l != Hint {
			said = append(said, msg)
		}
	}
	start := func(want, text string, models ...string) {
		t.Helper()
		said = nil
		cfg, _ := config.Load()
		if got, err := choose(t.Context(), o, cfg, "a", nil, models...); got != want || err != nil {
			t.Errorf("%q starts on %q (%v), want %q", models, got, err, want)
		}
		if got := strings.Join(said, "\n"); !strings.HasPrefix(got, text) || (got == "") != (text == "") {
			t.Errorf("%q says %q", models, got)
		}
	}
	limitSpark(t, 3*time.Hour, "a")
	start("b", "codex: a is at its limit ("+spark+" limit for 3h), so this session uses b", spark)
	start("a", "", "gpt-5.4")
	start("a", "")
	limitSpark(t, 3*time.Hour, "b", "c")
	start("a", "codex: no account has room for "+spark+": a is at its limit ("+spark+" limit for 3h), b is", spark)
	limit(t, "a", time.Hour)
	start("b", "codex: no account has room for "+spark, spark)
}

// A waiting conversation goes on where it is once the user picks another
// model, and moves once another account has room again.
func TestWaitForAModel(t *testing.T) {
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	turn := func(path, model string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		fmt.Fprintf(f, `{"type":"turn_context","payload":{"cwd":"/work","model":%q}}`+"\n", model)
	}
	for name, c := range map[string]struct {
		pick bool
		want string
	}{"waits": {false, "b"}, "picks another": {true, "a"}} {
		t.Run(name, func(t *testing.T) {
			o, cfg := relaySetup(t, "claude")
			moved := waitQuickly(t)
			t.Setenv("FAKE_LINGER", "2s")
			limitSpark(t, 5*time.Hour, "b", "c")
			path := spoke(t, cfg, "codex", "a", id, now, "fix the bug", "looking")
			turn(path, spark)
			failed := sparkLimited
			failed.Session, failed.Grace = id, c.pick // the note of a model tells at once too
			var said []string
			o.Notify = func(_ Level, msg string) {
				said = append(said, msg)
				moved(msg)
				if !strings.Contains(msg, "Pick another model with /model") {
					return
				}
				if c.pick {
					turn(path, "gpt-5.4")
				}
				time.AfterFunc(600*time.Millisecond, func() { _ = profiles.Clear("codex", "b") })
			}
			res, err := supervise(t.Context(), o, &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
				{Session: id, Transcript: path, Started: true}, failed,
			}}, profiles.Bin(o.Tool), "a")
			if res.next != nil || res.Profile != c.want { // b reports nothing here
				t.Errorf("ended on %q (%v), next %+v", res.Profile, err, res.next)
			}
			if want := "codex: a hit its " + spark + " limit and no other account has room for " + spark + ". Pick another model with /model to go on now; otherwise this conversation continues on a at "; len(said) == 0 || !strings.HasPrefix(said[0], want) {
				t.Errorf("said %q", said)
			}
			if c.pick && len(said) != 1 {
				t.Errorf("disturbed a session that can go on: %q", said)
			}
		})
	}
}

// claudeTwo adds a second Claude Code account, y, and takes Fable from x.
func claudeTwo(t *testing.T) Options {
	t.Helper()
	o, cfg := relaySetup(t)
	cfg, err := config.Update(func(c *config.Config) error {
		c.Tools["claude"].Profiles["y"] = &config.Profile{}
		c.Tools["claude"].Order = []string{"x", "y"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{".credentials.json", ".claude.json"} {
		testutil.Write(t, filepath.Join(cfg.Dir("claude", "y"), f), testutil.Read(t, filepath.Join(cfg.Dir("claude", "x"), f)))
	}
	if err := config.UpdateState("claude", "y", func(ps *config.ProfileState) { ps.UsageReadAt = now }); err != nil {
		t.Fatal(err)
	}
	o.Tool = tools.Get("claude")
	profiles.Sync(cfg, o.Tool, "y", false)
	testutil.Write(t, filepath.Join(cfg.Dir("claude", "x"), "LIMITED"), "You've hit your Fable limit · resets Jun 4 at 7am (Europe/Istanbul)")
	return o
}

// The whole way with the real processes: only the conversation on the model
// that ran out leaves the account.
func TestOnlyTheLimitedModelMoves(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude runs hooks with sh")
	}
	for model, want := range map[string]string{"claude-fable-5-2": "y", "claude-opus-5-5": "x"} {
		t.Run(model, func(t *testing.T) {
			o := claudeTwo(t)
			moved := waitQuickly(t)
			if want == "x" {
				t.Setenv("FAKE_LINGER", "500ms")
			}
			o.Args = []string{"--model", model}
			var said []string
			o.Notify = func(_ Level, msg string) { said = append(said, msg); moved(msg) }
			out, res, err := printed(t, func() (Result, error) { return Run(context.Background(), o) })
			if err != nil || res.Profile != want {
				t.Fatalf("ended on %q (%v): %q\n%s", res.Profile, err, said, out)
			}
			ps := config.LoadState().Get("claude", "x")
			if !ps.Until.IsZero() {
				t.Errorf("the whole account is marked: %+v", ps)
			}
			if want == "x" {
				hasNot(t, out, "as y")
				return
			}
			if !slices.Contains(said, "claude: x hit its Fable limit; continuing this conversation on y") {
				t.Errorf("said %q", said)
			}
			has(t, out, `claude interactive as y args=["--model" "claude-fable-5-2" "--resume" "s-x"`)
			if m := ps.Models["Fable"]; !m.Dated || m.Until.Before(now.Add(60*time.Hour)) {
				t.Errorf("mark: %+v", m)
			}
		})
	}
}

// A reading close to the limit moves the conversation before it is cut
// short, with the user's next prompt.
func TestMovesBeforeTheModelRunsOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude runs hooks with sh")
	}
	for model, want := range map[string]string{"claude-fable-5-2": "y", "claude-opus-5-5": "x"} {
		t.Run(model, func(t *testing.T) {
			o := claudeTwo(t)
			waitQuickly(t)
			t.Setenv("FAKE_NEXT_PROMPT", "next question")
			t.Setenv("FAKE_LINGER", "500ms")
			cfg, _ := config.Load()
			_ = os.Remove(filepath.Join(cfg.Dir("claude", "x"), "LIMITED"))
			o.Args = []string{"--model", model}
			var said []string
			o.Notify = func(_ Level, msg string) {
				if said = append(said, msg); len(said) == 1 { // it starts on x
					_ = config.UpdateState("claude", "x", func(ps *config.ProfileState) {
						ps.UsageReadAt, ps.Usage = now, &config.Usage{At: now, Groups: []tool.QuotaGroup{{Name: "Fable", Windows: []tool.Window{{Label: "7d", Percent: 97, ResetsAt: now.Add(48 * time.Hour)}}}}}
					})
				}
			}
			out, res, err := printed(t, func() (Result, error) { return Run(context.Background(), o) })
			if err != nil || res.Profile != want {
				t.Fatalf("ended on %q (%v): %q\n%s", res.Profile, err, said, out)
			}
			if moved := slices.Contains(said, "claude: x is about to run out of Fable; this conversation moves to y"); moved != (want == "y") {
				t.Errorf("said %q", said)
			}
		})
	}
}

func TestHeadlessRunsWhereTheModelHasRoom(t *testing.T) {
	o := claudeTwo(t)
	run := func(model string) (Result, string, string) {
		t.Helper()
		var out, said bytes.Buffer
		o := o
		o.Args = o.Tool.HeadlessArgs(tool.HeadlessOptions{Prompt: "go on", Model: model})
		o.Headless, o.NoStdin, o.Stdout, o.Stderr = true, true, &out, &said
		o.Notify = func(_ Level, msg string) { fmt.Fprintln(&said, msg) }
		res, err := Run(t.Context(), o)
		if err != nil || res.Code != 0 {
			t.Fatalf("%s: %+v %v\n%s%s", model, res, err, out.String(), said.String())
		}
		return res, out.String(), said.String()
	}
	if res, _, _ := run("claude-opus-5-5"); res.Profile != "x" {
		t.Errorf("Opus ran on %q", res.Profile)
	}
	res, out, said := run("fable")
	if res.Profile != "y" || !strings.Contains(out, "answer from y") || !strings.Contains(said, `claude/x hit its Fable limit before doing anything, retrying with "y"`) {
		t.Errorf("Fable ran on %q: %s", res.Profile, said)
	}
	// Known now, so x is not tried first.
	if res, _, said := run("fable"); res.Profile != "y" || strings.Contains(said, "retrying") || !strings.Contains(said, "claude: x is at its limit (Fable limit for ") {
		t.Errorf("again on %q: %s", res.Profile, said)
	}
	if res, _, said := run("claude-opus-5-5"); res.Profile != "x" || strings.Contains(said, "so this session uses") {
		t.Errorf("Opus left with Fable, for %q: %s", res.Profile, said)
	}
}

// limitFable marks Claude Code accounts with the limit of Fable.
func limitFable(t *testing.T, names ...string) {
	t.Helper()
	cfg, _ := config.Load()
	for _, n := range names {
		if err := profiles.MarkLimited(cfg, "claude", n, profiles.Limit{ResetsAt: now.Add(time.Hour), By: "a session", Detail: "You've hit your Fable limit"}); err != nil {
			t.Fatal(err)
		}
	}
}

// A run is not tried again on an account known to have no room for its model.
func TestHeadlessRetryNeedsRoomForTheModel(t *testing.T) {
	o := claudeTwo(t)
	limitFable(t, "y")
	var out, said bytes.Buffer
	o.Args = o.Tool.HeadlessArgs(tool.HeadlessOptions{Prompt: "go on", Model: "fable"})
	o.Headless, o.NoStdin, o.Stdout, o.Stderr = true, true, &out, &said
	o.Notify = func(_ Level, msg string) { fmt.Fprintln(&said, msg) }
	res, err := Run(t.Context(), o)
	if err != nil || res.Profile != "x" || res.Code != 1 || strings.Contains(said.String(), "retrying") || !strings.Contains(said.String(), "claude/x hit its Fable limit; new runs will use another profile") {
		t.Errorf("%+v %v: %s", res, err, said.String())
	}
}

// An answer from the model shows that its limit lifted on the account that
// gave it.
func TestAnswerLiftsTheModelLimit(t *testing.T) {
	for _, headless := range []bool{true, false} {
		t.Run(fmt.Sprintf("headless=%v", headless), func(t *testing.T) {
			if !headless && runtime.GOOS == "windows" {
				t.Skip("the fake claude runs hooks with sh")
			}
			o := claudeTwo(t)
			cfg, _ := config.Load()
			_ = os.Remove(filepath.Join(cfg.Dir("claude", "x"), "LIMITED"))
			limitFable(t, "x", "y")
			waitQuickly(t)
			t.Setenv("FAKE_LINGER", "500ms")
			o.Args = []string{"--model", "claude-fable-5-2"}
			if headless {
				o.Args = o.Tool.HeadlessArgs(tool.HeadlessOptions{Prompt: "go on", Model: "fable"})
				o.Headless, o.NoStdin, o.Stdout, o.Stderr = true, true, &bytes.Buffer{}, &bytes.Buffer{}
			}
			o.Notify = func(Level, string) {}
			if _, res, err := printed(t, func() (Result, error) { return Run(context.Background(), o) }); err != nil || res.Profile != "x" || res.Code != 0 {
				t.Fatalf("%+v %v", res, err)
			}
			st := config.LoadState()
			if x, y := st.Get("claude", "x").Models, st.Get("claude", "y").Models; len(x) != 0 || len(y) != 1 {
				t.Errorf("x %+v, y %+v", x, y)
			}
		})
	}
}

// moveSoon lets an idle session go back to an account right away.
func moveSoon(t *testing.T) {
	idle := settle
	settle = 50 * time.Millisecond
	t.Cleanup(func() { settle = idle })
}

// rollout is a codex conversation on a whose last turn was on model.
func rollout(t *testing.T, cfg *config.Config, id, model string) string {
	t.Helper()
	path := spoke(t, cfg, "codex", "a", id, now, "fix the bug", "looking")
	testutil.Write(t, path, testutil.Read(t, path)+fmt.Sprintf(`{"type":"turn_context","payload":{"cwd":"/work","model":%q}}`+"\n", model))
	return path
}

// Before its first answer, a session needs room for the model it started on.
func TestStartModelCountsBeforeAnAnswer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude runs hooks with sh")
	}
	o := claudeTwo(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "700ms")
	cfg, _ := config.Load()
	testutil.Write(t, filepath.Join(cfg.Dir("claude", "x"), "LIMITED"), "You've hit your session limit · resets 5pm")
	limitFable(t, "y")
	o.Args = []string{"--model", "claude-fable-5-2"}
	var said []string
	o.Notify = func(_ Level, msg string) { said = append(said, msg) }
	out, res, err := printed(t, func() (Result, error) { return Run(context.Background(), o) })
	if err != nil || res.Profile != "x" {
		t.Fatalf("ended on %q (%v): %q\n%s", res.Profile, err, said, out)
	}
	if !slices.ContainsFunc(said, func(m string) bool {
		return strings.HasPrefix(m, "claude: x hit its usage limit and no other account has room for Fable. Pick another model with /model")
	}) {
		t.Errorf("said %q", said)
	}
}

// A session that started elsewhere for its model does not go to the first
// account when a turn ends without an answer.
func TestInterruptedTurnKeepsTheAccountOfTheModel(t *testing.T) {
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	for model, want := range map[string]string{spark: "b", "gpt-5.4": "a"} {
		t.Run(model, func(t *testing.T) {
			o, cfg := relaySetup(t)
			waitQuickly(t)
			moveSoon(t)
			t.Setenv("FAKE_LINGER", "1500ms")
			limitSpark(t, 5*time.Hour, "a")
			path := spoke(t, cfg, "codex", "b", id, now, "fix the bug")
			o.model = model
			o.Notify = func(_ Level, msg string) { t.Log(msg) }
			res, _ := supervise(t.Context(), o, &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
				{Session: id, Transcript: path, Opened: true}, {Session: id, Started: true}, {Session: id},
			}}, profiles.Bin(o.Tool), "b")
			if res.Profile != want {
				t.Errorf("ended on %q, want %q", res.Profile, want)
			}
		})
	}
}

// What an agent of one conversation ran out of does not count for the next.
func TestNextConversationNeedsOnlyItsModel(t *testing.T) {
	const first, second = "0199a213-81c0-7800-8aa1-bbab2a035a53", "0199a213-81c0-7800-8aa1-bbab2a035a54"
	o, cfg := relaySetup(t)
	waitQuickly(t)
	moveSoon(t)
	t.Setenv("FAKE_LINGER", "2s")
	limitSpark(t, 5*time.Hour, "b", "c")
	failed := sparkLimited
	failed.Session = first
	var said []string
	o.Notify = func(_ Level, msg string) {
		if said = append(said, msg); len(said) == 1 {
			_ = profiles.Clear("codex", "b")
		}
	}
	res, err := supervise(t.Context(), o, &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
		{Session: first, Transcript: rollout(t, cfg, first, "gpt-5.4"), Started: true}, failed,
		{Session: second, Transcript: rollout(t, cfg, second, "gpt-5.4"), Opened: true}, {Session: second, Started: true}, {Session: second, Succeeded: true},
	}}, profiles.Bin(o.Tool), "a")
	if err != nil || res.Profile != "a" || len(said) != 1 {
		t.Errorf("ended on %q (%v): %q", res.Profile, err, said)
	}
}

// waitingFor runs a codex conversation on spark that ends its turn on a's
// limit, and returns what was said. After the first notice, then runs with the
// path of its transcript.
func waitingFor(t *testing.T, o Options, cfg *config.Config, failed tool.SessionEvent, then func(path string)) (Result, []string) {
	t.Helper()
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	path := rollout(t, cfg, id, spark)
	failed.Session = id
	var said []string
	o.Notify = func(_ Level, msg string) {
		if said = append(said, msg); len(said) == 1 && then != nil {
			then(path)
		}
	}
	res, _ := supervise(t.Context(), o, &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
		{Session: id, Transcript: path, Started: true}, failed,
	}}, profiles.Bin(o.Tool), "a")
	return res, said
}

// providerSays makes accounts look used up to a live check too.
func providerSays(t *testing.T, cfg *config.Config, names ...string) {
	t.Helper()
	for _, n := range names {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", n), "LIMITED"), "")
	}
}

const pickAnother = " and no other account has room for " + spark + ". Pick another model with /model to go on now"

// A session that waits for an account learns that one has room again, only not
// for its model.
func TestWaitLearnsAnotherModelWouldDo(t *testing.T) {
	o, cfg := relaySetup(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "700ms")
	limitSpark(t, 5*time.Hour, "b")
	limit(t, "b", 3*time.Hour) // lifted early, as the provider says
	limit(t, "c", 6*time.Hour)
	providerSays(t, cfg, "a", "c")
	if _, said := waitingFor(t, o, cfg, limited, nil); len(said) != 1 || !strings.HasPrefix(said[0], "codex: a hit its usage limit"+pickAnother) {
		t.Errorf("said %q", said)
	}
}

// What passes by itself does not change what a waiting session was told: a
// short rate limit of another session, and the minute after the reset.
func TestWaitForAModelIsNotDisturbed(t *testing.T) {
	for name, then := range map[string]func(cfg *config.Config){
		"a rate limit": func(cfg *config.Config) {
			_ = profiles.MarkLimited(cfg, "codex", "a", profiles.Limit{Reason: "busy", For: 2 * time.Minute, By: "a session"})
		},
		"the reset": func(*config.Config) { config.Now = func() time.Time { return now.Add(time.Hour + 10*time.Second) } },
	} {
		t.Run(name, func(t *testing.T) {
			o, cfg := relaySetup(t, "claude")
			waitQuickly(t)
			t.Setenv("FAKE_LINGER", "700ms")
			limitSpark(t, time.Hour, "b")
			if name == "a rate limit" {
				limit(t, "b", 5*time.Hour)
				providerSays(t, cfg, "b")
			}
			limit(t, "c", 5*time.Hour)
			providerSays(t, cfg, "c")
			res, said := waitingFor(t, o, cfg, sparkLimited, func(string) { then(cfg) })
			if len(said) != 1 || !strings.HasPrefix(said[0], "codex: a hit its "+spark+" limit"+pickAnother) || res.next != nil {
				t.Errorf("said %q, next %+v", said, res.next)
			}
		})
	}
}

// Another model picked on an account that is out itself goes on where that
// model has room, or waits for the account.
func TestPickedModelGoesOnElsewhere(t *testing.T) {
	for want, others := range map[string]time.Duration{"b": 0, "a": 6 * time.Hour} {
		t.Run(want, func(t *testing.T) {
			o, cfg := relaySetup(t)
			waitQuickly(t)
			t.Setenv("FAKE_LINGER", "1s")
			limitSpark(t, 5*time.Hour, "b")
			limit(t, "c", 6*time.Hour)
			providerSays(t, cfg, "a", "c")
			res, said := waitingFor(t, o, cfg, limited, func(path string) {
				testutil.Write(t, path, testutil.Read(t, path)+`{"type":"turn_context","payload":{"cwd":"/work","model":"gpt-5.4"}}`+"\n")
				if others > 0 {
					limit(t, "b", others)
				}
			})
			next := "codex: b works again; continuing this conversation on b"
			if others > 0 {
				next = "codex: every account is limited; this conversation continues on "
			}
			if res.Profile != want || len(said) != 2 || !strings.HasPrefix(said[0], "codex: a hit its usage limit"+pickAnother) || !strings.HasPrefix(said[1], next) {
				t.Errorf("ended on %q: %q", res.Profile, said)
			}
		})
	}
}

// A conversation another tool hands over starts on a model too.
func TestHandedOverConversationNeedsItsModel(t *testing.T) {
	o, cfg := relaySetup(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "700ms")
	limitSpark(t, 5*time.Hour, "b", "c")
	providerSays(t, cfg, "a")
	o.entry = &entry{account: "a", args: []string{"-m", spark, "--", "go on"}, cfg: cfg}
	var said []string
	o.Notify = func(l Level, msg string) {
		if l == Warn {
			said = append(said, msg)
		}
	}
	_, res, _ := printed(t, func() (Result, error) { return run(t.Context(), o) })
	if res.Profile != "a" || len(said) != 1 || !strings.HasPrefix(said[0], "codex: a hit its usage limit"+pickAnother) {
		t.Errorf("ended on %q: %q", res.Profile, said)
	}
}

// A conversation that comes back with its wait keeps waiting for its model
// before the tool has said which conversation it is.
func TestParkedConversationKeepsWaitingForItsModel(t *testing.T) {
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	o, cfg := relaySetup(t)
	waitQuickly(t)
	t.Setenv("FAKE_LINGER", "1s")
	limitSpark(t, 5*time.Hour, "a", "b", "c")
	o.entry = &entry{account: "a", cfg: cfg, parked: &halt{why: "a hit its " + spark + " limit", at: time.Now(), model: spark}}
	var said []string
	o.Notify = func(_ Level, msg string) {
		if said = append(said, msg); len(said) == 1 {
			_ = profiles.Clear("codex", "b")
		}
	}
	res, _ := supervise(t.Context(), o, &scripted{Supervisor: o.Tool.(tool.Supervisor), events: []tool.SessionEvent{
		{Opened: true}, {Session: id, Transcript: rollout(t, cfg, id, spark), Opened: true},
	}}, profiles.Bin(o.Tool), "a")
	if res.Profile != "b" || len(said) != 2 || !strings.HasPrefix(said[0], "codex: a hit its "+spark+" limit"+pickAnother) {
		t.Errorf("ended on %q: %q", res.Profile, said)
	}
}
