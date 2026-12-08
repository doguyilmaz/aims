package meter

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
)

// A claim says one aims process is asking a tool right now, so the app,
// keepalive and the CLI starting together ask it once between them.
type claimRecord struct {
	PID int       `json:"pid"`
	At  time.Time `json:"at"`
}

// claimTTL outlives the longest read, so a claim left by a process killed
// mid-read lets go once no read of it can still be running.
const claimTTL = readTimeout + 15*time.Second

func claimsPath() string { return filepath.Join(config.Home(), "meter-claims.json") }

func loadClaims() map[string]claimRecord {
	var c map[string]claimRecord
	if !fsx.ReadJSONLenient(claimsPath(), &c) || c == nil {
		return map[string]claimRecord{}
	}
	return c
}

func (c claimRecord) live(now time.Time) bool {
	return c.PID > 0 && !c.At.After(now.Add(time.Minute)) && now.Sub(c.At) < claimTTL && proc.Alive(c.PID)
}

// claim takes the tools this process should ask. A bulk refresh skips a tool
// another process is asking or that is not due, judged on the cache as it is
// now rather than as it was when this process started; a named refresh
// skips no due check but waits on, instead of repeating, a read in progress.
func claim(ms []Meter, bulk bool) (mine, busy []string) {
	if len(ms) == 0 {
		return nil, nil
	}
	err := fsx.WithLock(claimsPath(), func() error {
		claims, cache, now := loadClaims(), loadReadings(), config.Now()
		for id, c := range claims {
			if !c.live(now) {
				delete(claims, id)
			}
		}
		for _, m := range ms {
			id := m.ID()
			if _, taken := claims[id]; taken {
				if !bulk {
					busy = append(busy, id)
				}
				continue
			}
			if bulk && !due(observedReading(cache[id]), now) {
				continue
			}
			claims[id] = claimRecord{PID: os.Getpid(), At: now.UTC()}
			mine = append(mine, id)
		}
		if len(mine) == 0 {
			return nil
		}
		return fsx.WriteJSON(claimsPath(), claims, 0o600)
	})
	if err != nil {
		// Without the shared claim this process still asks what is due.
		mine, busy = nil, nil
		cache, now := loadReadings(), config.Now()
		for _, m := range ms {
			if !bulk || due(observedReading(cache[m.ID()]), now) {
				mine = append(mine, m.ID())
			}
		}
	}
	return mine, busy
}

// release gives up this process's claims once their readings are saved.
func release(ids []string) {
	if len(ids) == 0 {
		return
	}
	_ = fsx.WithLock(claimsPath(), func() error {
		claims := loadClaims()
		for _, id := range ids {
			if c, ok := claims[id]; ok && c.PID == os.Getpid() {
				delete(claims, id)
			}
		}
		return fsx.WriteJSON(claimsPath(), claims, 0o600)
	})
}

// awaitRelease waits until other processes finish asking ids.
func awaitRelease(ctx context.Context, ids []string) {
	if len(ids) == 0 {
		return
	}
	deadline := time.NewTimer(claimTTL)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		claims, now := loadClaims(), config.Now()
		if !slices.ContainsFunc(ids, func(id string) bool { c, ok := claims[id]; return ok && c.live(now) }) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-tick.C:
		}
	}
}
