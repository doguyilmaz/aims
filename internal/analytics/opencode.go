package analytics

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// Use the system SQLite client when available. Immutable mode prevents
// creating journals or shared-memory files, but ignores a pending WAL, which
// OpenCode has for as long as it runs. The WAL is then read through the shared
// memory OpenCode keeps. Without readonly_shm even a mode=ro reader writes to
// that file.
func scanDB(ctx context.Context, db string, idx index, hide bool, st *Stats) {
	fi, e := os.Lstat(db)
	if e != nil || !fi.Mode().IsRegular() {
		st.unavailable("opencode")
		return
	}
	if pending(db, "-journal") {
		st.unavailable("opencode")
		return
	}
	mode, live := "immutable=1&mode=ro", pending(db, "-wal")
	if live {
		mode = "mode=ro&readonly_shm=1"
	}
	modified := databaseModified(db, fi)
	k := hash("opencode|" + db)
	prev := idx[k]
	revision := parserRevision("opencode-db")
	if prev != nil && prev.Parser == revision && prev.Identity == identity(fi) && prev.Modified == modified && prev.Size == fi.Size() {
		return
	}
	bin := "/usr/bin/sqlite3"
	if _, err := os.Stat(bin); err != nil {
		st.unavailable("opencode")
		return
	}
	uri := (&url.URL{Scheme: "file", Path: db, RawQuery: mode}).String()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	command := func(sql string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, "-batch", "-bail", "-readonly", "-init", os.DevNull, uri, "PRAGMA trusted_schema=OFF; PRAGMA query_only=ON; "+sql)
		cmd.Env = []string{"HOME=/nonexistent", "SQLITE_TMPDIR=/nonexistent"}
		return cmd
	}
	tables, err := command("SELECT name FROM sqlite_schema WHERE type='table' AND name IN ('message','session_message') ORDER BY name").Output()
	if err != nil || len(tables) == 0 {
		st.unavailable("opencode")
		return
	}
	s := &stream{Parser: revision, Identity: identity(fi), Modified: modified, Size: fi.Size(), Guard: hash(string(tables))}
	if prev != nil && prev.Identity == s.Identity && prev.Guard == s.Guard && prev.Size <= s.Size {
		s.Rows = append(s.Rows, prev.Rows...)
		if prev.Parser == revision {
			s.Offset = prev.Offset
		}
	}
	var queries []string
	for _, table := range strings.Fields(string(tables)) {
		role := "type"
		if table == "message" {
			role = "json_extract(data,'$.role')"
		} else if table != "session_message" {
			return
		}
		// No message content, tool output or credentials cross the process boundary.
		// A reply without counters that isn't completed is still being written.
		queries = append(queries, fmt.Sprintf(`SELECT json_object('role','assistant','id',coalesce(json_extract(data,'$.id'),id),
 'sessionID',session_id,'modelID',coalesce(json_extract(data,'$.modelID'),json_extract(data,'$.model.id')),
 'time',json_object('created',json_extract(data,'$.time.created'),'completed',coalesce(json_extract(data,'$.time.completed'),json_extract(data,'$.time.created'))),
 'tokens',json_extract(data,'$.tokens'),'updated',time_updated)
 FROM %s WHERE time_updated >= %d AND %s='assistant' AND json_valid(data)
 AND coalesce(json_extract(data,'$.time.completed'),json_extract(data,'$.tokens.input')+json_extract(data,'$.tokens.output'))>0`, table, s.Offset, role))
	}
	cmd := command(strings.Join(queries, " UNION ALL "))
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		st.unavailable("opencode")
		return
	}
	reader := bufio.NewScanner(pipe)
	reader.Buffer(nil, 1<<20)
	seen := map[string]int{}
	for i, r := range s.Rows {
		seen[r.ID] = i
	}
	for reader.Scan() {
		b := reader.Bytes()
		st.Bytes += int64(len(b))
		s.Offset = max(s.Offset, gjson.GetBytes(b, "updated").Int())
		n := len(s.Rows)
		s.parse(b, "opencode", hide)
		if len(s.Rows) > n {
			r := s.Rows[n]
			if i, ok := seen[r.ID]; ok {
				s.Rows[i] = r
				s.Rows = s.Rows[:n]
			} else {
				seen[r.ID] = n
			}
		}
	}
	if reader.Err() != nil {
		cancel()
	}
	err = cmd.Wait()
	after, statErr := os.Stat(db)
	if err != nil || reader.Err() != nil || statErr != nil || !os.SameFile(fi, after) || !live && (!after.ModTime().Equal(fi.ModTime()) || pendingJournal(db)) {
		st.unavailable("opencode")
		return
	}
	idx[k] = s
	st.Changed++
}

// databaseModified is when the content of db last changed, in its WAL or in
// the file itself.
func databaseModified(db string, fi fs.FileInfo) int64 {
	at := fi.ModTime().UnixNano()
	if wal, err := os.Stat(db + "-wal"); err == nil && wal.Size() > 0 {
		at = max(at, wal.ModTime().UnixNano())
	}
	return at
}

func pendingJournal(db string) bool { return pending(db, "-wal") || pending(db, "-journal") }

func pending(db, suffix string) bool {
	side, err := os.Stat(db + suffix)
	return err == nil && side.Size() > 0 || err != nil && !os.IsNotExist(err)
}
