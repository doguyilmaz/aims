package tool

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Failure is why a run failed, when it matters to aims.
type Failure string

const (
	FailNone  Failure = ""
	FailLogin Failure = "login"
	// FailLimit: the plan's usage limit; it lasts until the window resets.
	FailLimit Failure = "limit"
	// FailBusy: a short-lived rate limit (429, too many requests), which on
	// a team plan can be the organization's and says nothing about the plan.
	FailBusy Failure = "busy"
)

// These are only ever applied to error output an Analyzer extracted, never to
// prompts or model text, so plain status codes are safe to match.
var (
	loginRe = regexp.MustCompile(`(?i)please run /login|oauth token (?:has expired|revoked)|invalid api key|not logged in|could not be refreshed|refresh token (?:was|has been) (?:already used|revoked)|sign in again|signing in again|log out and sign in|authentication required|run codex login|unauthori[sz]ed|\b401\b|token_expired|login (?:has )?reached its time limit|your account is on hold|has disabled claude subscription access`)
	limitRe = regexp.MustCompile(`(?i)you(?:'|’)ve (?:hit|reached) your (?:\w+(?:'|’)s )?(?:shared budget|(?:monthly |individual )?(?:usage |session |weekly |5-hour |spend |(?-i:[A-Z][a-z]+) (?:[\d.]+ )?)?limit)|hit your usage limit|usage limit reached|usage limit for|(?:5-hour|weekly|session|opus) limit|limit reached|quota exceeded|spend cap|out of (?:usage )?credits|out of extra usage|credit balance is too low|\b(?:opus|sonnet|haiku|fable|mythos)(?: [\d.]+)? (?:now )?(?:requires|uses) usage credits|reached its spend limit|to use codex with your chatgpt plan, upgrade to`)
	// A limit of one model, not of the account: modelRe names it, Claude's by
	// family and Codex's by the limit's name, newModelRe may be a model aims
	// does not know.
	modelRe    = regexp.MustCompile(`(?i)\b(opus|sonnet|haiku|fable|mythos) (?:[\d.]+ )?(?:(?:weekly )?limit|(?:now )?(?:requires|uses) usage credits)|out of usage credits\b.* to keep using (opus|sonnet|haiku|fable|mythos)\b|usage limit for (.+?)\. switch to another model`)
	newModelRe = regexp.MustCompile(`(?i)you(?:'|’)ve (?:hit|reached) your (?-i:[A-Z][a-z]+) (?:[\d.]+ )?limit`)
	busyRe     = regexp.MustCompile(`(?i)rate[ _-]?limit(?:ed|[ _-]exceeded|_error)?|too many requests|\b429\b`)
)

// Classify maps provider error text to a Failure.
func Classify(text string) Failure {
	switch {
	case strings.TrimSpace(text) == "":
		return FailNone
	case loginRe.MatchString(text):
		return FailLogin
	case limitRe.MatchString(text):
		return FailLimit
	case busyRe.MatchString(text):
		return FailBusy
	}
	return FailNone
}

var (
	weeklyRe   = regexp.MustCompile(`(?i)\bweekly\b|\bweek\b|7-day|seven[- ]day`)
	fiveHourRe = regexp.MustCompile(`(?i)5-hour|five[- ]hour|\b5h\b|\bsession limit\b`)
)

// limitLine is the first line of text that reports a limit, the run's own
// result: an "approaching weekly limit" warning further down stderr does not
// make a five-hour limit weekly.
func limitLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if limitRe.MatchString(line) {
			return line
		}
	}
	return ""
}

// ModelLimit reports whether the limit in text is one model's: the account's
// other models work.
func ModelLimit(text string) bool {
	return LimitedModel(text) != "" || newModelRe.MatchString(limitLine(text))
}

