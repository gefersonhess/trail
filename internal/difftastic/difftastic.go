// Package difftastic lines up two versions of a file with difftastic, which
// parses both and marks the syntax that changed rather than whole lines.
package difftastic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/logging"
)

var (
	errNoRows  = errors.New("difftastic reported a change but no aligned lines")
	errNotUTF8 = errors.New("a version isn't valid UTF-8, which difftastic may read as another encoding")
)

// Diff lines up a file's two versions, old in the base and new in the head.
// It runs difft from PATH, which picks the language from the file's name, so
// the versions are written to a scratch directory under that name first.
// When difftastic finds no change in the syntax, such as a change to
// formatting only, the rows still line up by the file's hunks but no line is
// marked changed. Text that isn't valid UTF-8 is refused: difftastic guesses
// another encoding for it, and its offsets then don't match the bytes.
func Diff(ctx context.Context, file core.File, old, new []byte) (core.FileDiff, error) {
	if !utf8.Valid(old) || !utf8.Valid(new) {
		return core.FileDiff{}, errNotUTF8
	}
	dir, err := os.MkdirTemp("", "trail-difft-")
	if err != nil {
		return core.FileDiff{}, fmt.Errorf("making a scratch directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			logging.From(ctx).Warn("difftastic.scratch_left", "dir", dir, "error", err)
		}
	}()

	name := scratchName(file.Path)
	oldPath, err := write(dir, "old", name, old)
	if err != nil {
		return core.FileDiff{}, err
	}
	newPath, err := write(dir, "new", name, new)
	if err != nil {
		return core.FileDiff{}, err
	}

	out, err := run(ctx, oldPath, newPath)
	if err != nil {
		return core.FileDiff{}, err
	}
	return decode(file, old, new, out)
}

// scratchName keeps the file's base name, which difftastic reads the
// language from.
func scratchName(p string) string {
	base := path.Base(p)
	if base == "." || base == ".." || base == "/" {
		return "file"
	}
	return base
}

func write(dir, side, name string, content []byte) (string, error) {
	sideDir := filepath.Join(dir, side)
	if err := os.Mkdir(sideDir, 0o700); err != nil {
		return "", fmt.Errorf("making a scratch directory: %w", err)
	}
	p := filepath.Join(sideDir, name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		return "", fmt.Errorf("writing a version to diff: %w", err)
	}
	return p, nil
}

func run(ctx context.Context, oldPath, newPath string) ([]byte, error) {
	//nolint:gosec // G204: the program is always difft, and its only variable arguments are files this package wrote to its scratch directory.
	cmd := exec.CommandContext(ctx, "difft", "--display", "json", "--color", "never", oldPath, newPath)
	// The JSON display is unstable in difftastic and refused without this.
	cmd.Env = append(os.Environ(), "DFT_UNSTABLE=yes")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("running difft: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("running difft: %w", err)
	}
	return stdout.Bytes(), nil
}

type output struct {
	Status string `json:"status"`
	// AlignedLines pairs 0-based line numbers, null on a side with no line.
	AlignedLines [][2]*int `json:"aligned_lines"`
	Chunks       [][]struct {
		LHS *side `json:"lhs"`
		RHS *side `json:"rhs"`
	} `json:"chunks"`
}

type side struct {
	LineNumber int `json:"line_number"`
	Changes    []struct {
		Start int `json:"start"`
		End   int `json:"end"`
	} `json:"changes"`
}

func decode(file core.File, old, new []byte, raw []byte) (core.FileDiff, error) {
	var out output
	if err := json.Unmarshal(raw, &out); err != nil {
		return core.FileDiff{}, fmt.Errorf("decoding difft output: %w", err)
	}
	d := core.LineDiff(file, old, new)
	d.Engine = core.EngineDifftastic
	d.OldChanges, d.NewChanges = []core.LineChange{}, []core.LineChange{}
	if out.Status == "unchanged" {
		return d, nil
	}
	if len(out.AlignedLines) == 0 {
		return core.FileDiff{}, errNoRows
	}

	d.Rows = make([]core.AlignedRow, 0, len(out.AlignedLines))
	for _, pair := range out.AlignedLines {
		r := core.AlignedRow{Old: lineOf(pair[0], len(d.Old)), New: lineOf(pair[1], len(d.New))}
		if r.Old != 0 || r.New != 0 {
			d.Rows = append(d.Rows, r)
		}
	}
	oldChanges, newChanges := map[core.Line][]core.ByteSpan{}, map[core.Line][]core.ByteSpan{}
	for _, chunk := range out.Chunks {
		for _, entry := range chunk {
			collect(oldChanges, entry.LHS, d.Old)
			collect(newChanges, entry.RHS, d.New)
		}
	}
	d.OldChanges, d.NewChanges = sorted(oldChanges), sorted(newChanges)
	return d, nil
}

// lineOf turns difftastic's 0-based line into a Line, or 0 when there is no
// line: difftastic counts the empty line after a final newline, which
// SplitLines doesn't.
func lineOf(n *int, count int) core.Line {
	if n == nil || *n < 0 || *n >= count {
		return 0
	}
	return core.Line(*n + 1)
}

func collect(changes map[core.Line][]core.ByteSpan, s *side, text []string) {
	if s == nil {
		return
	}
	line := lineOf(&s.LineNumber, len(text))
	if line == 0 {
		return
	}
	spans := changes[line]
	if spans == nil {
		spans = []core.ByteSpan{}
	}
	width := len(text[line-1])
	for _, c := range s.Changes {
		if c.Start >= 0 && c.Start < c.End && c.End <= width {
			spans = append(spans, core.ByteSpan{Start: c.Start, End: c.End})
		}
	}
	changes[line] = spans
}

func sorted(changes map[core.Line][]core.ByteSpan) []core.LineChange {
	out := make([]core.LineChange, 0, len(changes))
	for line, spans := range changes {
		slices.SortFunc(spans, func(a, b core.ByteSpan) int { return a.Start - b.Start })
		out = append(out, core.LineChange{Line: line, Spans: spans})
	}
	slices.SortFunc(out, func(a, b core.LineChange) int { return int(a.Line - b.Line) })
	return out
}
