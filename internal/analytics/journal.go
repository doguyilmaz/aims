package analytics

import (
	"os"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
)

type Event struct {
	Provider, Account, Session, Reason string
	From, Until                        int64
}
type interval struct {
	Event
	PID     int
	Started int64
	Binding string
}

// Watch is best effort. A failed write leaves a gap, never a routing decision.
type Watch struct{ current interval }

func binding(p *config.Profile, revision string) string {
	if p == nil || p.Purge != nil || p.Generation == "" && p.CreatedAt == "" {
		return ""
	}
	return hash(p.Generation + "|" + p.CreatedAt + "|" + revision)
}
func (w *Watch) Observe(id tool.ID, name, session, reason string, p *config.Profile, revision string, started, from time.Time) {
	if !tool.ValidSessionID(session) {
		w.Close()
		return
	}
	if w.current.Session == key(session) && w.current.Account == name {
		return
	}
	w.Close()
	if fsx.Stat(path("settings.json")) == nil {
		return
	}
	i := interval{Event: Event{Provider: string(id), Account: name, Session: key(session), From: from.UnixMilli(), Reason: reason}, PID: os.Getpid(), Started: started.UnixMilli(), Binding: binding(p, revision)}
	if update(i, false) {
		w.current = i
	}
}
func (w *Watch) Close() {
	if w.current.Session == "" {
		return
	}
	update(w.current, true)
	w.current = interval{}
}
func update(i interval, closeRun bool) bool {
	release, err := lock("journal", 25*time.Millisecond)
	if err != nil {
		return false
	}
	defer release()
	v, err := settings()
	if err != nil || !v.Enabled {
		return false
	}
	var events []interval
	if _, err = read("events.json", &events); err != nil {
		return false
	}
	if closeRun {
		for j := len(events) - 1; j >= 0; j-- {
			if events[j] == i {
				events[j].Until = max(time.Now().UnixMilli(), events[j].From+1)
				return write("events.json", events) == nil
			}
		}
		return false
	}
	events = append(events, i)
	return write("events.json", events[max(0, len(events)-10000):]) == nil
}

const openEnd int64 = 1<<63 - 1

type ownership map[string][]interval

func owners(events []interval, open []profiles.OpenSession, cfg *config.Config, state config.State, now int64) ownership {
	result := ownership{}
	for _, i := range events {
		if i.Until == 0 {
			for _, a := range open {
				if a.PID == i.PID && a.Started.UnixMilli() == i.Started && a.Profile == i.Account && string(a.Tool) == i.Provider && key(a.Conversation) == i.Session {
					// Future rows are filtered before assignment. Keep the
					// evidence stable across reads while the same process is alive.
					if i.From <= now {
						i.Until = openEnd
					}
				}
			}
		}
		id := tool.ID(i.Provider)
		if t := cfg.Tools[id]; t == nil || i.Binding == "" || binding(t.Profiles[i.Account], state.Get(id, i.Account).AccountRevision) != i.Binding {
			i.Account = ""
		}
		result[i.Provider+i.Session] = append(result[i.Provider+i.Session], i)
	}
	return result
}
func (o ownership) owner(r *record) (interval, bool) {
	var match interval
	for _, i := range o[r.Provider+r.Session] {
		if i.From <= r.At && i.Until > r.At {
			if match.Account != "" || i.Account == "" {
				return interval{}, false
			}
			match = i
		}
	}
	return match, match.Account != ""
}

func (o ownership) account(r *record) string {
	if r.profile != "" {
		return r.profile
	}
	if i, ok := o.owner(r); ok {
		return r.Provider + "/" + i.Account
	}
	return "Unassigned"
}