// LimitedModel names the model whose own limit text reports, as Modeler does:
// "Fable", "gpt-5.3-codex-spark". It is "" for a limit of the account, and
// for a model aims does not know, which cannot be told from other words.
func LimitedModel(text string) string {
	m := modelRe.FindStringSubmatch(limitLine(text))
	switch {
	case m == nil:
		return ""
	case m[3] != "":
		return strings.ToLower(m[3])
	}
	family := m[1] + m[2]
	return strings.ToUpper(family[:1]) + strings.ToLower(family[1:])
}

// LimitWindow reads which usage window a limit message is about: "7d" for
// the weekly limit, "5h" for the five-hour one (Claude Code calls it the
// session limit), "" when it does not say or names one model's own limit.
func LimitWindow(text string) string {
	switch line := limitLine(text); {
	case ModelLimit(text):
		return ""
	case weeklyRe.MatchString(line):
		return "7d"
	case fiveHourRe.MatchString(line):
		return "5h"
	}
	return ""
}

var (
	epochRe   = regexp.MustCompile(`\|(\d{10})\b`)
	clockRe   = regexp.MustCompile(`(?i)(?:resets?|try again)(?: at)? (\d{1,2})(?::(\d{2}))?\s*([ap]m)\b`)
	dateRe    = regexp.MustCompile(`(?i)(?:resets?|try again)(?: at)? (jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]* (\d{1,2})(?:st|nd|rd|th)?,?(?: (\d{4}),?)?(?: at)? (\d{1,2})(?::(\d{2}))?\s*([ap]m)\b`)
	durRe     = regexp.MustCompile(`(?i)try again in ((?:\d+\s*(?:days?|d|hours?|h|minutes?|mins?|m)\b[\s,]*(?:and\s+)?)+)`)
	durPartRe = regexp.MustCompile(`(?i)(\d+)\s*(days?|d|hours?|h|minutes?|mins?|m)\b`)
)

const months = "janfebmaraprmayjunjulaugsepoctnovdec"

// ResetTime reads when a limit lifts from a provider message: Claude Code's
// "usage limit reached|<epoch>", "resets 5pm" and "resets Oct 9 at 11am",
// Codex's "try again at 3:14 PM", "try again at Nov 2nd, 2026 3:14 PM" and
// "try again in 2 days 3 hours". Zero when it says nothing, and for the limit
// of one model that aims cannot name (LimitedModel).
func ResetTime(text string, now time.Time) time.Time {
	if ModelLimit(text) && LimitedModel(text) == "" {
		return time.Time{}
	}
	if m := epochRe.FindStringSubmatch(text); m != nil {
		if sec, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			if t := time.Unix(sec, 0); t.After(now) {
				return t
			}
		}
	}
	if m := dateRe.FindStringSubmatch(text); m != nil {
		day, _ := strconv.Atoi(m[2])
		if h, mins, ok := clock(m[4], m[5], m[6]); ok && day >= 1 && day <= 31 {
			local := now.Local()
			year, _ := strconv.Atoi(m[3])
			if year == 0 {
				year = local.Year()
			}
			month := time.Month(strings.Index(months, strings.ToLower(m[1]))/3 + 1)
			t := time.Date(year, month, day, h, mins, 0, 0, local.Location())
			if justPassed(t, now) || m[3] == "" && justPassed(t.AddDate(-1, 0, 0), now) {
				return now.Add(time.Minute)
			}
			if m[3] == "" && !t.After(now) {
				t = t.AddDate(1, 0, 0)
			}
			if t.After(now) {
				return t
			}
		}
	}
	if m := clockRe.FindStringSubmatch(text); m != nil {
		if h, mins, ok := clock(m[1], m[2], m[3]); ok {
			local := now.Local()
			t := time.Date(local.Year(), local.Month(), local.Day(), h, mins, 0, 0, local.Location())
			if justPassed(t, now) || justPassed(t.AddDate(0, 0, -1), now) {
				return now.Add(time.Minute)
			}
			if !t.After(now) {
				t = t.AddDate(0, 0, 1)
			}
			return t
		}
	}
	if m := durRe.FindStringSubmatch(text); m != nil {
		var d time.Duration
		for _, p := range durPartRe.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.Atoi(p[1])
			switch u := strings.ToLower(p[2]); {
			case strings.HasPrefix(u, "d"):
				d += time.Duration(n) * 24 * time.Hour
			case strings.HasPrefix(u, "h"):
				d += time.Duration(n) * time.Hour
			default:
				d += time.Duration(n) * time.Minute
			}
		}
		if d > 0 {
			return now.Add(d)
		}
	}
	return time.Time{}
}

