package cli

import (
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/ops"
)

// aims clear offers accounts with a saved mark, a model's own included, and
// not those only a reading keeps out.
func TestMarked(t *testing.T) {
	out := false
	for name, c := range map[string]struct {
		p    ops.ProfileStatus
		want bool
	}{
		"nothing":            {ops.ProfileStatus{Usable: true}, false},
		"limited":            {ops.ProfileStatus{Until: time.Now(), MarkedBy: "a session"}, true},
		"login died":         {ops.ProfileStatus{Reasons: []string{"login expired"}}, true},
		"logged out":         {ops.ProfileStatus{LoggedIn: &out}, false},
		"a model":            {ops.ProfileStatus{Usable: true, ModelLimits: []ops.ModelLimit{{Model: "Fable", MarkedBy: "a session"}}}, true},
		"a model by reading": {ops.ProfileStatus{Usable: true, ModelLimits: []ops.ModelLimit{{Model: "Fable"}}}, false},
	} {
		if got := marked(c.p); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
