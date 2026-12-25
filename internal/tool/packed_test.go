package tool_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/doguyilmaz/aims/internal/testutil"
	"github.com/doguyilmaz/aims/internal/tool"
)

func texts(lines [][]byte) []string {
	var out []string
	for _, l := range lines {
		out = append(out, string(l))
	}
	return out
}

func each(path string, limit int) (out []string) {
	tool.EachLine(path, limit, func(l []byte) { out = append(out, string(l)) })
	return out
}

// A compressed log reads like the plain one, also past the decoder's window.
func TestPackedLogReadsLikeThePlainOne(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	var b strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&b, "%d ", i)
		for range random.IntN(200) {
			fmt.Fprintf(&b, "%016x", random.Uint64())
		}
		b.WriteByte('\n')
	}
	b.WriteString("unfinished")
	path := filepath.Join(t.TempDir(), "log.jsonl")
	testutil.Write(t, path, b.String())
	all, short := each(path, 0), each(path, 1000)
	tails := map[int64][]string{}
	for _, n := range []int64{5, 1000, 1 << 20, 64 << 20} {
		tails[n] = texts(tool.TailLines(path, n))
	}
	if len(all) != 3000 || len(short) >= 3000 || len(tails[1<<20]) >= 3000 || len(tails[64<<20]) != 3000 {
		t.Fatal(len(all), len(short), len(tails[1<<20]), len(tails[64<<20]))
	}

	path = testutil.Compress(t, path)
	if got := each(path, 0); !slices.Equal(got, all) {
		t.Errorf("%d lines, want %d", len(got), len(all))
	}
	if got := each(path, 1000); !slices.Equal(got, short) {
		t.Errorf("%d short lines, want %d", len(got), len(short))
	}
	for n, want := range tails {
		if got := texts(tool.TailLines(path, n)); !slices.Equal(got, want) {
			t.Errorf("the last %d bytes have %d lines, want %d", n, len(got), len(want))
		}
	}
}

// What is left of a damaged log is not its end.
func TestDamagedPackedLogHasNoTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl")
	testutil.Write(t, path, strings.Repeat("a line\n", 1000))
	path = testutil.Compress(t, path)
	b := testutil.Read(t, path)
	testutil.Write(t, path, b[:len(b)-3])
	if got := tool.TailLines(path, 100); got != nil {
		t.Errorf("%q", got)
	}
}

// A log that asks for more memory than a decoder has to give is not read.
func TestPackedLogWindowIsBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl.zst")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc, err := zstd.NewWriter(f, zstd.WithWindowSize(64<<20))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := enc.Write([]byte(strings.Repeat("a line\n", 1000))); err != nil {
			t.Fatal(err)
		}
		if err := enc.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	if got := tool.TailLines(path, 100); got != nil {
		t.Errorf("%q", got)
	}
}
