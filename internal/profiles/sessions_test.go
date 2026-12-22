package profiles

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

// runDir makes the directory of one start of a run whose owner.lock holds
// owner, as supervise does.
func runDir(t *testing.T, owner int) string {
	t.Helper()
	root, err := os.MkdirTemp(mkdir(t, RunsDir()), "run-")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(root, "owner.lock"), strconv.Itoa(owner))
	return dir
}

func mkdir(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeRecord leaves a session record as another aims would.
func writeRecord(t *testing.T, file int, r sessionRecord) string {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(mkdir(t, sessionsDir()), strconv.Itoa(file)+".json")
	testutil.Write(t, path, string(b))
	return path
}

// deadPID is the pid of a process that has exited.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if proc.Alive(cmd.Process.Pid) {
		t.Skip("the pid was reused at once")
	}
	return cmd.Process.Pid
}

func TestTrackWritesPrivateRecord(t *testing.T) {
	testutil.Sandbox(t)
	dir := runDir(t, os.Getpid())
	Track(OpenSession{Tool: "claude", Profile: "work", Mode: Watched, Dir: "/src", Started: time.Now(), RunDir: dir, State: Idle})
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(sessionsDir()); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("sessions folder: %v %v", fi.Mode(), err)
		}
	}
	var r sessionRecord
	if err := json.Unmarshal([]byte(testutil.Read(t, sessionFile())), &r); err != nil {
		t.Fatal(err)
	}
	if r.PID != os.Getpid() || r.Run != dir {
		t.Fatalf("record: %+v", r)
	}
	if _, ok := proc.StartTime(os.Getpid()); ok && r.ProcStart == 0 {
		t.Fatal("the record does not say when its aims started")
	}
	Untrack()
	if _, err := os.Stat(sessionFile()); !os.IsNotExist(err) {
		t.Fatal("Untrack left the record")
	}
}

func TestTrackNarrowsAnOlderSessionsFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes")
	}
	testutil.Sandbox(t)
	if err := os.MkdirAll(sessionsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sessionsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	Track(OpenSession{Tool: "claude", Profile: "work", Mode: Pinned, Started: time.Now()})
	t.Cleanup(Untrack)
	if fi, _ := os.Stat(sessionsDir()); fi.Mode().Perm() != 0o700 {
		t.Fatalf("sessions folder stays %v", fi.Mode().Perm())
	}
}

func TestOpenSessionsDropsStaleRecords(t *testing.T) {
	testutil.Sandbox(t)
	self, started := os.Getpid(), time.Now().Add(-time.Hour)
	start, startKnown := proc.StartTime(self)
	base := OpenSession{Tool: "claude", Profile: "work", Mode: Watched, Started: started}

	dead := deadPID(t)
	deadRec := base
	deadRec.PID = dead
	deadFile := writeRecord(t, dead, sessionRecord{OpenSession: deadRec})

	// The file names one aims, the record another.
	misnamed := base
	misnamed.PID = self
	misnamedFile := writeRecord(t, self+1_000_000, sessionRecord{OpenSession: misnamed})

	var reusedFile string
	if startKnown {
		// Another aims had this pid and died: this process is not it.
		reused := base
		reused.PID = self
		reusedFile = writeRecord(t, self, sessionRecord{OpenSession: reused, Run: runDir(t, self), ProcStart: start + 1})
	}
	if got := OpenSessions(); len(got) != 0 {
		t.Fatalf("stale records are listed: %+v", got)
	}
	for _, f := range []string{deadFile, misnamedFile, reusedFile} {
		if _, err := os.Stat(f); f != "" && !os.IsNotExist(err) {
			t.Fatalf("stale record kept: %s", f)
		}
	}
}

func TestOpenSessionsChecksTheRunDirectory(t *testing.T) {
	testutil.Sandbox(t)
	self := os.Getpid()
	start, _ := proc.StartTime(self)
	rec := func(run string) sessionRecord {
		return sessionRecord{OpenSession: OpenSession{PID: self, Tool: "claude", Profile: "work", Mode: Watched, Started: time.Now(), State: Running}, Run: run, ProcStart: start}
	}
	outside := filepath.Join(t.TempDir(), "run-x", "1")
	mkdir(t, outside)
	testutil.Write(t, filepath.Join(filepath.Dir(outside), "owner.lock"), strconv.Itoa(self))
	for name, run := range map[string]string{
		"outside the runs folder": outside,
		"owned by another aims":   runDir(t, self+1),
		"missing":                 filepath.Join(RunsDir(), "run-gone", "1"),
		"none":                    "",
		"relative":                "runs/run-x/1",
	} {
		path := writeRecord(t, self, rec(run))
		if got := OpenSessions(); len(got) != 0 {
			t.Errorf("%s: listed %+v", name, got)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s: the record of a live aims was removed", name)
		}
	}
	good := runDir(t, self)
	writeRecord(t, self, rec(good))
	got := OpenSessions()
	if len(got) != 1 || got[0].RunDir != good || got[0].State != Running {
		t.Fatalf("a session in its own run: %+v", got)
	}

	// Between two tools it has none.
	moving := rec("")
	moving.State, moving.Moving = Moving, &MovingTo{To: "personal", Why: MoveLimit}
	writeRecord(t, self, moving)
	if got := OpenSessions(); len(got) != 0 {
		t.Errorf("moving to an account without a run: %+v", got)
	}
	moving.Moving.Tool = "codex"
	writeRecord(t, self, moving)
	if got := OpenSessions(); len(got) != 1 || got[0].Moving == nil || got[0].Moving.Tool != "codex" {
		t.Errorf("moving to another tool: %+v", got)
	}
}

