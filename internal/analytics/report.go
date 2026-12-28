package analytics

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/profiles"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usage"
)

type Query struct {
	Days            int
	EventLimit      int
	EventProvider   string
	Group, Provider string
	Session         string // one conversation, all of it when Days is 0
	Cached, Health  bool
}
type Metric struct {
	KiroCredits float64 `json:",omitempty"`
	Counts
	Name                                            string
	Tokens, Records, Unpriced, Agents, MissingCache int64
	APIUSD, Hit                                     *float64
}
type Live struct {
	PID                               int
	Tokens                            *int64
	LastTokenAt                       int64
	Partial                           bool
	Provider, Account, Session, State string
	Started, Context, Window, Agents  int64
	Rate                              *float64
}
type Report struct {
	Version                        int
	Settings                       Settings
	From, Through, Group, Provider string
	Session                        string `json:",omitempty"`
	Stats                          Stats
	Total                          Metric
	Groups, Days                   []Metric
	Dock                           map[string][]int64
	DockKiroCredits                []float64 `json:",omitempty"`
	Events                         []Event
	EventsOmitted                  int
	UnassignedTokens               int64
	UncertainPlans                 []string `json:",omitempty"`
	Live                           []Live
	Capacity                       []Capacity
	Ready                          int
	Health, Alerts, Notes, Idle    []string
	Today, Month                   Metric
}
type prices struct{ input, output, read, write, hour float64 }

// Standard USD per million for reference estimates only.
var tariff = map[string]prices{
	"codex/gpt-6.3-astra": {8, 40, .4, 0, 0},
	"codex/gpt-6.2-astra": {8, 40, .4, 0, 0},
	"codex/gpt-6-astra":   {10, 50, 1, 0, 0},
	"codex/gpt-6.2-sol":   {2, 10, .1, 0, 0},
	"codex/gpt-6.1-sol":   {2, 10, .1, 0, 0},
	"codex/gpt-6-sol":     {2, 10, .2, 0, 0},
	"codex/gpt-6.1-terra": {1, 5, .05, 0, 0},
	"codex/gpt-6-luna":    {.1, .5, .01, 0, 0},
	"codex/gpt-5.6-sol":   {5, 30, .5, 0, 0},
	"codex/gpt-5.6-terra": {2, 12, .2, 0, 0},
	"codex/gpt-5.6-luna":  {.2, 1.2, .02, 0, 0},
	"codex/gpt-5.5":       {5, 30, .5, 0, 0},
	"codex/gpt-5.4":       {2.5, 15, .25, 0, 0},

	"claude/claude-fable-5-2":  {8, 40, .2, 10, 16},
	"claude/claude-fable-5-1":  {10, 50, .25, 12.5, 20},
	"claude/claude-fable-5":    {10, 50, 1, 12.5, 20},
	"claude/claude-opus-5-6":   {4, 20, .2, 5, 8},
	"claude/claude-opus-5-5":   {4, 20, .2, 5, 8},
	"claude/claude-opus-5":     {5, 25, .5, 6.25, 10},
	"claude/claude-opus-4-8":   {5, 25, .5, 6.25, 10},
	"claude/claude-opus-4-7":   {5, 25, .5, 6.25, 10},
	"claude/claude-opus-4-6":   {5, 25, .5, 6.25, 10},
	"claude/claude-sonnet-5-6": {2, 10, .1, 2.5, 4},
	"claude/claude-sonnet-5-5": {2, 10, .1, 2.5, 4},
	"claude/claude-sonnet-5":   {2, 10, .2, 2.5, 4},
	"claude/claude-sonnet-4-6": {3, 15, .3, 3.75, 6},
	"claude/claude-haiku-5-5":  {.1, .5, .01, .125, .2},
	"claude/claude-haiku-4-5":  {1, 5, .1, 1.25, 2},
}

