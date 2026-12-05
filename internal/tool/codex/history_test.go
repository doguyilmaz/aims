package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/doguyilmaz/aims/internal/tool"
)

func TestHistoryListsCurrentFolderWithRequestedAccountScope(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX app-server fixture")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	script := `#!/bin/sh
read -r initialize
echo '{"id":0,"result":{}}'
read -r initialized
read -r list
printf '%s' "$list" > "$REQUEST_FILE"
echo '{"id":1,"result":{"data":[{"id":"recorded","name":"Shared title","updatedAt":1234}]}}'
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	request := filepath.Join(dir, "request")
	for _, accountOnly := range []bool{true, false} {
		rows, err := History(t.Context(), tool.Home{Bin: bin, Env: append(os.Environ(), "REQUEST_FILE="+request)}, dir, "meeting", accountOnly)
		if err != nil || len(rows) != 1 || rows[0] != (HistoryEntry{"recorded", "Shared title", 1234}) {
			t.Fatalf("history = %v, %v", rows, err)
		}
		b, err := os.ReadFile(request)
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			Method string
			Params struct {
				Cwd, SearchTerm    string
				CurrentAccountOnly *bool
			}
		}
		if err := json.Unmarshal(b, &req); err != nil {
			t.Fatal(err)
		}
		if req.Method != "thread/list" || req.Params.Cwd != dir || req.Params.SearchTerm != "meeting" || req.Params.CurrentAccountOnly == nil || *req.Params.CurrentAccountOnly != accountOnly {
			t.Fatalf("unexpected request: %s", b)
		}
	}
}
