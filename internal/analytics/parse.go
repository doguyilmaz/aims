// Package analytics reads local usage metadata. It never runs a provider.
package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

func hash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:16]) }
func key(s string) string {
	if s == "" {
		return ""
	}
	return hash(s)
}

var modelID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9.:_/-]{0,99}$")
var notAppID = regexp.MustCompile("[^a-z0-9]+")

// appIDs are the names Claude Code and Codex give to the ways they are
// started without another app. Every other app keeps the name it gives itself.
var appIDs = map[string]string{
	"cli": "terminal", "codex-cli-rs": "terminal", "codex-tui": "terminal",
	"sdk-cli": "headless", "codex-exec": "headless",
	"sdk-ts": "sdk", "sdk-py": "sdk", "codex-sdk-ts": "sdk", "codex-python-sdk": "sdk",
	"claude-vscode": "vscode", "codex-vscode": "vscode",
}

func model(s string) string {
	if !modelID.MatchString(s) {
		return "Unknown"
	}
	return strings.Clone(s)
}
func project(s string, hide bool) string {
	if hide || s == "" {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, filepath.Base(s)) + " · " + hash(s)[:6]
}

// app is the id of the app that started a conversation, the same for both
// tools: "T3 Code" and "t3-code" are one app.
func app(s string) string {
	id := strings.Trim(notAppID.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if known := appIDs[id]; known != "" {
		return known
	}
	return strings.Clone(id[:min(len(id), 40)])
}

// Input is uncached. Reasoning is included in Output. Hour is a subset of Write.
type Counts struct{ Input, Read, Write, Output, Reasoning, Hour int64 }

func (c Counts) Total() int64 { return c.Input + c.Read + c.Write + c.Output }
func (c Counts) add(b Counts) Counts {
	return Counts{c.Input + b.Input, c.Read + b.Read, c.Write + b.Write, c.Output + b.Output, c.Reasoning + b.Reasoning, c.Hour + b.Hour}
}
func (c Counts) sub(b Counts) Counts {
	return c.add(Counts{-b.Input, -b.Read, -b.Write, -b.Output, -b.Reasoning, -b.Hour})
}
func (c Counts) valid() bool {
	return c.Input >= 0 && c.Read >= 0 && c.Write >= 0 && c.Output >= 0 && c.Reasoning >= 0 && c.Reasoning <= c.Output && c.Hour >= 0 && c.Hour <= c.Write
}

type record struct {
	profile     string  // resolved at report time, never stored in the source index
	Began       int64   `json:",omitempty"`
	KiroCredits float64 `json:",omitempty"`
	Counts
	Request, App                                              string `json:",omitempty"`
	At                                                        int64
	ID, Session, Provider, Project, Model, Kind, Turn, Parent string
	Context, Window                                           int64
	Agent, UnknownTTL, MissingCache                           bool
	Copied                                                    bool `json:",omitempty"` // history a fork took over
}
type cursor struct {
	App                                   string `json:",omitempty"`
	Session, Project, Model, Turn, Parent string
	Last                                  Counts
	LastAt, ForkAt, Epoch                 int64
	StartedTurn, LastTurn                 string
	Rebase                                bool
	Have, Agent, Fork, Ledger             bool
	PendingRequest                        bool   `json:",omitempty"`
	ForkedFrom                            string `json:",omitempty"`
}
type stream struct {
	// Preserve the last complete reading while a changed source is rebuilt.
	Prior        *stream `json:",omitempty"`
	Provider     string  `json:",omitempty"`
	LastSkipped  int64   `json:",omitempty"`
	Incomplete   bool    `json:",omitempty"`
	Registration string  `json:",omitempty"`
	cursor
	Offset, Size, Modified int64
	Guard, Identity        string
	Rows                   []record
	Skipped                int
	UnverifiedAgy          int `json:",omitempty"`
	UnmeasuredKiro         int `json:",omitempty"`
	Parser                 int `json:",omitempty"`
}

func (s *stream) reading() *stream {
	if s != nil && s.Incomplete && s.Prior != nil {
		return s.Prior
	}
	return s
}

func (s *stream) skip(at int64) {
	if at <= 0 || s.Skipped > 0 && s.LastSkipped == 0 {
		// Undated gaps use the file modification time when available.
		s.LastSkipped = -1
	} else if s.LastSkipped >= 0 {
		s.LastSkipped = max(s.LastSkipped, at)
	}
	s.Skipped++
}

func timestamp(v gjson.Result) int64 {
	if v.Type == gjson.Number {
		n := v.Float()
		if n < 1e11 {
			n *= 1000
		}
		return int64(n)
	}
	if t, e := time.Parse(time.RFC3339Nano, v.Str); e == nil {
		return t.UnixMilli()
	}
	return 0
}
func numbers(u gjson.Result, names ...string) (Counts, bool) {
	c := Counts{}
	dest := []*int64{&c.Input, &c.Output, &c.Read, &c.Write, &c.Reasoning, &c.Hour}
	for i, n := range names {
		v := u.Get(n)
		if !v.Exists() && i >= 2 {
			continue
		}
		if v.Type != gjson.Number || v.Int() < 0 || v.Int() > 1e12 || v.Float() != float64(v.Int()) {
			return Counts{}, false
		}
		*dest[i] = v.Int()
	}
	return c, c.valid()
}
func inclusive(v gjson.Result) (Counts, bool) {
	c, ok := numbers(v, "input_tokens", "output_tokens", "cached_input_tokens", "cache_write_input_tokens", "reasoning_output_tokens")
	c.Input -= c.Read + c.Write
	t := v.Get("total_tokens")
	return c, ok && c.valid() && (!t.Exists() || t.Type == gjson.Number && t.Float() == float64(c.Total()))
}
func contextSizeOnly(usage gjson.Result) bool {
	size := usage.Get("total_tokens")
	if size.Type != gjson.Number || size.Int() <= 0 || size.Float() != float64(size.Int()) {
		return false
	}
	parts, valid := numbers(usage, "input_tokens", "output_tokens", "cached_input_tokens", "cache_write_input_tokens", "reasoning_output_tokens")
	return valid && parts == (Counts{})
}

// reply reads the counters of a Claude reply. One made in several parts has
// their sum, except for how long the cache keeps what it wrote.
func (r *record) reply(u gjson.Result) bool {
	c, ok := numbers(u, "input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens", "reasoning_tokens", "cache_creation.ephemeral_1h_input_tokens")
	short := u.Get("cache_creation.ephemeral_5m_input_tokens").Int()
	if short+c.Hour != c.Write {
		var minutes, hour int64
		u.Get("iterations").ForEach(func(_, part gjson.Result) bool {
			if part.Get("type").Str == "message" {
				minutes += part.Get("cache_creation.ephemeral_5m_input_tokens").Int()
				hour += part.Get("cache_creation.ephemeral_1h_input_tokens").Int()
			}
			return true
		})
		if minutes >= 0 && hour >= 0 && minutes+hour == c.Write {
			short, c.Hour = minutes, hour
		}
	}
	r.Counts = c
	r.UnknownTTL = c.Write > 0 && short+c.Hour != c.Write
	r.MissingCache = !u.Get("cache_read_input_tokens").Exists() || !u.Get("cache_creation_input_tokens").Exists()
	return ok
}

// describe reads what a session folder says about its session. The folder has
// the name of the session.
func (s *stream) describe(dir, file string, hide bool) {
	s.Session = key(filepath.Base(dir))
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxLine))
	if err != nil || !gjson.ValidBytes(b) {
		return
	}
	v := gjson.ParseBytes(b)
	s.Project = project(v.Get("workspacePaths.0").Str, hide)
	if from := v.Get("parentSessionId").Str; from != "" {
		s.ForkedFrom, s.ForkAt = key(from), timestamp(v.Get("createdAt"))
	}
}