func TestOpenSessionsKeepsLegacyAndStripsUnwatchedState(t *testing.T) {
	testutil.Sandbox(t)
	self := os.Getpid()
	// An aims from before run directories wrote no runDir, start or state.
	writeRecord(t, self, sessionRecord{OpenSession: OpenSession{PID: self, Tool: "codex", Profile: "a", Mode: Watched, Started: time.Now()}})
	if got := OpenSessions(); len(got) != 1 || got[0].State != "" {
		t.Fatalf("legacy record: %+v", got)
	}
	writeRecord(t, self, sessionRecord{OpenSession: OpenSession{PID: self, Tool: "codex", Profile: "a", Mode: Pinned, Started: time.Now(), State: Running, Conversation: "c-1"}, Run: "/elsewhere"})
	got := OpenSessions()
	if len(got) != 1 || got[0].State != "" || got[0].Conversation != "" || got[0].RunDir != "" {
		t.Fatalf("a pinned session's state is not known: %+v", got)
	}
}

func TestLastActivityIsTheEventsTimeNeverTheirContent(t *testing.T) {
	testutil.Sandbox(t)
	self := os.Getpid()
	start, _ := proc.StartTime(self)
	started := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	dir := runDir(t, self)
	writeRecord(t, self, sessionRecord{OpenSession: OpenSession{PID: self, Tool: "claude", Profile: "work", Mode: Watched, Started: started, State: Idle, StateSince: started}, Run: dir, ProcStart: start})
	if got := OpenSessions(); len(got) != 1 || !got[0].LastActivity.Equal(started) {
		t.Fatalf("without events: %+v", got)
	}
	events := filepath.Join(dir, tool.EventsFile)
	testutil.Write(t, events, `{"session":"s-1","prompt":"MY SECRET PROMPT"}`+"\n")
	hooked := started.Add(90 * time.Minute)
	if err := os.Chtimes(events, hooked, hooked); err != nil {
		t.Fatal(err)
	}
	got := OpenSessions()
	if len(got) != 1 || !got[0].LastActivity.Equal(hooked) {
		t.Fatalf("last activity: %+v", got)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), dir) {
		t.Fatalf("the output shows the events or the run directory: %s", b)
	}
}

func TestTrackerPublishesOnlyChanges(t *testing.T) {
	testutil.Sandbox(t)
	t.Cleanup(Untrack)
	dir := runDir(t, os.Getpid())
	s := OpenSession{Tool: "claude", Profile: "work", Mode: Watched, Started: time.Now(), RunDir: dir, State: Idle}
	var tr Tracker
	if !tr.Publish(s) {
		t.Fatal("the first record is not written")
	}
	first := tr.last.StateSince
	_ = os.Remove(sessionFile())
	if tr.Publish(s) {
		t.Fatal("an unchanged state is written again")
	}
	if _, err := os.Stat(sessionFile()); !os.IsNotExist(err) {
		t.Fatal("an unchanged state touched the record")
	}
	s.Conversation = "s-1"
	if !tr.Publish(s) || !tr.last.StateSince.Equal(first) {
		t.Fatalf("a named conversation: %+v", tr.last)
	}
	s.State = Running
	if !tr.Publish(s) || tr.last.StateSince.Before(first) {
		t.Fatalf("a new state: %+v", tr.last)
	}
	s.State, s.Moving = Moving, &MovingTo{To: "personal", Why: MoveAsked}
	tr.Publish(s)
	if tr.Publish(OpenSession{Tool: "claude", Profile: "work", Mode: Watched, Started: s.Started, RunDir: dir, State: Moving, Conversation: "s-1", Moving: &MovingTo{To: "personal", Why: MoveAsked}}) {
		t.Fatal("an equal move, in a new value, is written again")
	}
	got := OpenSessions()
	if len(got) != 1 || got[0].Moving == nil || got[0].Moving.To != "personal" || got[0].Conversation != "s-1" {
		t.Fatalf("published: %+v", got)
	}
}
