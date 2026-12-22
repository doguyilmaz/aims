package meter

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
	"github.com/doguyilmaz/aims/internal/usagehist"
)

// Profiled is a meter whose tool can keep several logins, one per home
// folder. aims runs its CLI with a profile's environment to log the profile
// in and out and to read its usage.
type Profiled interface {
	Meter
	// HomeVars are the variables that place the tool's login; an existing
	// profile saves them as they were when it adopted the login.
	HomeVars() []string
	// Env is base changed to run the tool on one profile: dir is the
	// profile's own home, unused by an existing profile.
	Env(base []string, dir string, p Profile) []string
	// NativeHome is the home the tool uses in env when no profile sets one.
	NativeHome(env []string) string
	// SingleRow is the ID of the one row the tool reports without profiles,
	// which a profile's row is named after; "" when it reports several, each
	// then kept below the profile's name.
	SingleRow() string
	LoginArgs(p Profile) []string
	LogoutArgs(p Profile) []string
	// Identity is the account the profile's home is logged in to, read
	// offline from the tool's own files. ok is false when none is known;
	// aims then names it by the account its last reading reported.
	Identity(env []string) (id Identity, ok bool)
}

// profileReader is a profiled meter that reads a profile's usage another way
// than the tool's own login.
type profileReader interface {
	ReadProfile(ctx context.Context, bin string, env []string, p Profile) Reading
}

// Identity names an account without any credential: an e-mail when the tool
// keeps one, else opaque hashes of its user and team IDs.
type Identity struct {
	Email string `json:"email,omitempty"`
	// Name labels an account without an e-mail, such as a workspace.
	Name string `json:"-"`
	User string `json:"-"`
	Team string `json:"-"`
}

// Same reports whether two identities are one account: one user, in one
// team. Without user IDs on both sides the e-mails decide, and without
// either the team is the account (an OpenCode Console workspace).
func (a Identity) Same(b Identity) bool {
	if a.Team != b.Team {
		return false
	}
	if a.User != "" && b.User != "" {
		return a.User == b.User
	}
	if a.Email != "" && b.Email != "" {
		return strings.EqualFold(a.Email, b.Email)
	}
	return a.Team != "" && a.User == "" && b.User == "" && a.Email == "" && b.Email == ""
}

// opaque is a stable, non-reversible label for one tool's account ID.
func opaque(tool, kind, id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("aims/" + tool + "/" + kind + "/" + id))
	return hex.EncodeToString(sum[:8])
}

// readingIdentity is the account the reading keyed key was reported for,
// while it is still logged in.
func readingIdentity(key string) (Identity, bool) {
	r := loadReadings()[key]
	if r.Account == nil {
		return Identity{}, false
	}
	if kind, _ := r.errorKind(); kind == KindSignIn {
		return Identity{}, false
	}
	id := Identity{Name: r.Account.Name, User: r.Account.User, Team: r.Account.Team}
	return id, id.User != "" || id.Team != ""
}

// Profile is one named login of a profiled meter.
type Profile struct {
	// Existing profiles use the login the tool already had, in its own home.
	Existing bool `json:"existing,omitempty"`
	// Env holds an existing profile's HomeVars as they were adopted; "" is unset.
	Env          map[string]string `json:"env,omitempty"`
	Generation   string            `json:"generation"`
	CreatedAt    time.Time         `json:"createdAt"`
	GenerationAt time.Time         `json:"generationAt,omitzero"`
	// Held keeps the profile out of automatic choices.
	Held bool `json:"held,omitempty"`
}

// Accounts are one meter's profiles.
type Accounts struct {
	Active   string              `json:"active,omitempty"`
	Order    []string            `json:"order"`
	Profiles map[string]*Profile `json:"profiles"`
}

// Store is ~/.aims/meter-profiles.json. It is kept out of config.json, which
// older aims versions rewrite and reject unknown tools in.
type Store struct {
	Version int                  `json:"version"`
	Meters  map[string]*Accounts `json:"meters"`
}

const storeVersion = 1

func storePath() string { return filepath.Join(config.Home(), "meter-profiles.json") }

