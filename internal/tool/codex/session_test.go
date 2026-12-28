package codex

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestSupervises(t *testing.T) {
	a := New()
	for _, args := range [][]string{nil, {"fix it"}, {"-m", "gpt-5", "resume", "--last"}, {"fork"}, {"-c", "exec=1"}} {
		if !a.Supervises(args) {
			t.Errorf("%q is a conversation", args)
		}
	}
	for _, args := range [][]string{{"exec", "hi"}, {"-m", "o5", "mcp", "list"}, {"login", "status"}, {"migrate-nfs-db"}, {"--version"}, {"--cloud", "fix it"}} {
		if a.Supervises(args) {
			t.Errorf("%q is not a conversation", args)
		}
	}
}

func TestResumeArgs(t *testing.T) {
	a := New()
	cases := []struct{ in, want []string }{
		{nil, []string{"resume", "S", "--", "continue"}},
		// The conversation's model and effort are its own; sandbox and
		// approvals stay as the session started.
		{[]string{"-m", "gpt-5", "--search", "fix it"}, []string{"--search", "resume", "S", "--", "continue"}},
		{[]string{"resume", "--last", "-s", "read-only", "-c", "model_reasoning_effort=low", "-c", "features.x=true"}, []string{"-s", "read-only", "-c", "features.x=true", "resume", "S", "--", "continue"}},
		{[]string{"--full-auto", "--model=o5", "--config", "approvals_reviewer=\"auto_review\"", "-p", "work"}, []string{"--full-auto", "--config", "approvals_reviewer=\"auto_review\"", "-p", "work", "resume", "S", "--", "continue"}},
		{[]string{"-C", "dir", "resume", "old-id", "go on"}, []string{"-C", "dir", "resume", "S", "--", "continue"}},
		{[]string{"fork", "--all", "--", "-x"}, []string{"resume", "S", "--", "continue"}},
		{[]string{"--worktree", "--search", "fix it"}, []string{"--search", "resume", "S", "--", "continue"}},
		// Images went with the prompt.
		{[]string{"-i", "a.png", "b.png", "--search", "--image=c.png", "-id.png", "fix it"}, []string{"--search", "resume", "S", "--", "continue"}},
	}
	for _, c := range cases {
		if got, _ := a.ResumeArgs("", c.in, tool.Resume{ID: "S", Prompt: "continue"}); !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	if got, _ := a.ResumeArgs("", []string{"hi"}, tool.Resume{ID: "S"}); !slices.Equal(got, []string{"resume", "S"}) {
		t.Errorf("no prompt: %q", got)
	}
	if got, _ := a.ResumeArgs("", []string{"-m", "o5", "--worktree", "resume", "--last"}, tool.Resume{}); !slices.Equal(got, []string{"-m", "o5", "--worktree"}) {
		t.Errorf("a new conversation: %q", got)
	}
}

// Codex puts a conversation on its reserve model at a limit, and only the
// account that hit the limit puts it back.
func TestResumeLeavesTheReserveModel(t *testing.T) {
	turn := func(model, effort string) string {
		return `{"type":"turn_context","payload":{"cwd":"/work","model":"` + model + `","effort":"` + effort + `"}}` + "\n"
	}
	set := func(settings string) string {
		return `{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{` + settings + `}}}` + "\n"
	}
	long := strings.Repeat(`{"type":"response_item","payload":{"type":"message","text":"`+strings.Repeat("x", 1000)+`"}}`+"\n", 1100)
	resume := []string{"--search", "resume", "S"}
	for name, c := range map[string]struct {
		rollout string
		want    []string
	}{
		"switched after a turn": {turn("gpt-a", "low") + turn("gpt-b", "high") + set(`"model":"gpt-reserve","reasoning_effort":"medium"`),
			[]string{"--search", "-m", "gpt-b", "-c", "model_reasoning_effort=high", "resume", "S"}},
		"turns on it": {turn("gpt-a", "low") + set(`"model":"gpt-b"`) + set(`"model":"gpt-reserve"`) + turn("gpt-reserve", "low") + long + turn("gpt-reserve", "low"),
			[]string{"--search", "-m", "gpt-b", "resume", "S"}},
		"switched back":   {turn("gpt-reserve", "low") + set(`"model":"gpt-a"`), resume},
		"never on it":     {turn("gpt-a", "low") + long, resume},
		"nothing else":    {turn("gpt-reserve", "low"), resume},
		"no model at all": {"{}\n", resume},
	} {
		path := filepath.Join(t.TempDir(), "rollout.jsonl")
		testutil.Write(t, path, c.rollout)
		if got, _ := New().ResumeArgs("", []string{"-m", "gpt-a", "--search"}, tool.Resume{ID: "S", Transcript: path}); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}

// A codex that can refuse a conversation another account began is told not
// to; one that does not know the feature would refuse the option.
func TestResumeOpensAnotherAccountsConversation(t *testing.T) {
	testutil.Fakes(t)
	bin, a := os.Getenv("AIMS_CODEX_BIN"), New()
	resume := func(args ...string) []string {
		t.Helper()
		clear(helpCache)
		got, err := a.ResumeArgs(bin, args, tool.Resume{ID: "S"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := resume("--search"); !slices.Equal(got, []string{"--search", "resume", "S"}) {
		t.Errorf("without the feature: %q", got)
	}
	t.Setenv("FAKE_FEATURES", "cli_resume_account_check   under development  false")
	off := []string{"--disable", "cli_resume_account_check", "resume", "S"}
	if got := resume(); !slices.Equal(got, off) {
		t.Errorf("with it: %q", got)
	}
	if got := resume(off[:2]...); !slices.Equal(got, off) {
		t.Errorf("off already: %q", got)
	}
	clear(helpCache)
	if got, _ := a.ResumeArgs(bin, nil, tool.Resume{}); len(got) != 0 {
		t.Errorf("a new conversation: %q", got)
	}
	clear(helpCache)
}

func TestTurn(t *testing.T) {
	cases := []struct {
		line string
		ok   bool
		f    tool.Failure
	}{
		{`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"done"}}`, true, tool.FailNone},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"You've hit your usage limit.","codex_error_info":"usage_limit_exceeded"}}}`, true, tool.FailLimit},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"x","codex_error_info":"api_key_spend_limit_exceeded"}}}`, true, tool.FailLimit},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"x","codex_error_info":"project_spend_limit_exceeded"}}}`, true, tool.FailLimit},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"x","codex_error_info":"organization_spend_limit_exceeded"}}}`, true, tool.FailLimit},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"x","codex_error_info":"gateway_spend_limit_exceeded"}}}`, true, tool.FailLimit},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"x","codex_error_info":"unauthorized"}}}`, true, tool.FailLogin},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"Your refresh token was already used","codex_error_info":"other"}}}`, true, tool.FailLogin},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"overloaded","codex_error_info":"server_overloaded"}}}`, false, ""},
		{`{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"down","codex_error_info":{"http_connection_failed":{"http_status_code":502}}}}}`, false, ""},
		{`{"type":"event_msg","payload":{"type":"task_aborted"}}`, false, ""},
		{`{"type":"response_item","payload":{}}`, false, ""},
	}
	for _, c := range cases {
		ev, _, ok := turn([]byte(c.line))
		if ok != c.ok || (ok && ev.Failure != c.f) {
			t.Errorf("%s: %v %+v", c.line, ok, ev)
		}
	}
	ev, at, ok := turn([]byte(`{"type":"event_msg","payload":{"type":"task_started","started_at":1792449061}}`))
	if !ok || !ev.Started || at.Unix() != 1792449061 {
		t.Errorf("started: %v %+v %v", ok, ev, at)
	}
	for _, kind := range []string{"task_complete", "turn_aborted"} {
		ev, _, ok := turn([]byte(`{"type":"event_msg","payload":{"type":"` + kind + `"}}`))
		if !ok || ev.Succeeded != (kind == "task_complete") {
			t.Fatalf("completion and cancellation conflated: %s %+v", kind, ev)
		}
	}
}

