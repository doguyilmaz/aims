// Package analytics reads local usage metadata. It never runs a provider.
package analytics

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	Counts
	At                                                        int64
	ID, Session, Provider, Project, Model, Kind, Turn, Parent string
	Context, Window                                           int64
	Agent, UnknownTTL, MissingCache                           bool
}
type cursor struct {
	Session, Project, Model, Turn, Parent string
	Last                                  Counts
	Have, Agent, Fork, Ledger             bool
}
type stream struct {
	cursor
	Offset, Size, Modified int64
	Guard                  string
	Rows                   []record
	Skipped                int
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
	return c, ok && c.valid() && (!t.Exists() || t.Int() == c.Total())
}
func (s *stream) emit(r record, id string, ok bool) {
	if !ok || id == "" || r.Session == "" || r.At <= 0 || !r.Counts.valid() || r.Total() == 0 {
		s.Skipped++
		return
	}
	r.ID = hash(r.Provider + "|" + id)
	r.Model = model(r.Model)
	s.Rows = append(s.Rows, r)
}
func (s *stream) parse(data []byte, provider string, hide bool) {
	if !gjson.ValidBytes(data) {
		s.Skipped++
		return
	}
	v := gjson.ParseBytes(data)
	kind := v.Get("type").Str
	r := record{Provider: provider, At: timestamp(v.Get("timestamp")), Model: s.Model, Session: s.Session, Project: s.Project, Agent: s.Agent, Turn: s.Turn, Parent: s.Parent}
	switch provider {
	case "claude":
		if kind != "assistant" || !v.Get("message.usage").Exists() {
			return
		}
		u := v.Get("message.usage")
		c, ok := numbers(u, "input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens", "reasoning_tokens", "cache_creation.ephemeral_1h_input_tokens")
		r.Counts = c
		r.MissingCache = !u.Get("cache_read_input_tokens").Exists() || !u.Get("cache_creation_input_tokens").Exists()
		r.UnknownTTL = c.Write > 0 && u.Get("cache_creation.ephemeral_5m_input_tokens").Int()+c.Hour != c.Write
		r.Session = key(v.Get("sessionId").Str)
		r.Model = v.Get("message.model").Str
		r.Project = project(v.Get("cwd").Str, hide)
		r.Agent = v.Get("isSidechain").Bool() || v.Get("agentId").Str != ""
		r.Kind = "message"
		id := v.Get("message.id").Str
		if id == "" {
			id = v.Get("requestId").Str
		}
		if r.Model != "<synthetic>" {
			s.emit(r, id, ok)
		}
	case "codex":
		p := v.Get("payload")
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
			s.Agent = p.Get("source.subagent").Exists()
			s.Parent = key(p.Get("source.subagent.thread_spawn.parent_thread_id").Str)
			s.Fork = p.Get("forked_from_id").Str != "" || p.Get("source.subagent.thread_spawn.parent_thread_id").Str != ""
		case "turn_context":
			s.Model = model(p.Get("model").Str)
			s.Turn = key(p.Get("turn_id").Str)
			s.Ledger = false
		case "token_usage_record":
			// A copied response in a fork has the same global response id.
			c, ok := inclusive(p.Get("usage"))
			r.Counts = c
			r.MissingCache = !p.Get("usage.cached_input_tokens").Exists()
			r.Kind = "request"
			if t := p.Get("thread_id").Str; t != "" && key(t) != s.Session {
				s.Skipped++
				return
			}
			if name := p.Get("model").Str; name != "" {
				r.Model = name
			}
			id := p.Get("response_id").Str
			if s.Fork && p.Get("thread_id").Str == "" {
				s.Skipped++
				return
			}
			s.emit(r, id, ok)
			s.Ledger = s.Ledger || ok && id != ""
		case "event_msg":
			switch p.Get("type").Str {
			case "token_count":
				info := p.Get("info")
				if !info.IsObject() {
					return
				}
				total, ok := inclusive(info.Get("total_token_usage"))
				last, has := inclusive(info.Get("last_token_usage"))
				if !ok {
					s.Skipped++
					return
				}
				delta := total.sub(s.Last)
				had := s.Have
				s.Last = total
				s.Have = true
				if s.Ledger {
					for i := len(s.Rows) - 1; i >= 0; i-- {
						if s.Rows[i].Kind == "request" {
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
					s.Skipped++
					return
				}
				// A discontinuity cannot be billed as one giant turn.
				if has && last != delta {
					s.Skipped++
					return
				}
				r.Counts = delta
				r.MissingCache = !info.Get("total_token_usage.cached_input_tokens").Exists()
				r.Kind = "delta"
				r.Window = info.Get("model_context_window").Int()
				if has {
					r.Context = last.Total()
				}
				s.emit(r, fmt.Sprint(r.Session, "/", total), true)
			}
		}
	case "grok":
		p := v.Get("params")
		x := p.Get("update")
		if x.Get("sessionUpdate").Str != "turn_completed" {
			return
		}
		if a := timestamp(p.Get("_meta.agentTimestampMs")); a > 0 {
			r.At = a
		}
		r.Session = key(p.Get("sessionId").Str)
		r.Kind = "turn"
		u := x.Get("usage")
		id := x.Get("prompt_id").Str
		add := func(name string, v gjson.Result) {
			c, ok := numbers(v, "inputTokens", "outputTokens", "cachedReadTokens", "cacheCreationTokens", "reasoningTokens")
			c.Input -= c.Read + c.Write
			r.Counts = c
			r.Model = name
			r.MissingCache = !v.Get("cachedReadTokens").Exists() || !v.Get("cacheCreationTokens").Exists()
			s.emit(r, fmt.Sprint(r.Session, "/", id, "/", r.At, "/", name), ok && id != "")
		}
		if m := u.Get("modelUsage"); m.IsObject() && len(m.Map()) > 0 {
			m.ForEach(func(k, v gjson.Result) bool { add(k.Str, v); return true })
		} else {
			add("", u)
		}
	case "kiro":
		r.Session = key(v.Get("session_id").Str)
		r.Project = project(v.Get("cwd").Str, hide)
		r.Kind = "turn"
		v.Get("session_state.conversation_metadata.user_turn_metadatas").ForEach(func(_, t gjson.Result) bool {
			c, ok := numbers(t, "input_token_count", "output_token_count", "cache_read_input_token_count", "cache_write_input_token_count")
			r.MissingCache = !t.Get("cache_read_input_token_count").Exists() || !t.Get("cache_write_input_token_count").Exists()
			r.At = timestamp(t.Get("end_timestamp"))
			r.Counts = c
			s.emit(r, fmt.Sprint(r.Session, "/", r.At), ok)
			return true
		})
	case "opencode":
		if v.Get("role").Str != "assistant" {
			return
		}
		r.Kind = "message"
		r.Session = key(v.Get("sessionID").Str)
		r.At = timestamp(v.Get("time.completed"))
		if r.At == 0 {
			r.At = timestamp(v.Get("time.created"))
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
