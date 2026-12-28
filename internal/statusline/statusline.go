// Package statusline implements `aims statusline`, Claude Code's status line
// command: it shows the account a session runs on and records the plan usage
// Claude Code reports, so aims can switch accounts before a limit is hit.
package statusline

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/launch"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/claude"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Run reads Claude Code's JSON on stdin and writes one status line to w.
func Run(ctx context.Context, w io.Writer) error {
	raw, _ := launch.ReadStdin(300*time.Millisecond, false)
	cfg, err := config.Load()
	if err != nil {
		// A broken config must not break every Claude Code session's status line.
		fmt.Fprintln(w, "aims: config error")
		return nil
	}
	name := cfg.ProfileForHomeEnv(claude.ID, os.Getenv("CLAUDE_CONFIG_DIR"))
	generation, supplied := os.LookupEnv(config.GenerationVar(claude.ID))
	changedProfile := supplied && name == ""
	if name != "" {
		expected := cfg.Tools[claude.ID].Profiles[name].Generation
		if (supplied || expected != "") && generation != expected {
			name, changedProfile = "", true
		}
	}
	windows := claude.ParseStatusLine(raw)
	if name != "" && len(windows) > 0 {
		seen := config.LoadStateFor(cfg).Get(claude.ID, name)
		if windows = profiles.Latest(seen.Usage, windows, func() bool { return answeredSince(raw, name, seen.Usage) }); changed(seen.Usage, windows) {
			profiles.LiftContradicted(cfg, claude.ID, name, seen)
			_ = profiles.RecordUsage(claude.ID, name, windows, "statusline", cfg)
		}
	}

	var parts []string
	if changedProfile {
		parts = append(parts, "aims: profile changed; restart via aims")
	}
	home := os.Getenv("CLAUDE_CONFIG_DIR")
	if home == "" || name != "" && !profiles.Private(cfg.Tools[claude.ID].Profiles[name], tools.Get(claude.ID).Layout())("settings.json") {
		// Shared settings were installed once in the hub; their saved command
		// belongs to that integration home, including Windows hard-link shims.
		home = profiles.HubHome(cfg, tools.Get(claude.ID)).Dir
	}
	if chain := cfg.Status.CommandForHome(home); !changedProfile && chain != "" && !claude.IsAimsStatusLine(chain) {
		if out := runChain(ctx, chain, raw); out != "" {
			parts = append(parts, out)
		}
	}
	if name != "" {
		parts = append(parts, segment(ctx, cfg, name, windows, claude.ModelOf(raw)))
	}
	fmt.Fprintln(w, strings.Join(parts, "  "))
	return nil
}

// answeredSince reports whether the session behind raw got an answer after
// the stored reading. A merged one carries the time of its oldest part.
func answeredSince(raw []byte, name string, stored *config.Usage) bool {
	at := stored.At
	if u := config.LoadState().Get(claude.ID, name).Usage; u != nil && u.At.After(at) {
		at = u.At
	}
	return claude.LastAnswer(raw).After(at)
}

// changed limits writes: the status line refreshes every few seconds.
func changed(prev *config.Usage, next []tool.Window) bool {
	if prev == nil || time.Since(prev.At) > time.Minute {
		return true
	}
	if len(prev.Windows) != len(next) {
		return true
	}
	matched := make([]bool, len(prev.Windows))
	for _, w := range next {
		found := false
		for i, p := range prev.Windows {
			if !matched[i] && p.ID == w.ID && p.Label == w.Label &&
				p.PercentUnknown == w.PercentUnknown && p.Limited == w.Limited &&
				math.Abs(p.Percent-w.Percent) < 1 && p.ResetsAt.Equal(w.ResetsAt) {
				found = true
				matched[i] = true
				break
			}
		}
		if !found {
			return true
		}
	}
	return false
}

const (
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	red    = "\x1b[31m"
	reset  = "\x1b[0m"
)

// segment is aims' part of the line, as short as it can be while still
// answering "which account, how much is left, what happens at the limit":
//
//	work ▰▱▱▱▱  11% · 7d 47% · auto → personal
//	work ▰▰▰▰▱  82% ↻1h20m · 7d 61% · auto → personal
//	work ▰▰▰▰▰  97% ↻54m · 7d 61% → personal
//	work Fable limited ↻2d ▰▱▱▱▱  11% · 7d 47% → personal
//	work ▰▱▱▱▱  11% · 7d 47% · pinned
//
// The arrow names the account the session moves to; a pinned session, or
// one Claude Code was started for without aims, stays where it is.
func segment(ctx context.Context, cfg *config.Config, name string, windows []tool.Window, model string) string {
	other := ""
	for _, n := range cfg.Tools[claude.ID].Order {
		if p := cfg.Tools[claude.ID].Profiles[n]; n != name && (p == nil || !p.Held) {
			other = n
			break
		}
	}
	return render(cfg, name, windows, config.LoadStateFor(cfg).Get(claude.ID, name), sessionMode(), other, func() string {
		return profiles.Choose(ctx, cfg, config.LoadStateFor(cfg), tools.Get(claude.ID), "", []string{name}, model).Name
	}, config.Now(), os.Getenv("NO_COLOR") == "", model)
}

