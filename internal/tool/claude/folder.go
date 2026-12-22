package claude

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/tidwall/gjson"
	"golang.org/x/text/unicode/norm"

	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/proc"
	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.Relocator = (*Adapter)(nil)

// pathFlags take a file or folder, and pathListFlags several, read from the
// folder Claude Code starts in.
var (
	pathFlags     = []string{"--append-system-prompt-file", "--debug-file", "--plugin-dir", "--settings", "--system-prompt-file"}
	pathListFlags = []string{"--add-dir", "--mcp-config"}
)

// projectNameMax is how much of a long path Claude Code keeps in a project's
// name; the rest becomes a short hash.
const projectNameMax = 200

// projectName is the folder of projects/ Claude Code keeps the conversations
// of dir in.
func projectName(dir string) string {
	var name []byte
	var sum int32
	for _, u := range utf16.Encode([]rune(norm.NFC.String(fsx.Real(dir)))) {
		sum = sum*31 + int32(u)
		if u >= '0' && u <= '9' || u >= 'a' && u <= 'z' || u >= 'A' && u <= 'Z' {
			name = append(name, byte(u))
		} else {
			name = append(name, '-')
		}
	}
	if len(name) <= projectNameMax {
		return string(name)
	}
	return string(name[:projectNameMax]) + "-" + strconv.FormatInt(max(int64(sum), -int64(sum)), 36)
}

func (a *Adapter) Conversation(home, id string) string {
	if !tool.ValidSessionID(id) {
		return ""
	}
	root := filepath.Join(home, a.Layout().TranscriptDir)
	matches, err := fs.Glob(os.DirFS(root), "*/"+id+".jsonl")
	if err != nil || len(matches) != 1 {
		return ""
	}
	path := filepath.Join(root, filepath.FromSlash(matches[0]))
	if fi := fsx.Lstat(path); fi == nil || !fi.Mode().IsRegular() {
		return ""
	}
	return path
}

// Folder prefers the folder the transcript is filed under: a turn can end in
// another one, which its last lines then name.
func (*Adapter) Folder(transcript string) string {
	lines := tool.TailLines(transcript, 1<<20)
	var last, seen string
	for i := len(lines) - 1; i >= 0; i-- {
		// Claude Code's own /cd writes relocatedCwd.
		dir := gjson.GetBytes(lines[i], "relocatedCwd").String()
		if dir == "" {
			dir = gjson.GetBytes(lines[i], "cwd").String()
		}
		if dir == "" || dir == seen {
			continue
		}
		if seen = dir; last == "" {
			last = dir
		}
		if own := projectDir(dir, transcript); own != "" {
			return own
		}
	}
	return last
}

// projectDir is dir, or the folder above it, that transcript is filed under;
// "" when it is neither.
func projectDir(dir, transcript string) string {
	project := filepath.Base(filepath.Dir(transcript))
	for ; filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		if projectName(dir) == project {
			return dir
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return ""
}

// OpenIn reads the records Claude Code keeps of its running processes.
func (*Adapter) OpenIn(home, id string) string {
	dir := filepath.Join(home, "sessions")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil || !gjson.ValidBytes(b) || gjson.GetBytes(b, "sessionId").String() != id {
			continue
		}
		if pid := int(gjson.GetBytes(b, "pid").Int()); pid > 0 && proc.Alive(pid) {
			return fmt.Sprintf("Claude Code (pid %d)", pid)
		}
	}
	return ""
}

// Relocate moves the transcript, and the folder of tool results and agents
// beside it, to dir's project, where Claude Code lists and continues it.
func (*Adapter) Relocate(transcript, dir string) (string, error) {
	project := filepath.Join(filepath.Dir(filepath.Dir(transcript)), projectName(dir))
	target := filepath.Join(project, filepath.Base(transcript))
	if target == transcript {
		return transcript, nil
	}
	beside, besideTarget := strings.TrimSuffix(transcript, ".jsonl"), strings.TrimSuffix(target, ".jsonl")
	if fsx.Lstat(target) != nil || fsx.Lstat(besideTarget) != nil {
		return "", errors.New("that folder already has a copy of this conversation")
	}
	if err := os.MkdirAll(project, 0o700); err != nil {
		return "", err
	}
	moved := fsx.Lstat(beside) != nil
	if moved {
		if err := os.Rename(beside, besideTarget); err != nil {
			return "", err
		}
	}
	if err := os.Rename(transcript, target); err != nil {
		if moved {
			err = errors.Join(err, os.Rename(besideTarget, beside))
		}
		return "", err
	}
	return target, nil
}

func (*Adapter) ResumeID(id string) []string { return []string{"--resume", id} }

func (*Adapter) WorkDir(dir string, _ []string) string { return dir }

func (*Adapter) FolderArgs(args []string, from, _ string) []string {
	return tool.AbsArgs(args, pathFlags, pathListFlags, from)
}

// Notes are kept once per repository, by its main worktree.
func (a *Adapter) Notes(home, dir string) string {
	if common := proc.GitCommonDir(dir); filepath.Base(common) == ".git" {
		dir = filepath.Dir(common)
	}
	return filepath.Join(home, a.Layout().TranscriptDir, projectName(dir), "memory")
}
