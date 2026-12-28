package analytics

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
	"github.com/doguyilmaz/aims/internal/profiles"
)

const (
	summaryFile = "summary-v2.json"
	pendingFile = "import-pending.json"
	shardCount  = 64
)

func part(n int) string { return fmt.Sprintf("index-v3-%02x.bin", n) }

// legacyFiles are the JSON indexes of earlier versions, oldest first.
func legacyFiles() []string {
	names := []string{"index-v1.json"}
	for i := range shardCount {
		names = append(names, fmt.Sprintf("index-v2-%02x.json", i))
	}
	return names
}

func indexFiles() []string {
	names := legacyFiles()
	for i := range shardCount {
		names = append(names, part(i))
	}
	return names
}

// Only remove known cache names. Leave other Aims and user files alone.
func dropIndex() error { return remove(append(indexFiles(), summaryFile, pendingFile)) }

func remove(names []string) error {
	for _, file := range names {
		if err := os.Remove(path(file)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Keep each source in one stable shard so appending to a single log
// doesn't rewrite every provider's history. A migration can be retried
// until all shards have been written. Newer shards win over the old files.
func readParts(ctx context.Context) (index, bool, error) {
	idx, legacy := index{}, false
	for _, file := range legacyFiles() {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		var chunk index
		found, err := read(file, &chunk)
		if err != nil || found && chunk == nil {
			return nil, false, errShard
		}
		maps.Copy(idx, chunk)
		legacy = legacy || found
	}
	for i := range shardCount {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		chunk, err := readShard(part(i))
		if err != nil {
			return nil, false, err
		}
		maps.Copy(idx, chunk)
	}
	for k, s := range idx {
		if len(k) != 32 || s == nil || s.Offset < 0 || s.Size < 0 {
			return nil, false, errors.New("invalid analytics source metadata")
		}
	}
	return idx, legacy, nil
}
func saveChanges(ctx context.Context, idx, before index, migrate bool, now time.Time) error {
	var chunks [shardCount]index
	var dirty [shardCount]bool
	cutoff := now.AddDate(0, 0, -367).UnixMilli()
	for id, s := range idx {
		first, err := hex.DecodeString(id[:2])
		if err != nil {
			return err
		}
		i := int(first[0]) % shardCount
		n := len(s.Rows)
		s.Rows = slices.DeleteFunc(s.Rows, func(r record) bool { return r.At < cutoff })
		if prior := s.Prior; prior != nil {
			count := len(prior.Rows)
			prior.Rows = slices.DeleteFunc(prior.Rows, func(r record) bool { return r.At < cutoff })
			if count != len(prior.Rows) {
				dirty[i] = true
			}
		}
		if n != len(s.Rows) || migrate || s != before[id] {
			dirty[i] = true
		}
		if chunks[i] == nil {
			chunks[i] = index{}
		}
		chunks[i][id] = s
	}
	for id := range before {
		if idx[id] != nil {
			continue
		}
		first, err := hex.DecodeString(id[:2])
		if err != nil {
			return err
		}
		i := int(first[0]) % shardCount
		dirty[i] = true
		if chunks[i] == nil {
			chunks[i] = index{}
		}
	}
	for i, changed := range dirty {
		if !changed {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := writeShard(part(i), chunks[i]); err != nil {
			return err
		}
	}
	if migrate {
		return remove(legacyFiles())
	}
	return nil
}

// A memo contains only the requested local activity. Quotas, readiness and
// integration checks are always rebuilt from their own current evidence.
type memo struct {
	Match, CachedMatch, Shards string
	At, Until                  int64
	Activity                   Report
}

func indexStamp() string {
	sum := sha256.New()
	for _, name := range indexFiles() {
		info, err := os.Lstat(path(name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return ""
		}
		fmt.Fprintf(sum, "%s %s %d %d\n", name, identity(info), info.Size(), info.ModTime().UnixNano())
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func fingerprint(q Query, v Settings, src []source, own ownership, open []profiles.OpenSession, now time.Time, reg registrations) string {
	sum := sha256.New()
	q.Health = false
	q.Cached = false
	encoder := json.NewEncoder(sum)
	// Hash the proof rather than persisting any live session path or raw ID.
	// Bump when parser or pricing semantics change, even for unchanged source files.
	const reportRevision = 11
	for _, x := range []any{reportRevision, q, v, own, open, reg, now.Format("2006-01-02 MST -0700"), now.Location().String()} {
		if encoder.Encode(x) != nil {
			return ""
		}
	}
	for _, s := range src {
		fmt.Fprintf(sum, "%s %s %t %d %d\n", s.id+s.registration, identity(s.info), s.pending, s.info.Size(), s.modified())
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// The next wall-clock change that can affect the same query, even with
// no writes: local midnight, the rolling alert windows or a live rate.
func expiry(rows []*record, open []profiles.OpenSession, v Settings, now time.Time) int64 {
	at := now.UnixMilli()
	end := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location()).UnixMilli()
	consider := func(ms int64) {
		if ms > at && ms < end {
			end = ms
		}
	}
	for _, r := range rows {
		consider(r.At)
		consider(r.At + time.Hour.Milliseconds() + 1)
		consider(r.At + 7*time.Hour.Milliseconds() + 1)
		if len(open) > 0 {
			consider(r.At + time.Minute.Milliseconds() + 1)
		}
	}
	for _, s := range open {
		if s.State == profiles.Running && v.LongMinutes > 0 {
			consider(s.StateSince.Add(time.Duration(v.LongMinutes) * time.Minute).UnixMilli())
		}
	}
	return end
}

const cachedNote = "Index only. Source availability has not been checked."

func activity(ctx context.Context, cfg *config.Config, q Query, now time.Time, out *Report) error {
	v, err := settings()
	if err != nil {
		return err
	}
	out.Settings = v
	if !v.Enabled {
		return nil
	}
	done, err := lock("index", time.Second)
	if err != nil {
		return err
	}
	defer done()
	v, err = settings()
	out.Settings = v
	if err != nil || !v.Enabled {
		return err
	}
	open := profiles.SessionSnapshot()
	state, stateErr := config.LoadStateView(cfg)
	var events []interval
	if _, err = read("events.json", &events); err != nil || stateErr != nil {
		out.Notes = append(out.Notes, "Account evidence unavailable")
		events = nil
	}
	own := owners(events, open, cfg, state, now.UnixMilli())
	store, storeErr := meter.LoadStore()
	var reg registrations
	if storeErr == nil {
		reg, storeErr = managedRegistrations(store, now, q.Cached)
	}
	if storeErr != nil {
		out.Stats.unavailable("grok", "opencode")
		out.Notes = append(out.Notes, "Profile evidence unavailable")
	}
	if q.Cached {
		if _, e := os.Lstat(path(pendingFile)); !os.IsNotExist(e) {
			out.Stats.unavailable("")
			out.Notes = append(out.Notes, "Import incomplete. Refresh to continue.")
		}
	}
	var sources []source
	match, cachedMatch := "", ""
	if !q.Cached {
		dirs := roots(cfg, store)
		sources, err = inventory(ctx, dirs, &out.Stats)
		for i := range sources {
			sources[i].registration = reg.match(sources[i])
		}
		if err != nil {
			return err
		}
	}
	if out.Stats.Unavailable == 0 && len(out.Notes) == 0 {
		cachedMatch = fingerprint(q, v, nil, own, open, now, reg)
		if !q.Cached {
			match = fingerprint(q, v, sources, own, open, now, reg)
		}
		var prev memo
		ok, e := read(summaryFile, &prev)
		sameIndex := e == nil && ok && prev.Activity.Version == out.Version && prev.Shards != "" && prev.Shards == indexStamp()
		if q.Cached && sameIndex {
			// Preserve source coverage even when regrouping the last scan.
			out.Stats.Unavailable = prev.Activity.Stats.Unavailable
			out.Stats.UnavailableProviders = prev.Activity.Stats.UnavailableProviders
			out.Stats.Retained = prev.Activity.Stats.Retained
			out.Stats.RetainedPartial = prev.Activity.Stats.RetainedPartial
		}
		if sameIndex && cachedMatch != "" && prev.CachedMatch == cachedMatch &&
			(q.Cached || match != "" && prev.Match == match) &&
			prev.At <= now.UnixMilli() && prev.Until > now.UnixMilli() {
			*out = prev.Activity
			out.Stats.Bytes = 0
			out.Stats.Changed = 0
			out.Stats.Reused = true
			if q.Cached {
				out.Notes = append(out.Notes, cachedNote)
			}
			return ctx.Err()
		}
	}
	idx, migrate, err := readParts(ctx)
	if err != nil {
		return err
	}
	if q.Cached {
		out.Notes = append(out.Notes, cachedNote)
	} else {
		if err := importSources(ctx, sources, idx, v.HideProjects, &out.Stats, migrate, now, 10*time.Second); err != nil {
			return err
		}
		// A pending SQLite journal is in the fingerprint. Reuse the
		// incomplete summary only while the journal is still present.
		pending := 0
		for _, source := range sources {
			if source.pending {
				pending++
			}
		}
		if out.Stats.Unavailable != pending {
			match = ""
		}
	}
	rows := uniqueRegistered(idx, &out.Stats, reg)
	if q.Session != "" {
		scope := conversation(rows, q.conversation())
		rows = scope.rows
		events = slices.DeleteFunc(events, func(i interval) bool { return !scope.sessions[i.Session] })
		open = slices.DeleteFunc(open, func(s profiles.OpenSession) bool { return !scope.sessions[key(s.Conversation)] })
		out.Session = scope.id
		if q.Provider == "" && len(rows) > 0 {
			q.Provider = rows[0].Provider
		}
		if q.Days == 0 {
			q.Days = scope.days(now)
		}
	}
	out.timeline(events, q, now, own)
	if err = ctx.Err(); err != nil {
		return err
	}
	out.aggregate(rows, own, reg, q, now)
	out.live(open, rows, own, now)
	if err = ctx.Err(); err != nil {
		return err
	}
	if !q.Cached && q.Session == "" && len(out.Groups) <= 5000 {
		if match == "" {
			// Keep coverage for cached regrouping without reusing a failed scan.
			cachedMatch = ""
		}
		// Optional acceleration. A failed memo write cannot invalidate the index.
		_ = write(summaryFile, memo{Match: match, CachedMatch: cachedMatch, Shards: indexStamp(), At: now.UnixMilli(), Until: expiry(rows, open, v, now), Activity: *out})
	}
	return nil
}

// A log moved to another folder is the same file with the same content.
// Its entry goes along, so it isn't also kept as one whose source is gone.
func followMoves(sources []source, idx index, present map[string]bool) bool {
	gone := map[string][]string{}
	for id, s := range idx {
		if !present[id] && s.Offset > 0 && s.Guard != "" {
			k := s.sourceProvider() + s.Identity
			gone[k] = append(gone[k], id)
		}
	}
	moved := false
	for _, src := range sources {
		if idx[src.id] != nil {
			continue
		}
		for _, id := range gone[src.provider+identity(src.info)] {
			s := idx[id]
			if s == nil || s.guarded(src.name) > src.info.Size() || !guarded(src.name, s) {
				continue
			}
			idx[src.id] = s
			delete(idx, id)
			moved = true
			break
		}
	}
	return moved
}

func guarded(name string, s *stream) bool {
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	return guard(f, s.guarded(name)) == s.Guard
}

// Persist progress after complete sources or guarded JSONL record boundaries.
// A cancelled import leaves a marker so cached reads cannot imply completeness.
func importSources(ctx context.Context, sources []source, idx index, hide bool, st *Stats, migrate bool, now time.Time, interval time.Duration) (result error) {
	before := maps.Clone(idx)
	present := make(map[string]bool, len(sources))
	for _, src := range sources {
		present[src.id] = true
	}
	cutoff := now.AddDate(0, 0, -367).UnixMilli()
	dirty := followMoves(sources, idx, present) || migrate
	for id, s := range idx {
		if present[id] {
			continue
		}
		if !slices.ContainsFunc(s.reading().Rows, func(r record) bool { return r.At >= cutoff }) {
			delete(idx, id)
			dirty = true
			continue
		}
		if !st.missing(s.sourceProvider()) {
			st.Retained++
			// Keep the checkpoint in case the file returns. Its absence
			// doesn't make the other sources unreadable.
			if s.reading().Incomplete {
				st.RetainedPartial++
			}
		}
		if slices.ContainsFunc(s.reading().Rows, func(r record) bool { return r.At < cutoff }) {
			dirty = true
		}
	}
	marked := false
	save := func(saveCtx context.Context) error {
		if !dirty {
			return nil
		}
		if !marked {
			if err := os.Remove(path(summaryFile)); err != nil && !os.IsNotExist(err) {
				return err
			}
			if err := write(pendingFile, true); err != nil {
				return err
			}
			marked = true
		}
		if err := saveChanges(saveCtx, idx, before, migrate, now); err != nil {
			return err
		}
		migrate = false
		dirty = false
		return nil
	}
	// Preserve completed work on an early interrupt, even before the
	// periodic checkpoint. Keep the lock until this bounded flush ends.
	defer func() {
		if dirty && ctx.Err() != nil {
			flush, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			if e := save(flush); e != nil {
				result = errors.Join(result, e)
			}
		}
	}()
	next := time.Now().Add(interval)
	for i, src := range sources {
		for {
			changes, failures := st.Changed, st.Unavailable
			err := refresh(ctx, sources[i:i+1], idx, hide, st)
			s := idx[src.id]
			if st.Unavailable == failures && s != nil && (s.Registration != src.registration || s.Provider != src.provider) {
				cp := *s
				cp.Registration = src.registration
				cp.Provider = src.provider
				idx[src.id] = &cp
				dirty = true
			}
			dirty = dirty || changes != st.Changed
			if err != nil {
				return err
			}
			if dirty && !time.Now().Before(next) {
				if err := save(ctx); err != nil {
					return err
				}
				before = maps.Clone(idx)
				next = time.Now().Add(interval)
			}
			if s == nil || !s.Incomplete || changes == st.Changed {
				break
			}
		}
	}
	if err := save(ctx); err != nil {
		return err
	}
	if err := os.Remove(path(pendingFile)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return ctx.Err()
}
