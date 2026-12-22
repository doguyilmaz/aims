package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/doguyilmaz/aims/internal/analytics"
)

type tokensIn struct {
	Days     int    `json:"days,omitempty" jsonschema:"calendar days up to and including today, 1-366; default: today, or the whole conversation with session"`
	Group    string `json:"group,omitempty" jsonschema:"model (default), provider, account, project, session or app"`
	Provider string `json:"provider,omitempty" jsonschema:"claude, codex, kiro, grok, agy (Antigravity) or opencode; default: all"`
	Session  string `json:"session,omitempty" jsonschema:"one conversation, by the id its own tool gives it"`
}

// tokensOut is the part of `aims tokens --json` that answers the question.
type tokensOut struct {
	From, Through, Group string
	Total                analytics.Metric
	Groups               []analytics.Metric
	GroupsOmitted        int `json:",omitempty"`
	Notes                []string
}

// tokenRows is how many groups an answer lists, the largest first.
const tokenRows = 20

func tokensTool(ctx context.Context, _ *mcp.CallToolRequest, in tokensIn) (*mcp.CallToolResult, any, error) {
	q := analytics.Query{Days: in.Days, Group: cmp.Or(in.Group, "model"), Provider: in.Provider, Session: in.Session}
	if q.Session == "" {
		q.Days = cmp.Or(q.Days, 1)
	}
	report, err := analytics.Read(ctx, q)
	if err != nil {
		return fail(err)
	}
	if !report.Settings.Enabled {
		return fail(errors.New("local analytics is off; the user can turn it on with: aims tokens enable"))
	}
	shown := min(len(report.Groups), tokenRows)
	out := tokensOut{From: report.From, Through: report.Through, Group: report.Group, Total: report.Total,
		Groups: report.Groups[:shown], GroupsOmitted: len(report.Groups) - shown, Notes: report.Notes}
	raw, err := json.Marshal(out)
	if err != nil {
		return fail(err)
	}
	r := text(string(raw))
	r.StructuredContent = out
	return r, nil, nil
}
