package meter

import (
	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/tool"
)

// Spent lists the row's windows that are at their limit now, which th sets.
func (r Row) Spent(th config.Thresholds) []tool.Window {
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
