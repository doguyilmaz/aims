package meter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

// grok reads Grok Build's plan usage with `grok usage --json`, which starts
// Grok's background service when it is not running.
type grok struct{}

const (
	GrokUsageUnavailable = "This Grok CLI cannot report plan usage here. Run /usage inside grok."
	GrokSignedOut        = "Grok is signed out. Run grok login to sign in."
	GrokTeamManaged      = "Grok usage limits are managed by your team."

	grokPartial = "Grok could not read all of its usage"
)

const grokReadTimeout = 30 * time.Second

func (grok) ID() string    { return "grok" }
func (grok) Title() string { return "Grok" }
func (grok) Bin() string   { return "grok" }

func (grok) OpenArgs(dirs []string, prompt string) []string {
	return append(tool.Repeat("--add-dir", dirs), "--", prompt)
}

func (grok) Read(ctx context.Context, bin string, env []string) Reading {
	ctx, cancel := context.WithTimeout(ctx, grokReadTimeout)
	defer cancel()
	out, err := run(ctx, bin, env, "usage", "--json")
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr := strings.ToLower(string(exit.Stderr))
			switch {
			case strings.Contains(stderr, "not signed in"):
				return Reading{Error: GrokSignedOut}
			case strings.Contains(stderr, "can't show your plan's usage"):
				return Reading{Error: GrokUsageUnavailable}
			}
		}
		return Reading{Error: "grok: " + err.Error()}
	}
	if strings.Contains(string(out), "managed by your team") {
		return Reading{Error: GrokTeamManaged}
	}
	return parseGrok(out)
}

func parseGrok(raw []byte) Reading {
	var doc struct {
		Status      string    `json:"status"`
		Plan        string    `json:"plan"`
		Period      string    `json:"period"`
		UsedPercent *float64  `json:"usedPercent"`
		ResetsAt    time.Time `json:"resetsAt"`
		Paid        struct {
			Mode  string  `json:"mode"`
			Used  float64 `json:"usedCents"`
			Limit float64 `json:"limitCents"`
		} `json:"payAsYouGo"`
		Partial json.RawMessage `json:"partialFailure"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Status != "ok" || (doc.UsedPercent == nil && doc.ResetsAt.IsZero()) {
		return Reading{Error: "grok did not report its plan usage"}
	}
	w := tool.Window{ID: "plan", Label: "plan", ResetsAt: doc.ResetsAt}
	if doc.Period != "" {
		w.Label = label(doc.Period)
	}
	var detail []string
	if doc.UsedPercent == nil || *doc.UsedPercent < 0 {
		w.PercentUnknown = true
		detail = append(detail, "Usage percentage not reported for this account")
	} else {
		w.Percent = *doc.UsedPercent
	}
	if p := doc.Paid; p.Used > 0 {
		switch {
		case p.Mode == "limited" && p.Limit > 0:
			detail = append(detail, fmt.Sprintf("$%.2f of $%g pay as you go", p.Used/100, p.Limit/100))
		case p.Mode == "unlimited":
			detail = append(detail, fmt.Sprintf("$%.2f pay as you go, no limit", p.Used/100))
		default:
			detail = append(detail, fmt.Sprintf("$%.2f pay as you go", p.Used/100))
		}
	}
	if len(doc.Partial) > 0 && string(doc.Partial) != "null" {
		detail = append(detail, grokPartial)
	}
	return Reading{Plan: doc.Plan, Rows: []Row{{ID: "credits", Name: "credits", Windows: []tool.Window{w}, Detail: strings.Join(detail, " · ")}}}
}