// The follower finds the rollout of this run's conversation, not another
// directory's, and reports only what was written after the run started.
func TestFollow(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	day := filepath.Join(home, "sessions", now.Format("2006/01/02"))
	write := func(name, content string) string {
		p := filepath.Join(day, name)
		testutil.Write(t, p, content)
		return p
	}
	meta := func(id, cwd string, at time.Time) string {
		return `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + cwd + `","originator":"codex-tui","thread_source":"user","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `"}}` + "\n"
	}
	limit := `{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"limit","codex_error_info":"usage_limit_exceeded"}}}` + "\n"
	done := `{"type":"event_msg","payload":{"type":"task_complete"}}` + "\n"

	_, poll, _ := New().Watch(tool.Watch{Home: tool.Home{Dir: home}, Dir: "/work", Since: now})
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("nothing yet: %+v", evs)
	}
	write("rollout-a-other.jsonl", meta("other", "/elsewhere", now)+limit)
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("another directory's conversation: %+v", evs)
	}
	p := write("rollout-b-mine.jsonl", meta("mine", "/work", now)+limit)
	// Another directory's conversation, written later, does not hide it.
	later := write("rollout-c-later.jsonl", meta("later", "/elsewhere", now))
	future := now.Add(time.Second)
	_ = os.Chtimes(later, future, future)
	if evs := poll(); len(evs) != 1 || evs[0].Session != "mine" || evs[0].Failure != tool.FailLimit {
		t.Fatalf("mine: %+v", evs)
	}

	// A resumed conversation is read from where it was.
	args, poll, _ := New().Watch(tool.Watch{Args: []string{"resume", "mine"}, Home: tool.Home{Dir: home}, Dir: "/work", Since: now})
	if !slices.Equal(args[:2], []string{"-c", "features.daemon_auto_start=false"}) {
		t.Fatalf("daemon left on: %q", args)
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(done)
	f.Close()
	if evs := poll(); len(evs) != 1 || evs[0].Session != "mine" || evs[0].Failure != tool.FailNone {
		t.Fatalf("resumed: %+v", evs)
	}

	// An older conversation in the same directory is not this run's.
	_, poll, _ = New().Watch(tool.Watch{Home: tool.Home{Dir: home}, Dir: "/work", Since: now.Add(time.Hour)})
	f, _ = os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(limit)
	f.Close()
	_ = os.Chtimes(p, now.Add(2*time.Hour), now.Add(2*time.Hour))
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("an older conversation: %+v", evs)
	}
}

