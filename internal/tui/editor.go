package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
)

type (
	// editMsg is the file to open, once it is known which one that is.
	editMsg struct {
		file editFile
		line int
		err  error
	}
	editorMsg struct {
		file editFile
		err  error
	}
)

// editFile is what the editor opens: the reviewer's own file, or a copy.
type editFile struct {
	path string
	// copied is the folder made for the copy, empty for their own file.
	copied string
}

func (f editFile) remove() error {
	if f.copied == "" {
		return nil
	}
	if err := os.RemoveAll(f.copied); err != nil {
		return fmt.Errorf("removing the copy: %w", err)
	}
	return nil
}

func reviewerEditor() []string {
	return strings.Fields(cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR")))
}

// edit opens the reviewer's editor at the cursor's line, on the version of the
// file that line is in: their own file when their checkout is at the head
// under review, or else a copy.
func (r *review) edit(a *App, lines []diffLine) tea.Cmd {
	if len(reviewerEditor()) == 0 {
		a.refuse("open the file", "set $VISUAL or $EDITOR first")
		return nil
	}
	if r.opened == nil {
		return nil
	}
	path, side, line := r.pv.current().file, protocol.SideHead, 1
	if r.pv.cursor < len(lines) {
		if l := lines[r.pv.cursor]; l.kind == lineDel {
			side, line = protocol.SideBase, l.old
			path = cmp.Or(r.files[path].OldPath, path)
		} else {
			line = max(l.new, 1)
		}
	}
	id, head, repo := r.opened.Review, r.opened.Commits.Head, r.target.Repo
	return a.do(func(ctx context.Context) tea.Msg {
		if side == protocol.SideHead {
			if root, ok := checkoutAt(ctx, repo, head); ok {
				return editMsg{file: editFile{path: filepath.Join(root, path)}, line: line}
			}
		}
		var res protocol.FileResult
		if err := a.request(ctx, protocol.MethodReviewFile, map[string]any{"review": id, "side": side, "path": path}, &res); err != nil {
			return editMsg{err: err}
		}
		file, err := copyToRead(filepath.Base(path), res.Lines)
		return editMsg{file: file, line: line, err: err}
	})
}

// checkoutAt is the root of the work tree repo is in, when head is checked
// out there. Git fails for a bare clone, which has no work tree.
func checkoutAt(ctx context.Context, repo, head string) (root string, ok bool) {
	//nolint:gosec // G204: the program is always git, and repo only follows -C.
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "HEAD", "--show-toplevel").Output()
	if err != nil {
		return "", false
	}
	at, root, ok := strings.Cut(strings.TrimSuffix(string(out), "\n"), "\n")
	return root, ok && at == head
}

// copyToRead writes lines to a file of their own that can't be written to, so
// nobody loses edits made in a file that is about to go.
func copyToRead(name string, lines []string) (editFile, error) {
	dir, err := os.MkdirTemp("", "trail-")
	if err != nil {
		return editFile{}, fmt.Errorf("making a folder for the copy: %w", err)
	}
	file := editFile{path: filepath.Join(dir, name), copied: dir}
	if err := os.WriteFile(file.path, []byte(strings.Join(lines, "\n")+"\n"), 0o400); err != nil {
		return editFile{}, errors.Join(fmt.Errorf("writing the copy: %w", err), file.remove())
	}
	return file, nil
}

func runEditor(file editFile, line int) tea.Cmd {
	editor := append(reviewerEditor(), "+"+strconv.Itoa(line), file.path)
	cmd := exec.Command(editor[0], editor[1:]...) //nolint:gosec // G204: the reviewer's own editor, from their environment.
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorMsg{file: file, err: err} })
}
