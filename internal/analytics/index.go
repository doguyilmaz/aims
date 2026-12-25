package analytics

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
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
		if err = dropIndex(); err != nil {
			return err
		}
	}
	if clear {
		for _, name := range []string{"events.json", anchorsFile} {
			if err = os.Remove(path(name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	if clear {
		return nil
	}
	return write("settings.json", v)
}

// files is the pattern of the only files read below dir. Without one, the
// files are chosen by provider.
type root struct{ provider, dir, files string }

func roots(cfg *config.Config, store meter.Store) []root {
	var result []root
	add := func(id string, base string) {
		if base == "" {
			return
		}
		if id == "opencode" {
			result = append(result, root{provider: "opencode-db", dir: base})
		}
		dirs := map[string][]string{"claude": {"projects"}, "codex": {"sessions", "archived_sessions"}, "kiro": {"sessions/cli"}, "grok": {"sessions"}, "opencode": {"storage/message"}}
		for _, suffix := range dirs[id] {
			result = append(result, root{provider: id, dir: filepath.Join(base, suffix)})
		}
		switch id {
		case "kiro":
			result = append(result, root{id, filepath.Join(base, "sessions"), filepath.Join("*", "*", "messages.jsonl")})
		case "grok":
			result = append(result, root{id, filepath.Join(base, "agent-host", "sessions"), filepath.Join("*", "usage.json")})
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
	if dir := os.Getenv("KIRO_HOME"); filepath.IsAbs(dir) {
		add("kiro", dir)
	}
	result = append(result, root{provider: "agy-db", dir: filepath.Join(fsx.Home(), ".gemini", "antigravity-cli", "conversations")})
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
	return result
}

type index map[string]*stream
type Stats struct {
	UnavailableProviders                             map[string]bool  `json:",omitempty"`
	LastSkippedByProvider                            map[string]int64 `json:",omitempty"`
	UnmeasuredKiro, UnverifiedAgy                    int
	Reused                                           bool
	LastRecord                                       int64
	Files, Changed, Skipped, Unavailable, Duplicates int
	Retained                                         int
	RetainedPartial                                  int `json:",omitempty"`
	Bytes                                            int64
}

func (st *Stats) unavailable(providers ...string) {
	st.Unavailable++
	if st.UnavailableProviders == nil {
		st.UnavailableProviders = make(map[string]bool)
	}
	for _, p := range providers {
		st.UnavailableProviders[strings.TrimSuffix(p, "-db")] = true
	}
}

func (st *Stats) missing(provider string) bool {
	return st.Unavailable > 0 && (provider == "" || len(st.UnavailableProviders) == 0 || st.UnavailableProviders[""] || st.UnavailableProviders[provider])
}

func (st *Stats) skipped(provider string, at int64, count int) {
	if count == 0 {
		return
	}
	st.Skipped += count
	if st.LastSkippedByProvider == nil {
		st.LastSkippedByProvider = map[string]int64{}
	}
	provider = strings.TrimSuffix(provider, "-db")
	if at <= 0 {
		at = math.MaxInt64
	}
	st.LastSkippedByProvider[provider] = max(st.LastSkippedByProvider[provider], at)
}

func (st *Stats) uncertain(provider string, start int64) bool {
	return st.missing(provider) || st.Skipped > 0 && (len(st.LastSkippedByProvider) == 0 || max(st.LastSkippedByProvider[""], st.LastSkippedByProvider[provider]) >= start)
}

func (s *stream) sourceProvider() string {
	if s.Provider != "" {
		return strings.TrimSuffix(s.Provider, "-db")
	}
	if len(s.Rows) > 0 {
		return s.Rows[0].Provider
	}
	return ""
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
func parserRevision(provider string) int {
	switch provider {
	case "kiro":
		return 4
	case "codex":
		return 3
	case "opencode", "opencode-db":
		return 2
	case "agy-db", "claude":
		return 1
	}
	return 0
}

func feed(ctx context.Context, f *os.File, fi fs.FileInfo, provider string, hide bool, prev *stream, stats *Stats) (*stream, error) {
	size := fi.Size()
	s := &stream{Parser: parserRevision(provider)}
	// Kiro session headers and OpenCode messages are JSON documents. Splitting
	// a pretty-printed header at newlines manufactures one failure per line.
	document := filepath.Ext(f.Name()) == ".json"
	// The offsets of a compressed file are those of the log in it.
	packed := tool.Packed(f.Name())
	switch {
	case prev == nil || prev.Parser != s.Parser:
	case packed:
		if !prev.Incomplete && prev.Modified == fi.ModTime().UnixNano() && prev.Size == tool.UnpackedSize(f) {
			// It was read before Codex compressed it, which keeps its time.
			*s = *prev
			s.Identity, s.Size, s.Guard = identity(fi), size, guard(f, size)
			return s, nil
		}
		if prev.Incomplete && unchanged(prev, fi, fi.ModTime().UnixNano()) {
			*s = *prev
		}
	case prev.Identity == identity(fi) && prev.Size < size && prev.Offset <= size && prev.Guard != "" && guard(f, prev.Offset) == prev.Guard && !document:
		*s = *prev
	}
	switch provider + "/" + filepath.Base(f.Name()) {
	case "kiro/messages.jsonl":
		s.describe(filepath.Dir(f.Name()), "session.json", hide)
	case "grok/usage.json":
		s.describe(filepath.Dir(f.Name()), "meta.json", hide)
	}
	end := size
	var rd *bufio.Reader
	if packed {
		log, err := tool.Unpack(f)
		if err != nil {
			return nil, err
		}
		defer log.Close()
		end = unpacked(size)
		rd = bufio.NewReaderSize(io.LimitReader(log, end), 64<<10)
		if err := discard(ctx, rd, s.Offset); err != nil {
			return nil, err
		}
	} else {
		if _, err := f.Seek(s.Offset, 0); err != nil {
			return nil, err
		}
		rd = bufio.NewReaderSize(io.LimitReader(f, size-s.Offset), 64<<10)
	}
	var line []byte
	oversize := false
	pos := s.Offset
	start := pos
	chunked := (s.Offset == 0 || s.Incomplete) && !document && identity(fi) != ""
	s.Incomplete = false
	for {
		if err := ctx.Err(); err != nil {
			if !chunked || s.Offset <= start || s.Offset >= end {
				return nil, err
			}
			// Discard only the unfinished line. The cursor and guard are
			// valid through the last complete record.
			end = s.Offset
			s.Incomplete = true
			break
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
		if err == bufio.ErrBufferFull || document && err == nil {
			continue
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		if err == io.EOF && !document {
			break
		}
		if oversize {
			s.skip(0)
		} else if len(line) > 0 {
			s.parse(line, provider, hide)
		}
		s.Offset = pos
		// Going on in a compressed file means unpacking it from its start.
		if chunked && !packed && pos-start >= 32<<20 && pos < end {
			end = pos
			s.Incomplete = true
			break
		}
		oversize = false
		line = line[:0]
		if err == io.EOF {
			break
		}
	}
	if packed && pos >= end && !s.Incomplete {
		s.skip(0)
	}
	if !s.Incomplete {
		s.Prior = nil
	} else if prev != nil && start == 0 && !prev.reading().Incomplete {
		s.Prior = prev.reading()
	}
	s.Identity = identity(fi)
	s.Size = end
	if packed {
		s.Size = size
	}
	s.Modified = fi.ModTime().UnixNano()
	s.Guard = guard(f, s.guarded(f.Name()))
	return s, nil
}

// unpacked is how much of a compressed log of size bytes is read at most. No
// real log unpacks to more, but a file made to do so would fill the time and
// the memory of every import.
func unpacked(size int64) int64 { return 64<<20 + 200*size }

// guarded is how much of the file name the guard of s covers.
func (s *stream) guarded(name string) int64 {
	if tool.Packed(name) {
		return s.Size
	}
	return s.Offset
}

// unchanged: the file is the one s was read from.
func unchanged(s *stream, fi fs.FileInfo, modified int64) bool {
	return s.Identity == identity(fi) && s.Size == fi.Size() && s.Modified == modified
}

// discard skips n bytes of r.
func discard(ctx context.Context, r *bufio.Reader, n int64) error {
	for n > 0 && ctx.Err() == nil {
		skipped, err := r.Discard(int(min(n, 4<<20)))
		if err != nil {
			return err
		}
		n -= int64(skipped)
	}
	return ctx.Err()
}

type source struct {
	provider, name, id string
	registration       string
	info               fs.FileInfo
	pending            bool
}

func (s source) modified() int64 {
	if s.provider == "opencode-db" {
		return databaseModified(s.name, s.info)
	}
	return s.info.ModTime().UnixNano()
}

// Enumerate once. Only opaque source identifiers and file stamps are used
// in the on-disk report key. Never follow children that are symlinks.
func inventory(ctx context.Context, dirs []root, stats *Stats) ([]source, error) {
	seen := map[string]bool{}
	var src []source
	add := func(provider, name string, d fs.DirEntry) {
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			stats.unavailable(provider)
			return
		}
		// Compressing a log does not make it another one.
		id := hash(strings.TrimSuffix(provider, "-db") + "|" + strings.TrimSuffix(name, tool.PackedExt))
		src = append(src, source{provider: provider, name: name, id: id, info: fi,
			pending: provider == "agy-db" && pendingJournal(name) || provider == "opencode-db" && pending(name, "-journal")})
	}
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		base, e := filepath.EvalSymlinks(dir.dir)
		if e != nil {
			if !os.IsNotExist(e) {
				stats.unavailable(dir.provider)
			}
			continue
		}
		if seen[base] {
			continue
		}
		seen[base] = true
		if dir.provider == "opencode-db" || dir.provider == "agy-db" {
			entries, e := os.ReadDir(base)
			if e != nil {
				stats.unavailable(dir.provider)
				continue
			}
			for _, d := range entries {
				name := d.Name()
				if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
					continue
				}
				if !strings.HasSuffix(name, ".db") {
					continue
				}
				if dir.provider == "agy-db" && name == "conversation_summaries.db" {
					continue
				}
				if dir.provider == "opencode-db" && name != "opencode.db" && !strings.HasPrefix(name, "opencode-") {
					continue
				}
				add(dir.provider, filepath.Join(base, name), d)
			}
			continue
		}
		err := filepath.WalkDir(base, func(name string, d fs.DirEntry, e error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e != nil {
				stats.unavailable(dir.provider)
				return nil
			}
			if dir.files != "" {
				rel, _ := filepath.Rel(base, name)
				deep := strings.Count(rel, string(filepath.Separator)) >= strings.Count(dir.files, string(filepath.Separator))
				if d.IsDir() && deep {
					return fs.SkipDir
				}
				if ok, _ := filepath.Match(dir.files, rel); ok && d.Type().IsRegular() {
					add(dir.provider, name, d)
				}
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			switch dir.provider {
			case "opencode":
				if !strings.HasSuffix(name, ".json") {
					return nil
				}
			case "kiro":
				if !strings.HasSuffix(name, ".jsonl") && !strings.HasSuffix(name, ".json") {
					return nil
				}
			case "grok":
				if d.Name() != "updates.jsonl" {
					return nil
				}
			case "codex":
				// Codex has both files for a moment when it unpacks one.
				if plain, ok := strings.CutSuffix(name, tool.PackedExt); !strings.HasSuffix(plain, ".jsonl") || ok && fsx.Lstat(plain) != nil {
					return nil
				}
			default:
				if !strings.HasSuffix(name, ".jsonl") {
					return nil
				}
			}
			add(dir.provider, name, d)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(src, func(a, b source) int {
		if len(a.name) != len(b.name) {
			return len(a.name) - len(b.name)
		}
		return strings.Compare(a.id, b.id)
	})
	// Pick one deterministic path for hard-linked transcripts.
	links := map[string]bool{}
	src = slices.DeleteFunc(src, func(s source) bool {
		ino := identity(s.info)
		if ino == "" || s.provider == "opencode-db" {
			return false
		}
		k := s.provider + ino
		exists := links[k]
		links[k] = true
		return exists
	})
	stats.Files = len(src)
	return src, nil
}

func scan(ctx context.Context, dirs []root, idx index, hide bool) (Stats, error) {
	var st Stats
	sources, err := inventory(ctx, dirs, &st)
	if err == nil {
		err = refresh(ctx, sources, idx, hide, &st)
	}
	return st, err
}

func refresh(ctx context.Context, sources []source, idx index, hide bool, st *Stats) error {
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		if src.pending {
			st.unavailable(src.provider)
			continue
		}
		prev := idx[src.id]
		if prev != nil && !prev.Incomplete && prev.Parser == parserRevision(src.provider) && unchanged(prev, src.info, src.modified()) {
			continue
		}
		if src.provider == "agy-db" {
			next, ok := readAgy(ctx, src, st)
			if !ok || prev != nil && len(prev.Rows) > 0 && len(next.Rows) == 0 {
				st.unavailable(src.provider)
				continue
			}
			idx[src.id] = next
			st.Changed++
			continue
		}
		if src.provider == "opencode-db" {
			scanDB(ctx, src.name, idx, hide, st)
			continue
		}
		f, e := os.Open(src.name)
		if e != nil {
			st.unavailable(src.provider)
			continue
		}
		fi, e := f.Stat()
		if e != nil || !os.SameFile(fi, src.info) {
			f.Close()
			st.unavailable(src.provider)
			continue
		}
		next, e := feed(ctx, f, fi, src.provider, hide, prev, st)
		after, statErr := f.Stat()
		f.Close()
		if e != nil || statErr != nil || after.Size() < fi.Size() || after.Size() == fi.Size() && !after.ModTime().Equal(fi.ModTime()) {
			st.unavailable(src.provider)
			continue
		}
		if prev != nil && len(prev.reading().Rows) > 0 && !next.Incomplete && len(next.Rows) == 0 && (next.Skipped > 0 || next.UnmeasuredKiro > 0 || next.Offset < next.Size || next.Size == 0) {
			st.unavailable(src.provider)
			continue
		}
		idx[src.id] = next
		st.Changed++
	}
	return ctx.Err()
}