// justPassed reports whether a reset is over by moments: the messages leave out
// the seconds, so one read within its minute names a time already past, not
// tomorrow's.
func justPassed(t, now time.Time) bool {
	return !t.After(now) && now.Sub(t) < 5*time.Minute
}

// clock reads a 12-hour time: "3", "14", "PM" is 15:14.
func clock(h, m, ampm string) (hour, mins int, ok bool) {
	hour, _ = strconv.Atoi(h)
	mins, _ = strconv.Atoi(m)
	if hour < 1 || hour > 12 || mins > 59 {
		return 0, 0, false
	}
	hour %= 12
	if strings.EqualFold(ampm, "pm") {
		hour += 12
	}
	return hour, mins, true
}

// Activity says whether a run demonstrably did something with side effects.
type Activity int

const (
	// ActivityUnknown: the output format hides tool calls.
	ActivityUnknown Activity = iota
	ActivityNone
	ActivitySome
)

// Analyzer watches a headless run line by line and reports the provider's
// error and whether a tool ran, without reading the prompt or the model's text.
type Analyzer interface {
	Line(stderr bool, line string)
	// ResultFailed: a structured final result reported failure, whatever the exit code.
	ResultFailed() bool
	ErrorText() string
	Activity() Activity
	// FinalText is the answer of a structured run, or "".
	FinalText() string
}

// Coded is an Analyzer that reads why a run failed, and when a limit lifts,
// from codes in the output instead of the wording.
type Coded interface {
	Failure() (Failure, time.Time)
}

// OptionValue returns the value of a --flag in args (before any "--").
func OptionValue(args []string, name, def string) string {
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return def
}

// HasFlag reports whether args contain flag before any "--".
func HasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == flag {
			return true
		}
	}
	return false
}

// Tail keeps the last Max non-empty lines.
type Tail struct {
	Max   int
	lines []string
}

// Add appends a line, dropping the oldest beyond Max.
func (t *Tail) Add(line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	t.lines = append(t.lines, line)
	if t.Max > 0 && len(t.lines) > t.Max {
		t.lines = t.lines[len(t.lines)-t.Max:]
	}
}

func (t *Tail) String() string { return strings.Join(t.lines, "\n") }

// Arity is how many values an option takes.
type Arity int

const (
	ArgNone Arity = iota
	ArgRequired
	ArgOptional
	ArgVariadic
)

// optionLine matches an option in a CLI's help: "  -r, --resume [value]",
// "  --add-dir <directories...>", "      --search".
var optionLine = regexp.MustCompile(`^\s+((?:-{1,2}[\w-]+)(?:, -{1,2}[\w-]+)*)(?: ([<\[][^>\]]*[>\]](?:\.\.\.)?))?`)

// ParseOptions reads which options take a value from a CLI's help text.
func ParseOptions(help string) map[string]Arity {
	out := map[string]Arity{}
	for line := range strings.SplitSeq(help, "\n") {
		m := optionLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		kind := ArgNone
		switch v := m[2]; {
		case v == "":
		case strings.Contains(v, "..."):
			kind = ArgVariadic
		case strings.HasPrefix(v, "<"):
			kind = ArgRequired
		default:
			kind = ArgOptional
		}
		for n := range strings.SplitSeq(m[1], ", ") {
			out[n] = kind
		}
	}
	return out
}