// Thresholds apply per request to the entire input, including cache hits.
// A Codex write has no retention tier in the current ledger, so it stays unpriced.
func referenceRates(r record) (prices, bool) {
	// Only verified snapshot aliases share a tariff. Unknown revisions
	// must not inherit a price solely because their IDs end in a date.
	if r.Provider == "claude" && r.Model == "claude-haiku-4-5-20251001" {
		r.Model = "claude-haiku-4-5"
	}
	p, ok := tariff[r.Provider+"/"+r.Model]
	if !ok || r.MissingCache || r.UnknownTTL || r.Write > 0 && p.write == 0 {
		return prices{}, false
	}
	input := r.Input + r.Read + r.Write
	if r.Provider == "codex" && input > 272000 {
		p.input *= 2
		p.read *= 2
		p.output *= 1.5
	}
	if r.Provider == "claude" && r.Model == "claude-haiku-5-5" && input > 100000 {
		p = prices{.5, 2.5, .05, .625, 1}
	}
	return p, true
}

func (m *Metric) add(r *record) {
	m.KiroCredits += r.KiroCredits
	if r.Total() == 0 {
		return
	}
	m.Counts = m.Counts.add(r.Counts)
	m.Tokens += r.Total()
	m.Records++
	if r.Agent {
		m.Agents++
	}
	if r.MissingCache {
		m.MissingCache++
		m.Hit = nil
	}
	if n := m.Input + m.Read + m.Write; n > 0 && m.MissingCache == 0 {
		v := 100 * float64(m.Read) / float64(n)
		m.Hit = &v
	}
	p, ok := referenceRates(*r)
	if !ok {
		m.Unpriced++
		return
	}
	if m.APIUSD == nil {
		m.APIUSD = new(float64)
	}
	*m.APIUSD += (float64(r.Input)*p.input + float64(r.Output)*p.output + float64(r.Read)*p.read + float64(r.Write-r.Hour)*p.write + float64(r.Hour)*p.hour) / 1e6
}
func unique(idx index, stats *Stats) []*record { return uniqueRegistered(idx, stats, nil) }

