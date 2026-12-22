package mcpserver

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/doguyilmaz/aims/internal/analytics"
	"github.com/doguyilmaz/aims/internal/testutil"
)

func TestTokensOfAPeriodAndOfOneConversation(t *testing.T) {
	home := setup(t)
	cs := connect(t)
	if out, isErr := call(t, cs, "aims_tokens", nil); !isErr || !strings.Contains(out, "aims tokens enable") {
		t.Fatalf("collection is off: %q", out)
	}
	if err := analytics.Configure(false, func(v *analytics.Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	line := func(session, model string, at time.Time) string {
		return fmt.Sprintf(`{"type":"assistant","entrypoint":"t3-code","sessionId":%q,"timestamp":%q,"message":{"id":%q,"model":%q,"usage":{"input_tokens":4,"output_tokens":6,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n",
			session, at.Format(time.RFC3339Nano), session+model+at.String(), model)
	}
	now := time.Now()
	testutil.Write(t, filepath.Join(home, ".claude", "projects", "p", "one.jsonl"),
		line("one", "claude-opus-5-6", now.AddDate(0, 0, -3))+line("one", "claude-opus-5-6", now)+line("one", "local", now))
	var many strings.Builder
	for i := range tokenRows + 5 {
		many.WriteString(line(fmt.Sprintf("many-%d", i), "claude-opus-5-6", now))
	}
	testutil.Write(t, filepath.Join(home, ".claude", "projects", "p", "many.jsonl"), many.String())

	read := func(args map[string]any) tokensOut {
		t.Helper()
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "aims_tokens", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("aims_tokens %v: %+v, %v", args, res, err)
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var out tokensOut
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := read(nil); out.From != out.Through || out.Group != "model" || out.Total.Tokens != 270 || len(out.Groups) != 2 {
		t.Errorf("today: %+v", out)
	}
	one := read(map[string]any{"session": "one"})
	if one.Total.Tokens != 30 || one.Total.Unpriced != 1 || one.Total.APIUSD == nil || one.From == one.Through {
		t.Errorf("one conversation: %+v", one)
	}
	if out := read(map[string]any{"group": "app", "days": 7}); len(out.Groups) != 1 || out.Groups[0].Name != "t3-code" || out.Total.Tokens != 280 {
		t.Errorf("by app: %+v", out)
	}
	if out := read(map[string]any{"group": "session"}); len(out.Groups) != tokenRows || out.GroupsOmitted != 6 || out.Groups[0].Tokens != 20 {
		t.Errorf("many conversations: %d groups, %d left out", len(out.Groups), out.GroupsOmitted)
	}
	if out, isErr := call(t, cs, "aims_tokens", map[string]any{"group": "mood"}); !isErr || !strings.Contains(out, "grouping") {
		t.Errorf("unknown group: %q", out)
	}
}
