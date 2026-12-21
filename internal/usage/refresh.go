package usage

import (
	"context"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Refresh reads limits without a model prompt, from every provider or the one
// filter names. A named provider is asked now, every provider only once its
// refresh interval has passed, unless force. Claude keeps its minimum
// interval and any wait it asked for. each runs one account's read, to show
// its progress and outcome; nil runs it silently.
func Refresh(ctx context.Context, filter string, force bool, each func(label string, read func() (tool.Probe, error)) error) error {
	if each == nil {
		each = func(_ string, read func() (tool.Probe, error)) error {
			_, err := read()
			return err
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	readUsage := profiles.ReadUsage
	if filter == "" && !force {
		readUsage = profiles.ReadUsageIfDue
	}
	for _, id := range tools.IDs() {
		a := tools.Get(id)
		if filter != "" && filter != string(id) || profiles.Bin(a) == "" {
			continue
		}
		for _, n := range cfg.Tools[id].Order {
			if err := each(string(id)+"/"+n, func() (tool.Probe, error) { return readUsage(ctx, cfg, a, n) }); err != nil {
				return err
			}
		}
	}
	switch _, core := tools.Parse(filter); {
	case core:
		return nil
	case filter != "":
		_, err = meter.Refresh(ctx, filter)
	case force:
		_, err = meter.RefreshNow(ctx)
	default:
		_, err = meter.Refresh(ctx)
	}
	return err
}
