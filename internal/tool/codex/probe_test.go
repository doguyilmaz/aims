package codex

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

// Codex drops a login it is renewing when its input ends. A renewed one that
// is not saved is lost: its refresh token works once.
func TestProbeLeavesTimeToSaveARenewedLogin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX app-server fixture")
	}
	pause := savePause
	t.Cleanup(func() { savePause = pause })
	savePause = time.Second
	const usage = `"result":{"rateLimits":{"primary":{"usedPercent":1}}}`
	const refused = `"error":{"message":"failed to fetch codex rate limits: 401 Unauthorized"}`
	const account, none = `{"account":{"type":"chatgpt"}}`, `{"account":null,"requiresOpenaiAuth":true}`
	for name, c := range map[string]struct {
		account string
		limits  string
		refresh bool
		after   string
		saved   bool
	}{
		// Not saved: a plain read does not wait.
		"usage":               {account, usage, false, "exit 0", false},
		"refused":             {account, refused, false, "exit 0", true},
		"no login":            {none, refused, true, "exit 0", false},
		"asked to renew":      {account, usage, true, "exit 0", true},
		"does not exit":       {account, usage, false, "exec sleep 20", false},
		"renews, stays there": {account, refused, false, "exec sleep 20", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			bin, saved, ended := filepath.Join(dir, "codex"), filepath.Join(dir, "saved"), filepath.Join(dir, "ended")
			testutil.Write(t, bin, `#!/bin/sh
[ "$*" = "app-server -c features.plugins=false" ] || exit 1
read -r initialize; echo '{"id":0,"result":{}}'; read -r initialized
read -r account; echo '{"id":1,"result":`+c.account+`}'
read -r limits
(sleep 0.3; kill -0 $$ && echo x > '`+saved+`') &
echo '{"id":2,`+c.limits+`}'
read -r more
kill $! 2> /dev/null
echo x > '`+ended+`'
`+c.after+"\n")
			if err := os.Chmod(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			p := probe(t.Context(), tool.Home{Bin: bin, Env: os.Environ()}, c.refresh)
			took := time.Since(start)
			if want := map[bool]tool.ProbeStatus{true: tool.ProbeLogin, false: tool.ProbeOK}[c.limits == refused]; p.Status != want {
				t.Errorf("status %q, want %q: %s", p.Status, want, p.Detail)
			}
			if _, err := os.Stat(saved); (err == nil) != c.saved {
				t.Errorf("saved: %t, want %t", err == nil, c.saved)
			}
			if _, err := os.Stat(ended); err != nil {
				t.Error("killed before it could end by itself")
			}
			if took > 12*time.Second {
				t.Errorf("took %s", took)
			}
		})
	}
}

func TestProbeStopsWaitingWhenCanceled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX app-server fixture")
	}
	dir := t.TempDir()
	bin, answered := filepath.Join(dir, "codex"), filepath.Join(dir, "answered")
	testutil.Write(t, bin, `#!/bin/sh
read -r initialize; echo '{"id":0,"result":{}}'; read -r initialized
read -r account; echo '{"id":1,"error":{"message":"401 Unauthorized"}}'
read -r limits; echo '{"id":2,"error":{"message":"401 Unauthorized"}}'
echo x > '`+answered+`'
exec sleep 20
`)
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	canceled := make(chan time.Time, 1)
	go func() {
		for _, err := os.Stat(answered); err != nil && ctx.Err() == nil; _, err = os.Stat(answered) {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		canceled <- time.Now()
		cancel()
	}()
	p := probe(ctx, tool.Home{Bin: bin, Env: os.Environ()}, false)
	if took := time.Since(<-canceled); p.Status != tool.ProbeLogin || took > time.Second {
		t.Fatalf("%+v %s after it was canceled", p, took)
	}
}