// The records of the result are those of the index, which must stay as it is.
func uniqueRegistered(idx index, stats *Stats, reg registrations) []*record {
	// Copies of a record can disagree. Going through the sources in one order
	// makes the same one win each time.
	order := slices.Sorted(maps.Keys(idx))
	total := 0
	for _, item := range idx {
		if s := item.reading(); s != nil {
			total += len(s.Rows)
		}
	}
	byID := make(map[string]*record, total)
	creditConflict := map[string]bool{}
	ledger := map[string]bool{}
	// A duplicate export may retain only the request ID. Resolve that
	// alias to a message when it is unique, without storing either raw ID.
	aliases := map[string]string{}
	for _, source := range order {
		s := idx[source].reading()
		if s == nil {
			continue
		}
		for i := range s.Rows {
			r := &s.Rows[i]
			if r.Request != "" {
				if other, exists := aliases[r.Request]; exists && other != r.ID {
					aliases[r.Request] = ""
				} else {
					aliases[r.Request] = r.ID
				}
			}
		}
	}
	for _, source := range order {
		s := idx[source].reading()
		if s == nil {
			stats.unavailable("")
			continue
		}
		proof := reg[s.Registration]
		last := s.LastSkipped
		if last <= 0 {
			last = time.Unix(0, s.Modified).UnixMilli()
		}
		stats.skipped(s.sourceProvider(), last, s.Skipped)
		stats.UnmeasuredKiro += s.UnmeasuredKiro
		stats.UnverifiedAgy += s.UnverifiedAgy
		for i := range s.Rows {
			r := &s.Rows[i]
			// A request can straddle a login. Its completion alone must
			// not override evidence that it started under another profile.
			inPeriod := r.At > proof.Since
			if r.Provider == "opencode" {
				inPeriod = inPeriod && r.Began > proof.Since && r.Began <= r.At
			}
			if proof.Account != "" && inPeriod && strings.HasPrefix(proof.Account, r.Provider+"/") {
				copy := *r
				copy.profile = proof.Account
				r = &copy
			}
			if r.Kind == "request" {
				ledger[r.Session+r.Turn] = true
			}
			id := r.ID
			if canonical, found := aliases[id]; found && r.Request == "" {
				if canonical == "" {
					stats.skipped(r.Provider, r.At, 1)
					continue
				}
				id = canonical
			}
			old, ok := byID[id]
			if ok {
				stats.Duplicates++
				if r.Copied != old.Copied {
					r, old = original(r, old)
				}
				// Repeated content blocks may have partial counters. Never add them.
				if r.Session != old.Session || r.At != old.At && r.Kind == "request" || r.profile != old.profile {
					left, right := *r, *old
					r = &left
					old = &right
					r.Session = ""
					old.Session = ""
					r.profile, old.profile = "", ""
				}
				// Duplicate Kiro exports may carry disjoint measurements.
				// A conflicting positive amount has no reliable winner.
				credits := max(r.KiroCredits, old.KiroCredits)
				if old.KiroCredits > 0 && r.KiroCredits > 0 && old.KiroCredits != r.KiroCredits && !creditConflict[id] {
					creditConflict[id] = true
					stats.skipped(r.Provider, r.At, 1)
				}
				if old.Total() > r.Total() || old.Total() == r.Total() && (old.At < r.At || old.At == r.At && old.Model < r.Model) {
					r = old
				}
				if credits > 0 {
					merged := *r
					merged.KiroCredits = credits
					if creditConflict[id] {
						merged.KiroCredits = 0
					}
					r = &merged
				}
			}
			byID[id] = r
		}
	}
	rows := make([]*record, 0, len(byID))
	for _, r := range byID {
		if creditConflict[r.ID] && r.Total() == 0 {
			continue
		}
		if r.Kind == "delta" && ledger[r.Session+r.Turn] {
			stats.skipped(r.Provider, r.At, 1)
			continue
		}
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b *record) int {
		if a.At == b.At {
			return strings.Compare(a.ID, b.ID)
		}
		if a.At < b.At {
			return -1
		}
		return 1
	})
	return rows
}