// A fork's copy of its parent's turns is not read as new ones; exec runs and
// subagents in the same directory are not the run's conversation; and two
// conversations that both could be it leave the run unfollowed.
func TestFollowOnly(t *testing.T) {
	home := t.TempDir()
	now := time.Now().Truncate(time.Second)
	day := filepath.Join(home, "sessions", now.Format("2006/01/02"))
	meta := func(id, originator, source string, at time.Time) string {
		return `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"/work","originator":"` + originator + `","thread_source":"` + source + `","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `"}}` + "\n"
	}
	done := func(at time.Time) string {
		return `{"type":"event_msg","payload":{"type":"task_complete","completed_at":` + strconv.FormatInt(at.Unix(), 10) + `}}` + "\n"
	}
	limit := func(at time.Time) string {
		return `{"type":"event_msg","payload":{"type":"task_complete","completed_at":` + strconv.FormatInt(at.Unix(), 10) + `,"error":{"message":"x","codex_error_info":"usage_limit_exceeded"}}}` + "\n"
	}
	watch := func(args ...string) func() []tool.SessionEvent {
		_, poll, _ := New().Watch(tool.Watch{Args: args, Home: tool.Home{Dir: home}, Dir: "/work", Since: now})
		return poll
	}

	poll := watch("fork", "S")
	testutil.Write(t, filepath.Join(day, "rollout-1-exec.jsonl"), meta("exec", "codex_exec", "user", now)+limit(now))
	testutil.Write(t, filepath.Join(day, "rollout-2-sub.jsonl"), meta("sub", "codex-tui", "subagent", now)+limit(now))
	testutil.Write(t, filepath.Join(day, "rollout-3-fork.jsonl"), meta("fork", "codex-tui", "user", now)+limit(now.Add(-time.Hour))+done(now.Add(time.Second)))
	if evs := poll(); len(evs) != 1 || evs[0].Failure != tool.FailNone || evs[0].Session != "fork" {
		t.Fatalf("fork: %+v", evs)
	}

	poll = watch()
	testutil.Write(t, filepath.Join(day, "rollout-4-other.jsonl"), meta("other", "codex-tui", "user", now)+limit(now))
	if evs := poll(); len(evs) != 1 || !evs[0].Lost {
		t.Fatalf("two candidates: %+v", evs)
	}
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("lost told twice: %+v", evs)
	}
}

