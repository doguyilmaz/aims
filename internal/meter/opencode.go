package meter

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

// opencode asks the OpenCode background server, which holds the login, for
// the budgets of the workspace it is signed in to.
type opencode struct{}

// OpenCodeSignedOut: the store is signed in to no OpenCode Console workspace.
const OpenCodeSignedOut = "OpenCode is not signed in to OpenCode Console. Run opencode auth login to sign in."

func (opencode) ID() string    { return "opencode" }
func (opencode) Title() string { return "OpenCode" }
func (opencode) Bin() string   { return "opencode" }

func (opencode) OpenArgs(_ []string, prompt string) []string { return []string{"--prompt", prompt} }

func (o opencode) Read(ctx context.Context, bin string, env []string) Reading {
	return o.read(ctx, bin, env)
}

// read asks for the limits, with flags before the command.
func (opencode) read(ctx context.Context, bin string, env []string, flags ...string) Reading {
	out, err := run(ctx, bin, env, append(flags, "api", "GET", "/api/experimental/usage/limits")...)
	if err != nil {
		return Reading{Error: "opencode: " + err.Error()}
	}
	return parseOpenCode(out)
}

func parseOpenCode(raw []byte) Reading {
	var signedOut struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &signedOut) == nil && string(signedOut.Data) == "null" {
		return Reading{Error: OpenCodeSignedOut}
	}
	var doc struct {
		Data struct {
			Workspace struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"workspace"`
			Go *struct {
				Rolling *openCodeMeter `json:"rolling"`
				Weekly  *openCodeMeter `json:"weekly"`
				Monthly *openCodeMeter `json:"monthly"`
			} `json:"go"`
			Budgets []struct {
				ID       string   `json:"id"`
				Limit    *float64 `json:"limit"`
				Spent    *float64 `json:"spent"`
				Per      string   `json:"per"`
				Coverage string   `json:"coverage"`
				ResetsAt int64    `json:"resetsAt"`
				Models   []struct {
					ID       string   `json:"modelID"`
					Provider string   `json:"providerID"`
					Name     string   `json:"name"`
					Spent    *float64 `json:"spent"`
				} `json:"models"`
			} `json:"budgets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || (doc.Data.Budgets == nil && doc.Data.Go == nil) {
		return Reading{Error: "OpenCode did not report its budgets"}
	}
	var r Reading
	if ws := doc.Data.Workspace; ws.ID != "" {
		// Console budgets belong to the workspace: it is the account.
		r.Account = &Account{Team: opaque("opencode", "workspace", ws.ID)}
		if ws.Name != "" {
			r.Account.Name = "workspace " + ws.Name
		}
	}
	if g := doc.Data.Go; g != nil {
		row := Row{ID: "go", LimitKind: "go", Name: doc.Data.Workspace.Name + " · Go"}
		// The IDs key the usage history.
		for _, p := range []struct {
			id, label string
			m         *openCodeMeter
		}{{"rolling", "5h", g.Rolling}, {"7d", "7d", g.Weekly}, {"month", "month", g.Monthly}} {
			if p.m == nil {
				continue
			}
			w := tool.Window{ID: p.id, Label: p.label, PercentUnknown: p.m.Percent == nil, Limited: p.m.Limited}
			if p.m.Percent != nil {
				w.Percent = *p.m.Percent
			}
			if p.m.ResetsAt > 0 {
				w.ResetsAt = time.UnixMilli(p.m.ResetsAt).UTC()
			}
			row.Windows = append(row.Windows, w)
		}
		r.Rows = append(r.Rows, row)
	}
	for i, b := range doc.Data.Budgets {
		if b.Limit == nil || *b.Limit < 0 {
			return Reading{Error: "OpenCode did not report a valid budget limit"}
		}
		limit := *b.Limit
		w := tool.Window{Label: label(b.Per), PercentUnknown: b.Spent == nil || limit == 0, Limited: limit == 0}
		if !w.PercentUnknown {
			w.Percent = pct(*b.Spent, limit)
		}
		if w.Label == "set" || w.Label == "" {
			w.Label = "budget"
		}
		if b.ResetsAt > 0 {
			w.ResetsAt = time.UnixMilli(b.ResetsAt).UTC()
		}
		id := b.ID
		if id == "" {
			id = fmt.Sprintf("budget/%d", i)
		}
		some, scope := b.Coverage == "models", ""
		if some {
			scope = " · some models only"
		}
		if b.Per == "model" && len(b.Models) > 0 {
			for _, m := range b.Models {
				mw := w
				mw.Percent = 0
				mw.PercentUnknown = m.Spent == nil || limit == 0
				var amount *Amount
				detail := fmt.Sprintf("$%g budget per model", limit)
				if m.Spent != nil {
					amount = &Amount{Used: *m.Spent, Limit: limit, Unit: "USD"}
					detail = fmt.Sprintf("$%.2f of $%g per model", *m.Spent, limit)
					if limit > 0 {
						mw.Percent = pct(*m.Spent, limit)
					}
				}
				r.Rows = append(r.Rows, Row{LimitKind: "console", ID: id + "/" + m.Provider + "/" + m.ID, Name: doc.Data.Workspace.Name + " · " + m.Name, Windows: []tool.Window{mw}, Detail: detail + scope, Amount: amount, SomeModels: some})
			}
		} else {
			detail := fmt.Sprintf("$%g budget", limit)
			var amount *Amount
			if b.Spent != nil {
				amount = &Amount{Used: *b.Spent, Limit: limit, Unit: "USD"}
				detail = fmt.Sprintf("$%.2f of $%g", *b.Spent, limit)
			}
			if limit == 0 {
				detail += " · $0 budget blocks spend"
			}
			r.Rows = append(r.Rows, Row{LimitKind: "console", ID: id, Name: doc.Data.Workspace.Name, Windows: []tool.Window{w}, Detail: detail + scope, Amount: amount, SomeModels: some})
		}
	}
	if len(r.Rows) == 0 {
		r.Rows = []Row{{ID: "workspace", Name: doc.Data.Workspace.Name, Windows: []tool.Window{}, Detail: "No Console budgets or Go allowance reported"}}
	}
	return r
}

type openCodeMeter struct {
	Percent  *float64 `json:"percent"`
	Limited  bool     `json:"limited"`
	ResetsAt int64    `json:"resetsAt"`
}