// credits adds up the credits in a list of Kiro amounts. One invalid amount
// makes the whole list unknown.
func (s *stream) credits(list gjson.Result, field string, at int64) (sum float64) {
	list.ForEach(func(_, entry gjson.Result) bool {
		if entry.Get("unit").Str != "credit" {
			return true
		}
		value := entry.Get(field)
		if value.Type != gjson.Number || value.Float() < 0 || value.Float() > 1e9 {
			sum = 0
			s.skip(at)
			return false
		}
		sum += value.Float()
		return true
	})
	return sum
}

func (s *stream) emit(r record, id string, ok bool) {
	if !ok || id == "" || r.Session == "" || r.At <= 0 || !r.Counts.valid() || (r.Total() == 0 && r.KiroCredits <= 0) {
		s.skip(r.At)
		return
	}
	r.ID = hash(r.Provider + "|" + id)
	r.Model = model(r.Model)
	s.Rows = append(s.Rows, r)
}
func (s *stream) parse(data []byte, provider string, hide bool) {
	if !gjson.ValidBytes(data) {
		s.skip(0)
		return
	}
	v := gjson.ParseBytes(data)
	kind := v.Get("type").Str
	r := record{Provider: provider, At: timestamp(v.Get("timestamp")), Model: s.Model, Session: s.Session, Project: s.Project, Agent: s.Agent, Turn: s.Turn, Parent: s.Parent, App: s.App}
	switch provider {
	case "claude":
		if kind != "assistant" || !v.Get("message.usage").Exists() {
			return
		}
		u := v.Get("message.usage")
		ok := r.reply(u)
		r.Session = key(v.Get("sessionId").Str)
		if from := v.Get("forkedFrom.sessionId").Str; from != "" {
			r.Session, r.Copied = key(from), true
		}
		r.App = app(v.Get("entrypoint").Str)
		r.Model = v.Get("message.model").Str
		r.Project = project(v.Get("cwd").Str, hide)
		r.Agent = v.Get("isSidechain").Bool() || v.Get("agentId").Str != ""
		r.Kind = "message"
		id := v.Get("message.id").Str
		if req := v.Get("requestId").Str; req != "" && id != "" {
			r.Request = hash("claude|" + req)
		}
		if id == "" {
			id = v.Get("requestId").Str
		}
		if r.Model == "<synthetic>" {
			return
		}
		s.emit(r, id, ok)
		if v.Get("message.id").Str == "" {
			return
		}
		// The model consulted in a reply is billed apart from it, at its own
		// rates, and is not in the counters of the reply.
		u.Get("iterations").ForEach(func(i, part gjson.Result) bool {
			if part.Get("type").Str == "advisor_message" {
				advice := r
				advice.Request, advice.Model = "", part.Get("model").Str
				if ok := advice.reply(part); !ok || advice.Total() > 0 {
					s.emit(advice, fmt.Sprint(id, "/", i.Int()), ok)
				}
			}
			return true
		})
	case "codex":
		p := v.Get("payload")
		if turn := p.Get("turn_id").Str; turn != "" {
			r.Turn = key(turn)
		}
		switch kind {
		case "session_meta":
			if s.Session != "" {
				return
			}
			s.Session = key(p.Get("id").Str)
			if s.Session == "" {
				s.Session = key(p.Get("session_id").Str)
			}
			s.Project = project(p.Get("cwd").Str, hide)
			s.App = app(p.Get("originator").Str)
			s.Agent = p.Get("source.subagent").Exists()
			s.Parent = key(p.Get("source.subagent.thread_spawn.parent_thread_id").Str)
			s.Fork = p.Get("forked_from_id").Str != "" || p.Get("source.subagent.thread_spawn.parent_thread_id").Str != ""
			if s.Fork {
				s.ForkAt = r.At
			}
		case "compacted":
			s.Rebase = true
		case "turn_context":
			// A conversation can go on in another folder.
			if cwd := p.Get("cwd").Str; cwd != "" {
				s.Project = project(cwd, hide)
			}
			s.Model = model(p.Get("model").Str)
			s.Turn = key(p.Get("turn_id").Str)
			if s.Turn != "" && s.Turn == s.StartedTurn && r.At > s.ForkAt {
				s.Fork = false
			}
			if s.Turn == "" && r.At > 0 {
				s.Turn = hash(fmt.Sprint("context/", r.At))
			}
			s.Ledger = false
		case "token_usage_record":
			// A copied response in a fork has the same global response id.
			c, ok := inclusive(p.Get("usage"))
			r.Counts = c
			r.MissingCache = !p.Get("usage.cached_input_tokens").Exists()
			r.Kind = "request"
			if t := p.Get("thread_id").Str; t != "" && key(t) != s.Session {
				s.skip(r.At)
				return
			}
			if name := p.Get("model").Str; name != "" {
				r.Model = name
			} else if r.Turn != "" && s.Turn != r.Turn {
				// A response can arrive after the next turn has changed models.
				r.Model = "Unknown"
			}
			id := p.Get("response_id").Str
			if s.Fork && p.Get("thread_id").Str == "" {
				s.skip(r.At)
				return
			}
			s.emit(r, id, ok)
			if ok && id != "" && r.At > 0 && s.Session != "" && c.Total() > 0 {
				s.Ledger = true
				s.PendingRequest = true
			}
		case "event_msg":
			switch p.Get("type").Str {
			case "task_started", "turn_started":
				s.StartedTurn = ""
				if r.At > s.ForkAt && s.ForkAt > 0 {
					s.StartedTurn = key(p.Get("turn_id").Str)
				}
			case "context_compacted":
				s.Rebase = true
			case "token_count":
				info := p.Get("info")
				if !info.IsObject() {
					return
				}
				total, ok := inclusive(info.Get("total_token_usage"))
				usage := info.Get("last_token_usage")
				last, has := inclusive(usage)
				pending := s.PendingRequest
				s.PendingRequest = false
				if !ok || r.At <= 0 || r.At < s.LastAt {
					s.skip(r.At)
					return
				}
				if usage.IsObject() && !has {
					// Compaction can report a context size with zero token components.
					if pending && s.Rebase && s.Have && total == s.Last && contextSizeOnly(usage) {
						s.LastAt = r.At
						return
					}
					s.skip(r.At)
					return
				}
				delta := total.sub(s.Last)
				had := s.Have
				// Accept a reset only with a later snapshot and an exact first
				// request. Identical cumulative re-emissions remain duplicates.
				if had && !delta.valid() && total.Total() > 0 && r.At == s.LastAt {
					s.skip(r.At)
					return
				}
				if had && has && total == last && total.Total() > 0 && r.At > s.LastAt && (!delta.valid() || r.Turn != "" && r.Turn != s.LastTurn && (s.Rebase || delta != (Counts{})) || s.Rebase && s.Last == (Counts{})) {
					s.Epoch = r.At
					delta = last
				}
				if total.Total() == 0 && had {
					s.Rebase = true
				}
				if delta != (Counts{}) && total.Total() > 0 {
					s.Rebase = false
				}
				s.Last = total
				s.Have = true
				s.LastAt = r.At
				s.LastTurn = r.Turn
				if s.Ledger {
					for i := len(s.Rows) - 1; i >= 0; i-- {
						if s.Rows[i].Kind == "request" && s.Rows[i].Turn == r.Turn && has {
							s.Rows[i].Context = last.Total()
							s.Rows[i].Window = info.Get("model_context_window").Int()
							break
						}
					}
					return
				}
				if delta == (Counts{}) {
					return
				}
				if s.Fork || !delta.valid() || (!had && !has) {
					s.skip(r.At)
					return
				}
				// A discontinuity cannot be billed as one giant turn.
				if has && last != delta {
					s.skip(r.At)
					return
				}
				r.Counts = delta
				r.MissingCache = !info.Get("total_token_usage.cached_input_tokens").Exists()
				r.Kind = "delta"
				r.Window = info.Get("model_context_window").Int()
				if has {
					r.Context = last.Total()
				}
				id := fmt.Sprint(r.Session, "/", total)
				if s.Epoch != 0 {
					id += fmt.Sprint("/", s.Epoch)
				}
				s.emit(r, id, true)
			}
		}
	case "grok":
		r.Kind = "turn"
		turn := func(id string, u gjson.Result) {
			add := func(name string, v gjson.Result) {
				c, ok := numbers(v, "inputTokens", "outputTokens", "cachedReadTokens", "cacheCreationTokens", "reasoningTokens")
				c.Input -= c.Read + c.Write
				r.Counts = c
				r.Model = name
				r.MissingCache = !v.Get("cachedReadTokens").Exists() || !v.Get("cacheCreationTokens").Exists()
				s.emit(r, id+"/"+name, ok && id != "")
			}
			if m := u.Get("modelUsage"); m.IsObject() && len(m.Map()) > 0 {
				m.ForEach(func(k, v gjson.Result) bool { add(k.Str, v); return true })
			} else {
				add(u.Get("primaryModelId").Str, u)
			}
		}
		if turns := v.Get("turns"); turns.IsArray() {
			turns.ForEach(func(_, t gjson.Result) bool {
				r.At = timestamp(t.Get("endedAt"))
				turn(t.Get("turnId").Str, t)
				return true
			})
			return
		}
		p := v.Get("params")
		x := p.Get("update")
		if x.Get("sessionUpdate").Str != "turn_completed" {
			return
		}
		if a := timestamp(p.Get("_meta.agentTimestampMs")); a > 0 {
			r.At = a
		}
		r.Session = key(p.Get("sessionId").Str)
		id := x.Get("prompt_id").Str
		if id != "" {
			id = fmt.Sprint(r.Session, "/", id, "/", r.At)
		}
		turn(id, x.Get("usage"))
	case "kiro":
		if p := v.Get("payload"); p.Exists() {
			if p.Get("type").Str != "usage_summary" {
				return
			}
			r.Kind = "turn"
			// A fork starts with the rows of the session it came from.
			if s.ForkedFrom != "" && r.At < s.ForkAt {
				r.Session, r.Copied = s.ForkedFrom, true
			}
			s.UnmeasuredKiro++
			if r.KiroCredits = s.credits(p.Get("promptTurnSummaries"), "usage", r.At); r.KiroCredits > 0 {
				s.emit(r, v.Get("id").Str, true)
			}
			return
		}
		r.Session = key(v.Get("session_id").Str)
		r.Project = project(v.Get("cwd").Str, hide)
		r.Kind = "turn"
		v.Get("session_state.conversation_metadata.user_turn_metadatas").ForEach(func(_, t gjson.Result) bool {
			c, ok := numbers(t, "input_token_count", "output_token_count", "cache_read_input_token_count", "cache_write_input_token_count")
			r.KiroCredits = s.credits(t.Get("metering_usage"), "value", r.At)
			// Metering is independent of optional token counters. Do not
			// manufacture input or output when Kiro supplies credits alone.
			if !ok && r.KiroCredits > 0 {
				if t.Get("input_token_count").Exists() || t.Get("output_token_count").Exists() {
					s.skip(r.At)
				}
				c, ok = Counts{}, true
			}
			if ok && c.Total() == 0 {
				s.UnmeasuredKiro++
				if r.KiroCredits == 0 {
					return true
				}
			}
			r.MissingCache = !t.Get("cache_read_input_token_count").Exists() || !t.Get("cache_write_input_token_count").Exists()
			r.At = timestamp(t.Get("end_timestamp"))
			r.Counts = c
			id := fmt.Sprint(r.Session, "/", r.At)
			// Resumed turns may repeat the first message. Use the complete ordered
			// ID list and the end time, never the current account or path.
			if ids := t.Get("message_ids"); ids.IsArray() && ids.Get("0").Str != "" {
				var parts strings.Builder
				ids.ForEach(func(_, v gjson.Result) bool { parts.WriteString(hash(v.Str)); return true })
				id = fmt.Sprint("messages/", hash(parts.String()), "/", r.At)
			}
			s.emit(r, id, ok)
			return true
		})
	case "opencode":
		if v.Get("role").Str != "assistant" {
			return
		}
		r.Kind = "message"
		r.Session = key(v.Get("sessionID").Str)
		r.At = timestamp(v.Get("time.completed"))
		r.Began = r.At
		if created := v.Get("time.created"); created.Exists() && created.Type != gjson.Null {
			r.Began = timestamp(created)
		}
		if r.At == 0 {
			r.At = r.Began
		}
		r.Model = v.Get("modelID").Str
		r.Project = project(v.Get("path.cwd").Str, hide)
		c, ok := numbers(v.Get("tokens"), "input", "output", "cache.read", "cache.write")
		reasoning := v.Get("tokens.reasoning")
		if reasoning.Exists() {
			ok = ok && reasoning.Type == gjson.Number && reasoning.Int() >= 0 && reasoning.Int() <= 1e12 && reasoning.Float() == float64(reasoning.Int())
			c.Reasoning = reasoning.Int()
		}
		ok = ok && v.Get("tokens.cache.read").Exists() && v.Get("tokens.cache.write").Exists()
		c.Output += c.Reasoning
		r.Counts = c

		s.emit(r, v.Get("id").Str, ok)
	}
}