// Profiles lists the meters that keep named profiles.
func Profiles() []Profiled {
	var out []Profiled
	for _, m := range all {
		if p, ok := m.(Profiled); ok {
			out = append(out, p)
		}
	}
	return out
}

// ProfiledMeter finds a profiled meter by ID.
func ProfiledMeter(id string) (Profiled, bool) {
	for _, p := range Profiles() {
		if p.ID() == id {
			return p, true
		}
	}
	return nil, false
}

// Find finds any meter by ID.
func Find(id string) (Meter, bool) {
	for _, m := range all {
		if m.ID() == id {
			return m, true
		}
	}
	return nil, false
}

// BinPath is the meter's CLI on PATH ("" when absent).
func BinPath(m Meter) string { return binOf(m.ID(), m.Bin()) }

// LoadStore reads the meter profiles. A store aims cannot read is an error,
// never an empty one, so no command overwrites it.
func LoadStore() (Store, error) {
	s := Store{Version: storeVersion, Meters: map[string]*Accounts{}}
	if _, err := fsx.ReadJSON(storePath(), &s); err != nil {
		return s, fmt.Errorf("meter-profiles.json: %w", err)
	}
	if s.Version != storeVersion {
		return s, fmt.Errorf("meter-profiles.json has version %d, which this aims cannot read; update aims", s.Version)
	}
	if s.Meters == nil {
		s.Meters = map[string]*Accounts{}
	}
	for _, a := range s.Meters {
		if a != nil && a.Profiles == nil {
			a.Profiles = map[string]*Profile{}
		}
	}
	return s, nil
}

// Of returns id's accounts, empty when it has none.
func (s Store) Of(id string) Accounts {
	if a := s.Meters[id]; a != nil {
		return *a
	}
	return Accounts{Profiles: map[string]*Profile{}}
}

func updateStore(change func(*Store) error) (Store, error) {
	var out Store
	if err := os.MkdirAll(config.Home(), 0o700); err != nil {
		return out, err
	}
	err := fsx.WithLock(storePath(), func() error {
		s, err := LoadStore()
		if err != nil {
			return err
		}
		if err := change(&s); err != nil {
			return err
		}
		for id, a := range s.Meters {
			if a == nil || len(a.Order) == 0 {
				delete(s.Meters, id)
			}
		}
		out = s
		return fsx.WriteJSON(storePath(), s, 0o600)
	})
	return out, err
}

// Dir is where a profile's login lives: the tool's own home for an existing
// profile, else ~/.aims/profiles/<id>/<name>.
func Dir(m Profiled, name string, p *Profile) string {
	if p != nil && p.Existing {
		return m.NativeHome(savedEnv(os.Environ(), m, p))
	}
	return filepath.Join(config.ProfilesRoot(), m.ID(), name)
}

// ProfileEnv is the environment the tool runs in for profile name.
func ProfileEnv(m Profiled, name string) ([]string, *Profile, error) {
	s, err := LoadStore()
	if err != nil {
		return nil, nil, err
	}
	p := s.Of(m.ID()).Profiles[name]
	if p == nil {
		return nil, nil, fmt.Errorf("no %s profile %q (see: aims status %s)", m.ID(), name, m.ID())
	}
	return m.Env(os.Environ(), Dir(m, name, p), *p), p, nil
}

// savedEnv is base with an existing profile's home variables as adopted.
func savedEnv(base []string, m Profiled, p *Profile) []string {
	out := base
	for _, k := range m.HomeVars() {
		v, ok := p.Env[k]
		out = setEnv(out, k, v, ok && v != "")
	}
	return out
}

// setEnv sets key to v in env (a copy), or removes it when !set.
func setEnv(env []string, key, v string, set bool) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(e string) bool {
		k, _, _ := strings.Cut(e, "=")
		return k == key
	})
	if set {
		out = append(out, key+"="+v)
	}
	return out
}

