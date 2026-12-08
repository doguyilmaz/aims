package meter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var _ Profiled = grok{}

// grokRow is the one row Grok reports without profiles.
const grokRow = "credits"

// grokCredentialVars carry a login or a key that outranks, or stands in for,
// a profile's own login: a signed-out profile would bill the key otherwise.
var grokCredentialVars = []string{"XAI_API_KEY", "GROK_CODE_XAI_API_KEY", "GROK_AUTH"}

func (grok) HomeVars() []string { return []string{"GROK_HOME", "GROK_AUTH_PATH"} }

func (g grok) Env(base []string, dir string, p Profile) []string {
	out := slices.Clone(base)
	for _, k := range grokCredentialVars {
		out = setEnv(out, k, "", false)
	}
	if p.Existing {
		return savedEnv(out, g, &p)
	}
	out = setEnv(out, "GROK_HOME", dir, true)
	out = setEnv(out, "GROK_AUTH_PATH", "", false)
	// One managed binary for every home, not one download per profile.
	return setEnv(out, "GROK_DISABLE_AUTOUPDATER", "1", true)
}

func (grok) NativeHome(env []string) string {
	if v := getenv(env, "GROK_HOME"); v != "" {
		return v
	}
	return filepath.Join(homeIn(env), ".grok")
}

func (grok) LoginArgs() []string  { return []string{"login"} }
func (grok) LogoutArgs() []string { return []string{"logout"} }

// grokAuthLimit bounds the auth file aims reads; Grok's is a few KB.
const grokAuthLimit = 1 << 20

// Identity reads the account of the home's auth.json, which Grok keys by
// issuer and client: each login there carries the account's e-mail, user ID
// and team ID beside its tokens. Only those three fields are decoded; the
// tokens are skipped by the decoder and never kept, printed or stored.
// User and team IDs are kept only as hashes.
func (g grok) Identity(env []string) (Identity, bool) {
	path := getenv(env, "GROK_AUTH_PATH")
	if path == "" {
		path = filepath.Join(g.NativeHome(env), "auth.json")
	}
	f, err := os.Open(path)
	if err != nil {
		return Identity{}, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, grokAuthLimit))
	if err != nil {
		return Identity{}, false
	}
	return parseGrokIdentity(b)
}

func parseGrokIdentity(b []byte) (Identity, bool) {
	var logins map[string]struct {
		Email  string `json:"email"`
		UserID string `json:"user_id"`
		TeamID string `json:"team_id"`
	}
	if json.Unmarshal(b, &logins) != nil {
		return Identity{}, false
	}
	keys := make([]string, 0, len(logins))
	for k := range logins {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// A login with an e-mail (grok.com) names the account better than one
	// with an ID alone (a Cursor session).
	best, found := Identity{}, false
	for _, k := range keys {
		l := logins[k]
		id := Identity{Email: strings.TrimSpace(l.Email), User: opaque("user", l.UserID), Team: opaque("team", l.TeamID)}
		if id.Email == "" && id.User == "" {
			continue
		}
		if !found || (best.Email == "" && id.Email != "") {
			best, found = id, true
		}
	}
	return best, found
}

// opaque is a stable, non-reversible label for an account ID.
func opaque(kind, id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("aims/grok/" + kind + "/" + id))
	return hex.EncodeToString(sum[:8])
}