// sessionMode is how aims started the session; "" when it did not.
func sessionMode() profiles.Mode {
	if m := os.Getenv(profiles.ModeVar); m != "" {
		return profiles.Mode(m)
	}
	if os.Getenv(profiles.RunVar) != "" {
		return profiles.Watched // an aims from before ModeVar
	}
	return ""
}

func render(cfg *config.Config, name string, windows []tool.Window, ps *config.ProfileState, mode profiles.Mode, other string, next func() string, now time.Time, color bool, model string) string {
	paint := func(c, s string) string {
		if !color {
			return s
		}
		return c + s + reset
	}
	level := func(w tool.Window) string {
		switch {
		case w.Percent >= cfg.ThresholdFor(claude.ID, name, w.Label):
			return red
		case w.Percent >= 70:
			return yellow
		}
		return green
	}
	parts := []string{paint(bold, name)}
	limited := false
	if profiles.CooldownActive(cfg, claude.ID, name, ps, now) {
		limited = true
		duration := profiles.Duration(ps.Until.Sub(now))
		mark := paint(red, "limited") + paint(dim, " ↻"+duration)
		if ps.Reason == "busy" {
			mark = paint(yellow, "retry in") + paint(dim, " "+duration)
		}
		parts = append(parts, mark)
	}
	if why, until := profiles.ModelLimited(cfg, claude.ID, name, ps, model, now); why != "" {
		limited = true
		mark := paint(red, model+" limited")
		if !until.IsZero() {
			mark += paint(dim, " ↻"+profiles.Duration(until.Sub(now)))
		}
		parts = append(parts, mark)
	}
	var tail []string
	for _, w := range windows {
		if w.PercentUnknown {
			text := paint(dim, w.Label+" —")
			if w.Limited {
				limited = true
				text = paint(dim, w.Label+" ") + paint(red, "limited")
			}
			tail = append(tail, text)
			continue
		}
		c := level(w)
		var p string
		if w.Label == "5h" {
			cells := int(w.Percent/20 + 0.5)
			cells = max(0, min(cells, 5))
			p = paint(c, strings.Repeat("▰", cells)) + paint(dim, strings.Repeat("▱", 5-cells)) + "  " + paint(c, fmt.Sprintf("%.0f%%", w.Percent))
		} else {
			p = paint(dim, w.Label+" ") + paint(c, fmt.Sprintf("%.0f%%", w.Percent))
		}
		if w.Percent >= 70 && w.ResetsAt.After(now) {
			p += paint(dim, " ↻"+profiles.Duration(w.ResetsAt.Sub(now)))
		}
		if w.Percent >= cfg.ThresholdFor(claude.ID, name, w.Label) {
			limited = true
		}
		if w.Label == "5h" {
			parts = append(parts, p)
		} else {
			tail = append(tail, p)
		}
	}
	out := strings.Join(parts, " ")
	if len(tail) > 0 {
		out += paint(dim, " · ") + strings.Join(tail, paint(dim, " · "))
	}
	tag := ""
	switch mode {
	case profiles.Watched:
		if limited {
			if n := next(); n != "" {
				return out + paint(yellow, " → "+n)
			}
		}
		tag = "auto"
		if other != "" {
			tag += " → " + other
		}
	case profiles.Pinned:
		tag = "pinned"
	case profiles.Unwatched:
		tag = "auto off"
	default:
		tag = "not via aims"
	}
	return out + paint(dim, " · "+tag)
}

var chainTimeout = 3 * time.Second

const (
	chainCacheTTL      = 10 * time.Minute
	maxChainCacheBytes = 16 << 10
)

// runChain runs the user's previous status line command with the same input.
func runChain(ctx context.Context, chain string, input []byte) string {
	ctx, cancel := context.WithTimeout(ctx, chainTimeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/d", "/s", "/c", chain)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", chain)
	}
	cmd.Stdin = strings.NewReader(string(input))
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	line := strings.TrimRight(string(out), " \t\r\n")
	if err != nil {
		cached, updated := readChainCache(chainCachePath(chain))
		if age := time.Since(updated); age >= 0 && age < chainCacheTTL {
			return cached
		}
	} else if line != "" && len(line) <= maxChainCacheBytes {
		path := chainCachePath(chain)
		if cached, _ := readChainCache(path); cached != line {
			_ = fsx.WritePrivateFile(path, []byte(line))
		}
	}
	return line
}

func chainCachePath(chain string) string {
	return filepath.Join(config.Home(), "statusline-chain", fmt.Sprintf("%x", sha256.Sum256([]byte(chain))))
}

func readChainCache(path string) (string, time.Time) {
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxChainCacheBytes {
		return "", time.Time{}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxChainCacheBytes+1))
	if err != nil || len(b) == 0 || len(b) > maxChainCacheBytes {
		return "", time.Time{}
	}
	return string(b), info.ModTime()
}