// AddResult is what AddProfile did.
type AddResult struct {
	Dir    string
	Active bool
	// SameAs lists the profiles already logged in to this login's account.
	SameAs []string
	// Identity is the adopted login's account, for --existing.
	Identity *Identity
	// Renamed are the usage rows of the adopted login, renamed after the profile.
	Renamed []RowRename
}

// RowRename is a usage row's ID before and after a rename.
type RowRename struct{ From, To string }

// adoptedRows pairs the rows of the tool's own login without profiles with
// the IDs they have in profile name once it adopts that login.
func adoptedRows(m Profiled, name string) []RowRename {
	if row := m.SingleRow(); row != "" {
		return []RowRename{{row, name}}
	}
	var out []RowRename
	for i, r := range loadReadings()[m.ID()].Rows {
		out = append(out, RowRename{RowID(r, i), profileRowID(m.ID(), name, r, i)})
	}
	return out
}

// AddProfile registers a profile. A new one gets its own empty home; an
// existing one adopts the tool's own login and takes over its native
// reading, history and reminders.
func AddProfile(m Profiled, name string, existing bool) (AddResult, error) {
	if !config.ValidName(name) {
		return AddResult{}, fmt.Errorf("invalid profile name %q: use letters, digits, '.', '_' or '-' (at most 40, starting and ending with a letter or digit)", name)
	}
	id := m.ID()
	p := &Profile{Existing: existing, Generation: rand.Text(), CreatedAt: config.Now().UTC()}
	p.GenerationAt = p.CreatedAt
	if existing {
		p.Env = map[string]string{}
		for _, k := range m.HomeVars() {
			p.Env[k] = os.Getenv(k)
		}
	}
	dir := Dir(m, name, p)
	var res AddResult
	_, err := updateStore(func(s *Store) error {
		a := s.Meters[id]
		if a == nil {
			a = &Accounts{Profiles: map[string]*Profile{}}
			s.Meters[id] = a
		}
		for _, n := range a.Order {
			if strings.EqualFold(n, name) {
				return fmt.Errorf("%s already has a profile %q", id, n)
			}
			if existing && a.Profiles[n].Existing {
				return fmt.Errorf("%s/%s already uses %s's own login", id, n, m.Title())
			}
		}
		if !existing {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			if err := os.Chmod(dir, 0o700); err != nil {
				return err
			}
		}
		a.Profiles[name] = p
		a.Order = append(a.Order, name)
		if a.Active == "" {
			a.Active = name
		}
		res.Active = a.Active == name
		return nil
	})
	if err != nil {
		return AddResult{}, err
	}
	res.Dir = dir
	if existing {
		// The native reading becomes this profile's: same cache key, its rows
		// renamed after the profile.
		res.Renamed = adoptedRows(m, name)
		for _, r := range res.Renamed {
			_ = usagehist.Rename(id+"/"+r.From, id+"/"+r.To)
		}
	} else {
		forget(id, cacheKey(id, name, p), name)
	}
	if ident, ok := identityOf(m, name, p); ok {
		res.Identity = &ident
		res.SameAs = SameAs(m, name, ident)
	}
	return res, nil
}

// forget drops profile name's cached reading, keyed key, and its history.
func forget(id, key, name string) {
	_ = fsx.WithLock(path(), func() error {
		cache := loadReadings()
		if _, ok := cache[key]; !ok {
			return nil
		}
		delete(cache, key)
		return fsx.WriteJSON(path(), cache, 0o600)
	})
	_ = usagehist.Remove(tool.ID(id), profileRowPrefix(id, name, key == id))
}

func identityOf(m Profiled, name string, p *Profile) (Identity, bool) {
	if id, ok := m.Identity(envFor(m, name, p)); ok {
		return id, true
	}
	return readingIdentity(cacheKey(m.ID(), name, p))
}

// Identify is the account profile name is logged in to.
func Identify(m Profiled, name string) (Identity, bool) {
	s, err := LoadStore()
	if err != nil {
		return Identity{}, false
	}
	p := s.Of(m.ID()).Profiles[name]
	if p == nil {
		return Identity{}, false
	}
	return identityOf(m, name, p)
}