// original gives the copy of a fork the place in time, conversation and
// account of the record it repeats.
func original(a, b *record) (*record, *record) {
	if a.Copied {
		a, b = b, a
	}
	copied := *b
	copied.At, copied.Session, copied.profile, copied.Copied = a.At, a.Session, a.profile, false
	return a, &copied
}
func group(r *record, account, by string) string {
	switch by {
	case "app":
		if r.App == "" {
			return "Unknown"
		}
		return r.App
	case "account":
		return account
	case "session":
		if r.Session == "" {
			return "Ambiguous"
		}
		return r.Provider + "/" + r.Session[:min(len(r.Session), 12)]
	case "project":
		if r.Project == "" {
			return "Hidden or unknown"
		}
		return r.Project
	case "model":
		return r.Provider + "/" + r.Model
	}
	return r.Provider
}
func (out *Report) aggregate(rows []*record, own ownership, reg registrations, q Query, now time.Time) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	from := today.AddDate(0, 0, 1-q.Days)
	out.From = from.Format(time.DateOnly)
	out.Through = today.Format(time.DateOnly)
	out.Group = q.Group
	out.Provider = q.Provider
	buckets := map[string]*Metric{}
	days := map[string]*Metric{}
	active := map[string]bool{}
	uncertain := map[string]bool{"kiro": true, "agy": true}
	planStart := today.AddDate(0, 0, -29).UnixMilli()
	month := today.AddDate(0, 0, 1-today.Day()).UnixMilli()
	for date := from; !date.After(today); date = date.AddDate(0, 0, 1) {
		k := date.Format(time.DateOnly)
		days[k] = &Metric{Name: k}
	}
	out.Dock = map[string][]int64{}
	dockDays := map[string]int{}
	for i := 0; i < 14; i++ {
		dockDays[today.AddDate(0, 0, i-13).Format(time.DateOnly)] = i
	}
	// The rows are in order of time, so a day is worked out once.
	var date string
	var tomorrow int64
	var recent, prior Metric
	for _, r := range rows {
		if r.At > now.UnixMilli() {
			out.Stats.skipped(r.Provider, r.At, 1)
			continue
		}
		if date == "" || r.At >= tomorrow {
			at := time.UnixMilli(r.At).In(now.Location())
			date = at.Format(time.DateOnly)
			tomorrow = time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, now.Location()).UnixMilli()
		}
		if day, ok := dockDays[date]; ok {
			if out.Dock[r.Provider] == nil {
				out.Dock[r.Provider] = make([]int64, 14)
			}
			out.Dock[r.Provider][day] += r.Total()
			if r.Provider == "kiro" && r.KiroCredits > 0 {
				if out.DockKiroCredits == nil {
					out.DockKiroCredits = make([]float64, len(dockDays))
				}
				out.DockKiroCredits[day] += r.KiroCredits
			}
		}
		if (r.Total() > 0 || r.KiroCredits > 0) && (q.Provider == "" || q.Provider == r.Provider) {
			out.Stats.LastRecord = max(out.Stats.LastRecord, r.At)
		}
		account := own.account(r)
		if r.At >= planStart {
			active[account] = true
			if account == "Unassigned" {
				uncertain[r.Provider] = true
			}
		}
		if r.At >= today.UnixMilli() {
			out.Today.add(r)
		}
		if r.At >= month {
			out.Month.add(r)
		}
		if r.At >= now.Add(-time.Hour).UnixMilli() {
			recent.add(r)
		} else if r.At >= now.Add(-7*time.Hour).UnixMilli() {
			prior.add(r)
		}
		if r.At < from.UnixMilli() || q.Provider != "" && q.Provider != r.Provider {
			continue
		}

		if account == "Unassigned" {
			out.UnassignedTokens += r.Total()
		}
		name := group(r, account, q.Group)
		if buckets[name] == nil {
			buckets[name] = &Metric{Name: name}
		}
		buckets[name].add(r)
		out.Total.add(r)
		days[date].add(r)
	}
	for _, v := range buckets {
		out.Groups = append(out.Groups, *v)
	}
	for _, v := range days {
		out.Days = append(out.Days, *v)
	}
	slices.SortFunc(out.Days, func(a, b Metric) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(out.Groups, func(a, b Metric) int {
		if a.Tokens == b.Tokens {
			return strings.Compare(a.Name, b.Name)
		}
		if a.Tokens > b.Tokens {
			return -1
		}
		return 1
	})
	if q.Session != "" {
		return
	}
	for _, p := range out.Settings.Plans {
		if active[p.Account] {
			continue
		}
		provider, _, _ := strings.Cut(p.Account, "/")
		missing := (provider == "grok" || provider == "opencode") && !reg.covers(p.Account, planStart)
		if uncertain[provider] || missing || out.Stats.uncertain(provider, planStart) {
			out.UncertainPlans = append(out.UncertainPlans, p.Account)
		} else {
			out.Idle = append(out.Idle, p.Account)
		}
	}
	if n := out.Settings.DailyTokens; n > 0 && out.Today.Tokens >= n {
		out.Alerts = append(out.Alerts, "Daily token budget reached")
	}
	if n := out.Settings.MonthlyUSD; n > 0 && out.Month.APIUSD != nil && *out.Month.APIUSD >= n {
		out.Alerts = append(out.Alerts, "Monthly API equivalent reached")
	}
	if prior.Records >= 12 && recent.Records >= 3 {
		if recent.Tokens >= 10000 && recent.Tokens > prior.Tokens/2 {
			out.Alerts = append(out.Alerts, "Last hour above 3× the previous six-hour average")
		}
		if recent.Hit != nil && prior.Hit != nil && *prior.Hit-*recent.Hit >= 25 {
			out.Alerts = append(out.Alerts, "Cache hit rate down at least 25 points")
		}
	}
}

