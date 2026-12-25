package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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

func TestElsewhere(t *testing.T) {
	for args, want := range map[string]bool{
		"resume|--last":                                 false,
		"resume|--last|-c|model=gpt":                    false,
		"resume|--last|--profile-dir":                   false,
		"resume|--last|--|--oss":                        false,
		"resume|--last|--oss":                           true,
		"-plocal|resume|--last":                         true,
		"-p|local|resume|--last":                        true,
		"--profile=local|resume|--last":                 true,
		"resume|--last|-c|model_provider = \"ollama\"":  true,
		"resume|--last|-cmodel_provider=ollama":         true,
		"resume|--last|--config=model_provider=\"x\"":   true,
		"resume|--last|--config|profile=\"local\"":      true,
		"resume|--last|-c|model_providers.x.name=\"x\"": false,
		"resume|--last|-c|profiles.x.model_provider=y":  true,
		"resume|--last|-c|profiles.x.model=y":           false,
		"--remote|ws://host|resume|--last":              true,
	} {
		if got := elsewhere(strings.Split(args, "|")); got != want {
			t.Errorf("%s: %v", args, got)
		}
	}
}

func TestResumeLastNamesTheNewestConversation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX app-server fixture")
	}
	const id = "0199aaaa-bbbb-7ccc-8ddd-eeeeffff0000"
	dir := t.TempDir()
	bin, request := filepath.Join(dir, "codex"), filepath.Join(dir, "request")
	script := `#!/bin/sh
read -r initialize
echo '{"id":0,"result":{}}'
read -r initialized
read -r list
printf '%s' "$list" > "$REQUEST_FILE"
printf '{"id":1,"result":{"data":[%s]}}\n' "$ROWS"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	const row = `{"id":"` + id + `","updatedAt":1234}`
	for _, c := range []struct {
		name, rows string
		args, want []string
		// cwd and kinds are what the lookup asks for; no lookup without cwd.
		cwd   any
		kinds []any
	}{
		{"last", row, []string{"resume", "--last"}, []string{"resume", id}, dir, nil},
		{"options and a prompt", row, []string{"-m", "o5", "resume", "--last", "--search", "go on"}, []string{"-m", "o5", "resume", id, "--search", "go on"}, dir, nil},
		{"prompt before the option", row, []string{"resume", "go on", "--last"}, []string{"resume", id, "go on"}, dir, nil},
		{"after --", row, []string{"resume", "--last", "--", "--last"}, []string{"resume", id, "--", "--last"}, dir, nil},
		{"other folder", row, []string{"-C", "/elsewhere", "resume", "--last"}, []string{"-C", "/elsewhere", "resume", id}, "/elsewhere", nil},
		{"every folder", row, []string{"resume", "--last", "--all"}, []string{"resume", id}, "", nil},
		{"headless ones too", row, []string{"resume", "--last", "--include-non-interactive"}, []string{"resume", id}, dir, []any{"cli", "vscode", "exec", "appServer"}},
		{"fork", row, []string{"fork", "--last"}, []string{"fork", id}, dir, nil},
		{"exec", row, []string{"exec", "--sandbox", "read-only", "resume", "--last", "--json", "--", "go on"}, []string{"exec", "--sandbox", "read-only", "resume", id, "--json", "--", "go on"}, dir, []any{"cli", "vscode", "exec", "appServer"}},
		{"none saved", "", []string{"resume", "--last"}, []string{"resume", "--last"}, dir, nil},
		{"not an id", `{"id":"--yolo"}`, []string{"resume", "--last"}, []string{"resume", "--last"}, dir, nil},
		{"named", row, []string{"resume", "other"}, []string{"resume", "other"}, nil, nil},
		{"the picker", row, []string{"resume"}, []string{"resume"}, nil, nil},
		{"a prompt", row, []string{"exec", "--", "resume --last"}, []string{"exec", "--", "resume --last"}, nil, nil},
		{"another server", row, []string{"--remote", "ws://host", "resume", "--last"}, []string{"--remote", "ws://host", "resume", "--last"}, nil, nil},
		{"another provider", row, []string{"resume", "--last", "-c", "model_provider=ollama"}, []string{"resume", "--last", "-c", "model_provider=ollama"}, nil, nil},
		{"a profile", row, []string{"--profile=local", "resume", "--last"}, []string{"--profile=local", "resume", "--last"}, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			_ = os.Remove(request)
			got := New().ResumeLast(t.Context(), tool.Home{Bin: bin, Env: append(os.Environ(), "REQUEST_FILE="+request, "ROWS="+c.rows)}, dir, c.args)
			if !slices.Equal(got, c.want) {
				t.Fatalf("%q became %q, want %q", c.args, got, c.want)
			}
			b, err := os.ReadFile(request)
			if c.cwd == nil {
				if err == nil {
					t.Fatalf("asked for conversations: %s", b)
				}
				return
			}
			var req struct {
				Method string
				Params map[string]any
			}
			if err := json.Unmarshal(b, &req); err != nil {
				t.Fatal(err)
			}
			kinds, _ := req.Params["sourceKinds"].([]any)
			cwd, _ := req.Params["cwd"].(string)
			if req.Method != "thread/list" || req.Params["currentAccountOnly"] != false || cwd != c.cwd || !slices.Equal(kinds, c.kinds) {
				t.Fatalf("unexpected request: %s", b)
			}
		})
	}
}
