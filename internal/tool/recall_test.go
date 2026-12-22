package tool

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRecallKeepsTheLastAnswerBeforeEachMessage(t *testing.T) {
	at := time.Unix(1_700_000_000, 0)
	var r Recall
	r.Ask(at, "  fix the login  ", 0)
	r.Answer(at, "Looking.")
	r.Did("ran %s", "go test\n  ./...")
	r.Answer(at, "Fixed.")
	r.Answer(at, "  ")
	r.Ask(at, "", 2)
	r.Ask(at, " ", 0)
	want := []Said{{at, true, "fix the login"}, {at, false, "Fixed."}, {at, true, "(with 2 image(s), which are not here)"}}
	if !slices.Equal(r.Talk, want) {
		t.Errorf("Talk = %+v", r.Talk)
	}
	if want := []string{"said: Looking.", "ran go test ./...", "said: Fixed."}; !slices.Equal(r.Steps, want) {
		t.Errorf("Steps = %q", r.Steps)
	}
}

func TestRecallListsAFileOnceAtItsLastChange(t *testing.T) {
	var r Recall
	for _, f := range []string{"a.go", "b.go", "a.go", ""} {
		r.Changed(f)
	}
	if want := []string{"b.go", "a.go"}; !slices.Equal(r.Files, want) {
		t.Errorf("Files = %q, want %q", r.Files, want)
	}
}

func TestRecallKeepsTheLastSteps(t *testing.T) {
	var r, next Recall
	for i := range recallSteps + 5 {
		r.Did("step %d", i)
		r.Did("step %d", i) // the same again is no new step
	}
	if len(r.Steps) != recallSteps || r.Steps[0] != "step 5" {
		t.Errorf("%d steps from %q", len(r.Steps), r.Steps[0])
	}
	next.Did("the end")
	r.Then(next)
	if len(r.Steps) != recallSteps || r.Steps[0] != "step 6" || r.Steps[recallSteps-1] != "the end" {
		t.Errorf("after Then: %d steps, %q to %q", len(r.Steps), r.Steps[0], r.Steps[len(r.Steps)-1])
	}
}

func TestRecallThen(t *testing.T) {
	var a, b, c Recall
	a.Goal, a.Summary = "ship it", "before"
	a.Ask(time.Time{}, "one", 0)
	a.Answer(time.Time{}, "first")
	a.Changed("a.go")
	a.Changed("b.go")
	b.Answer(time.Time{}, "second")
	b.Changed("a.go")
	c.Ask(time.Time{}, "two", 0)
	a.Then(b)
	a.Then(c)
	if want := []Said{{User: true, Text: "one"}, {Text: "second"}, {User: true, Text: "two"}}; !slices.Equal(a.Talk, want) {
		t.Errorf("Talk = %+v", a.Talk)
	}
	if want := []string{"b.go", "a.go"}; !slices.Equal(a.Files, want) || a.Goal != "ship it" || a.Summary != "before" {
		t.Errorf("Files %q, goal %q, summary %q", a.Files, a.Goal, a.Summary)
	}
}

func TestClip(t *testing.T) {
	if got := Clip("short", 5); got != "short" {
		t.Errorf("Clip kept %q", got)
	}
	long := strings.Repeat("ğ", 100)
	got := Clip(long, 41)
	if want := fmt.Sprintf("%s [... 80 characters left out ...] %s", strings.Repeat("ğ", 15), strings.Repeat("ğ", 5)); got != want {
		t.Errorf("Clip = %q, want %q", got, want)
	}
}