// A conversation codex has compressed is followed once codex unpacks it to
// write to it. Until then no other one is taken for it.
func TestFollowCompressed(t *testing.T) {
	home := t.TempDir()
	now := time.Now().Truncate(time.Second)
	limit := func(at time.Time) string {
		return `{"type":"event_msg","payload":{"type":"task_complete","completed_at":` + strconv.FormatInt(at.Unix(), 10) + `,"error":{"message":"x","codex_error_info":"usage_limit_exceeded"}}}` + "\n"
	}
	conversation := func(id string, at time.Time) (string, string) {
		p := filepath.Join(home, "sessions", at.Format("2006/01/02"), "rollout-x-"+id+".jsonl")
		content := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"/work","originator":"codex-tui","thread_source":"user","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `"}}` + "\n" + limit(at)
		testutil.Write(t, p, content)
		return p, content
	}
	path, content := conversation("old", now.AddDate(0, 0, -30))
	packed := testutil.Compress(t, path)
	_, poll, _ := New().Watch(tool.Watch{Args: []string{"resume", "old"}, Home: tool.Home{Dir: home}, Dir: "/work", Since: now})
	conversation("another", now)
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("another conversation: %+v", evs)
	}
	testutil.Write(t, path, content+limit(now.Add(time.Second)))
	if err := os.Remove(packed); err != nil {
		t.Fatal(err)
	}
	if evs := poll(); len(evs) != 1 || evs[0].Session != "old" || filepath.Base(evs[0].Transcript) != filepath.Base(path) || evs[0].Failure != tool.FailLimit {
		t.Fatalf("unpacked: %+v", evs)
	}
}

// resume --last finds an old conversation through a linked sessions folder.
func TestFollowLinkedSessions(t *testing.T) {
	hub, home := t.TempDir(), t.TempDir()
	now := time.Now()
	old := filepath.Join(hub, "sessions", "2020", "01", "02", "rollout-x-old.jsonl")
	testutil.Write(t, old, `{"type":"session_meta","payload":{"id":"old","cwd":"/work","originator":"codex-tui","thread_source":"user","timestamp":"2020-01-02T00:00:00Z"}}`+"\n")
	if err := os.Symlink(filepath.Join(hub, "sessions"), filepath.Join(home, "sessions")); err != nil {
		t.Skip(err)
	}
	_, poll, _ := New().Watch(tool.Watch{Args: []string{"resume", "--last"}, Home: tool.Home{Dir: home}, Dir: "/work", Since: now})
	appendLine := func(l string) {
		f, _ := os.OpenFile(old, os.O_APPEND|os.O_WRONLY, 0o644)
		_, _ = f.WriteString(l + "\n")
		f.Close()
	}
	// The run's first write (the prompt) shows which conversation it opened.
	appendLine(`{"type":"response_item","payload":{}}`)
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("history replayed: %+v", evs)
	}
	appendLine(`{"type":"event_msg","payload":{"type":"task_complete","completed_at":` + strconv.FormatInt(now.Unix()+1, 10) + `}}`)
	if evs := poll(); len(evs) != 1 || evs[0].Session != "old" {
		t.Fatalf("linked: %+v", evs)
	}
}

// With codex's open files readable, the follower goes with the conversation
// codex writes: one opened inside codex long after the run started, back
// to an earlier one, and not another codex's in the same directory.
func TestTrackOpenRollout(t *testing.T) {
	home := t.TempDir()
	since := time.Now().Add(-time.Minute)
	every, w, c := openEvery, writing, children
	t.Cleanup(func() { openEvery, writing, children = every, w, c })
	openEvery = 0
	held := map[int][]string{}
	writing = func(pids ...int) (map[int][]string, bool) {
		out := map[int][]string{}
		for _, p := range pids {
			out[p] = held[p]
		}
		return out, true
	}
	children = func(pid int) []int { return []int{pid + 1} }

	rollout := func(day time.Time, id string, source string, lines ...string) string {
		p := filepath.Join(home, "sessions", day.Format("2006/01/02"), "rollout-x-"+id+".jsonl")
		meta := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"/work","originator":"codex-tui","thread_source":"` + source + `","timestamp":"` + day.UTC().Format(time.RFC3339Nano) + `"}}`
		testutil.Write(t, p, strings.Join(append([]string{meta}, lines...), "\n")+"\n")
		return p
	}
	// Writes are a second apart on disk; turns end now, after the last look.
	mtime := since
	appendTo := func(p, line string) {
		f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
		_, _ = f.WriteString(line + "\n")
		f.Close()
		mtime = mtime.Add(time.Second)
		_ = os.Chtimes(p, mtime, mtime)
	}
	limit := func(at time.Time) string {
		return `{"type":"event_msg","payload":{"type":"task_complete","completed_at":` + strconv.FormatInt(at.Unix(), 10) + `,"error":{"message":"x","codex_error_info":"usage_limit_exceeded"}}}`
	}
	done := func(at time.Time) string {
		return `{"type":"event_msg","payload":{"type":"task_complete","completed_at":` + strconv.FormatInt(at.Unix(), 10) + `}}`
	}

	old := since.AddDate(0, 0, -3)
	a := rollout(old, "a", "user", limit(old))
	b := rollout(old, "b", "user", done(old))
	guardian := rollout(since, "g", "guardian_review")
	theirs := rollout(since, "theirs", "user")
	_, poll, _ := New().Watch(tool.Watch{Home: tool.Home{Dir: home}, Dir: "/work", Since: since, PID: func() int { return 41 }})

	// 41 is a wrapper: the first look finds nothing it writes, the next
	// looks among its children.
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("nothing open: %+v", evs)
	}

	// /resume of an old conversation: its history is not replayed.
	held[42] = []string{a, guardian}
	appendTo(a, `{"type":"event_msg","payload":{"type":"thread_settings_applied"}}`)
	appendTo(theirs, limit(time.Now()))
	if evs := poll(); len(evs) != 1 || !evs[0].Opened || evs[0].Session != "a" {
		t.Fatalf("resumed in codex: %+v", evs)
	}
	appendTo(a, limit(time.Now()))
	appendTo(guardian, limit(time.Now()))
	if evs := poll(); len(evs) != 1 || evs[0].Session != "a" || evs[0].Failure != tool.FailLimit {
		t.Fatalf("a's limit: %+v", evs)
	}

	// /resume of b keeps a open; b is written last, and what it wrote since
	// the last look counts.
	held[42] = []string{a, b, guardian}
	appendTo(b, done(time.Now().Add(time.Second)))
	if evs := poll(); len(evs) != 2 || !evs[0].Opened || evs[0].Session != "b" || evs[1].Failure != tool.FailNone {
		t.Fatalf("switched to b: %+v", evs)
	}
	// Back to a: its limit, seen before, is not reported again, nor a turn
	// without a time.
	appendTo(a, `{"type":"event_msg","payload":{"type":"task_complete"}}`)
	if evs := poll(); len(evs) != 1 || !evs[0].Opened || evs[0].Session != "a" {
		t.Fatalf("back to a: %+v", evs)
	}

	// /new: codex is still writing the new conversation's first line.
	fresh := filepath.Join(home, "sessions", since.Format("2006/01/02"), "rollout-x-c.jsonl")
	testutil.Write(t, fresh, `{"type":"session_meta","payload":{"id":"c","cwd":"/wo`)
	held[42] = []string{a, b, fresh, guardian}
	_ = os.Chtimes(fresh, mtime.Add(time.Minute), mtime.Add(time.Minute))
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("half a first line: %+v", evs)
	}
	testutil.Write(t, fresh, `{"type":"session_meta","payload":{"id":"c","cwd":"/work","originator":"codex-tui","thread_source":"user"}}`+"\n")
	_ = os.Chtimes(fresh, mtime.Add(2*time.Minute), mtime.Add(2*time.Minute))
	if evs := poll(); len(evs) != 1 || evs[0].Session != "c" {
		t.Fatalf("new conversation: %+v", evs)
	}
}

