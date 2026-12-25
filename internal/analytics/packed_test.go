package analytics

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/doguyilmaz/aims/internal/testutil"
)

// rolloutOf is a codex rollout of one reply for each of requests.
func rolloutOf(id string, requests ...string) string {
	at := time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	line := func(kind, payload string) string {
		return fmt.Sprintf(`{"type":%q,"timestamp":%q,"payload":%s}`, kind, at, payload) + "\n"
	}
	b := line("session_meta", fmt.Sprintf(`{"id":%q,"cwd":"/work"}`, id)) + line("turn_context", `{"model":"gpt-5.4","turn_id":"a"}`)
	for _, r := range requests {
		b += line("token_usage_record", fmt.Sprintf(`{"response_id":%q,"thread_id":%q,"usage":{"input_tokens":100,"output_tokens":50}}`, r, id))
	}
	return b
}

func TestCompressedConversations(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CODEX_HOME", filepath.Join(h, ".codex"))
	sessions := filepath.Join(h, ".codex", "sessions", "2026", "01", "02")
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	check := func(what string, requests, files, read int) {
		t.Helper()
		r, err := Read(t.Context(), Query{Days: 7, Group: "session"})
		if err != nil || r.Total.Tokens != int64(150*requests) || r.Stats.Files != files || r.Stats.Bytes != int64(read) || r.Stats.Unavailable != 0 || r.Stats.Retained != 0 {
			t.Fatalf("%s: %d tokens, %+v, %v", what, r.Total.Tokens, r.Stats, err)
		}
	}

	never := filepath.Join(sessions, "rollout-x-never-read.jsonl")
	put(t, never, rolloutOf("never-read", "n1", "n2"))
	testutil.Compress(t, never)
	path := filepath.Join(sessions, "rollout-x-one.jsonl")
	content := rolloutOf("one", "o1")
	put(t, path, content)
	check("first import", 3, 2, len(rolloutOf("never-read", "n1", "n2"))+len(content))

	packed := testutil.Compress(t, path)
	check("compressed since", 3, 2, 0)
	check("again", 3, 2, 0)

	// Codex unpacks a conversation to go on with it.
	longer := rolloutOf("one", "o1", "o2")
	put(t, path, longer)
	check("both files", 4, 2, len(longer))
	if err := os.Remove(packed); err != nil {
		t.Fatal(err)
	}
	check("unpacked", 4, 2, 0)
	packed = testutil.Compress(t, path)
	check("compressed again", 4, 2, 0)

	archived := filepath.Join(h, ".codex", "archived_sessions", filepath.Base(packed))
	if err := os.MkdirAll(filepath.Dir(archived), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(packed, archived); err != nil {
		t.Fatal(err)
	}
	check("archived", 4, 2, 0)
}

// A file that differs from what was read before it was compressed is read
// again.
func TestCompressedAfterMoreWasWritten(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Join(h, "sessions")
	path := filepath.Join(dir, "rollout-x-one.jsonl")
	put(t, path, rolloutOf("one", "o1"))
	idx := index{}
	if _, err := scan(t.Context(), []root{{provider: "codex", dir: dir}}, idx, true); err != nil {
		t.Fatal(err)
	}
	content := rolloutOf("one", "o1", "o2")
	put(t, path, content)
	testutil.Compress(t, path)
	st, err := scan(t.Context(), []root{{provider: "codex", dir: dir}}, idx, true)
	if err != nil || st.Bytes != int64(len(content)) || len(idx) != 1 || len(unique(idx, &st)) != 2 {
		t.Fatal(st, len(idx), err)
	}
}

// The same bytes are not a compressed rollout in another provider's folder,
// and a damaged one leaves the last good reading in place.
func TestCompressedElsewhereOrDamaged(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Join(h, "sessions")
	path := filepath.Join(dir, "rollout-x-one.jsonl")
	put(t, path, rolloutOf("one", "o1"))
	idx := index{}
	dirs := []root{{provider: "codex", dir: dir}}
	if _, err := scan(t.Context(), dirs, idx, true); err != nil {
		t.Fatal(err)
	}
	put(t, path, rolloutOf("one", "o1", "o2"))
	packed := testutil.Compress(t, path)
	if st, err := scan(t.Context(), []root{{provider: "claude", dir: dir}}, index{}, true); err != nil || st.Files != 0 {
		t.Fatal(st, err)
	}
	b := testutil.Read(t, packed)
	put(t, packed, b[:len(b)-3])
	st, err := scan(t.Context(), dirs, idx, true)
	if err != nil || st.Unavailable != 1 || len(unique(idx, &st)) != 1 {
		t.Fatal(st, err)
	}
}

// A small file that unpacks to far more than a log is read up to a limit, and
// only once.
func TestCompressedToFarTooLittle(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Join(h, "sessions")
	path := filepath.Join(dir, "rollout-x-one.jsonl")
	put(t, path, rolloutOf("one", "o1")+strings.Repeat("x", 80<<20))
	fi, err := os.Stat(testutil.Compress(t, path))
	if err != nil {
		t.Fatal(err)
	}
	idx := index{}
	for i, read := range []int64{unpacked(fi.Size()), 0} {
		st, err := scan(t.Context(), []root{{provider: "codex", dir: dir}}, idx, true)
		if err != nil || st.Bytes != read || len(unique(idx, &st)) != 1 || st.Skipped != 1 || st.Unavailable != 0 {
			t.Fatal(i, st, err)
		}
	}
}

// An interrupted import of a compressed file goes on after the last line it
// has read, as long as the file is the same.
func TestInterruptedCompressedImport(t *testing.T) {
	h := sandbox(t)
	path := filepath.Join(h, "rollout-x-one.jsonl")
	content := rolloutOf("one", "o1", "o2", "o3")
	put(t, path, content)
	packed := testutil.Compress(t, path)
	fi, err := os.Stat(packed)
	if err != nil {
		t.Fatal(err)
	}
	if identity(fi) == "" {
		t.Skip("resume requires stable identity")
	}
	now := time.Now()
	id := hash("a")
	src := []source{{id: id, name: packed, info: fi, provider: "codex"}}
	idx := index{}
	var st Stats
	if err := importSources(interruptAfterRead{t.Context(), &st}, src, idx, true, &st, false, now, 10*time.Second); err != context.Canceled {
		t.Fatal(err)
	}
	saved, _, err := readParts(t.Context())
	first := int64(strings.Index(content, "\n") + 1)
	if err != nil || saved[id] == nil || !saved[id].Incomplete || saved[id].Offset != first {
		t.Fatal(err, saved[id])
	}
	var resumed Stats
	if err := importSources(t.Context(), src, saved, true, &resumed, false, now, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if resumed.Bytes != int64(len(content))-first || len(unique(saved, &Stats{})) != 3 || saved[id].Incomplete {
		t.Fatal(resumed, saved[id])
	}
}