// Live counters cover the current conversation since this aims process
// started, across verified profile changes. They are independent of the
// Activity date range. Child activity stays separate from direct tokens.
func (out *Report) live(open []profiles.OpenSession, rows []*record, own ownership, now time.Time) {
	type progress struct {
		index, count                  int
		first, last, produced, tokens int64
	}
	active := make(map[string]*progress, len(open))
	for _, s := range open {
		l := Live{PID: s.PID, Provider: string(s.Tool), Account: s.Profile, Session: key(s.Conversation), Started: s.Started.UnixMilli(), State: string(s.State)}
		if l.State == "" {
			l.State = string(s.Mode)
		}
		if s.State == profiles.Running && out.Settings.LongMinutes > 0 && !s.StateSince.IsZero() && now.Sub(s.StateSince) >= time.Duration(out.Settings.LongMinutes)*time.Minute {
			out.Alerts = append(out.Alerts, fmt.Sprintf("%s/%s running for over %d min", s.Tool, s.Profile, out.Settings.LongMinutes))
		}
		if l.Session != "" && !s.Started.IsZero() {
			k := l.Provider + l.Session
			if _, duplicate := active[k]; duplicate {
				// Two launchers viewing the same conversation cannot safely
				// share rates, context or counters.
				active[k] = nil
			} else {
				active[k] = &progress{index: len(out.Live)}
			}
		}
		out.Live = append(out.Live, l)
	}
	if len(active) == 0 {
		return
	}
	for _, r := range rows {
		if r.At > now.UnixMilli() {
			continue
		}
		if r.Parent != "" {
			if p := active[r.Provider+r.Parent]; p != nil && r.At >= out.Live[p.index].Started {
				out.Live[p.index].Agents++
			}
		}
		p := active[r.Provider+r.Session]
		if p == nil {
			continue
		}
		l := &out.Live[p.index]
		if r.At < l.Started || r.Parent == l.Session {
			continue
		}
		if r.Agent && r.Provider == "claude" {
			l.Agents++
			continue
		}
		if r.Total() > 0 {
			if i, ok := own.owner(r); ok && i.PID == l.PID && i.Started == l.Started && l.PID > 0 {
				p.tokens += r.Total()
				l.LastTokenAt = r.At
			} else {
				l.Partial = true
			}
		}
		if r.Context > 0 {
			l.Context, l.Window = r.Context, r.Window
		}
		if r.At >= now.Add(-time.Minute).UnixMilli() {
			if p.count == 0 {
				p.first = r.At
			} else {
				p.produced += r.Output
			}
			p.last = r.At
			p.count++
		}
	}
	for _, p := range active {
		if p == nil {
			continue
		}
		l := &out.Live[p.index]
		if p.tokens > 0 {
			l.Tokens = &p.tokens
		}
		if p.last-p.first >= 5000 && p.count >= 2 {
			v := float64(p.produced) * 1000 / float64(p.last-p.first)
			l.Rate = &v
		}
	}
}

// Never truncate the journal used for ownership. Bound only its display copy.
func (out *Report) timeline(events []interval, q Query, now time.Time, own ownership) {
	provider := q.EventProvider
	if provider == "" {
		provider = q.Provider
	} else if provider == "all" {
		provider = ""
	}
	running := map[interval]bool{}
	for _, list := range own {
		for _, item := range list {
			if item.Until == openEnd {
				item.Until = 0
				running[item] = true
			}
		}
	}
	start := time.Date(now.Year(), now.Month(), now.Day()+1-q.Days, 0, 0, 0, 0, now.Location()).UnixMilli()
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i].Event
		if provider != "" && ev.Provider != provider {
			continue
		}
		if q.EventLimit != -1 && (ev.From > now.UnixMilli() || ev.From < start && !running[events[i]]) {
			continue
		}
		if q.EventLimit > 0 && len(out.Events) >= q.EventLimit {
			out.EventsOmitted++
			continue
		}
		out.Events = append(out.Events, ev)
	}
}