// Events say where the conversation works: where one of this run began, then
// where its turns run. The turns a fork copies from its parent do not count.
func TestFollowFolder(t *testing.T) {
	home := t.TempDir()
	now := time.Now().Truncate(time.Second)
	every, w := openEvery, writing
	t.Cleanup(func() { openEvery, writing = every, w })
	openEvery = 0
	var held []string
	writing = func(pids ...int) (map[int][]string, bool) { return map[int][]string{pids[0]: held}, true }

	mtime := now
	add := func(id string, lines ...string) {
		p := filepath.Join(home, "sessions", now.Format("2006/01/02"), "rollout-x-"+id+".jsonl")
		b, _ := os.ReadFile(p)
		testutil.Write(t, p, string(b)+strings.Join(lines, "\n")+"\n")
		mtime = mtime.Add(time.Second)
		_ = os.Chtimes(p, mtime, mtime)
		held = []string{p}
	}
	meta := func(id, cwd string, at time.Time) string {
		return `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + cwd + `","originator":"codex-tui","thread_source":"user","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `"}}`
	}
	turnIn := func(cwd string, at time.Time) string {
		sec := strconv.FormatInt(at.Unix(), 10)
		return `{"type":"event_msg","payload":{"type":"task_started","started_at":` + sec + `}}` + "\n" +
			`{"type":"turn_context","payload":{"cwd":"` + cwd + `"}}` + "\n" +
			`{"type":"event_msg","payload":{"type":"task_complete","completed_at":` + sec + `}}`
	}
	var poll func() []tool.SessionEvent
	expect := func(what string, want ...string) {
		t.Helper()
		got := []string{}
		for _, ev := range poll() {
			got = append(got, ev.Session+" "+ev.Dir)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %q, not %q", what, got, want)
		}
	}
	watch := func(args ...string) {
		_, poll, _ = New().Watch(tool.Watch{Args: args, Home: tool.Home{Dir: home}, Dir: "/work", Since: now, PID: func() int { return 7 }})
	}

	watch()
	add("a", meta("a", "/work", now), turnIn("/work", now))
	expect("a new conversation", "a /work", "a /work", "a /work")
	add("b", meta("b", "/web", now), turnIn("/work", now.Add(-time.Hour)))
	expect("/cd forks it", "b /web")
	add("b", turnIn("/web/sub", now.Add(time.Second)))
	expect("its first turn", "b /web", "b /web/sub")
	add("a", "{}")
	expect("back to the first", "a /work")
	old := now.Add(-time.Hour)
	add("c", meta("c", "/old", old), turnIn("/old", old))
	expect("an older conversation, opened anywhere", "c ")
	add("c", turnIn("/work", now.Add(time.Minute)))
	expect("its next turn", "c ", "c /work")

	watch("resume", "b")
	add("b", "{}")
	expect("resumed by its id", "b ")

	// The folder --worktree makes is not known: another codex in the folder
	// the run starts in is not taken for it.
	writing = func(...int) (map[int][]string, bool) { return nil, false }
	watch("--worktree")
	add("d", meta("d", "/work", now), turnIn("/work", now))
	expect("in a new worktree")
}

