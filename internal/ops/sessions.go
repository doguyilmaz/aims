package ops

import (
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
)

// SessionsReport is `aims sessions --json`: the sessions aims started that
// still run. It is read from aims' own records alone, without asking a
// provider, and never holds what the user typed.
type SessionsReport struct {
	SchemaVersion int                    `json:"schemaVersion"`
	GeneratedAt   time.Time              `json:"generatedAt"`
	Sessions      []profiles.OpenSession `json:"sessions"`
}

// Sessions reports the open sessions, oldest first.
func Sessions() SessionsReport {
	open := profiles.OpenSessions()
	if open == nil {
		open = []profiles.OpenSession{}
	}
	return SessionsReport{SchemaVersion: 1, GeneratedAt: config.Now().UTC(), Sessions: open}
}
