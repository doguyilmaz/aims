package usage

import (
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func TestSnapshotSaysHowOldAnAccountsReadingIs(t *testing.T) {
	testutil.Sandbox(t)
	clock, now := config.Now, time.Now().UTC()
	t.Cleanup(func() { config.Now = clock })
	config.Now = func() time.Time { return now }
	ages := map[string]time.Duration{"just-read": 0, "within": 5 * time.Minute, "past": 5*time.Minute + time.Second, "ahead": -time.Hour}
	if _, err := config.Update(func(c *config.Config) error {
		for name := range ages {
			c.Tools["claude"].Profiles[name] = &config.Profile{}
			c.Tools["claude"].Order = append(c.Tools["claude"].Order, name)
		}
		c.Tools["claude"].Profiles["never"] = &config.Profile{}
		c.Tools["claude"].Order = append(c.Tools["claude"].Order, "never")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name, age := range ages {
		if err := config.UpdateState("claude", name, func(p *config.ProfileState) {
			p.Usage = &config.Usage{At: now.Add(-age), Windows: []tool.Window{{Label: "5h", Percent: 1}}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Load("claude")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		seconds int64
		due     bool
	}{"just-read": {0, false}, "within": {300, false}, "past": {301, true}, "ahead": {0, true}}
	for _, r := range s.Providers[0].Rows {
		if r.ID == "never" {
			if r.AgeSeconds != nil || !r.RefreshDue {
				t.Errorf("an account never read: %+v", r)
			}
			continue
		}
		if w := want[r.ID]; r.AgeSeconds == nil || *r.AgeSeconds != w.seconds || r.RefreshDue != w.due {
			t.Errorf("%s: age %v, due %v, want %+v", r.ID, r.AgeSeconds, r.RefreshDue, w)
		}
	}
}
