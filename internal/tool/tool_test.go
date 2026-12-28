package tool

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	cases := map[string]Failure{
		"":                                    FailNone,
		"Invalid API key · Please run /login": FailLogin,
		"OAuth token has expired. Please obtain a new token or refresh your existing token.": FailLogin,
		"401 Unauthorized": FailLogin,
		"Your refresh token was already used. Please log out and sign in again.": FailLogin,
		"You've hit your session limit · resets 5pm":                             FailLimit,
		"You’ve hit your weekly limit":                                           FailLimit,
		"stream error: 429 Too Many Requests":                                    FailBusy,
		"rate_limit_exceeded":                                                    FailBusy,
		"API Error: 429 {\"type\":\"rate_limit_error\"}":                         FailBusy,
		"5-hour limit reached ∙ resets 3pm":                                      FailLimit,
		"Claude AI usage limit reached|1767225600":                               FailLimit,
		"You've hit your monthly spend limit":                                    FailLimit,
		"You've hit your org's monthly spend limit · run /usage-credits to ask your admin for a higher limit": FailLimit,
		"You’ve hit your org’s monthly usage limit":                                                           FailLimit,
		"You're out of usage credits. Run /usage-credits to keep using Fable":                                 FailLimit,
		"You're out of extra usage":                                                  FailLimit,
		"You've reached your Fable limit for this week.":                             FailLimit,
		"You've hit your Fable 5 limit · resets Dec 25 at 1pm":                       FailLimit,
		"You've hit your individual spend limit · ask your admin for a higher limit": FailLimit,
		"You've hit your individual usage limit":                                     FailLimit,
		"You've hit your team's shared budget · ask your admin to raise it":          FailLimit,
		"You've hit your channel's monthly spend limit":                              FailLimit,
		"Fable 5 requires usage credits":                                             FailLimit,
		"Claude stopped here because Fable 5.2 now requires usage credits. Switch models with /model, or send a message to choose again.": FailLimit,
		"Fast mode requires usage credits":                                                                       FailNone,
		"Your workspace is out of credits. Add credits to continue.":                                             FailLimit,
		"Your organization has reached its spend limit.":                                                         FailLimit,
		"To use Codex with your ChatGPT plan, upgrade to Plus: https://chatgpt.com/explore/plus":                 FailLimit,
		"Failed to authenticate: this login reached its time limit and cannot be renewed. Run claude auth login": FailLogin,
		"Your account is on hold and can't use Claude Code":                                                      FailLogin,
		"Your organization has disabled Claude subscription access for Claude Code":                              FailLogin,
		"You've hit your rate limit":                                                                             FailBusy,
		"Error: ENOENT: no such file or directory":                                                               FailNone,
		"connection reset by peer":                                                                               FailNone,
		"port 14290 in use":                                                                                      FailNone,
	}
	for in, want := range cases {
		if got := Classify(in); got != want {
			t.Errorf("Classify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWindows(t *testing.T) {
	for label, short := range map[string]bool{"5h": true, "300m": true, "7d": false, "24h": false, "": false, "opus": false} {
		if got := (Window{Label: label}).Short(); got != short {
			t.Errorf("Short(%q) = %v", label, got)
		}
	}
	for label, weekly := range map[string]bool{"7d": true, "Sonnet 7d": true, "Opus 7d": true, "168h": true, "weekly": true, "5h": false, "1d": false, "17d": false, "month": false, "plan": false, "": false} {
		if got := WeeklyWindow(label); got != weekly {
			t.Errorf("WeeklyWindow(%q) = %v", label, got)
		}
	}
	cases := map[string]string{
		"You've hit your session limit · resets 1:10am (Europe/Istanbul)":                               "5h",
		"5-hour limit reached ∙ resets 3pm":                                                             "5h",
		"You’ve hit your weekly limit":                                                                  "7d",
		"Weekly limit reached ∙ resets Oct 9, 11am":                                                     "7d",
		"You've hit your org's monthly spend limit · your 5-hour limit resets 5:20pm (Europe/Istanbul)": "5h",
		"You've hit your monthly spend limit":                                                           "",
		// One model's limit is not a window of the account.
		"Opus weekly limit reached ∙ resets Oct 9, 11am":           "",
		"You've reached your Fable limit for this week.":           "",
		"Fable 5 requires usage credits · your weekly limit is up": "",
		"Claude AI usage limit reached|1767225600":                 "",
		"You've hit your usage limit. Try again in 2 days 3 hours": "",
		// Only the first line that reports a limit counts.
		"Approaching your weekly allowance\nYou've hit your session limit · resets 5pm": "5h",
		"You've hit your session limit · resets 5pm\nApproaching weekly limit":          "5h",
		"Claude AI usage limit reached|1767225600\nApproaching weekly limit":            "",
	}
	for in, want := range cases {
		if got := LimitWindow(in); got != want {
			t.Errorf("LimitWindow(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLimitedModel(t *testing.T) {
	for in, want := range map[string]string{
		"You've hit your Fable limit · resets Nov 22 at 7am (Europe/Istanbul)":                                        "Fable",
		"You've hit your Fable 5.1 limit":                                                                             "Fable",
		"Opus weekly limit reached ∙ resets Oct 9, 11am":                                                              "Opus",
		"Prompt is too long · automatic compaction failed: You've hit your Fable limit · resets Nov 22 at 7am":        "Fable",
		"Fable limit reached · continuing on Fable 5.1 uses usage credits, and the prompt to confirm went unanswered": "Fable",
		"Fable 5.1 now uses usage credits · the prompt to confirm went unanswered":                                    "Fable",
		"You're out of usage credits. Run /usage-credits to keep using Fable":                                         "Fable",
		"You've hit your usage limit for GPT-5.3-Codex-Spark. Switch to another model now, or try again at 3:14 PM.":  "gpt-5.3-codex-spark",
		// The account's, or no telling whose.
		"You've hit your session limit · resets 5pm":    "",
		"You've hit your weekly limit":                  "",
		"You've hit your usage limit. Try again later.": "",
		"You've hit your Newname limit":                 "",
		"You're out of usage credits":                   "",
		"Fable is a fine model":                         "",
	} {
		if got := LimitedModel(in); got != want {
			t.Errorf("LimitedModel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFlags(t *testing.T) {
	args := []string{"-p", "--output-format=json", "--model", "opus", "--", "--model", "x"}
	if v := OptionValue(args, "--output-format", "text"); v != "json" {
		t.Errorf("--output-format = %q", v)
	}
	if v := OptionValue(args, "--model", ""); v != "opus" {
		t.Errorf("--model = %q", v)
	}
	if v := OptionValue([]string{"--", "--model", "x"}, "--model", "def"); v != "def" {
		t.Errorf("value after -- was read: %q", v)
	}
	if !HasFlag(args, "-p") || HasFlag([]string{"--", "-p"}, "-p") {
		t.Error("HasFlag must stop at --")
	}
}

func TestParseTime(t *testing.T) {
	want := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	for _, v := range []any{float64(want.Unix()), float64(want.UnixMilli()), "2026-05-01T12:00:00Z", want.Unix()} {
		if got := ParseTime(v); !got.Equal(want) {
			t.Errorf("ParseTime(%v) = %v", v, got)
		}
	}
	for _, v := range []any{nil, float64(0), "soon", float64(-5)} {
		if got := ParseTime(v); !got.IsZero() {
			t.Errorf("ParseTime(%v) = %v, want zero", v, got)
		}
	}
}

func TestTail(t *testing.T) {
	tl := Tail{Max: 2}
	for _, l := range []string{"a", " ", "b", "c"} {
		tl.Add(l)
	}
	if tl.String() != "b\nc" {
		t.Errorf("tail = %q", tl.String())
	}
}

func TestCommandError(t *testing.T) {
	if e := (&CommandError{Output: "noise\nreal problem\n", Code: 1}); e.Error() != "real problem" {
		t.Errorf("Error() = %q", e.Error())
	}
	if e := (&CommandError{Code: 3}); e.Error() != "exit status 3" {
		t.Errorf("Error() = %q", e.Error())
	}
}

func TestLayoutEntries(t *testing.T) {
	l := Layout{Shared: Names("projects"), History: Names("projects")}
	if !l.IsShared("projects") || l.IsShared(".credentials.json") || !l.IsHistory("projects") {
		t.Error("Layout matching is wrong")
	}
}

func TestResetTime(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	now := time.Date(2026, 6, 1, 10, 30, 0, 0, loc)
	old := time.Local
	time.Local = loc
	defer func() { time.Local = old }()
	cases := map[string]time.Time{
		"Claude AI usage limit reached|1780312500":                       time.Unix(1780312500, 0),
		"You've hit your limit · resets 5pm (Europe/Istanbul)":           time.Date(2026, 6, 1, 17, 0, 0, 0, loc),
		"5-hour limit reached ∙ resets 9:15am":                           time.Date(2026, 6, 2, 9, 15, 0, 0, loc),
		"You've hit your usage limit. Try again at 3:14 PM.":             time.Date(2026, 6, 1, 15, 14, 0, 0, loc),
		"You've hit your usage limit. Try again in 2 days 3 hours 5 min": now.Add(51*time.Hour + 5*time.Minute),
		"You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at Nov 2nd, 2026 3:14 PM.": time.Date(2026, 11, 2, 15, 14, 0, 0, loc),
		"Weekly limit reached ∙ resets Oct 9, 11am":                                                     time.Date(2026, 10, 9, 11, 0, 0, 0, loc),
		"You've hit your weekly limit · resets Jun 4 at 1pm (Europe/Istanbul)":                          time.Date(2026, 6, 4, 13, 0, 0, 0, loc),
		"You've hit your weekly limit · resets Jan 3, 2027 at 9:30am":                                   time.Date(2027, 1, 3, 9, 30, 0, 0, loc),
		"You've hit your org's monthly spend limit · your 5-hour limit resets 5:20pm (Europe/Istanbul)": time.Date(2026, 6, 1, 17, 20, 0, 0, loc),
		"Opus weekly limit reached ∙ resets Oct 9, 11am":                                                time.Date(2026, 10, 9, 11, 0, 0, 0, loc),
		"You've hit your Fable limit · resets Jun 4 at 1pm":                                             time.Date(2026, 6, 4, 13, 0, 0, 0, loc),
		// A model aims cannot name counts for the account, whose other models
		// work: it must not rest until then.
		"You've hit your Newname limit · resets Jun 4 at 1pm":              {},
		"Weekly limit reached ∙ resets Jan 3, 9:30am (Europe/Istanbul)":    time.Date(2027, 1, 3, 9, 30, 0, 0, loc),
		"You've hit your usage limit. Try again at May 2nd, 2026 3:14 PM.": {}, // in the past
		"You've hit your usage limit.":                                     {},
		"Claude AI usage limit reached|1000000000":                         {}, // in the past
	}
	for in, want := range cases {
		if got := ResetTime(in, now); !got.Equal(want) {
			t.Errorf("ResetTime(%q) = %v, want %v", in, got, want)
		}
	}
}

// Messages leave out the seconds of a reset: read within its minute, it names
// a time just past, not tomorrow's or next year's.
func TestResetTimeJustPassed(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	old := time.Local
	time.Local = loc
	defer func() { time.Local = old }()
	for in, now := range map[string]time.Time{
		"You've hit your session limit · resets 3pm":              time.Date(2026, 6, 1, 15, 0, 20, 0, loc),
		"You've hit your usage limit. Try again at 3:00 PM.":      time.Date(2026, 6, 1, 15, 0, 20, 0, loc),
		"You've hit your weekly limit · resets Jun 1 at 3pm":      time.Date(2026, 6, 1, 15, 0, 20, 0, loc),
		"You've hit your usage limit. Try again at 11:59 PM.":     time.Date(2026, 6, 2, 0, 0, 5, 0, loc),
		"You've hit your weekly limit · resets Dec 31 at 11:59pm": time.Date(2027, 1, 1, 0, 0, 5, 0, loc),
	} {
		if got := ResetTime(in, now); !got.Equal(now.Add(time.Minute)) {
			t.Errorf("ResetTime(%q) at %v = %v", in, now, got)
		}
	}
}

func TestFollowEvents(t *testing.T) {
	dir := t.TempDir()
	_ = RecordEvent(dir, SessionEvent{Session: "stale"})
	poll := FollowEvents(dir)
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("a new run starts empty: %+v", evs)
	}
	_ = RecordEvent(dir, SessionEvent{Session: "one"})
	_ = RecordEvent(dir, SessionEvent{Session: "two", Failure: FailLimit})
	if evs := poll(); len(evs) != 2 || evs[1].Failure != FailLimit {
		t.Fatalf("events: %+v", evs)
	}
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("read twice: %+v", evs)
	}
}

// TailLines keeps a line the window starts exactly on, and drops one it
// starts inside.
func TestTailLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	if err := os.WriteFile(p, []byte("aaaa\nbbbb\ncccc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := TailLines(p, 10); len(got) != 2 || string(got[0]) != "bbbb" {
		t.Errorf("on a line start: %q", got)
	}
	if got := TailLines(p, 8); len(got) != 1 || string(got[0]) != "cccc" {
		t.Errorf("inside a line: %q", got)
	}
}

func TestReadLinesFrom(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	add := func(s string) {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	read := func(c Cursor, limit int) ([]string, Cursor) {
		lines, c := ReadLinesFrom(p, c, limit)
		var out []string
		for _, l := range lines {
			out = append(out, string(l))
		}
		return out, c
	}

	// A line written in parts is read once whole, never lost or cut.
	add(`{"a":`)
	got, c := read(Cursor{}, 16)
	if len(got) != 0 || c != (Cursor{}) {
		t.Fatalf("partial: %q %+v", got, c)
	}
	add("1}\n{\"b\"")
	if got, c = read(c, 16); !slices.Equal(got, []string{`{"a":1}`}) || c.Offset != 8 {
		t.Fatalf("whole: %q %+v", got, c)
	}
	add(":2}\n")
	if got, c = read(c, 16); !slices.Equal(got, []string{`{"b":2}`}) {
		t.Fatalf("rest: %q %+v", got, c)
	}

	// A line over the limit is passed, also while it is still being
	// written, and what follows it is read.
	add(strings.Repeat("x", 40))
	if got, c = read(c, 16); len(got) != 0 || !c.Skip || c.Offset != 56 {
		t.Fatalf("long, unfinished: %q %+v", got, c)
	}
	add(strings.Repeat("x", 40) + "\n" + `{"done":1}` + "\n")
	if got, c = read(c, 16); !slices.Equal(got, []string{`{"done":1}`}) || c.Skip {
		t.Fatalf("after the long line: %q %+v", got, c)
	}
	// Without a limit, every line is kept.
	if got, _ := ReadLines(p, 0); len(got) != 4 || len(got[2]) != 80 {
		t.Fatalf("no limit: %d lines", len(got))
	}
}

// Skipping a huge line holds a small buffer, not the line.
func TestReadLinesFromBounded(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	huge := bytes.Repeat([]byte("y"), 48<<20)
	if err := os.WriteFile(p, append(append(huge, '\n'), []byte(`{"event":1}`+"\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var c Cursor
	var got [][]byte
	for range 20 {
		var lines [][]byte
		lines, c = ReadLinesFrom(p, c, 64<<10)
		got = append(got, lines...)
	}
	runtime.ReadMemStats(&after)
	if len(got) != 1 || string(got[0]) != `{"event":1}` {
		t.Fatalf("lines: %d", len(got))
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 4<<20 {
		t.Fatalf("allocated %d MiB to skip a 48 MiB line", alloc>>20)
	}
	// Many lines come back over several reads, none lost.
	lines := strings.Repeat(strings.Repeat("z", 1023)+"\n", 10<<10)
	if err := os.WriteFile(p, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	c, n, calls := Cursor{}, 0, 0
	for ; calls < 10 && c.Offset < int64(len(lines)); calls++ {
		var batch [][]byte
		batch, c = ReadLinesFrom(p, c, 4<<20)
		n += len(batch)
	}
	if n != 10<<10 || calls < 2 {
		t.Fatalf("%d lines in %d reads", n, calls)
	}
}
