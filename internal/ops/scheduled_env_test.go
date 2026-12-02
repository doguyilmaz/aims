package ops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
)

func TestScheduledEnvironmentRestoresOnlyProviderPaths(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"HOME", "LOCALAPPDATA", "XDG_CACHE_HOME", config.HomeVar, "AIMS_GROK_BIN", "UNRELATED_FIXTURE"} {
		t.Setenv(key, dir)
	}
	path, err := scheduledEnvPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := LoadScheduledEnvironment(); err == nil {
		t.Fatal("missing scheduled setup accepted")
	}
	data := filepath.Join(dir, "custom aims home")
	env := map[string]string{config.HomeVar: data, "AIMS_GROK_BIN": "custom-provider", "UNRELATED_FIXTURE": "unexpected"}
	if err := fsx.WriteJSON(path, env, 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadScheduledEnvironment(); err != nil || config.Home() != data || os.Getenv("AIMS_GROK_BIN") != "custom-provider" || os.Getenv("UNRELATED_FIXTURE") != dir {
		t.Fatalf("scheduled environment: %v", err)
	}
}
