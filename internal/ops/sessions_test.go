package ops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

// ownRun makes a run directory this process owns, as supervise does.
func ownRun(t *testing.T) string {
	t.Helper()
	if err := os.MkdirAll(profiles.RunsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp(profiles.RunsDir(), "run-")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, filepath.Join(root, "owner.lock"), strconv.Itoa(os.Getpid()))
	return dir
}

func TestSessionsReport(t *testing.T) {
	testutil.Sandbox(t)
	b, _ := json.Marshal(Sessions())
	if !strings.Contains(string(b), `"schemaVersion":1`) || !strings.Contains(string(b), `"sessions":[]`) {
		t.Fatalf("no sessions: %s", b)
	}
	dir := ownRun(t)
	testutil.Write(t, filepath.Join(dir, tool.EventsFile), `{"prompt":"MY SECRET PROMPT"}`+"\n")
	profiles.Track(profiles.OpenSession{Tool: "claude", Profile: "work", Mode: profiles.Watched, Dir: "/src", Started: time.Now(), RunDir: dir,
		State: profiles.Waiting, StateSince: time.Now(), Waiting: &profiles.WaitingFor{On: "personal", At: time.Now().Add(time.Hour)}, Conversation: "s-1"})
	t.Cleanup(profiles.Untrack)
	b, _ = json.Marshal(Sessions())
	for _, want := range []string{`"pid":` + strconv.Itoa(os.Getpid()), `"state":"waiting"`, `"waiting":{"on":"personal"`, `"conversation":"s-1"`, `"lastActivity":`, `"stateSince":`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "runDir") || strings.Contains(string(b), "procStart") {
		t.Fatalf("the report shows more than it should: %s", b)
	}
}
