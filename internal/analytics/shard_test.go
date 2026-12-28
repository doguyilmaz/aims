package analytics

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fill gives every field its own value, so a field the codec leaves out or
// mixes up with another one shows.
func fill(v reflect.Value, n *int64) {
	*n++
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Field(i)
			if v.Type().Field(i).Name == "profile" {
				continue // resolved at report time
			}
			// The parser state is embedded under an unexported name.
			fill(reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem(), n)
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range v.Len() {
			fill(v.Index(i), n)
		}
	case reflect.Pointer: // Prior, set by the test
	case reflect.String:
		v.SetString(strings.Repeat("é", int(*n%3)) + hash(string(rune(*n))))
	case reflect.Int, reflect.Int64:
		v.SetInt(*n * 1e14 * (1 - 2*(*n%2)))
	case reflect.Float64:
		v.SetFloat(float64(*n) / 7)
	case reflect.Bool:
		v.SetBool(true)
	default:
		panic("no value for " + v.Type().String())
	}
}

func filled(n *int64) *stream {
	s := &stream{}
	fill(reflect.ValueOf(s).Elem(), n)
	return s
}

func TestShardKeepsEveryField(t *testing.T) {
	var n int64
	s := filled(&n)
	s.Prior = filled(&n)
	want := index{key("a"): s, key("b"): {Rows: []record{}}, key("c"): filled(&n)}
	got, err := decodeShard(encodeShard(want))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v\n got %+v\nwant %+v", err, got[key("a")], s)
	}
	// Each flag has its own place.
	for i := range 4 {
		r := record{}
		flags := []*bool{&r.Agent, &r.UnknownTTL, &r.MissingCache, &r.Copied}
		*flags[i] = true
		got, err := decodeShard(encodeShard(index{"x": {Rows: []record{r}}}))
		if err != nil || got["x"].Rows[0] != r {
			t.Fatal(i, got, err)
		}
	}
	for i := range 6 {
		c := cursor{}
		flags := []*bool{&c.Rebase, &c.Have, &c.Agent, &c.Fork, &c.Ledger, &c.PendingRequest}
		*flags[i] = true
		got, err := decodeShard(encodeShard(index{"x": {cursor: c}}))
		if err != nil || got["x"].cursor != c {
			t.Fatal(i, got, err)
		}
	}
}

func TestDamagedShardIsRefused(t *testing.T) {
	var n int64
	good := encodeShard(index{key("a"): filled(&n)})
	for i := range good {
		if _, err := decodeShard(good[:i]); err == nil {
			t.Fatal("read a shard cut at", i)
		}
		bad := slices.Clone(good)
		bad[i] ^= 0x55
		if _, err := decodeShard(bad); err == nil {
			t.Fatal("read a shard damaged at", i)
		}
	}
	if _, err := decodeShard(append(slices.Clone(good), 0)); err == nil {
		t.Fatal("read a shard with more after it")
	}
}

// Whatever passes the checksum must still not crash or ask for much memory.
func FuzzShard(f *testing.F) {
	var n int64
	f.Add(encodeShard(index{key("a"): filled(&n)})[len(shardMagic)+4:])
	f.Fuzz(func(t *testing.T, b []byte) {
		if chunk, err := decodeShard(sealed(b)); err == nil {
			if _, err := decodeShard(encodeShard(chunk)); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// History whose log is gone is only in the index, so a move to a newer format
// has to take it along, also when it is interrupted halfway.
func TestJSONIndexMovesOver(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	dir := filepath.Join(h, ".claude", "projects", "example")
	for _, name := range []string{"one", "two", "three"} {
		put(t, filepath.Join(dir, name+".jsonl"), message(name)+"\n")
	}
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	q := Query{Days: 7, Group: "provider"}
	if _, err := Read(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	idx, legacy, err := readParts(t.Context())
	if err != nil || legacy || len(idx) != 3 {
		t.Fatal(len(idx), legacy, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	old := func() {
		t.Helper()
		if err := write(legacyFiles()[3], idx); err != nil {
			t.Fatal(err)
		}
	}
	check := func(note string) {
		t.Helper()
		r, err := Read(t.Context(), q)
		if err != nil || r.Total.Tokens != 138 || r.Stats.Retained != 3 || r.Stats.Unavailable != 0 {
			t.Fatal(note, r.Total, r.Stats, err)
		}
		left, err := filepath.Glob(path("index-v[12]*.json"))
		if err != nil || len(left) != 0 {
			t.Fatal(note, "left the old index behind", left, err)
		}
	}
	if err := dropIndex(); err != nil {
		t.Fatal(err)
	}
	old()
	check("json only")
	shards, _ := filepath.Glob(path("index-v3-*.bin"))
	if len(shards) == 0 {
		t.Fatal("no new index")
	}
	old()
	if err := os.Remove(shards[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path(summaryFile)); err != nil {
		t.Fatal(err)
	}
	check("interrupted")
	if err := saveChanges(t.Context(), index{}, idx, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if left, _, err := readParts(t.Context()); err != nil || len(left) != 0 {
		t.Fatal("kept removed streams", len(left), err)
	}
}

func TestUnreadableShardStopsTheReport(t *testing.T) {
	sandbox(t)
	if err := Configure(false, func(v *Settings) error { v.Enabled = true; return nil }); err != nil {
		t.Fatal(err)
	}
	put(t, path(part(0)), "damaged")
	if _, err := Read(t.Context(), Query{Days: 7, Group: "provider"}); err == nil {
		t.Fatal("reported without part of the history")
	}
	if b, err := os.ReadFile(path(part(0))); err != nil || string(b) != "damaged" {
		t.Fatal("replaced a shard it could not read", err)
	}
}