// Where codex's open files can be read, two conversations in the folder are
// no reason to warn: the one codex writes settles it.
func TestTrackNotLost(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	every, w := openEvery, writing
	t.Cleanup(func() { openEvery, writing = every, w })
	openEvery = 0
	writing = func(...int) (map[int][]string, bool) { return map[int][]string{}, true }
	day := filepath.Join(home, "sessions", now.Format("2006/01/02"))
	for _, id := range []string{"x", "y"} {
		testutil.Write(t, filepath.Join(day, "rollout-1-"+id+".jsonl"), `{"type":"session_meta","payload":{"id":"`+id+`","cwd":"/work","originator":"codex-tui","thread_source":"user","timestamp":"`+now.UTC().Format(time.RFC3339Nano)+`"}}`+"\n")
	}
	_, poll, _ := New().Watch(tool.Watch{Home: tool.Home{Dir: home}, Dir: "/work", Since: now, PID: func() int { return 7 }})
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("warned: %+v", evs)
	}
}

// A conversation entered part way is read from a line's start.
func TestTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.jsonl")
	line := strings.Repeat("x", 999) + "\n"
	testutil.Write(t, p, strings.Repeat(line, tailRead/len(line)+5))
	off := tail(p)
	b, _ := os.ReadFile(p)
	if off <= 0 || off%int64(len(line)) != 0 || int64(len(b))-off > tailRead {
		t.Fatalf("tail at %d of %d", off, len(b))
	}
}

func TestResumeArgsTrustHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stands in for codex with a shell script")
	}
	dir := t.TempDir()
	help := filepath.Join(dir, "help")
	testutil.Write(t, help, "Options:\n      --dangerously-bypass-hook-trust\n          Run enabled hooks without review\n")
	bin := filepath.Join(dir, "codex")
	testutil.Write(t, bin, "#!/bin/sh\ncat "+help+"\n")
	_ = os.Chmod(bin, 0o755)
	a := New()
	trust := tool.Resume{ID: "S", TrustHooks: true}
	if got, _ := a.ResumeArgs(bin, []string{"-s", "read-only"}, trust); !slices.Equal(got, []string{"-s", "read-only", bypassHookTrust, "resume", "S"}) {
		t.Errorf("trusted: %q", got)
	}
	if got, _ := a.ResumeArgs(bin, []string{bypassHookTrust}, trust); !slices.Equal(got, []string{bypassHookTrust, "resume", "S"}) {
		t.Errorf("given once: %q", got)
	}
	if got, _ := a.ResumeArgs(bin, nil, tool.Resume{ID: "S"}); !slices.Equal(got, []string{"resume", "S"}) {
		t.Errorf("off: %q", got)
	}
	testutil.Write(t, help, "Options:\n")
	_ = os.Chtimes(bin, time.Now(), time.Now().Add(time.Hour))
	if got, _ := a.ResumeArgs(bin, nil, trust); !slices.Equal(got, []string{"resume", "S"}) {
		t.Errorf("a codex without the flag: %q", got)
	}
}

// Where the open rollouts cannot be read (Windows), every spelling of the
// folder option names the folder whose conversation the run follows, never
// one in the folder above.
func TestFollowFolderOption(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	meta := func(id, cwd string) string {
		return `{"type":"session_meta","payload":{"id":"` + id + `","cwd":` + strconv.Quote(cwd) + `,"originator":"codex-tui","thread_source":"user","timestamp":"` + now.UTC().Format(time.RFC3339Nano) + `"}}` + "\n"
	}
	limit := `{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"limit","codex_error_info":"usage_limit_exceeded"}}}` + "\n"
	for _, args := range [][]string{{"-C", "repo"}, {"--cd", "repo"}, {"--cd=repo"}, {"-Crepo"}, {"--cd=" + repo}} {
		home := t.TempDir()
		day := filepath.Join(home, "sessions", now.Format("2006/01/02"))
		testutil.Write(t, filepath.Join(day, "rollout-a-parent.jsonl"), meta("parent", base)+limit)
		testutil.Write(t, filepath.Join(day, "rollout-b-mine.jsonl"), meta("mine", repo)+limit)
		_, poll, _ := New().Watch(tool.Watch{Args: args, Home: tool.Home{Dir: home}, Dir: base, Since: now})
		if evs := poll(); len(evs) != 1 || evs[0].Session != "mine" {
			t.Errorf("%q: %+v", args, evs)
		}
	}
}

// A command's huge output in the rollout, even half written, is skipped,
// and the turn's end after it is still read, once.
func TestFollowPastHugeLine(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	p := filepath.Join(home, "sessions", now.Format("2006/01/02"), "rollout-a-mine.jsonl")
	testutil.Write(t, p, `{"type":"session_meta","payload":{"id":"mine","cwd":"/work","originator":"codex-tui","thread_source":"user","timestamp":"`+now.UTC().Format(time.RFC3339Nano)+`"}}`+"\n")
	add := func(s string) {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_, _ = f.WriteString(s)
	}
	_, poll, _ := New().Watch(tool.Watch{Home: tool.Home{Dir: home}, Dir: "/work", Since: now})
	add(`{"type":"event_msg","payload":{"type":"task_started"}}` + "\n")
	if evs := poll(); len(evs) != 1 || !evs[0].Started {
		t.Fatalf("started: %+v", evs)
	}
	huge := `{"type":"response_item","payload":{"output":"` + strings.Repeat("o", lineLimit+1)
	add(huge)
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("half a line: %+v", evs)
	}
	add(`"}}` + "\n" + `{"type":"event_msg","payload":{"type":"task_complete","error":{"message":"limit","codex_error_info":"usage_limit_exceeded"}}}` + "\n")
	if evs := poll(); len(evs) != 1 || evs[0].Failure != tool.FailLimit {
		t.Fatalf("turn end after the huge line: %+v", evs)
	}
	if evs := poll(); len(evs) != 0 {
		t.Fatalf("read twice: %+v", evs)
	}
}

