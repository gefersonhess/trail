package core

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"strconv"
	"strings"
)

// hunkIDBytes is how much of the SHA-256 a hunk id keeps: 64 bits make a
// collision between two different hunks of one review practically impossible
// while keeping ids short enough to read in a log.
const hunkIDBytes = 8

var (
	errUnexpectedLine = errors.New("unexpected line")
	errHunkHeader     = errors.New("malformed hunk header")
	errHunkLength     = errors.New("hunk lines don't match its header")
	errPath           = errors.New("malformed path")
	errNoPath         = errors.New("file has no path")
)

// ParseDiff reads the output of
//
//	git diff --no-color --no-ext-diff --no-textconv -U0 -M --src-prefix=a/ --dst-prefix=b/
//
// into the files it changes, in the order git lists them. Context lines are
// accepted but not needed.
func ParseDiff(r io.Reader) ([]File, error) {
	var p parser
	reader := bufio.NewReader(r)
	for n := 1; ; n++ {
		line, readErr := reader.ReadString('\n')
		if line != "" {
			if err := p.line(strings.TrimSuffix(line, "\n")); err != nil {
				return nil, fmt.Errorf("parsing diff at line %d: %w", n, err)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("reading diff: %w", readErr)
		}
	}
	if err := p.endFile(); err != nil {
		return nil, fmt.Errorf("parsing diff at end: %w", err)
	}
	return p.files, nil
}

type parser struct {
	files []File
	file  *fileParser
}

type fileParser struct {
	status           FileStatus
	binary           bool
	gitOld, gitNew   string
	fromOld, fromNew string
	minusOld         string
	plusNew          string
	devNullOld       bool
	devNullNew       bool
	hunks            []Hunk
	ids              map[HunkID]int
	hunk             *hunkParser
	path             string
}

type hunkParser struct {
	hunk     Hunk
	oldLeft  int
	newLeft  int
	contents hash.Hash
}

func (p *parser) line(line string) error {
	if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
		if err := p.endFile(); err != nil {
			return fmt.Errorf("starting next file: %w", err)
		}
		before, after, err := splitGitPaths(rest)
		if err != nil {
			return fmt.Errorf("reading diff --git paths: %w", err)
		}
		p.file = &fileParser{gitOld: before, gitNew: after, ids: map[HunkID]int{}}
		return nil
	}
	f := p.file
	if f == nil {
		return errUnexpectedLine
	}
	if f.hunk != nil && (f.hunk.oldLeft > 0 || f.hunk.newLeft > 0) {
		if err := f.hunkLine(line); err != nil {
			return fmt.Errorf("reading hunk line: %w", err)
		}
		return nil
	}
	if strings.HasPrefix(line, `\`) {
		return nil
	}
	if strings.HasPrefix(line, "@@ ") {
		if err := f.startHunk(line); err != nil {
			return fmt.Errorf("starting hunk: %w", err)
		}
		return nil
	}
	if f.hunk != nil {
		return errUnexpectedLine
	}
	if err := f.header(line); err != nil {
		return fmt.Errorf("reading file header: %w", err)
	}
	return nil
}

func (p *parser) endFile() error {
	if p.file == nil {
		return nil
	}
	file, err := p.file.finish()
	if err != nil {
		return fmt.Errorf("finishing file: %w", err)
	}
	p.files = append(p.files, file)
	p.file = nil
	return nil
}

func (f *fileParser) header(line string) error {
	var err error
	switch {
	case strings.HasPrefix(line, "new file mode "):
		f.status = FileAdded
	case strings.HasPrefix(line, "deleted file mode "):
		f.status = FileDeleted
	case strings.HasPrefix(line, "rename from "):
		f.status = FileRenamed
		f.fromOld, err = unquote(strings.TrimPrefix(line, "rename from "))
	case strings.HasPrefix(line, "rename to "):
		f.fromNew, err = unquote(strings.TrimPrefix(line, "rename to "))
	case strings.HasPrefix(line, "copy from "):
		f.status = FileCopied
		f.fromOld, err = unquote(strings.TrimPrefix(line, "copy from "))
	case strings.HasPrefix(line, "copy to "):
		f.fromNew, err = unquote(strings.TrimPrefix(line, "copy to "))
	case strings.HasPrefix(line, "--- "):
		f.minusOld, f.devNullOld, err = sidePath(strings.TrimPrefix(line, "--- "), "a/")
	case strings.HasPrefix(line, "+++ "):
		f.plusNew, f.devNullNew, err = sidePath(strings.TrimPrefix(line, "+++ "), "b/")
	case strings.HasPrefix(line, "Binary files "), line == "GIT binary patch":
		f.binary = true
	case strings.HasPrefix(line, "@@"):
		return errHunkHeader
	}
	if err != nil {
		return fmt.Errorf("reading path: %w", err)
	}
	return nil
}

func (f *fileParser) startHunk(line string) error {
	before, after, err := parseHunkHeader(line)
	if err != nil {
		return fmt.Errorf("parsing ranges: %w", err)
	}
	if before.Count == 0 && after.Count == 0 {
		return errHunkHeader
	}
	if f.path == "" {
		f.path, _ = f.paths()
		if f.path == "" {
			return errNoPath
		}
	}
	contents := sha256.New()
	contents.Write([]byte(f.path))
	contents.Write([]byte{0})
	f.hunk = &hunkParser{
		hunk:     Hunk{Old: before, New: after},
		oldLeft:  before.Count,
		newLeft:  after.Count,
		contents: contents,
	}
	return nil
}

func (f *fileParser) hunkLine(line string) error {
	h := f.hunk
	if line == "" {
		return errHunkLength
	}
	switch line[0] {
	case '-':
		if h.oldLeft == 0 {
			return errHunkLength
		}
		h.oldLeft--
	case '+':
		if h.newLeft == 0 {
			return errHunkLength
		}
		h.newLeft--
	case ' ':
		if h.oldLeft == 0 || h.newLeft == 0 {
			return errHunkLength
		}
		h.oldLeft--
		h.newLeft--
	case '\\':
		return nil
	default:
		return errHunkLength
	}
	h.contents.Write([]byte(line))
	h.contents.Write([]byte{'\n'})
	if h.oldLeft == 0 && h.newLeft == 0 {
		f.endHunk()
	}
	return nil
}

func (f *fileParser) endHunk() {
	h := f.hunk
	id := HunkID("h" + hex.EncodeToString(h.contents.Sum(nil)[:hunkIDBytes]))
	f.ids[id]++
	if n := f.ids[id]; n > 1 {
		id = HunkID(fmt.Sprintf("%s-%d", id, n))
	}
	h.hunk.ID = id
	f.hunks = append(f.hunks, h.hunk)
}

// paths settles where the file is, preferring the most explicit header: rename
// and copy lines, then the ---/+++ lines, then the diff --git line, which
// alone is all git prints for a binary file or a mode change.
func (f *fileParser) paths() (path, oldPath string) {
	before := firstNonEmpty(f.fromOld, f.minusOld, f.gitOld)
	after := firstNonEmpty(f.fromNew, f.plusNew, f.gitNew)
	switch f.status {
	case FileAdded:
		return after, ""
	case FileDeleted:
		return before, before
	case FileStatusUnknown, FileModified, FileRenamed, FileCopied:
	}
	if f.devNullOld {
		return after, ""
	}
	if f.devNullNew {
		return before, before
	}
	return after, before
}

func (f *fileParser) finish() (File, error) {
	if f.hunk != nil && (f.hunk.oldLeft > 0 || f.hunk.newLeft > 0) {
		return File{}, errHunkLength
	}
	path, oldPath := f.paths()
	if path == "" {
		return File{}, errNoPath
	}
	status := f.status
	switch {
	case status != FileStatusUnknown:
	case oldPath == "":
		status = FileAdded
	case f.devNullNew:
		status = FileDeleted
	default:
		status = FileModified
	}
	return File{Path: path, OldPath: oldPath, Status: status, Binary: f.binary, Hunks: f.hunks}, nil
}

func parseHunkHeader(line string) (before, after Span, err error) {
	fields := strings.Fields(line)
	if len(fields) < 4 || fields[0] != "@@" || fields[3] != "@@" {
		return Span{}, Span{}, errHunkHeader
	}
	minus, ok := strings.CutPrefix(fields[1], "-")
	if !ok {
		return Span{}, Span{}, errHunkHeader
	}
	plus, ok := strings.CutPrefix(fields[2], "+")
	if !ok {
		return Span{}, Span{}, errHunkHeader
	}
	if before, err = parseSpan(minus); err != nil {
		return Span{}, Span{}, fmt.Errorf("parsing old range: %w", err)
	}
	if after, err = parseSpan(plus); err != nil {
		return Span{}, Span{}, fmt.Errorf("parsing new range: %w", err)
	}
	return before, after, nil
}

func parseSpan(text string) (Span, error) {
	startText, countText, hasCount := strings.Cut(text, ",")
	start, err := parseCount(startText)
	if err != nil {
		return Span{}, fmt.Errorf("parsing start: %w", err)
	}
	count := 1
	if hasCount {
		if count, err = parseCount(countText); err != nil {
			return Span{}, fmt.Errorf("parsing count: %w", err)
		}
	}
	return Span{Start: Line(start), Count: count}, nil
}

func parseCount(text string) (int, error) {
	if text == "" || text[0] < '0' || text[0] > '9' {
		return 0, errHunkHeader
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		// NumError's message quotes the input; its Err alone keeps values out.
		var numErr *strconv.NumError
		if errors.As(err, &numErr) {
			err = numErr.Err
		}
		return 0, fmt.Errorf("parsing number: %w", err)
	}
	return n, nil
}

// splitGitPaths reads the two paths of a "diff --git" line. Unquoted paths
// can contain spaces, so they're only recoverable when both are the same,
// which is the case whenever no rename or copy header follows to name them.
func splitGitPaths(rest string) (before, after string, err error) {
	if strings.HasPrefix(rest, `"`) {
		first, remainder, err := cutQuoted(rest)
		if err != nil {
			return "", "", fmt.Errorf("reading old path: %w", err)
		}
		second, err := unquote(strings.TrimPrefix(remainder, " "))
		if err != nil {
			return "", "", fmt.Errorf("reading new path: %w", err)
		}
		return strings.TrimPrefix(first, "a/"), strings.TrimPrefix(second, "b/"), nil
	}
	if strings.HasSuffix(rest, `"`) {
		return "", "", nil
	}
	n := (len(rest) - len("a/ b/")) / 2
	if n <= 0 || len(rest) != 2*n+len("a/ b/") {
		return "", "", nil
	}
	before, after = rest[len("a/"):len("a/")+n], rest[len("a/")+n+len(" b/"):]
	if !strings.HasPrefix(rest, "a/") || rest[len("a/")+n:len("a/")+n+len(" b/")] != " b/" || before != after {
		return "", "", nil
	}
	return before, after, nil
}

// sidePath reads the path on a ---/+++ line. Git ends the path with a tab
// when it contains a space.
func sidePath(text, prefix string) (path string, devNull bool, err error) {
	text = strings.TrimSuffix(text, "\t")
	if text == "/dev/null" {
		return "", true, nil
	}
	path, err = unquote(text)
	if err != nil {
		return "", false, fmt.Errorf("unquoting path: %w", err)
	}
	return strings.TrimPrefix(path, prefix), false, nil
}

func cutQuoted(text string) (quoted, rest string, err error) {
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			path, err := strconv.Unquote(text[:i+1])
			if err != nil {
				return "", "", fmt.Errorf("unescaping path: %w", err)
			}
			return path, text[i+1:], nil
		}
	}
	return "", "", errPath
}

// unquote reads a path git may have C-quoted; Go's escapes are a superset of
// git's, octal bytes included.
func unquote(text string) (string, error) {
	if !strings.HasPrefix(text, `"`) {
		return text, nil
	}
	path, rest, err := cutQuoted(text)
	if err != nil {
		return "", fmt.Errorf("reading quoted path: %w", err)
	}
	if rest != "" {
		return "", errPath
	}
	return path, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
