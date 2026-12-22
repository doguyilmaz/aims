package tool

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Recaller is a tool whose conversations another tool can go on with.
type Recaller interface {
	// Recall reads what the conversation saved in transcript was about, or,
	// with since set, what was said and done in it from then on.
	Recall(transcript string, since time.Time) (Recall, error)
}

// Recall is what a conversation was about and how far it got, for a tool that
// does not have it.
type Recall struct {
	// Summary is the tool's own, of the turns it dropped when it compacted
	// the conversation; Talk is what was said since.
	Summary string
	Talk    []Said
	// Goal is what the user set the conversation to work towards, until met.
	Goal string
	// Plan is the last one the tool wrote for the user to approve. Planning:
	// it may not change anything yet.
	Plan     string
	Planning bool
	// Steps are the last things the tool did and said, in order, each on one
	// line.
	Steps []string
	// Files are the ones it changed, each once, the last one last.
	Files []string
}

// Said is a message: one of the user's, or the last one of the tool's before
// the user's next.
type Said struct {
	At   time.Time
	User bool
	Text string
}

const (
	// recallSteps is how many steps a Recall keeps, recallText and recallStep
	// how many bytes of a message and of a step.
	recallSteps = 60
	recallText  = 12 << 10
	recallStep  = 400
	// RecallLine is the longest transcript line read for one: a message with
	// images can be long, and a longer one is skipped.
	RecallLine = 32 << 20
)

// Ask adds a message of the user's, sent with images.
func (r *Recall) Ask(at time.Time, text string, images int) {
	if text = strings.TrimSpace(text); images > 0 {
		text = strings.TrimSpace(fmt.Sprintf("%s\n(with %d image(s), which are not here)", text, images))
	}
	if text != "" {
		r.Talk = append(r.Talk, Said{At: at, User: true, Text: Clip(text, recallText)})
	}
}

// Answer adds a message of the tool's.
func (r *Recall) Answer(at time.Time, text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	said := Said{At: at, Text: Clip(text, recallText)}
	if n := len(r.Talk); n > 0 && !r.Talk[n-1].User {
		r.Talk[n-1] = said
	} else {
		r.Talk = append(r.Talk, said)
	}
	r.Did("said: %s", text)
}

// Did adds a step.
func (r *Recall) Did(format string, args ...any) {
	step := Clip(strings.Join(strings.Fields(fmt.Sprintf(format, args...)), " "), recallStep)
	if n := len(r.Steps); n > 0 && r.Steps[n-1] == step {
		return
	}
	if len(r.Steps) == recallSteps {
		r.Steps = slices.Delete(r.Steps, 0, 1)
	}
	r.Steps = append(r.Steps, step)
}

// Changed adds a file the tool changed.
func (r *Recall) Changed(path string) {
	if path != "" {
		r.file(path)
		r.Did("changed %s", path)
	}
}

func (r *Recall) file(path string) {
	if i := slices.Index(r.Files, path); i >= 0 {
		r.Files = slices.Delete(r.Files, i, i+1)
	}
	r.Files = append(r.Files, path)
}

// Then adds what was said and done after r.
func (r *Recall) Then(next Recall) {
	if n := len(r.Talk); n > 0 && len(next.Talk) > 0 && !r.Talk[n-1].User && !next.Talk[0].User {
		r.Talk = r.Talk[:n-1]
	}
	r.Talk = append(r.Talk, next.Talk...)
	r.Steps = append(r.Steps, next.Steps...)
	r.Steps = r.Steps[max(len(r.Steps)-recallSteps, 0):]
	for _, path := range next.Files {
		r.file(path)
	}
}

// Repeat gives an option once for each value.
func Repeat(option string, values []string) []string {
	var out []string
	for _, v := range values {
		out = append(out, option, v)
	}
	return out
}

// Clip shortens s to about n bytes, keeping its start and its end.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	head, tail := n*3/4, n/4
	for head > 0 && !utf8.RuneStart(s[head]) {
		head--
	}
	from := len(s) - tail
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	return s[:head] + fmt.Sprintf(" [... %d characters left out ...] ", utf8.RuneCountInString(s[head:from])) + s[from:]
}
