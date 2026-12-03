package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

type HistoryEntry struct {
	ID        string
	Name      string
	UpdatedAt int64
}

func History(ctx context.Context, h tool.Home, cwd, search string, accountOnly bool) ([]HistoryEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	params := map[string]any{"cwd": cwd, "limit": 50, "sortKey": "updated_at", "currentAccountOnly": accountOnly}
	if search != "" {
		params["searchTerm"] = search
	}
	out, err := rpc(ctx, h, []call{{"thread/list", params}})
	if err != nil {
		return nil, err
	}
	r := out["thread/list"]
	if r.Error != nil {
		return nil, fmt.Errorf("Codex history: %s", r.Error.Message)
	}
	var page struct{ Data []HistoryEntry }
	if err := json.Unmarshal(r.Result, &page); err != nil {
		return nil, err
	}
	return page.Data, nil
}
