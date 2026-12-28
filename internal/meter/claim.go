package meter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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

// claim takes the readings this process should ask for, keyed by target. A
// scheduled refresh skips claimed targets and checks whether each unclaimed
// target is due using the current cache. Other refreshes share active reads.
func claim(ts []target, when timing) (mine, busy map[string]claimRecord) {
	if len(ts) == 0 {
		return nil, nil
	}
	mine, busy = make(map[string]claimRecord), make(map[string]claimRecord)
	isDue := func(t target, last Reading, now time.Time) bool { return due(t.m.ID(), last, now) }
	if when == scheduled {
		intervals := map[string]time.Duration{}
		for _, t := range ts {
			if id := t.m.ID(); intervals[id] == 0 {
				intervals[id] = scheduledInterval(id, ts)
			}
		}
		isDue = func(t target, last Reading, now time.Time) bool {
			return scheduledDue(t.m.ID(), last, intervals[t.m.ID()], now)
		}
	}
	err := fsx.WithLock(claimsPath(), func() error {
		claims, cache, now := loadClaims(), loadReadings(), config.Now()
		for id, c := range claims {
			if !c.live(now) {
				delete(claims, id)
			}
		}
		for _, t := range ts {
			if other, taken := claims[t.key]; taken {
				if when == forced {
					busy[t.key] = other
				}
				continue
			}
			if when != forced && !isDue(t, observedReading(cache[t.key]), now) {
				continue
			}
			claims[t.key] = claimRecord{PID: os.Getpid(), At: now.UTC()}
			mine[t.key] = claims[t.key]
		}
		if len(mine) == 0 {
			return nil
		}
		return fsx.WriteJSON(claimsPath(), claims, 0o600)
	})
	if err != nil {
		mine = make(map[string]claimRecord)
		claims, cache, now := loadClaims(), loadReadings(), config.Now()
		for _, t := range ts {
			if _, shared := busy[t.key]; shared {
				continue
			}
			if other, taken := claims[t.key]; taken && other.live(now) {
				if when == forced {
					busy[t.key] = other
				}
				continue
			}
			if when == forced || isDue(t, observedReading(cache[t.key]), now) {
				mine[t.key] = claimRecord{}
			}
		}
	}
	return mine, busy
}

// release gives up this process's claims once their readings are saved.
func release(mine map[string]claimRecord) {
	if len(mine) == 0 {
		return
	}
	_ = fsx.WithLock(claimsPath(), func() error {
		claims := loadClaims()
		for id, owner := range mine {
			if c, ok := claims[id]; ok && c == owner && owner.PID > 0 {
				delete(claims, id)
			}
		}
		return fsx.WriteJSON(claimsPath(), claims, 0o600)
	})
}

// Wait for the claimed read and confirm the owner actually saved a result.
// If the owner dies after contacting a provider, a named refresh reports the
// interruption so the caller can decide whether to ask again.
func awaitRelease(ctx context.Context, busy map[string]claimRecord) error {
	if len(busy) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, claimTTL)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		claims, now := loadClaims(), config.Now()
		var cache map[string]Reading
		for id, owner := range busy {
			if current := claims[id]; current == owner && current.live(now) {
				continue
			}
			if cache == nil {
				cache = loadReadings()
			}
			at := cache[id].AttemptedAt
			if at.Before(owner.At) || at.After(config.Now()) {
				return fmt.Errorf("%s refresh ended without saving a reading", id)
			}
			delete(busy, id)
		}
		if len(busy) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
