package analytics

import (
	"math"
	"strings"
	"time"
)

// scope is one conversation with the agents it started.
type scope struct {
	id       string
	sessions map[string]bool
	rows     []*record
}

// conversation is the id in q, without the provider that a report by session
// puts before it.
func (q Query) conversation() string { return q.Session[strings.LastIndex(q.Session, "/")+1:] }

// conversation finds the records of the conversation id, which is the one its
// own tool gives it or the short one a report by session shows.
func conversation(rows []*record, id string) scope {
	s := scope{id: key(id)}
	for _, r := range rows {
		if len(id) >= 12 && strings.HasPrefix(r.Session, id) {
			s.id = r.Session
			break
		}
	}
	s.sessions = map[string]bool{s.id: true}
	for found := 0; found != len(s.sessions); {
		found = len(s.sessions)
		for _, r := range rows {
			if r.Session != "" && s.sessions[r.Parent] {
				s.sessions[r.Session] = true
			}
		}
	}
	for _, r := range rows {
		if s.sessions[r.Session] || s.sessions[r.Parent] {
			s.rows = append(s.rows, r)
		}
	}
	return s
}

// days is how many calendar days up to now the conversation spans.
func (s scope) days(now time.Time) int {
	if len(s.rows) == 0 {
		return 1
	}
	noon := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, now.Location())
	}
	first := noon(time.UnixMilli(s.rows[0].At).In(now.Location()))
	return min(max(int(math.Round(noon(now).Sub(first).Hours()/24)), 0)+1, 366)
}