// SameAs lists the other profiles logged in to ident's account, in order.
func SameAs(m Profiled, name string, ident Identity) []string {
	s, err := LoadStore()
	if err != nil {
		return nil
	}
	a := s.Of(m.ID())
	var out []string
	for _, n := range a.Order {
		if n == name {
			continue
		}
		if o, ok := identityOf(m, n, a.Profiles[n]); ok && o.Same(ident) {
			out = append(out, n)
		}
	}
	return out
}

// NativeIdentity is the account of the tool's own login, which no profile
// may have adopted yet.
func NativeIdentity(m Profiled) (Identity, bool) {
	if id, ok := m.Identity(nil); ok {
		return id, true
	}
	return readingIdentity(m.ID())
}

// HasExisting reports whether a profile of m adopted the tool's own login.
func HasExisting(m Profiled) bool {
	s, err := LoadStore()
	if err != nil {
		return false
	}
	a := s.Of(m.ID())
	return slices.ContainsFunc(a.Order, func(n string) bool { return a.Profiles[n].Existing })
}

// LoggedIn records a login of profile name: readings and history from before
// belong to whoever was logged in then.
func LoggedIn(m Profiled, name string) error {
	return rotate(m, name)
}

func rotate(m Profiled, name string) error {
	var p *Profile
	_, err := updateStore(func(s *Store) error {
		a := s.Meters[m.ID()]
		if a == nil || a.Profiles[name] == nil {
			return fmt.Errorf("no %s profile %q", m.ID(), name)
		}
		p = a.Profiles[name]
		p.Generation = rand.Text()
		p.GenerationAt = config.Now().UTC()
		return nil
	})
	if err != nil {
		return err
	}
	forget(m.ID(), cacheKey(m.ID(), name, p), name)
	return nil
}

// Logout runs the tool's own logout for profile name, then forgets its
// reading and history.
func Logout(m Profiled, name string, run func(bin string, args, env []string) error) error {
	env, p, err := ProfileEnv(m, name)
	if err != nil {
		return err
	}
	bin := BinPath(m)
	if bin == "" {
		return fmt.Errorf("%s is not installed", m.Title())
	}
	if err := run(bin, m.LogoutArgs(*p), env); err != nil {
		return err
	}
	return rotate(m, name)
}

// RemoveResult is what RemoveProfile did.
type RemoveResult struct {
	Dir       string
	Purged    bool
	LogoutErr error
	// Renamed are the usage rows the tool's own login has again.
	Renamed []RowRename
}

// LogoutWith runs a tool's own logout for a profile, for at most a minute.
func LogoutWith(ctx context.Context) func(bin string, args, env []string) error {
	return func(bin string, args, env []string) error {
		out, code, err := proc.CombinedOutputContext(ctx, bin, args, env, time.Minute)
		if err != nil {
			return err
		}
		if code != 0 {
			return &tool.CommandError{Output: out, Code: code}
		}
		return nil
	}
}

// ErrPurgeExisting: an existing profile's login is the tool's own.
var ErrPurgeExisting = errors.New("uses the tool's own login, which aims never deletes; remove it without --purge")

