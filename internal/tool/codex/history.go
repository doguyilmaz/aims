package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.LastResumer = (*Adapter)(nil)

type HistoryEntry struct {
	ID        string
	Name      string
	UpdatedAt int64
}

func History(ctx context.Context, h tool.Home, cwd, search string, accountOnly bool) ([]HistoryEntry, error) {
	params := map[string]any{"cwd": cwd, "limit": 50, "sortKey": "updated_at", "currentAccountOnly": accountOnly}
	if search != "" {
		params["searchTerm"] = search
	}
	return threads(ctx, h, params)
}

func threads(ctx context.Context, h tool.Home, params map[string]any) ([]HistoryEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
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

// elsewhere reports whether args make codex look on another server, or for the
// conversations of another model provider, than its app-server here does.
func elsewhere(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		switch name, _, _ := strings.Cut(a, "="); name {
		case "--remote", "--cloud", "--oss", "--local-provider", "--profile", "-p":
			return true
		}
		if strings.Contains(a, "model_provider=") {
			return true
		}
	}
	return false
}

// ResumeLast looks where codex itself does: exec resume also takes headless
// conversations, and --all those of every folder.
func (*Adapter) ResumeLast(ctx context.Context, h tool.Home, dir string, args []string) []string {
	cmd, i := command(args)
	exec := cmd == "exec" || cmd == "e"
	if exec {
		next, j := command(args[i+1:])
		cmd, i = next, i+1+j
	}
	if cmd != "resume" && (exec || cmd != "fork") || !tool.HasFlag(args[i:], "--last") || elsewhere(args) {
		return args
	}
	params := map[string]any{"limit": 1, "sortKey": "updated_at", "currentAccountOnly": false}
	if !tool.HasFlag(args[i:], "--all") {
		params["cwd"] = SessionDir(dir, args)
	}
	if exec || tool.HasFlag(args[i:], "--include-non-interactive") {
		params["sourceKinds"] = []string{"cli", "vscode", "exec", "appServer"}
	}
	rows, err := threads(ctx, h, params)
	if err != nil || len(rows) == 0 || !tool.ValidSessionID(rows[0].ID) {
		return args
	}
	out := append(slices.Clone(args[:i+1]), rows[0].ID)
	out = append(out, anyAccount(h.Bin, args)...)
	for j, a := range args[i+1:] {
		if a == "--" {
			return append(out, args[i+1+j:]...)
		}
		if !slices.Contains(resumeFlags, a) {
			out = append(out, a)
		}
	}
	return out
}
