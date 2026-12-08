package meter

import (
	"context"
	"path/filepath"
	"slices"
)

var (
	_ Profiled      = opencode{}
	_ profileReader = opencode{}
)

// openCodeCredentialVars carry a key that stands in for a profile's own
// login: a signed-out profile would use the parent's key otherwise.
var openCodeCredentialVars = []string{"OPENCODE_API_KEY"}

// openCodeConsole is the integration whose login the usage limits read.
const openCodeConsole = "opencode"

// HomeVars place OpenCode's store: its data (opencode.db, with the login),
// its state (the address of its background service) and a database path
// that outranks both.
func (opencode) HomeVars() []string {
	return []string{"XDG_DATA_HOME", "XDG_STATE_HOME", "OPENCODE_DB"}
}

func (o opencode) Env(base []string, dir string, p Profile) []string {
	out := slices.Clone(base)
	for _, k := range openCodeCredentialVars {
		out = setEnv(out, k, "", false)
	}
	if p.Existing {
		return savedEnv(out, o, &p)
	}
	// Data and state move together: with data alone, OpenCode still reaches
	// the user's own background service and its login. Config and cache stay
	// shared, plugins and settings with them.
	out = setEnv(out, "XDG_DATA_HOME", filepath.Join(dir, "data"), true)
	out = setEnv(out, "XDG_STATE_HOME", filepath.Join(dir, "state"), true)
	return setEnv(out, "OPENCODE_DB", "", false)
}

func (opencode) NativeHome(env []string) string {
	if v := getenv(env, "XDG_DATA_HOME"); v != "" {
		return filepath.Join(v, "opencode")
	}
	return filepath.Join(homeIn(env), ".local", "share", "opencode")
}

// SingleRow: OpenCode reports a row per budget and one for Go.
func (opencode) SingleRow() string { return "" }

// private are the flags that keep a profile of aims' own off any background
// service: a private server runs for the one command and exits with it. The
// tool's own login keeps the user's service, as OpenCode does by itself.
func (opencode) private(p Profile) []string {
	if p.Existing {
		return nil
	}
	return []string{"--standalone"}
}

func (o opencode) LoginArgs(p Profile) []string {
	return append(o.private(p), "auth", "login", openCodeConsole)
}

func (o opencode) LogoutArgs(p Profile) []string {
	return append(o.private(p), "auth", "logout", openCodeConsole)
}

func (o opencode) ReadProfile(ctx context.Context, bin string, env []string, p Profile) Reading {
	return o.read(ctx, bin, env, o.private(p)...)
}

// Identity: OpenCode keeps the account's e-mail only beside its tokens, which
// aims never reads. The usage reading names the account by its Console
// workspace instead.
func (opencode) Identity([]string) (Identity, bool) { return Identity{}, false }
