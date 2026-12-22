package codex

import (
	"path/filepath"
	"strings"

	"github.com/doguyilmaz/aims/internal/tool"
)

var _ tool.Relocator = (*Adapter)(nil)

func (a *Adapter) Conversation(home, id string) string {
	return Rollout(filepath.Join(home, a.Layout().TranscriptDir), id)
}

// Folder is the folder of the last turn, or the one the conversation began in.
func (*Adapter) Folder(transcript string) string {
	lines := tool.TailLines(transcript, 1<<20)
	for i := len(lines) - 1; i >= 0; i-- {
		if dir := turnDir(lines[i]); dir != "" {
			return dir
		}
	}
	return readMeta(transcript).cwd
}

func (*Adapter) OpenIn(string, string) string { return "" }

// Relocate leaves the rollout where it is: Codex files conversations by date
// and takes their folder from the run that resumes them.
func (*Adapter) Relocate(transcript, _ string) (string, error) { return transcript, nil }

func (*Adapter) ResumeID(id string) []string { return []string{"resume", id} }

func (*Adapter) WorkDir(dir string, args []string) string {
	return filepath.Clean(SessionDir(dir, args))
}

// FolderArgs names the folder with -C, in place of the folder or the new
// worktree args name: without it Codex asks which of the two to resume in.
func (a *Adapter) FolderArgs(args []string, from, to string) []string {
	args = tool.AbsArgs(args, []string{"--add-dir"}, nil, a.WorkDir(from, args))
	out := []string{"-C", to}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			return append(out, args[i:]...)
		case a == "-C" || a == "--cd":
			i++
		case a == "--worktree" || strings.HasPrefix(a, "-C") || strings.HasPrefix(a, "--cd="):
		default:
			out = append(out, a)
		}
	}
	return out
}

func (*Adapter) Notes(string, string) string { return "" }
