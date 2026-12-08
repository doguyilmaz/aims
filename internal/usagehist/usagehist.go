// Package usagehist keeps a short history of usage percentages per account
// window in ~/.aims/usage-history.json, for trend displays. It stores only
// percentages, timestamps and profile labels: no e-mail, tenant or prompt.
//
// The history is optional. A busy lock skips the write instead of delaying a
// launch or the status line, and a damaged or newer-format file is kept and
// never overwritten.
package usagehist

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/tools"
)

const (
	schema = "1.0.0"
	// Retention is how long a point is kept.
	Retention = 14 * 24 * time.Hour
	// lockWait bounds how long a writer waits for another one.
	lockWait = 200 * time.Millisecond
	// resetTolerance absorbs reset times computed from "seconds left", which
	// move by a second or two between readings of the same window.
	resetTolerance = 10 * time.Minute
)

// maxBytes caps the file; a variable so tests can lower it.
var maxBytes = 1 << 20

// ErrBusy reports a write skipped because another aims process held the lock.
var ErrBusy = errors.New("usage history is busy; skipped this reading")

// Point is one reading: a Unix time in seconds and the percent used. It is
// stored as a two-element array to keep the file small.
type Point struct {
	At  int64
	Pct float64
}

func (p Point) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{p.At, p.Pct})
}

func (p *Point) UnmarshalJSON(b []byte) error {
	var v []float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if len(v) != 2 {
		return fmt.Errorf("usage history point has %d values, want 2", len(v))
	}
	p.At, p.Pct = int64(v[0]), v[1]
	return nil
}

type window struct {
	Reset  int64   `json:"reset,omitempty"`
	Points []Point `json:"points"`
}

type series struct {
	Generation      string             `json:"generation,omitempty"`
	AccountRevision string             `json:"accountRevision,omitempty"`
	Windows         map[string]*window `json:"windows"`
}

type history struct {
	SchemaVersion string             `json:"schemaVersion"`
	Series        map[string]*series `json:"series"`
}

// Reading is one usage report for a row: "claude/personal",
// "claude/personal/opus" for a model group, "kiro/credits" for a meter row.
// Generation and Revision are the profile's registration and account fences;
// meter rows have neither.
type Reading struct {
	Key        string
	Generation string
	Revision   string
	Windows    []tool.Window
	At         time.Time
}

// Path is the history file.
func Path() string { return filepath.Join(config.Home(), "usage-history.json") }

// Add records one row's windows. See Record.
func Add(key, generation, revision string, windows []tool.Window, observedAt time.Time) error {
	return Record(Reading{Key: key, Generation: generation, Revision: revision, Windows: windows, At: observedAt})
}

// Record adds readings and prunes the file. A reading not newer than a
// window's last point is ignored. Within one hour bucket a window keeps one
// point, the latest time with the peak percent; a new hour or a new reset
// time starts a new point. Unknown percentages are skipped.
func Record(readings ...Reading) error {
	readings = slices.DeleteFunc(slices.Clone(readings), func(r Reading) bool {
		return r.Key == "" || r.At.IsZero() || !slices.ContainsFunc(r.Windows, known)
	})
	if len(readings) == 0 {
		return nil
	}
	unlock, ok, err := fsx.Lock(Path(), lockWait)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBusy
	}
	defer unlock()
	h, err := read()
	if err != nil {
		return err // never overwrite damaged or newer-format data
	}
	changed := false
	for _, r := range readings {
		changed = h.add(r) || changed
	}
	// The status line reports every few seconds; most readings repeat the hour's peak.
	if !changed {
		return nil
	}
	h.prune(currentFence(), config.Now())
	return write(h)
}

func known(w tool.Window) bool {
	return !w.PercentUnknown && !math.IsNaN(w.Percent) && !math.IsInf(w.Percent, 0) && windowKey(w) != ""
}