func (q Query) Validate() error {
	if q.EventLimit < -1 || q.EventLimit > 10000 {
		return errors.New("event limit must be -1 or 0–10000")
	}
	if q.Session != "" && !tool.ValidSessionID(q.conversation()) {
		return errors.New("choose a conversation by its id")
	}
	if q.Days < 1 && (q.Days < 0 || q.Session == "") || q.Days > 366 || !slices.Contains([]string{"provider", "model", "project", "session", "account", "app"}, q.Group) {
		return errors.New("choose 1–366 days and a supported grouping")
	}
	providers := []string{"", "claude", "codex", "kiro", "grok", "opencode", "agy"}
	if !slices.Contains(providers, q.Provider) || q.EventProvider != "all" && !slices.Contains(providers, q.EventProvider) {
		return errors.New("unknown provider")
	}
	return nil
}

func (out *Report) quotas(cfg *config.Config, q Query, now time.Time) {
	state, stateErr := config.LoadStateView(cfg)
	snap, err := usage.Load("")
	if err != nil || stateErr != nil {
		out.Notes = append(out.Notes, "Quota cache unavailable")
		return
	}
	snap.AddHistory("")
	out.capacity(snap, cfg, state, now)
	if q.Health {
		out.health(snap, cfg)
	}
}

func Read(ctx context.Context, q Query) (Report, error) {
	out := Report{Version: 1, Groups: []Metric{}, Days: []Metric{}, Events: []Event{}, Live: []Live{}, Capacity: []Capacity{}, Health: []string{}, Alerts: []string{}, Notes: []string{}, Idle: []string{}}
	if e := q.Validate(); e != nil {
		return out, e
	}
	cfg, err := config.Load()
	if err != nil {
		return out, err
	}
	now := time.Now()
	if err = activity(ctx, cfg, q, now, &out); err != nil || !out.Settings.Enabled {
		return out, err
	}
	if q.Session == "" {
		out.quotas(cfg, q, now)
	} else if out.Total.Records == 0 {
		out.Notes = append(out.Notes, "No token records for this conversation in this period.")
	}
	if out.Stats.Skipped+out.Stats.Unavailable > 0 {
		out.Notes = append(out.Notes, "Partial coverage. Some records or sources were unavailable.")
	}
	if out.Stats.UnverifiedAgy > 0 && (out.Provider == "" || out.Provider == "agy") {
		out.Notes = append(out.Notes, "Antigravity coverage is partial. Only individually timed responses with stable IDs are counted. Untimed metadata can overlap these responses.")
	}
	if out.Stats.UnmeasuredKiro > 0 && (out.Provider == "" || out.Provider == "kiro") {
		out.Notes = append(out.Notes, "Kiro omitted usage for some local turns. Empty counters are excluded.")
	}
	if out.Total.MissingCache > 0 {
		out.Notes = append(out.Notes, "Missing cache breakdown. Hit rate unavailable and input may include cached tokens.")
	}
	if out.Stats.Retained > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("History retained for %d sources not found in the latest scan.", out.Stats.Retained))
		if out.Stats.RetainedPartial > 0 {
			out.Notes = append(out.Notes, fmt.Sprintf("Retained sources with only a partial import: %d.", out.Stats.RetainedPartial))
		}
	}
	if out.EventsOmitted > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d earlier changes omitted. Use --event-limit 0 for the full period.", out.EventsOmitted))
	}
	if out.Month.Unpriced > 0 && out.Settings.MonthlyUSD > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("Monthly budget covers %d of %d records with known prices. The alert may be late.", out.Month.Records-out.Month.Unpriced, out.Month.Records))
	}
	if out.Total.Unpriced > 0 {
		out.Notes = append(out.Notes, "Unpriced requests excluded from API equivalent.")
	}
	if q.Session == "" {
		out.Notes = append(out.Notes, "Local evidence only. Kiro requires measured turns, OpenCode SQLite or legacy JSON, Antigravity checkpointed CLI databases.")
	}
	return out, ctx.Err()
}
