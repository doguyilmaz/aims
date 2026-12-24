package analytics

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/meter"
)

// This proves which managed profile recorded a turn, not which provider
// billed it. Never apply it to shared Claude/Codex or adopted native homes.
type registration struct {
	Account string
	Since   int64
	dirs    []string
}
type registrations map[string]registration

const anchorsFile = "registrations.json"

func managedRegistrations(store meter.Store, now time.Time, cached bool) (registrations, error) {
	result := registrations{}
	old := map[string]int64{}
	if _, err := read(anchorsFile, &old); err != nil {
		return nil, err
	}
	anchors := map[string]int64{}
	root, err := filepath.EvalSymlinks(config.ProfilesRoot())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, provider := range []string{"grok", "opencode"} {
		m, ok := meter.ProfiledMeter(provider)
		if !ok {
			continue
		}
		// Count aliases before considering ownership. The other claimant can
		// be a symlink, the native store or a profile with no known login.
		claims := map[string]int{}
		claim := func(base string) {
			if base == "" {
				return
			}
			stores := []string{base, filepath.Join(base, "storage", "message")}
			if provider == "grok" {
				stores = grokStores(base)
			}
			for _, store := range stores {
				if dir, err := filepath.EvalSymlinks(store); err == nil {
					claims[dir]++
				}
			}
		}
		claim(m.NativeHome(os.Environ()))
		for name, p := range store.Of(provider).Profiles {
			if p != nil && config.ValidName(name) {
				base := meter.Dir(m, name, p)
				if provider == "opencode" && !p.Existing {
					base = filepath.Join(base, "data", "opencode")
				}
				claim(base)
			}
		}
		for name, p := range store.Of(provider).Profiles {
			if p == nil || p.Existing || p.Generation == "" || !config.ValidName(name) || p.CreatedAt.IsZero() {
				continue
			}
			account := provider + "/" + name
			token := hash(account + "|" + p.Generation + "|" + p.CreatedAt.UTC().Format(time.RFC3339Nano))
			since := p.GenerationAt
			if v := old[token]; since.IsZero() && v > 0 {
				anchors[token] = v
				since = time.UnixMilli(v)
			}
			// A temporarily unavailable store cannot prove ownership now,
			// but it must not erase an existing generation's first observation.
			if root == "" {
				continue
			}
			base := meter.Dir(m, name, p)
			stores := grokStores(base)
			if provider == "opencode" {
				stores = []string{filepath.Join(base, "data", "opencode")}
			}
			// One store that isn't the profile's own leaves the others without
			// proof too, or the profile would look idle while it is in use.
			var dirs []string
			own := true
			for _, store := range stores {
				dir, e := filepath.EvalSymlinks(store)
				if os.IsNotExist(e) {
					continue
				}
				rel, e2 := filepath.Rel(config.ProfilesRoot(), store)
				own = own && e == nil && e2 == nil && dir == filepath.Join(root, rel) && claims[dir] == 1
				dirs = append(dirs, dir)
			}
			if !own || len(dirs) == 0 {
				continue
			}
			if provider == "opencode" {
				messages := filepath.Join(dirs[0], "storage", "message")
				if claims[messages] > 1 {
					continue
				}
				if actual, err := filepath.EvalSymlinks(messages); err == nil && actual != messages {
					continue
				}
			}
			if since.IsZero() {
				if cached {
					continue
				}
				// A legacy generation starts at its first verified scan.
				since = now
				anchors[token] = since.UnixMilli()
			}
			result[token] = registration{Account: account, Since: max(since.UnixMilli(), p.CreatedAt.UnixMilli()), dirs: dirs}
		}
	}
	if !cached && !maps.Equal(old, anchors) {
		if err := write(anchorsFile, anchors); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// grokStores are the folders of a Grok home that hold sessions, those of
// Grok 2 in the second.
func grokStores(home string) []string {
	return []string{filepath.Join(home, "sessions"), filepath.Join(home, "agent-host", "sessions")}
}

func (reg registrations) match(src source) string {
	id := strings.TrimSuffix(src.provider, "-db")
	if (id != "grok" && id != "opencode") || !singleLink(src.info) {
		return ""
	}
	found := ""
	for token, p := range reg {
		if !strings.HasPrefix(p.Account, id+"/") || !slices.ContainsFunc(p.dirs, func(dir string) bool {
			return strings.HasPrefix(src.name, dir+string(filepath.Separator))
		}) {
			continue
		}
		if found != "" {
			return ""
		}
		found = token
	}
	return found
}

func (reg registrations) covers(account string, since int64) bool {
	for _, r := range reg {
		if r.Account == account && r.Since <= since {
			return true
		}
	}
	return false
}
