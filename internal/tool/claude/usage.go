package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.UsageReader = (*Adapter)(nil)

// cedar_ember asks for the banked reset inventory; skip_spend drops the
// extra-usage billing block aims does not show.
const usageEndpoint = "https://api.anthropic.com/api/oauth/usage?cedar_ember=1&skip_spend=1"

const UsageInterval = 5 * time.Minute
const UsageWaitMessage = "Claude asked aims to wait before checking usage again."

var (
	versionMu sync.Mutex
	versions  = map[string]string{}
)

// claudeVersion is the version of the installed claude, such as "2.1.358", or
// "" when it cannot be read.
func claudeVersion(ctx context.Context, bin string) string {
	if bin == "" {
		return ""
	}
	versionMu.Lock()
	defer versionMu.Unlock()
	if v, ok := versions[bin]; ok {
		return v
	}
	out, code, err := proc.OutputContext(ctx, bin, []string{"--version"}, nil, 5*time.Second)
	version, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	if err != nil || code != 0 || strings.ContainsFunc(version, func(r rune) bool { return (r < '0' || r > '9') && r != '.' }) {
		version = ""
	}
	if ctx.Err() == nil {
		versions[bin] = version
	}
	return version
}

// claudeUserAgent names the installed Claude Code version as Claude Code does:
// the reset inventory is only reported to its own surface.
func claudeUserAgent(ctx context.Context, bin string) string {
	version := claudeVersion(ctx, bin)
	if version == "" {
		return ""
	}
	return "claude-cli/" + version + " (external, cli)"
}

// Usage asks only for subscription quotas. Native Claude Code remains the sole
// owner of token renewal: no refresh-token request, credential write or model
// invocation is performed, including on authentication failure.
func (*Adapter) Usage(ctx context.Context, h tool.Home) tool.Probe {
	for _, key := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"} {
		if h.ProfileEnv[key] != "" {
			return usageFailure("Claude subscription usage is unavailable for a token override; use Claude Code's /usage for this account.")
		}
	}
	_, credential, err := readOAuth(ctx, h)
	if ctx.Err() != nil {
		return usageFailure("Claude usage read cancelled.")
	}
	if err != nil {
		return usageFailure("The macOS keychain could not be read; unlock it, then retry Refresh.")
	}
	if credential == nil || credential.AccessToken == "" {
		return usageFailure("Claude usage access is unavailable; open this account in Claude Code and retry Refresh.")
	}
	var p tool.Probe
	switch now := time.Now(); {
	case credential.over(now):
		p = tool.Probe{Status: tool.ProbeLogin, Detail: "The login has ended; log in again."}
	case credential.ExpiresAt > 0 && !time.UnixMilli(credential.ExpiresAt).After(now):
		p = usageFailure("Claude usage access has expired; use this account in Claude Code, then retry Refresh. Aims did not renew the login.")
	default:
		p = fetchUsage(ctx, usageClient(), credential.AccessToken, claudeUserAgent(ctx, h.Bin))
	}
	p.LoginEnds = credential.ends()
	return p
}

func usageRest(retryAfter string, now time.Time) time.Duration {
	retryAfter = strings.TrimSpace(retryAfter)
	if seconds, err := strconv.ParseUint(retryAfter, 10, 64); err == nil {
		maxSeconds := uint64(math.MaxInt64 / int64(time.Second))
		delay := time.Duration(min(seconds, maxSeconds)) * time.Second
		return max(UsageInterval, delay)
	}
	if date, err := http.ParseTime(retryAfter); err == nil {
		return max(UsageInterval, date.Sub(now))
	}
	return 0
}

func usageClient() *http.Client {
	return &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("refused a redirect from the Claude usage endpoint")
		},
	}
}

func usageFailure(message string) tool.Probe {
	return tool.Probe{Status: tool.ProbeError, Detail: message, UsageError: message}
}

func fetchUsage(ctx context.Context, client *http.Client, token, userAgent string) tool.Probe {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, usageEndpoint, nil)
	if err != nil {
		return usageFailure("Claude usage request could not be prepared.")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("Accept", "application/json")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	response, err := client.Do(req)
	if err != nil {
		return usageFailure("Claude usage could not be refreshed; the previous measurement is retained. Retry Refresh later.")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return usageFailure("Claude usage access was rejected; open this account's /usage in Claude Code, then retry Refresh. Aims did not change the login.")
	case http.StatusTooManyRequests:
		p := usageFailure(UsageWaitMessage)
		p.UsageRateLimited = true
		p.UsageRest = usageRest(response.Header.Get("Retry-After"), time.Now())
		return p
	default:
		return usageFailure("Claude usage is temporarily unavailable; the previous measurement is retained.")
	}
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit {
		return usageFailure("Claude returned an unreadable usage response; the previous measurement is retained.")
	}
	windows, ok := parseUsage(body)
	if !ok {
		return usageFailure("Claude did not report recognized quota data; the previous measurement is retained.")
	}
	groups, resets := parseExtras(body, time.Now())
	return tool.Probe{Status: tool.ProbeOK, Windows: windows, Groups: groups, Resets: resets, UsageReported: true}
}