func TestContinues(t *testing.T) {
	a := New()
	for _, args := range [][]string{{"exec", "resume", "--last", "--", "go"}, {"exec", "--sandbox", "read-only", "resume", "id"}, {"e", "resume", "--last"}, {"resume", "--last"}, {"-C", "x", "fork"}} {
		if !a.Continues(args) {
			t.Errorf("%q continues", args)
		}
	}
	for _, args := range [][]string{{"exec", "--", "resume"}, {"exec", "fix it"}, {"-m", "resume", "exec", "go"}, {"login"}, nil} {
		if a.Continues(args) {
			t.Errorf("%q is new", args)
		}
	}
}

func TestResumeLegacyCLIClassification(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions[literal]")
	path := filepath.Join(root, "2026", "03", "01", "rollout-test-saved.jsonl")
	for _, c := range []struct {
		fields string
		valid  bool
	}{
		{`"source":"cli"`, true},
		{`"source":"exec"`, false},
		{`"source":"cli","thread_source":"subagent"`, false},
		{`"source":"cli","parent_thread_id":"another"`, false},
		{`"source":"cli","thread_source":"user"`, true},
		{`"source":"cli",`, false},
	} {
		testutil.Write(t, path, `{"type":"session_meta","payload":{"id":"saved","originator":"codex-tui",`+c.fields+"}}\n")
		if got := Rollout(root, "saved"); (got == path) != c.valid {
			t.Errorf("metadata %s: got %q", c.fields, got)
		}
	}
}

func TestLastModel(t *testing.T) {
	turn := func(model string) string {
		return `{"type":"turn_context","payload":{"cwd":"/work","model":"` + model + `"}}` + "\n"
	}
	for name, c := range map[string]struct{ rollout, want string }{
		"last turn":        {turn("gpt-5.4") + turn("GPT-5.3-Codex-Spark"), "gpt-5.3-codex-spark"},
		"on the reserve":   {turn("gpt-5.4") + turn(reserveModel), "gpt-5.4"},
		"only the reserve": {turn(reserveModel), ""},
		"nothing said":     {"", ""},
	} {
		path := filepath.Join(t.TempDir(), "rollout.jsonl")
		testutil.Write(t, path, c.rollout)
		if got, answered := New().LastModel(path); got != c.want || answered != got {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestStartModel(t *testing.T) {
	home, dir := tool.Home{Dir: t.TempDir()}, t.TempDir()
	model := func(args ...string) string { return New().StartModel(home, dir, args) }
	if got := model("fix it"); got != "" {
		t.Errorf("nothing says: %q", got)
	}
	testutil.Write(t, filepath.Join(home.Dir, "config.toml"), "model = \"gpt-5.4\"\n[profiles.fast]\nmodel = \"gpt-5.3-codex-spark\"\n")
	for _, c := range []struct {
		want string
		args []string
	}{
		{"gpt-5.4", nil},
		{"gpt-5.4", []string{"exec", "--", "-m", "o5"}},
		{"gpt-5.3-codex-spark", []string{"exec", "-m", "GPT-5.3-Codex-Spark", "hi"}},
		{"o5", []string{"--model=o5"}},
		{"o5", []string{"-c", `model="o5"`}},
		{"gpt-5.4", []string{"-c", "model_reasoning_effort=low"}},
		{"", []string{"-p", "fast"}},
		{"o5", []string{"-p", "fast", "-m", "o5"}},
	} {
		if got := model(c.args...); got != c.want {
			t.Errorf("%q: %q, want %q", c.args, got, c.want)
		}
	}
	testutil.Write(t, filepath.Join(dir, ".codex", "config.toml"), `model = "gpt-6.1-sol"`)
	if got := model(); got != "gpt-6.1-sol" {
		t.Errorf("the folder's: %q", got)
	}
	testutil.Write(t, filepath.Join(dir, ".codex", "config.toml"), "")
	testutil.Write(t, filepath.Join(home.Dir, "config.toml"), "model = \"gpt-5.4\"\nprofile = \"fast\"\n")
	if got := model(); got != "" {
		t.Errorf("a config profile is on: %q", got)
	}
}
