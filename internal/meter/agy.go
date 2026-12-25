package meter

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/tool"
)

// agy is Google Antigravity's CLI. `agy usage` (1.5.22+) reads the quota
// without a conversation and reports a missing login instead of signing in.
type agy struct{}

func (agy) ID() string    { return "agy" }
func (agy) Title() string { return "Antigravity" }
func (agy) Bin() string   { return "agy" }

func (agy) OpenArgs(dirs []string, prompt string) []string {
	return append(tool.Repeat("--add-dir", dirs), "-i", prompt)
}

const agyReadTimeout = 20 * time.Second

const (
	AgySignedOut = "Antigravity is signed out. Run agy to sign in."
	AgyTooOld    = "Update Antigravity (agy update) to 1.5.22 or newer to show its limits."
	AgyVerify    = "Google asks you to verify this account for Antigravity. Open agy to verify it."
	AgyNoQuota   = "agy did not report its quota"

	agyUnmetered = "No metered limit"
)

func (agy) Read(ctx context.Context, bin string, env []string) Reading {
	ctx, cancel := context.WithTimeout(ctx, agyReadTimeout)
	defer cancel()
	v, err := run(ctx, bin, env, "--version")
	if err != nil {
		return Reading{Error: "agy: " + err.Error()}
	}
	if !agyHasUsage(string(v)) {
		return Reading{Error: AgyTooOld}
	}
	out, err := run(ctx, bin, env, "usage", "--json")
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr := strings.ToLower(string(exit.Stderr))
			switch {
			case strings.Contains(stderr, "verify your account"):
				return Reading{Error: AgyVerify}
			case strings.Contains(strings.ToLower(firstLine(exit.Stderr)), "sign in"):
				return Reading{Error: AgySignedOut}
			}
			if msg := strings.TrimPrefix(firstLine(exit.Stderr), "Error: "); msg != "" {
				return Reading{Error: "agy: " + msg}
			}
		}
		return Reading{Error: "agy: " + err.Error()}
	}
	return parseAgy(out)
}

func agyHasUsage(version string) bool {
	parts := strings.SplitN(strings.TrimSpace(version), ".", 3)
	if len(parts) < 3 {
		return false
	}
	var n [3]int
	for i, p := range parts {
		end := strings.IndexFunc(p, func(r rune) bool { return r < '0' || r > '9' })
		if end == 0 {
			return false
		}
		if end > 0 {
			p = p[:end]
		}
		n[i], _ = strconv.Atoi(p)
	}
	return n[0] > 1 || n[0] == 1 && (n[1] > 5 || n[1] == 5 && n[2] >= 22)
}

func parseAgy(raw []byte) Reading {
	var doc struct {
		Command struct {
			Data struct {
				Groups []struct {
					ID          string      `json:"id"`
					Name        string      `json:"name"`
					Description string      `json:"description"`
					Buckets     []agyBucket `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Command.Data.Groups) == 0 {
		return Reading{Error: AgyNoQuota}
	}
	var r Reading
	enabled, measured := 0, 0
	for _, g := range doc.Command.Data.Groups {
		row := Row{ID: g.ID, Name: g.Name, Models: agyModels(g.Description)}
		if row.ID == "" {
			row.ID = g.Name
		}
		if len(g.Buckets) == 0 {
			row.Detail = agyUnmetered
		}
		slices.SortStableFunc(g.Buckets, func(a, b agyBucket) int {
			return cmp.Compare(agyWindowRank(label(a.Window)), agyWindowRank(label(b.Window)))
		})
		var counts []string
		for _, b := range g.Buckets {
			// agy turns a window off for a plan without it: no limit to show.
			if b.Disabled {
				continue
			}
			enabled++
			w := tool.Window{ID: b.ID, Label: label(b.Window), PercentUnknown: true}
			if b.Remaining != nil && *b.Remaining >= 0 && *b.Remaining <= 1 {
				w.Percent, w.PercentUnknown = pct(1-*b.Remaining, 1), false
			}
			// An unused group reports the Unix epoch: no window is running.
			if b.ResetTime.Unix() > 0 {
				w.ResetsAt = b.ResetTime
			}
			counted := w.PercentUnknown && b.Count != ""
			if counted {
				counts = append(counts, fmt.Sprintf("%s: %s left", w.Label, b.Count))
				n, err := b.Count.Float64()
				w.Limited = err == nil && n <= 0
			}
			if !w.PercentUnknown || !w.ResetsAt.IsZero() || counted {
				measured++
			}
			row.Windows = append(row.Windows, w)
		}
		if len(counts) > 0 {
			row.Detail = strings.Join(counts, " · ")
		}
		r.Rows = append(r.Rows, row)
	}
	// A reading that measured nothing would replace the last good numbers.
	if enabled > 0 && measured == 0 {
		return Reading{Error: AgyNoQuota}
	}
	return r
}

type agyBucket struct {
	ID        string      `json:"id"`
	Window    string      `json:"window"`
	Remaining *float64    `json:"remaining_fraction"`
	Count     json.Number `json:"remaining_amount"` // instead of the fraction, without the total
	ResetTime time.Time   `json:"reset_time"`
	Disabled  bool        `json:"disabled"`
}

// agyModels reads the models of a group from its description, "Models within
// this group: Gemini Neon, Gemini Carbon".
func agyModels(description string) []string {
	_, list, ok := strings.Cut(description, "Models within this group:")
	if !ok {
		return nil
	}
	var out []string
	for m := range strings.SplitSeq(list, ",") {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out
}

// agy lists the weekly bucket first; rows show the shortest window first.
func agyWindowRank(label string) int {
	if i := slices.Index([]string{"5h", "1d", "7d", "month"}, label); i >= 0 {
		return i
	}
	return 4
}

func firstLine(b []byte) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return line
}