func windowKey(w tool.Window) string {
	if w.ID != "" {
		return w.ID
	}
	return w.Label
}

// add reports whether the reading changed what is stored.
func (h *history) add(r Reading) (changed bool) {
	s := h.Series[r.Key]
	if s == nil || s.Generation != r.Generation || s.AccountRevision != r.Revision {
		changed = true
		s = &series{Generation: r.Generation, AccountRevision: r.Revision, Windows: map[string]*window{}}
		h.Series[r.Key] = s
	}
	if s.Windows == nil {
		s.Windows = map[string]*window{}
	}
	at := r.At.Unix()
	for _, w := range r.Windows {
		if !known(w) {
			continue
		}
		k := windowKey(w)
		hw := s.Windows[k]
		if hw == nil {
			hw = &window{}
			s.Windows[k] = hw
		}
		var reset int64
		if !w.ResetsAt.IsZero() {
			reset = w.ResetsAt.Unix()
		}
		pct := math.Round(w.Percent*10) / 10
		n := len(hw.Points)
		if n > 0 && at <= hw.Points[n-1].At {
			continue
		}
		if n == 0 || at/3600 != hw.Points[n-1].At/3600 || resetChanged(hw.Reset, reset) {
			hw.Points = append(hw.Points, Point{At: at, Pct: pct})
			changed = true
		} else if last := &hw.Points[n-1]; pct > last.Pct {
			last.At, last.Pct = at, pct
			changed = true
		}
		hw.Reset = reset
	}
	return changed
}

func resetChanged(prior, current int64) bool {
	if (prior == 0) != (current == 0) {
		return true
	}
	d := prior - current
	if d < 0 {
		d = -d
	}
	return d > int64(resetTolerance/time.Second)
}

// fence says which profile series still belong to the current registration
// and account. Rows of tools aims does not run profiles for (meters) are
// fenced by age only.
type fence struct {
	cfg   *config.Config
	state config.State
}

func currentFence() *fence {
	cfg, err := config.Load()
	if err != nil {
		return nil // keep series rather than judge them against an unreadable config
	}
	return &fence{cfg: cfg, state: config.LoadState()}
}

func (f *fence) valid(key string, s *series) bool {
	provider, rest, _ := strings.Cut(key, "/")
	id := tool.ID(provider)
	if tools.Get(id) == nil {
		return true
	}
	if f == nil {
		return true
	}
	name, _, _ := strings.Cut(rest, "/")
	var p *config.Profile
	if t := f.cfg.Tools[id]; t != nil {
		p = t.Profiles[name]
	}
	if p == nil || p.Purge != nil || p.Generation != s.Generation {
		return false
	}
	return f.state.Get(id, name).AccountRevision == s.AccountRevision
}

func (h *history) prune(f *fence, now time.Time) {
	cutoff := now.Add(-Retention).Unix()
	for key, s := range h.Series {
		if s == nil || !f.valid(key, s) {
			delete(h.Series, key)
			continue
		}
		for k, w := range s.Windows {
			if w != nil {
				w.Points = slices.DeleteFunc(w.Points, func(p Point) bool { return p.At < cutoff })
			}
			if w == nil || len(w.Points) == 0 {
				delete(s.Windows, k)
			}
		}
		if len(s.Windows) == 0 {
			delete(h.Series, key)
		}
	}
}

// dropOldest removes about the oldest fraction of all points, at least one.
func (h *history) dropOldest(fraction float64) bool {
	var times []int64
	for _, s := range h.Series {
		for _, w := range s.Windows {
			for _, p := range w.Points {
				times = append(times, p.At)
			}
		}
	}
	if len(times) == 0 {
		return false
	}
	slices.Sort(times)
	k := min(len(times), max(1, int(math.Ceil(float64(len(times))*fraction))))
	cutoff := times[k-1]
	h.prune(nil, time.Unix(cutoff+1, 0).Add(Retention))
	return true
}

