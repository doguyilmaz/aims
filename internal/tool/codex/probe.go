package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

const UsageInterval = 2 * time.Minute

// savePause is how long codex keeps running after its last answer when it may
// be renewing the login.
var savePause = 2 * time.Second

// Probe asks `codex app-server` (JSON-RPC over stdio) for the account and its
// rate limits. Neither call spends tokens.
func (*Adapter) Probe(ctx context.Context, h tool.Home) tool.Probe { return probe(ctx, h, false) }

func (*Adapter) FreeProbe() {}

// Refresh is Probe that first makes codex renew the login.
func (*Adapter) Refresh(ctx context.Context, h tool.Home) tool.Probe { return probe(ctx, h, true) }

func probe(ctx context.Context, h tool.Home, refresh bool) tool.Probe {
	if h.Bin == "" {
		return tool.Probe{Status: tool.ProbeError, Detail: "codex is not installed"}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := rpc(ctx, h, []call{
		{"account/read", map[string]any{"refreshToken": refresh}},
		{"account/rateLimits/read", map[string]any{"excludeResetCreditDetails": false}},
	})
	if err != nil && res["account/read"] == nil {
		return tool.Probe{Status: tool.ProbeError, Detail: err.Error()}
	}
	return interpret(res["account/read"], res["account/rateLimits/read"])
}

type call struct {
	method string
	params any
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// rpc runs one app-server session: initialize, then each call in order.
func rpc(ctx context.Context, h tool.Home, calls []call) (map[string]*reply, error) {
	// With plugins on, every start checks each plugin marketplace with git.
	cmd, err := proc.CommandContext(ctx, h.Bin, []string{"app-server", "-c", "features.plugins=false"}, h.Env)
	if err != nil {
		return nil, err
	}
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out := map[string]*reply{}
	defer func() {
		// Codex exits when its input ends, also in the middle of a renewal. The
		// refresh token works once, so a new one it did not save is a lost login.
		wait := time.Second
		if renewing(calls, out) {
			wait = 3 * time.Second
			select {
			case <-time.After(savePause):
			case <-ctx.Done():
			}
		}
		stdin.Close()
		ended := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(ended)
		}()
		select {
		case <-ended:
			return
		case <-time.After(wait):
		case <-ctx.Done():
		}
		_ = cmd.Process.Kill()
		<-ended
	}()

	// A descendant may still hold the peer end after the native CLI exits.
	// Close our pipes on cancellation so the scanner and writer can return.
	stopClose := context.AfterFunc(ctx, func() {
		_ = stdout.Close()
		_ = stdin.Close()
	})
	defer stopClose()

	send := func(v map[string]any) error {
		v["jsonrpc"] = "2.0"
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = stdin.Write(append(b, '\n'))
		return err
	}
	if err := send(map[string]any{"id": 0, "method": "initialize", "params": map[string]any{"clientInfo": map[string]any{"name": "aims", "title": "aims", "version": "1.0.0"}}}); err != nil {
		return nil, err
	}

	next := 0
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var msg struct {
			ID *int `json:"id"`
			reply
		}
		if json.Unmarshal([]byte(line), &msg) != nil || msg.ID == nil {
			continue // notifications
		}
		if *msg.ID != next || msg.Result == nil && msg.Error == nil {
			continue
		}
		if next == 0 {
			if msg.Error != nil {
				return out, fmt.Errorf("codex app-server initialization failed: %s", msg.Error.Message)
			}
			if err := send(map[string]any{"method": "initialized"}); err != nil {
				return out, err
			}
		} else {
			r := msg.reply
			out[calls[next-1].method] = &r
		}
		if next == len(calls) {
			return out, nil
		}
		c := calls[next]
		next++
		if err := send(map[string]any{"id": next, "method": c.method, "params": c.params}); err != nil {
			return out, err
		}
	}
	if ctx.Err() != nil {
		return out, fmt.Errorf("codex app-server did not answer in time")
	}
	return out, fmt.Errorf("codex app-server closed the connection")
}

// renewing: codex was asked to renew the login, or does so by itself because
// OpenAI refused it.
func renewing(calls []call, out map[string]*reply) bool {
	if a := out["account/read"]; a != nil && a.Error == nil && gjson.GetBytes(a.Result, "account").Type == gjson.Null {
		return false // no login
	}
	return slices.ContainsFunc(calls, func(c call) bool {
		params, _ := c.params.(map[string]any)
		r := out[c.method]
		return params["refreshToken"] == true || r != nil && r.Error != nil && tool.Classify(r.Error.Message) == tool.FailLogin
	})
}

