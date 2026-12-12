package analytics

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Antigravity CLI stores protobuf metadata alongside messages. Read only
// metadata columns from checkpointed databases. Unknown wire layouts fail
// closed. Never substitute a conversation timestamp or file mtime for a step.
type protoFields struct {
	numbers map[int]int64
	blobs   map[int][]byte
	retries [][]byte
}

func decodeFields(data []byte, retry int) (protoFields, bool) {
	f := protoFields{numbers: map[int]int64{}, blobs: map[int][]byte{}}
	for n := 0; len(data) > 0; n++ {
		tag, k := binary.Uvarint(data)
		if n >= 4096 || k <= 0 || tag < 8 || tag>>3 > 0x1fffffff {
			return protoFields{}, false
		}
		data = data[k:]
		id := int(tag >> 3)
		switch tag & 7 {
		case 0:
			v, k := binary.Uvarint(data)
			if k <= 0 {
				return protoFields{}, false
			}
			f.numbers[id] = int64(v)
			data = data[k:]
		case 2:
			size, k := binary.Uvarint(data)
			if k <= 0 || size > uint64(len(data)-k) {
				return protoFields{}, false
			}
			b := data[k : k+int(size)]
			if id == retry {
				f.retries = append(f.retries, b)
			} else {
				f.blobs[id] = b
			}
			data = data[k+int(size):]
		case 1, 5:
			size := 8
			if tag&7 == 5 {
				size = 4
			}
			if len(data) < size {
				return protoFields{}, false
			}
			data = data[size:]
		default:
			return protoFields{}, false
		}
	}
	return f, true
}

func eventTime(b []byte) int64 {
	f, ok := decodeFields(b, 0)
	sec, ns := f.numbers[1], f.numbers[2]
	if !ok || sec < 1577836800 || sec >= 4102444800 || ns < 0 || ns >= 1e9 {
		return 0
	}
	return sec*1000 + ns/1e6
}

func (s *stream) antigravity(blob []byte, step bool, session string) {
	if !step {
		outer, ok := decodeFields(blob, 0)
		if !ok || len(outer.blobs[1]) == 0 {
			s.Skipped++
			return
		}
		blob = outer.blobs[1]
	}
	retry, usage := 17, 4
	if step {
		retry, usage = 28, 9
	}
	f, ok := decodeFields(blob, retry)
	if !ok {
		s.Skipped++
		return
	}
	var at int64
	names := []int{19, 21}
	m := f
	if step {
		at = eventTime(f.blobs[8])
		if at == 0 {
			at = eventTime(f.blobs[1])
		}
		m, _ = decodeFields(f.blobs[24], 0)
		names = []int{12, 8}
	} else {
		t, _ := decodeFields(f.blobs[9], 0)
		at = eventTime(t.blobs[4])
	}
	name := ""
	for _, i := range names {
		v := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(string(m.blobs[i])), " ", "-"))
		if strings.HasPrefix(v, "gemini-") || strings.HasPrefix(v, "claude-") || strings.HasPrefix(v, "gpt-") {
			name = model(v)
			break
		}
	}
	add := func(b []byte, modelName string) {
		if len(b) == 0 {
			return
		}
		u, ok := decodeFields(b, 0)
		if !ok {
			s.Skipped++
			return
		}
		for _, i := range []int{2, 3, 4, 5, 9, 10} {
			if _, wrong := u.blobs[i]; wrong || u.numbers[i] < 0 || u.numbers[i] > 1e12 {
				s.Skipped++
				return
			}
		}
		n := u.numbers
		c := Counts{Input: n[2], Read: n[5], Write: n[4], Output: max(n[3], n[9]+n[10]), Reasoning: n[9]}
		if c.Total() == 0 {
			return
		}
		id := u.blobs[11]
		if at == 0 || len(id) == 0 || len(id) > 512 || !utf8.Valid(id) || strings.TrimSpace(string(id)) == "" {
			s.UnverifiedAgy++
			return
		}
		s.emit(record{Provider: "agy", Session: session, Kind: "response", Model: modelName, At: at, Counts: c}, string(id), true)
	}
	add(f.blobs[usage], name)
	for _, b := range f.retries {
		nested, ok := decodeFields(b, 0)
		if !ok {
			s.Skipped++
			continue
		}
		add(nested.blobs[2], "")
	}
}

func readAgy(ctx context.Context, src source, st *Stats) (*stream, bool) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	db := src.name
	if pendingJournal(db) {
		return nil, false
	}
	uri := (&url.URL{Scheme: "file", Path: db, RawQuery: "immutable=1&mode=ro"}).String()
	command := func(sql string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", "-batch", "-bail", "-readonly", "-init", os.DevNull, uri,
			"PRAGMA trusted_schema=OFF; PRAGMA query_only=ON; "+sql)
		cmd.Env = []string{"HOME=/nonexistent", "SQLITE_TMPDIR=/nonexistent"}
		return cmd
	}
	tables, err := command("SELECT name FROM sqlite_schema WHERE type='table' AND name IN ('steps','gen_metadata')").Output()
	if err != nil {
		return nil, false
	}
	var queries []string
	for _, name := range strings.Fields(string(tables)) {
		switch name {
		case "steps":
			queries = append(queries, "SELECT 's'||CASE WHEN length(metadata)<=8388608 THEN hex(metadata) ELSE '!' END FROM steps WHERE metadata IS NOT NULL")
		case "gen_metadata":
			queries = append(queries, "SELECT 'g'||CASE WHEN length(data)<=8388608 THEN hex(data) ELSE '!' END FROM gen_metadata WHERE data IS NOT NULL")
		}
	}
	if len(queries) == 0 {
		return nil, false
	}
	cmd := command(strings.Join(queries, " UNION ALL "))
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil, false
	}
	s := &stream{Identity: identity(src.info), Size: src.info.Size(), Modified: src.info.ModTime().UnixNano(), Parser: parserRevision(src.provider)}
	session := key(strings.TrimSuffix(filepath.Base(db), ".db"))
	sc := bufio.NewScanner(pipe)
	sc.Buffer(nil, 2*maxLine+4)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) < 2 {
			s.Skipped++
			continue
		}
		step := line[0] == 's'
		n, err := hex.Decode(line, line[1:])
		if err != nil {
			s.Skipped++
			continue
		}
		st.Bytes += int64(n)
		s.antigravity(line[:n], step, session)
	}
	if sc.Err() != nil {
		cancel()
	}
	err = cmd.Wait()
	after, e := os.Lstat(db)
	if err != nil || sc.Err() != nil || e != nil || !os.SameFile(src.info, after) || s.Size != after.Size() || !src.info.ModTime().Equal(after.ModTime()) || pendingJournal(db) {
		return nil, false
	}
	return s, true
}