// parseExtras reads model-scoped weekly limits, shown beside the account but
// never used for failover, and the banked reset inventory.
func parseExtras(body []byte, now time.Time) ([]tool.QuotaGroup, *tool.ResetBalance) {
	var doc struct {
		Limits []struct {
			Kind     string   `json:"kind"`
			Percent  *float64 `json:"percent_precise"`
			ResetsAt any      `json:"resets_at"`
			Scope    *struct {
				Model *struct {
					Name string `json:"display_name"`
				} `json:"model"`
			} `json:"scope"`
		} `json:"limits"`
		Resets *struct {
			Eligible bool `json:"eligible"`
			Grants   []struct {
				ID        string    `json:"id"`
				Label     string    `json:"label"`
				Type      string    `json:"type"`
				Left      int64     `json:"resets_left"`
				Starts    time.Time `json:"starts_at"`
				Ends      time.Time `json:"ends_at"`
				Paused    bool      `json:"paused"`
				Usable    bool      `json:"usable_now"`
				GivesBack bool      `json:"gives_back_weekly"`
			} `json:"grants"`
		} `json:"cedar_ember"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil, nil
	}
	var groups []tool.QuotaGroup
	for _, l := range doc.Limits {
		if l.Kind != "weekly_scoped" || l.Scope == nil || l.Scope.Model == nil || l.Scope.Model.Name == "" || l.Percent == nil || *l.Percent < 0 {
			continue
		}
		name := l.Scope.Model.Name
		groups = append(groups, tool.QuotaGroup{ID: strings.ToLower(name), Name: name, Windows: []tool.Window{{Label: "7d", Percent: *l.Percent, ResetsAt: tool.ParseTime(l.ResetsAt)}}})
	}
	if doc.Resets == nil || !doc.Resets.Eligible {
		return groups, nil
	}
	resets := &tool.ResetBalance{Credits: []tool.ResetCredit{}}
	for _, g := range doc.Resets.Grants {
		if g.Paused || !g.Usable || g.Left <= 0 || (!g.Ends.IsZero() && !g.Ends.After(now)) {
			continue
		}
		kind := g.Type
		if g.GivesBack {
			kind = "fable"
		}
		resets.Available += g.Left
		resets.Credits = append(resets.Credits, tool.ResetCredit{ID: g.ID, Kind: kind, Status: "available", Title: g.Label, GrantedAt: g.Starts, ExpiresAt: g.Ends})
	}
	return groups, resets
}

func parseUsage(body []byte) ([]tool.Window, bool) {
	var document map[string]json.RawMessage
	if json.Unmarshal(body, &document) != nil || document == nil {
		return nil, false
	}
	var windows []tool.Window
	recognized := false
	for _, spec := range []struct{ key, label string }{
		{"five_hour", "5h"}, {"seven_day", "7d"},
		{"seven_day_sonnet", "Sonnet 7d"}, {"seven_day_opus", "Opus 7d"},
	} {
		raw, exists := document[spec.key]
		if spec.key == "seven_day" && (!exists || string(raw) == "null") {
			if fallback, found := document["seven_day_oauth_apps"]; found {
				raw, exists = fallback, true
			}
		}
		if !exists {
			continue
		}
		recognized = true
		if string(raw) == "null" {
			continue // Explicit absence is not zero usage.
		}
		var window struct {
			Utilization *float64 `json:"utilization"`
			ResetsAt    any      `json:"resets_at"`
		}
		if json.Unmarshal(raw, &window) != nil || window.Utilization == nil || math.IsNaN(*window.Utilization) || math.IsInf(*window.Utilization, 0) || *window.Utilization < 0 {
			return nil, false
		}
		reset := tool.ParseTime(window.ResetsAt)
		if window.ResetsAt != nil && reset.IsZero() {
			return nil, false
		}
		windows = append(windows, tool.Window{Label: spec.label, Percent: *window.Utilization, ResetsAt: reset})
	}
	return windows, recognized
}
