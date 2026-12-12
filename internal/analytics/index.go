package analytics

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/tool"
)

type Plan struct {
	Account        string
	Monthly, Extra float64
	Renewal        string
}
type Settings struct {
	Enabled, HideProjects    bool
	DailyTokens, LongMinutes int64
	MonthlyUSD               float64
	Plans                    []Plan
}

func path(file string) string { return filepath.Join(config.Home(), "analytics", file) }
func read(file string, v any) (bool, error) {
	f, err := os.Lstat(path(file))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil || !f.Mode().IsRegular() {
		return false, errors.New("invalid analytics file")
	}
	return fsx.ReadJSON(path(file), v)
}
func settings() (Settings, error) {
	v := Settings{HideProjects: true, LongMinutes: 120, Plans: []Plan{}}
	_, err := read("settings.json", &v)
	return v, err
}
func write(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return fsx.WritePrivateFile(path(file), b)
}
func lock(name string, wait time.Duration) (func(), error) {
	if f, err := os.Lstat(filepath.Dir(path(name))); err == nil && !f.IsDir() {
		return nil, errors.New("unsafe analytics directory")
	}
	done, ok, err := fsx.Lock(path(name), wait)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("analytics busy")
	}
	return done, nil
}
func Configure(clear bool, change func(*Settings) error) error {
	done, err := lock("index", 2*time.Second)
	if err != nil {
		return err
	}
	defer done()
	release, err := lock("journal", time.Second)
	if err != nil {
		return err
	}
	defer release()
	v, err := settings()
	if err != nil {
		return err
	}
	hide := v.HideProjects
	if err = change(&v); err != nil {
		return err
	}
	if math.IsNaN(v.MonthlyUSD) || math.IsInf(v.MonthlyUSD, 0) || v.DailyTokens < 0 || v.MonthlyUSD < 0 || v.LongMinutes < 0 || v.LongMinutes > 525600 {
		return errors.New("invalid alert threshold")
	}
	for _, p := range v.Plans {
		provider, name, _ := strings.Cut(p.Account, "/")
		if !config.ValidName(name) || !slices.Contains([]string{"claude", "codex", "grok", "opencode", "kiro", "agy"}, provider) || math.IsNaN(p.Monthly+p.Extra) || math.IsInf(p.Monthly+p.Extra, 0) || p.Monthly < 0 || p.Extra < 0 {
			return errors.New("invalid plan or account, use provider/profile")
		}
		if p.Renewal != "" {
			if _, err = time.Parse(time.DateOnly, p.Renewal); err != nil {
				return errors.New("expected renewal YYYY-MM-DD")
			}
		}
	}
	if clear {
		v.Enabled = false
		if err := write("settings.json", v); err != nil {
			return err
		}
	}
	if hide != v.HideProjects || clear {
		if err = os.Remove(path("index-v1.json")); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if clear {
		if err = os.Remove(path("events.json")); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if clear {
		return nil
	}
	return write("settings.json", v)
}

type root struct{ provider, dir string }

func roots(cfg *config.Config) ([]root, error) {
	var result []root
	add := func(id string, base string) {
		if base == "" {
			return
		}
		if id == "opencode" {
			result = append(result, root{"opencode-db", base})
		}
		dirs := map[string][]string{"claude": {"projects"}, "codex": {"sessions", "archived_sessions"}, "kiro": {"sessions/cli"}, "grok": {"sessions"}, "opencode": {"storage/message"}}
		for _, suffix := range dirs[id] {
			result = append(result, root{id, filepath.Join(base, suffix)})
		}
	}
	for _, id := range []tool.ID{"claude", "codex"} {
		if t := cfg.Tools[id]; t != nil {
			add(string(id), cfg.EnsureHub(id))
			for name, p := range t.Profiles {
				if p != nil && p.Purge == nil {
					add(string(id), cfg.Dir(id, name))
				}
			}
		} else {
			add(string(id), filepath.Join(fsx.Home(), "."+string(id)))
		}
	}
	add("kiro", filepath.Join(fsx.Home(), ".kiro"))
	store, err := meter.LoadStore()
	for _, id := range []string{"grok", "opencode"} {
		if m, ok := meter.ProfiledMeter(id); ok {
			add(id, m.NativeHome(os.Environ()))
			for name, p := range store.Of(id).Profiles {
				if p != nil {
					base := meter.Dir(m, name, p)
					if id == "opencode" && !p.Existing {
						base = filepath.Join(base, "data", "opencode")
					}
					add(id, base)
				}
			}
		}
	}
	return result, err
}

type index map[string]*stream
type Stats struct {
	Files, Changed, Skipped, Unavailable, Duplicates int
	Bytes                                            int64
}

const maxLine = 8 << 20

func guard(f *os.File, n int64) string {
	a := make([]byte, min(n, 256))
	b := make([]byte, len(a))
	if _, err := f.ReadAt(a, 0); err != nil {
		return ""
	}
	if _, err := f.ReadAt(b, n-int64(len(b))); err != nil {
		return ""
	}
	return hash(string(a) + string(b))
}
func feed(ctx context.Context, f *os.File, fi fs.FileInfo, provider string, hide bool, prev *stream, stats *Stats) (*stream, error) {
	size := fi.Size()
	s := &stream{}
	if prev != nil && prev.Size < size && prev.Offset <= size && prev.Guard != "" && guard(f, prev.Offset) == prev.Guard && provider != "kiro" && provider != "opencode" {
		*s = *prev
	}
	if _, err := f.Seek(s.Offset, 0); err != nil {
		return nil, err
	}
	rd := bufio.NewReaderSize(io.LimitReader(f, size-s.Offset), 64<<10)
	var line []byte
	oversize := false
	pos := s.Offset
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part, err := rd.ReadSlice('\n')
		stats.Bytes += int64(len(part))
		pos += int64(len(part))
		if len(part)+len(line) > maxLine {
			oversize = true
		}
		if !oversize {
			line = append(line, part...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		if err == io.EOF && provider != "opencode" && provider != "kiro" {
			break
		}
		if oversize {
			s.Skipped++
		} else if len(line) > 0 {
			s.parse(line, provider, hide)
		}
		s.Offset = pos
		oversize = false
		line = line[:0]
		if err == io.EOF {
			break
		}
	}
	s.Size = size
	s.Modified = fi.ModTime().UnixNano()
	s.Guard = guard(f, s.Offset)
	return s, nil
}
func scan(ctx context.Context, dirs []root, idx index, hide bool) (Stats, error) {
	var st Stats
	seen := map[string]bool{}
	for _, dir := range dirs {
		base, e := filepath.EvalSymlinks(dir.dir)
		if e != nil {
			if !os.IsNotExist(e) {
				st.Unavailable++
			}
			continue
		}
		if ctx.Err() != nil {
			return st, ctx.Err()
		}
		if seen[base] {
			continue
		}
		seen[base] = true
		if dir.provider == "opencode-db" {
			scanOpenCode(ctx, base, idx, hide, &st)
			continue
		}
		err := filepath.WalkDir(base, func(name string, d fs.DirEntry, e error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e != nil {
				st.Unavailable++
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			suffix := ".jsonl"
			if dir.provider == "opencode" {
				suffix = ".json"
			}
			if !strings.HasSuffix(name, suffix) && !(dir.provider == "kiro" && strings.HasSuffix(name, ".json")) {
				return nil
			}
			if dir.provider == "grok" && d.Name() != "updates.jsonl" {
				return nil
			}
			fi, e := d.Info()
			if e != nil || !fi.Mode().IsRegular() {
				st.Unavailable++
				return nil
			}
			k := hash(dir.provider + "|" + name)
			prev := idx[k]
			st.Files++
			if prev != nil && prev.Size == fi.Size() && prev.Modified == fi.ModTime().UnixNano() {
				return nil
			}
			f, e := os.Open(name)
			if e != nil {
				st.Unavailable++
				return nil
			}
			defer f.Close()
			real, e := f.Stat()
			if e != nil || !os.SameFile(real, fi) {
				st.Unavailable++
				return nil
			}
			next, e := feed(ctx, f, fi, dir.provider, hide, prev, &st)
			if e != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				st.Unavailable++
				return nil
			}
			// Do not replace a usable measurement with a failed or incomplete rewrite.
			if prev != nil && len(prev.Rows) > 0 && len(next.Rows) == 0 && (next.Skipped > 0 || next.Offset < next.Size || next.Size == 0) {
				st.Unavailable++
				return nil
			}
			idx[k] = next
			st.Changed++
			return nil
		})
		if err != nil {
			return st, err
		}
	}
	return st, ctx.Err()
}
func loadIndex(ctx context.Context, cfg *config.Config, cache bool) (Settings, index, Stats, error) {
	var st Stats
	v, err := settings()
	idx := index{}
	if err != nil || !v.Enabled {
		return v, idx, st, err
	}
	done, err := lock("index", time.Second)
	if err != nil {
		return v, nil, st, err
	}
	defer done()
	v, err = settings()
	if err != nil || !v.Enabled {
		return v, idx, st, err
	}
	if _, err = read("index-v1.json", &idx); err != nil || idx == nil {
		return v, nil, st, fmt.Errorf("unreadable analytics index, use aims tokens clear")
	}
	if !cache {
		dirs, bad := roots(cfg)
		st, err = scan(ctx, dirs, idx, v.HideProjects)
		if bad != nil {
			st.Unavailable++
		}
		if err == nil && st.Changed > 0 {
			cutoff := time.Now().AddDate(0, 0, -367).UnixMilli()
			for _, s := range idx {
				if s != nil {
					s.Rows = slices.DeleteFunc(s.Rows, func(r record) bool { return r.At < cutoff })
				}
			}
			err = write("index-v1.json", idx)
		}
	}
	return v, idx, st, err
}
