package meter

import (
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

// Spent lists the row's windows that keep the tool from working now: those at
// their limit, which th sets, unless the limit is for some models only.
func (r Row) Spent(th config.Thresholds) []tool.Window {
	if r.SomeModels {
		return nil
	}
	now := config.Now()
	var out []tool.Window
	for _, w := range r.Windows {
		full := w.Limited || !w.PercentUnknown && w.Percent >= th.For(w.Label)
		if full && (w.ResetsAt.IsZero() || w.ResetsAt.After(now)) {
			out = append(out, w)
		}
	}
	return out
}
