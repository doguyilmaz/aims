package proc

import "testing"

func TestStatStartReadsFieldTwentyTwo(t *testing.T) {
	// The command name can hold spaces and parentheses.
	line := "4242 (a) b (c)) S 1 4242 4242 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 987654 1000 10"
	if v, ok := statStart(line); !ok || v != 987654 {
		t.Fatalf("start = %d %v", v, ok)
	}
	if _, ok := statStart("4242 (short) S 1"); ok {
		t.Fatal("a short line")
	}
}
