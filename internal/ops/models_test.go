package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

const spark = "gpt-5.3-codex-spark"

func limitSpark(t *testing.T, name string) {
	t.Helper()
	cfg, _ := config.Load()
	if err := profiles.MarkLimited(cfg, "codex", name, profiles.Limit{
		ResetsAt: config.Now().Add(48 * time.Hour), By: "a session", Detail: "You've hit your usage limit for GPT-5.3-Codex-Spark. Switch to another model now",
	}); err != nil {
		t.Fatal(err)
	}
}

// A conversation is moved only where its model has room.
func TestMoveNeedsRoomForTheModel(t *testing.T) {
	holdSetup(t, "personal", "work", "spare")
	t.Cleanup(profiles.Untrack)
	cfg, _ := config.Load()
	for _, n := range []string{"personal", "work", "spare"} {
		profiles.Sync(cfg, tools.Get("codex"), n, false)
	}
	const id = "0199a213-81c0-7800-8aa1-bbab2a035a53"
	on := func(model string) {
		testutil.Write(t, filepath.Join(cfg.Dir("codex", "personal"), "sessions", "2026", "06", "01", "rollout-2026-06-01T12-00-00-"+id+".jsonl"),
			`{"type":"session_meta","payload":{"id":"`+id+`","originator":"codex-tui","thread_source":"user"}}`+"\n"+`{"type":"turn_context","payload":{"cwd":"/work","model":"`+model+`"}}`+"\n")
	}
	dir := ownRun(t)
	profiles.Track(profiles.OpenSession{Tool: "codex", Profile: "personal", Mode: profiles.Watched, Started: time.Now(), RunDir: dir, State: profiles.Idle, Conversation: id})
	limitSpark(t, "work")

	on(spark)
	if _, err := MoveSession(t.Context(), os.Getpid(), "work"); err == nil || !strings.Contains(err.Error(), "work has no room for "+spark+", which this conversation is on: "+spark+" limit for 2d") {
		t.Errorf("moved without room: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, launch.MoveFile)); !os.IsNotExist(err) {
		t.Error("a rejected move left a request")
	}
	if res, err := MoveSession(t.Context(), os.Getpid(), ""); err != nil || res.To != "spare" {
		t.Errorf("picked %q (%v)", res.To, err)
	}
	on("gpt-5.4")
	if res, err := MoveSession(t.Context(), os.Getpid(), "work"); err != nil || res.To != "work" {
		t.Errorf("another model: %q (%v)", res.To, err)
	}
}

// Status names the models an account has no room for, and still calls the
// account usable.
func TestStatusListsModelLimits(t *testing.T) {
	holdSetup(t, "work")
	limitSpark(t, "work")
	cfg, _ := config.Load()
	resets := config.Now().Add(24 * time.Hour)
	_ = config.UpdateState("codex", "work", func(ps *config.ProfileState) {
		ps.Usage = &config.Usage{At: config.Now(), Windows: []tool.Window{{Label: "7d", Percent: 20}, {Label: "Opus 7d", Percent: 99, ResetsAt: resets}, {Label: "Sonnet 7d", Percent: 5, ResetsAt: resets}},
			Groups: []tool.QuotaGroup{{Name: "GPT-5.3-Codex-Spark", Windows: []tool.Window{{Label: "7d", Percent: 100, ResetsAt: resets}}}, {Name: "Fable", Windows: []tool.Window{{Label: "7d", Percent: 40, ResetsAt: resets}}}}}
	})
	row := toolStatus(t.Context(), cfg, config.LoadStateFor(cfg), tools.Get("codex")).Profiles[0]
	var got []string
	for _, m := range row.ModelLimits {
		got = append(got, m.String())
	}
	if want := spark + " limited for 2d, Opus limited for 24h"; strings.Join(got, ", ") != want || !row.Usable {
		t.Fatalf("usable %v: %q, want %q", row.Usable, got, want)
	}
	if m := row.ModelLimits[0]; m.MarkedBy != "a session" || m.Detail == "" {
		t.Errorf("not explained: %+v", m)
	}
}