type window struct {
	UsedPercent        *float64 `json:"usedPercent"`
	ResetsAt           *int64   `json:"resetsAt"`
	WindowDurationMins *int64   `json:"windowDurationMins"`
}

func interpret(acct, limits *reply) tool.Probe {
	if acct == nil {
		return tool.Probe{Status: tool.ProbeError, Detail: "no answer from codex app-server"}
	}
	if acct.Error != nil {
		return failure(acct.Error.Message)
	}
	var a struct {
		Account *struct {
			Type     string `json:"type"`
			Email    string `json:"email"`
			PlanType string `json:"planType"`
		} `json:"account"`
		RequiresOpenaiAuth *bool `json:"requiresOpenaiAuth"`
	}
	if err := json.Unmarshal(acct.Result, &a); err != nil {
		return tool.Probe{Status: tool.ProbeError, Detail: "unexpected account answer"}
	}
	if a.Account == nil {
		if a.RequiresOpenaiAuth == nil {
			return tool.Probe{Status: tool.ProbeError, Detail: "unexpected account answer"}
		}
		if *a.RequiresOpenaiAuth {
			return tool.Probe{Status: tool.ProbeLogin, Detail: "not logged in"}
		}
		return tool.Probe{Status: tool.ProbeOK}
	}
	p := tool.Probe{Status: tool.ProbeOK, Email: a.Account.Email, Plan: a.Account.PlanType}
	if p.Plan == "" {
		p.Plan = a.Account.Type
	}
	if limits == nil {
		p.UsageError = "unavailable"
		return p
	}
	if limits.Error != nil {
		f := failure(limits.Error.Message)
		if f.Status == tool.ProbeError {
			f.Status = tool.ProbeOK // rate limits are optional (API key accounts)
		}
		f.Email, f.Plan = p.Email, p.Plan
		f.UsageError = "unavailable"
		return f
	}
	var l struct {
		OrdinaryUsageAllowed *bool `json:"ordinaryUsageAllowed"`
		RateLimits           *struct {
			Primary              *window `json:"primary"`
			Secondary            *window `json:"secondary"`
			RateLimitReachedType *string `json:"rateLimitReachedType"`
			SpendControlReached  bool    `json:"spendControlReached"`
		} `json:"rateLimits"`
	}
	if json.Unmarshal(limits.Result, &l) != nil {
		p.UsageError = "unavailable"
		return p
	}
	additionalUsage(limits.Result, &p)
	if l.RateLimits == nil && l.OrdinaryUsageAllowed == nil && len(p.Groups) == 0 && p.Resets == nil {
		p.UsageError = "unavailable"
		return p
	}
	p.UsageReported = true
	if l.OrdinaryUsageAllowed != nil && !*l.OrdinaryUsageAllowed {
		p.Status, p.Detail = tool.ProbeLimit, "usage not allowed"
	}
	if l.RateLimits == nil {
		return p
	}
	for _, w := range []struct {
		w        *window
		fallback string
	}{{l.RateLimits.Primary, "5h"}, {l.RateLimits.Secondary, "7d"}} {
		if w.w == nil {
			continue
		}
		win := w.w.usageWindow(w.fallback)
		p.Windows = append(p.Windows, win)
	}
	if l.RateLimits.SpendControlReached {
		p.Status, p.Detail = tool.ProbeLimit, "spend limit reached"
	}
	if l.RateLimits.RateLimitReachedType != nil {
		p.Status = tool.ProbeLimit
		p.Detail = strings.ReplaceAll(*l.RateLimits.RateLimitReachedType, "_", " ")
	}
	return p
}

func (w *window) usageWindow(fallback string) tool.Window {
	win := tool.Window{Label: label(w.WindowDurationMins, fallback), PercentUnknown: w.UsedPercent == nil}
	if w.UsedPercent != nil {
		win.Percent = *w.UsedPercent
	}
	if w.ResetsAt != nil && *w.ResetsAt > 0 {
		win.ResetsAt = time.Unix(*w.ResetsAt, 0).UTC()
	}
	return win
}

func failure(msg string) tool.Probe {
	switch tool.Classify(msg) {
	case tool.FailLogin:
		return tool.Probe{Status: tool.ProbeLogin, Detail: msg}
	case tool.FailLimit:
		return tool.Probe{Status: tool.ProbeLimit, Detail: msg}
	}
	return tool.Probe{Status: tool.ProbeError, Detail: msg}
}

func label(mins *int64, fallback string) string {
	if mins == nil || *mins <= 0 {
		return fallback
	}
	m := *mins
	switch {
	case m%1440 == 0:
		return fmt.Sprintf("%dd", m/1440)
	case m%60 == 0:
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dm", m)
}
