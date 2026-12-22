// Package handoff checks what a supervised session can carry between homes.
// Checks are local and never repair a link or grant a permission.
package handoff

import (
	"os"
	"path/filepath"

	"github.com/tidwall/gjson"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tool/codex"
)

// Conversation pins the actual file the source was using across a restart.
// A path alone could point at a different file after a sync or logout.
type Conversation struct {
	ID       string
	file     os.FileInfo
	relative string
}

func Capture(cfg *config.Config, a tool.Adapter, from, to, id, path string) *Conversation {
	if !tool.ValidSessionID(id) || !filepath.IsAbs(path) {
		return nil
	}
	root := fsx.Real(filepath.Join(cfg.Dir(a.ID(), from), a.Layout().TranscriptDir))
	real := fsx.Real(path)
	rel, err := filepath.Rel(root, real)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	fi := fsx.Stat(path)
	if fi == nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return nil
	}
	c := &Conversation{ID: id, file: fi, relative: rel}
	if !c.Available(cfg, a, to) {
		return nil
	}
	switch a.ID() {
	case "codex":
		// The follower also checks metadata, but a second file with the
		// same ID would make an explicit resume ambiguous.
		if codex.Rollout(root, id) != real {
			return nil
		}
	case "claude":
		if filepath.Base(real) != id+".jsonl" {
			return nil
		}
		lines := tool.TailLines(real, 1<<20)
		for i := len(lines) - 1; i >= 0; i-- {
			row := gjson.ParseBytes(lines[i])
			if t := row.Get("type").String(); (t == "user" || t == "assistant") && !row.Get("isSidechain").Bool() && row.Get("sessionId").Exists() {
				if row.Get("sessionId").String() == id && gjson.ValidBytes(lines[i]) {
					return c
				}
				return nil
			}
		}
		return nil
	default:
		return nil
	}
	return c
}

// At pins the same file at path, where Relocate put it.
func (c *Conversation) At(cfg *config.Config, a tool.Adapter, name, path string) *Conversation {
	root := fsx.Real(filepath.Join(cfg.Dir(a.ID(), name), a.Layout().TranscriptDir))
	rel, err := filepath.Rel(root, fsx.Real(path))
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	moved := &Conversation{ID: c.ID, file: c.file, relative: rel}
	if !moved.Available(cfg, a, name) {
		return nil
	}
	return moved
}

func (c *Conversation) Available(cfg *config.Config, a tool.Adapter, name string) bool {
	root := filepath.Join(cfg.Dir(a.ID(), name), a.Layout().TranscriptDir)
	path := filepath.Join(root, c.relative)
	return fsx.Within(fsx.Real(path), fsx.Real(root)) && c.matches(path)
}

func (c *Conversation) matches(path string) bool {
	fi := fsx.Stat(path)
	return fi != nil && fi.Mode().IsRegular() && fi.Size() >= c.file.Size() && os.SameFile(c.file, fi)
}

// Confirm accepts evidence from the new process, not its command line.
func (c *Conversation) Confirm(ev tool.SessionEvent) bool {
	return !ev.Lost && ev.Session == c.ID && c.matches(ev.Transcript)
}
