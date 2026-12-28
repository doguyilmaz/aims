package analytics

import (
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/profiles"
)

func TestLiveTokensRequireUniqueRunEvidence(t *testing.T) {
	now := time.UnixMilli(9000000)
	start := now.Add(-time.Minute)
	id := key("same")
	launch := profiles.OpenSession{Tool: "claude", Profile: "personal", PID: 42, Started: start, Conversation: "same"}
	span := func(name string, from, until int64) interval {
		return interval{Event: Event{Session: id, Provider: "claude", Account: name, From: start.UnixMilli() + from, Until: start.UnixMilli() + until}, PID: 42, Started: start.UnixMilli()}
	}
	work, personal := span("work", 0, 20000), span("personal", 20000, 70000)
	row := func(dt int64) *record {
		return &record{Provider: "claude", Session: id, At: start.UnixMilli() + dt, Counts: Counts{Input: 10, Read: 30, Write: 5, Output: 15, Reasoning: 6}}
	}
	agent, child, other := row(400), row(420), row(440)
	agent.Agent = true
	child.Parent = id
	child.Session = key("child")
	other.Provider = "codex"
	rows := []*record{row(-1), row(0), agent, child, other, row(20000), row(60001)}
	measure := func(events []interval, sessions ...profiles.OpenSession) []Live {
		var report Report
		report.live(sessions, rows, ownership{"claude" + id: events}, now)
		return report.Live
	}
	events := []interval{work, personal}
	got := measure(events, launch)[0]
	if got.Tokens == nil || *got.Tokens != 120 || got.Partial || got.Agents != 2 || got.LastTokenAt != start.UnixMilli()+20000 {
		t.Fatalf("totals across switch: %+v", got)
	}
	overlap := measure([]interval{work, personal, work}, launch)[0]
	if overlap.Tokens == nil || *overlap.Tokens != 60 || !overlap.Partial {
		t.Fatalf("overlap: %+v", overlap)
	}
	wrongPID, wrongStart, unknown := launch, launch, launch
	wrongPID.PID++
	wrongStart.Started = start.Add(-time.Second)
	unknown.Conversation = ""
	for _, group := range [][]Live{measure(nil, launch), measure(events, wrongPID), measure(events, wrongStart), measure(events, unknown), measure(events, launch, wrongPID)} {
		for _, l := range group {
			if l.Tokens != nil || l.LastTokenAt != 0 {
				t.Fatalf("unproven total: %+v", l)
			}
		}
	}
}

func TestLiveManySessions(t *testing.T) {
	now := time.Unix(12345, 0)
	open := make([]profiles.OpenSession, 200)
	var rows []*record
	own := ownership{}
	for i := range open {
		id := string(rune('A' + i))
		s := profiles.OpenSession{Tool: "codex", Profile: "work", Conversation: id, PID: i + 1, Started: now.Add(-time.Hour)}
		open[i] = s
		own["codex"+key(id)] = []interval{{Event: Event{From: s.Started.UnixMilli(), Until: now.UnixMilli(), Account: s.Profile}, PID: s.PID, Started: s.Started.UnixMilli()}}
		rows = append(rows, &record{Provider: "codex", Session: key(id), At: now.UnixMilli() - 1, Counts: Counts{Input: int64(i + 1)}})
	}
	var report Report
	report.live(open, rows, own, now)
	if len(report.Live) != len(open) {
		t.Fatal(len(report.Live))
	}
	for _, l := range report.Live {
		if l.Tokens == nil || *l.Tokens != int64(l.PID) {
			t.Fatalf("crossed counters: %+v", l)
		}
	}
}
