package tool

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestAbsArgs(t *testing.T) {
	dir := t.TempDir()
	abs := func(p string) string { return filepath.Join(dir, p) }
	in := []string{"x", "--dirs", "a", "../b", abs("c"), "~/d", "--other", "e", "--dirs=f", "g", "--file", "h", "a prompt", "--dirs", "--file", `{"i":1}`, "--", "--file", "j"}
	want := []string{"x", "--dirs", abs("a"), abs("../b"), abs("c"), "~/d", "--other", "e", "--dirs=" + abs("f"), "g", "--file", abs("h"), "a prompt", "--dirs", "--file", `{"i":1}`, "--", "--file", "j"}
	got := AbsArgs(in, []string{"--file"}, []string{"--dirs"}, dir)
	if !slices.Equal(got, want) {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	if in[2] != "a" {
		t.Fatal("the caller's args changed")
	}
}
