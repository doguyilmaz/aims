package tool

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// ValidSessionID reports whether id looks like a conversation id, safe to
// pass as an argument: not empty, not an option.
func ValidSessionID(id string) bool { return sessionIDRe.MatchString(id) }

// EventsFile is where hooks record the turns of a supervised run, in its
// RunDir.
const EventsFile = "events"

// RecordEvent appends a turn's end to dir's events file.
func RecordEvent(dir string, ev SessionEvent) error {
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, EventsFile), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// ReadLines returns the complete lines of path written after offset, and
// the new offset. A line still being written is left for the next read.
func ReadLines(path string, offset int64) ([][]byte, int64) {
	lines, c := ReadLinesFrom(path, Cursor{Offset: offset}, 0)
	return lines, c.Offset
}

// Cursor is where a reader of a file that only grows is: the offset of the
// next line, and whether that is the rest of a line too long to keep.
type Cursor struct {
	Offset int64
	Skip   bool
}

// readBatch is about how much one ReadLinesFrom returns; the rest waits for
// the next call.
const readBatch = 4 << 20

// ReadLinesFrom returns the complete lines of path after c, and where the
// next read starts. A line still being written is left for the next read.
// With limit > 0, a line longer than limit bytes is skipped without being
// held in memory, also while it is still being written.
func ReadLinesFrom(path string, c Cursor, limit int) ([][]byte, Cursor) {
	f, err := os.Open(path)
	if err != nil {
		return nil, c
	}
	defer f.Close()
	if _, err := f.Seek(c.Offset, io.SeekStart); err != nil {
		return nil, c
	}
	r := bufio.NewReaderSize(f, 64<<10)
	var out [][]byte
	var line []byte
	read, n := 0, int64(0)
	for read < readBatch {
		chunk, err := r.ReadSlice('\n')
		n += int64(len(chunk))
		if !c.Skip {
			line = append(line, chunk...)
			if limit > 0 && len(bytes.TrimSuffix(line, []byte("\n"))) > limit {
				c.Skip, line = true, nil
			}
		}
		switch {
		case err == nil:
			if !c.Skip {
				out = append(out, line[:len(line)-1])
			}
			read += int(n)
			c.Offset, c.Skip, line, n = c.Offset+n, false, nil, 0
		case errors.Is(err, bufio.ErrBufferFull):
		default:
			// The end, inside a line: a skipped one is passed for good, a
			// kept one is read again once it is whole.
			if c.Skip {
				c.Offset += n
			}
			return out, c
		}
	}
	return out, c
}

// EachLine calls do with every complete line of path, except those longer
// than limit bytes.
func EachLine(path string, limit int, do func(line []byte)) {
	for at, end := (Cursor{}), false; !end; {
		lines, next := ReadLinesFrom(path, at, limit)
		at, end = next, next == at
		for _, l := range lines {
			do(l)
		}
	}
}

// TailLines returns the whole lines in the last n bytes of path.
func TailLines(path string, n int64) [][]byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	// From one byte before the window, to tell whether it starts a line.
	start := max(fi.Size()-n-1, 0)
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil
	}
	b, _ := io.ReadAll(f)
	if start > 0 {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return nil
		}
		b = b[i+1:]
	}
	var out [][]byte
	for line := range bytes.Lines(b) {
		if l, ok := bytes.CutSuffix(line, []byte("\n")); ok {
			out = append(out, l)
		}
	}
	return out
}

// FollowEvents returns a poll over dir's events file, starting empty.
func FollowEvents(dir string) func() []SessionEvent {
	path := filepath.Join(dir, EventsFile)
	_ = os.Remove(path)
	var offset int64
	return func() []SessionEvent {
		var lines [][]byte
		lines, offset = ReadLines(path, offset)
		var out []SessionEvent
		for _, l := range lines {
			var ev SessionEvent
			if json.Unmarshal(l, &ev) == nil && ev.Session != "" {
				out = append(out, ev)
			}
		}
		return out
	}
}