func empty() history { return history{SchemaVersion: schema, Series: map[string]*series{}} }

func read() (history, error) {
	h := empty()
	path := Path()
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return h, fmt.Errorf("usage history is not a regular file; file kept")
	} else if err != nil && !os.IsNotExist(err) {
		return h, err
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return h, err
	}
	if len(b) > maxBytes {
		return h, fmt.Errorf("usage history is too large; file kept")
	}
	var decoded history
	if err := json.Unmarshal(b, &decoded); err != nil {
		return h, fmt.Errorf("usage history is damaged; file kept: %w", err)
	}
	if decoded.SchemaVersion != schema || decoded.Series == nil {
		return h, fmt.Errorf("unsupported usage history; file kept")
	}
	return decoded, nil
}

func write(h history) error {
	for {
		b, err := json.Marshal(h)
		if err != nil {
			return err
		}
		if len(b)+1 <= maxBytes {
			return fsx.WritePrivateFile(Path(), append(b, '\n'))
		}
		if !h.dropOldest(float64(len(b)+1-maxBytes) / float64(len(b))) {
			return fmt.Errorf("usage history would exceed its size limit; previous file kept")
		}
	}
}

// Snapshot returns the history of every row still bound to its current
// registration and account, within the retention period, keyed by
// "<provider>/<rowId>" and then by window ID or label. provider "" means all.
// It reads without the lock: writers replace the file atomically.
func Snapshot(provider string) (map[string]map[string][]Point, error) {
	out := map[string]map[string][]Point{}
	h, err := read()
	if err != nil {
		return out, err
	}
	h.prune(currentFence(), config.Now())
	for key, s := range h.Series {
		if p, _, _ := strings.Cut(key, "/"); provider != "" && p != provider {
			continue
		}
		windows := map[string][]Point{}
		for k, w := range s.Windows {
			windows[k] = w.Points
		}
		out[key] = windows
	}
	return out, nil
}

// Rename moves the rows keyed from, and those below it, to to, replacing what
// to had. A busy or unreadable file is left as is.
func Rename(from, to string) error {
	if from == to || from == "" || to == "" {
		return nil
	}
	if _, err := os.Stat(Path()); os.IsNotExist(err) {
		return nil
	}
	unlock, ok, err := fsx.Lock(Path(), lockWait)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBusy
	}
	defer unlock()
	h, err := read()
	if err != nil {
		return nil
	}
	moved := map[string]*series{}
	for k, s := range h.Series {
		if k == from || strings.HasPrefix(k, from+"/") {
			moved[to+strings.TrimPrefix(k, from)] = s
			delete(h.Series, k)
		}
	}
	if len(moved) == 0 {
		return nil
	}
	for k := range h.Series {
		if k == to || strings.HasPrefix(k, to+"/") {
			delete(h.Series, k)
		}
	}
	maps.Copy(h.Series, moved)
	return write(h)
}

// Remove forgets a profile's rows, its model groups included. The generation
// and account fences already hide them; this only frees the space now. A
// busy or unreadable file is left as is.
func Remove(id tool.ID, name string) error {
	if _, err := os.Stat(Path()); os.IsNotExist(err) {
		return nil
	}
	unlock, ok, err := fsx.Lock(Path(), lockWait)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBusy
	}
	defer unlock()
	h, err := read()
	if err != nil {
		return nil
	}
	key := string(id) + "/" + name
	changed := false
	for k := range h.Series {
		if k == key || strings.HasPrefix(k, key+"/") {
			delete(h.Series, k)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return write(h)
}

// Clear deletes the history file. It reports whether there was one.
func Clear() (bool, error) {
	err := os.Remove(Path())
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// Notes reports a history file that could not be read and was kept.
func Notes() []string {
	if _, err := read(); err != nil {
		return []string{"usage-history.json could not be read and was kept (delete it to start a new history): " + err.Error()}
	}
	return nil
}