// RemoveProfile forgets profile name. With purge it logs it out first and
// deletes its folder, which must be one aims created, and hold no git
// worktree unless force.
func RemoveProfile(m Profiled, name string, purge, force bool, logout func(bin string, args, env []string) error) (RemoveResult, error) {
	s, err := LoadStore()
	if err != nil {
		return RemoveResult{}, err
	}
	p := s.Of(m.ID()).Profiles[name]
	if p == nil {
		return RemoveResult{}, fmt.Errorf("no %s profile %q (see: aims status %s)", m.ID(), name, m.ID())
	}
	res := RemoveResult{Dir: Dir(m, name, p)}
	if purge {
		root := filepath.Join(config.ProfilesRoot(), m.ID())
		if p.Existing {
			return res, fmt.Errorf("%s/%s %w", m.ID(), name, ErrPurgeExisting)
		}
		if !fsx.Within(res.Dir, root) || fsx.Abs(res.Dir) == fsx.Abs(root) {
			return res, fmt.Errorf("%s is not a folder aims created; remove the profile without --purge", fsx.Tildify(res.Dir))
		}
		if !force {
			if err := fsx.NoWorktrees(res.Dir); err != nil {
				return res, err
			}
		}
		if bin := BinPath(m); bin != "" {
			env, _, _ := ProfileEnv(m, name)
			res.LogoutErr = logout(bin, m.LogoutArgs(*p), env)
		}
	}
	if _, err := updateStore(func(s *Store) error {
		a := s.Meters[m.ID()]
		if a == nil || a.Profiles[name] == nil {
			return fmt.Errorf("no %s profile %q", m.ID(), name)
		}
		delete(a.Profiles, name)
		a.Order = slices.DeleteFunc(a.Order, func(n string) bool { return n == name })
		if a.Active == name {
			a.Active = ""
			if len(a.Order) > 0 {
				a.Active = a.Order[0]
			}
		}
		return nil
	}); err != nil {
		return res, err
	}
	if p.Existing {
		// The tool's own login shows as before again, history included.
		for _, r := range adoptedRows(m, name) {
			res.Renamed = append(res.Renamed, RowRename{r.To, r.From})
			_ = usagehist.Rename(m.ID()+"/"+r.To, m.ID()+"/"+r.From)
		}
	} else {
		forget(m.ID(), cacheKey(m.ID(), name, p), name)
	}
	if purge {
		if err := os.RemoveAll(res.Dir); err != nil {
			return res, err
		}
		res.Purged = true
		_ = os.Remove(filepath.Join(config.ProfilesRoot(), m.ID())) // only when empty
	}
	return res, nil
}

// Use makes name the profile new sessions start on. changed is false when it
// already was.
func Use(m Profiled, name string) (changed bool, err error) {
	_, err = updateStore(func(s *Store) error {
		a := s.Meters[m.ID()]
		if a == nil || a.Profiles[name] == nil {
			return fmt.Errorf("no %s profile %q (see: aims status %s)", m.ID(), name, m.ID())
		}
		changed = a.Active != name
		a.Active = name
		return nil
	})
	return changed, err
}

// Hold takes a profile out of automatic choices, or puts it back. free lists
// the profiles still in them.
func Hold(m Profiled, name string, on bool) (changed bool, free []string, err error) {
	_, err = updateStore(func(s *Store) error {
		a := s.Meters[m.ID()]
		if a == nil || a.Profiles[name] == nil {
			return fmt.Errorf("no %s profile %q (see: aims status %s)", m.ID(), name, m.ID())
		}
		p := a.Profiles[name]
		changed = p.Held != on
		p.Held = on
		for _, n := range a.Order {
			if !a.Profiles[n].Held {
				free = append(free, n)
			}
		}
		return nil
	})
	return changed, free, err
}

// cacheKey names a profile's reading in meters.json: an existing profile
// keeps the meter's own key, so its last native reading carries over.
func cacheKey(id, name string, p *Profile) string {
	if p.Existing {
		return id
	}
	return id + "/" + name
}

// profileRowPrefix keeps a profile of aims' own that is named like the tool's
// single row apart from that row: "@" is outside the valid profile names.
func profileRowPrefix(id, profile string, existing bool) string {
	if m, ok := ProfiledMeter(id); ok && !existing && profile != "" && profile == m.SingleRow() {
		return "@" + profile
	}
	return profile
}

// profileRowID is row i of a profile of meter id, in aims usage and its
// history: the prefix for a tool's single row, else the row below it.
func profileRowID(id, prefix string, r Row, i int) string {
	if m, ok := ProfiledMeter(id); ok && i == 0 && m.SingleRow() != "" {
		return prefix
	}
	return prefix + "/" + RowID(r, i)
}

// ParseTarget splits "grok@work" into a meter ID and a profile.
func ParseTarget(s string) (id, profile string) {
	id, profile, _ = strings.Cut(s, "@")
	return id, profile
}

// envFor builds the environment of a profile target.
func envFor(m Profiled, name string, p *Profile) []string {
	return m.Env(os.Environ(), Dir(m, name, p), *p)
}
