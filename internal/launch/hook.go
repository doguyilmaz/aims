package launch

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Hook records what a hook of tool id says on stdin, for the supervisor of the
// session it runs in. Outside such a session it does nothing.
func Hook(id string) {
	dir := os.Getenv(profiles.RunVar)
	a, ok := tools.Parse(id)
	if dir == "" || !ok {
		return
	}
	h, ok := a.(tool.Hooker)
	if !ok {
		return
	}
	raw, _ := ReadStdin(2*time.Second, false)
	ev, ok := h.HookEvent(raw)
	if !ok {
		return
	}
	if ev.Started {
		if b, err := os.ReadFile(filepath.Join(dir, tool.ExpectedFile)); err == nil && ev.Session != strings.TrimSpace(string(b)) {
			_ = tool.RecordEvent(dir, tool.SessionEvent{Session: ev.Session})
			_, _ = os.Stdout.Write(h.HoldPrompt("aims: the original conversation did not resume. Message blocked."))
			return
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, tool.HoldFile)); err == nil && ev.Started {
		ev.HeldFor = strings.TrimSpace(string(b))
		if err := tool.RecordEvent(dir, ev); err == nil {
			_, _ = os.Stdout.Write(h.HoldPrompt("aims: moving this conversation to " + ev.HeldFor + "; your message goes along"))
		}
		return
	}
	_ = tool.RecordEvent(dir, ev)
}
