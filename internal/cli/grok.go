package cli

// aims grok starts Grok on a Grok profile. Grok's accounts change only at
// launch: a running session stays on the profile it started on.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/ui"
)

const grokID = "grok"

// grokRefreshWait bounds the usage read a launch makes when the cached one is
// missing or old, so Grok starts soon either way.
const grokRefreshWait = 5 * time.Second

func newGrokCmd() *cobra.Command {
	return &cobra.Command{
		Use:                grokID + " [args...]",
		Short:              "Start Grok (" + grokID + "@<profile> pins it)",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runGrok(cmd.Context(), "", args)
		},
	}
}

// runGrok starts grok with args on profile pinned, or on the profile
// pickMeterProfile chooses; with no profiles, on Grok's own login.
func runGrok(ctx context.Context, pinned string, args []string) error {
	m, _ := meter.ProfiledMeter(grokID)
	bin := meter.BinPath(m)
	if bin == "" {
		ui.Error(fmt.Errorf("%s is not installed", m.Title()))
		return exitCode(127)
	}
	store, err := meter.LoadStore()
	if err != nil {
		return err
	}
	var env []string
	name := pinned
	if name == "" && len(store.Of(grokID).Order) > 0 {
		if name, err = chooseGrok(ctx, m); err != nil {
			return err
		}
	}
	if name != "" {
		if env, _, err = meter.ProfileEnv(m, name); err != nil {
			ui.Error(err)
			return exitCode(2)
		}
	}
	code, err := proc.RunAttached(bin, args, env, "")
	if err != nil {
		ui.Error(err)
	}
	return exitCode(code)
}

// chooseGrok reads the profiles from the cache, refreshing the readings that
// are missing or old first, and says why when it passes the active one over.
func chooseGrok(ctx context.Context, m meter.Profiled) (string, error) {
	if due := meter.Due(m.ID()); len(due) > 0 {
		c, cancel := context.WithTimeout(ctx, grokRefreshWait)
		_, _ = meter.Refresh(c, due...)
		cancel()
	}
	ms, err := meterStatuses(m)
	if err != nil || len(ms) == 0 {
		return "", err
	}
	name, note, warn := pickMeterProfile(ms[0])
	switch {
	case warn:
		ui.Warn("%s", note)
	case note != "":
		ui.Info("%s", note)
	}
	return name, nil
}

// pickMeterProfile is the profile a session starts on: the active one when it
// is usable, else the first usable one in order, else the active one anyway.
// note says why when it is not the active one, or that none is usable (warn).
func pickMeterProfile(t meterToolStatus) (name, note string, warn bool) {
	if len(t.Profiles) == 0 {
		return "", "", false
	}
	active := t.Profiles[0]
	for _, p := range t.Profiles {
		if p.Name == t.Active {
			active = p
			break
		}
	}
	if active.Usable {
		return active.Name, "", false
	}
	for _, p := range t.Profiles {
		if p.Name != active.Name && p.Usable {
			return p.Name, fmt.Sprintf("%s: %s is %s, so this session uses %s", t.ID, active.Name, unusableText(active), p.Name), false
		}
	}
	return active.Name, fmt.Sprintf("%s: no account looks usable; %s is %s, starting on it anyway", t.ID, active.Name, unusableText(active)), true
}

func unusableText(p meterProfileStatus) string {
	if len(p.Reasons) > 0 {
		return strings.Join(p.Reasons, ", ")
	}
	if p.UsageError != "" {
		return "awaiting a successful usage check"
	}
	return "not logged in"
}
