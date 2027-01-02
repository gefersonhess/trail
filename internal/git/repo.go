package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gefersonhess/trail/internal/core"
)

var (
	ErrNotRepository   = errors.New("not a git repository")
	ErrUnknownRevision = errors.New("unknown revision")
	ErrNoMergeBase     = errors.New("no common history")

	errLogFields = errors.New("git log wrote an incomplete commit")
	// ErrFileNotFound means no file is at a path in a commit: nothing is
	// there, or a directory or a submodule is.
	ErrFileNotFound = errors.New("no file at that path")
)

// Exit codes git uses for the cases these functions tell apart.
const (
	// exitFatal is git's exit code for a fatal error, such as running
	// outside any repository or passing a revision that doesn't exist to a
	// command without --quiet.
	exitFatal = 128
	// exitNotFound is what rev-parse --verify --quiet returns when a revision
	// names nothing, and what merge-base returns when two commits share no
	// history.
	exitNotFound = 1
)

// Repo is a repository, read with the git command: a work tree, or a bare
// repository such as the clones trail watch keeps.
type Repo struct {
	root string
}

// Open finds the repository that contains path, which may be any directory
// inside its work tree, or a bare repository's own directory.
func Open(ctx context.Context, path string) (*Repo, error) {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return nil, ErrNotRepository
	}
	bare, err := run(ctx, path, "rev-parse", "--is-bare-repository")
	if exitCode(err) == exitFatal {
		return nil, ErrNotRepository
	}
	if err != nil {
		return nil, fmt.Errorf("finding repository root: %w", err)
	}
	what := "--show-toplevel"
	if strings.TrimSpace(string(bare)) == "true" {
		what = "--absolute-git-dir"
	}
	out, err := run(ctx, path, "rev-parse", what)
	if exitCode(err) == exitFatal {
		return nil, ErrNotRepository
	}
	if err != nil {
		return nil, fmt.Errorf("finding repository root: %w", err)
	}
	root := strings.TrimSuffix(string(out), "\n")
	if root == "" {
		return nil, ErrNotRepository
	}
	return &Repo{root: filepath.Clean(root)}, nil
}

// Root is the repository's top-level directory, or a bare repository's
// directory.
func (r *Repo) Root() string {
	return r.root
}

// Resolve turns a revision into the full hash of the commit it names. A
// revision is anything git accepts, such as:
//
//	main                  a branch
//	v1.2.0                a tag; an annotated tag resolves to its commit
//	HEAD~1                one commit before HEAD
//	origin/main^2         a merge commit's second parent
//	4be2c1d               an abbreviated hash
//
// It returns ErrUnknownRevision when rev names nothing, or names something
// that isn't a commit, such as a tree (HEAD^{tree}). rev can't be taken as an
// option: --all is just a revision that doesn't exist.
func (r *Repo) Resolve(ctx context.Context, rev string) (core.Commit, error) {
	if rev == "" {
		return "", ErrUnknownRevision
	}
	out, err := run(ctx, r.root, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if exitCode(err) == exitNotFound {
		return "", ErrUnknownRevision
	}
	if err != nil {
		return "", fmt.Errorf("resolving revision: %w", err)
	}
	return core.Commit(strings.TrimSpace(string(out))), nil
}

// MergeBase returns the newest commit that both a and b descend from. For a
// feature branch and main, that's where the branch forked, so a review that
// diffs the merge base against the branch shows only the branch's own
// changes, not what landed on main since. It returns ErrNoMergeBase when a
// and b share no history, such as an orphan branch.
func (r *Repo) MergeBase(ctx context.Context, a, b core.Commit) (core.Commit, error) {
	out, err := run(ctx, r.root, "merge-base", "--end-of-options", string(a), string(b))
	if exitCode(err) == exitNotFound {
		return "", ErrNoMergeBase
	}
	if err != nil {
		return "", fmt.Errorf("finding merge base: %w", err)
	}
	return core.Commit(strings.TrimSpace(string(out))), nil
}

// Diff lists what changed from one commit to another. The flags pin the
// output core.ParseDiff expects, whatever the user's git config says.
func (r *Repo) Diff(ctx context.Context, from, to core.Commit) ([]core.File, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := command(ctx, r.root, "diff",
		"--no-color", "--no-ext-diff", "--no-textconv", "--no-relative",
		"--submodule=short", "-U0", "-M",
		"--src-prefix=a/", "--dst-prefix=b/",
		"--end-of-options", string(from), string(to))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("diffing commits: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("diffing commits: %w", err)
	}

	files, parseErr := core.ParseDiff(stdout)
	if parseErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if parseErr != nil {
		return nil, fmt.Errorf("diffing commits: %w", parseErr)
	}
	if waitErr != nil {
		return nil, fmt.Errorf("diffing commits: %w", describe(waitErr, &stderr))
	}
	return files, nil
}

// logFormat writes logFields fields per commit.
const (
	logFormat = "tformat:%H%x00%h%x00%s%x00%an%x00%cI%x00%P"
	logFields = 6
)

// Log lists the commits reachable from to but not from from, oldest first.
// Fields and commits are separated by NUL, which a commit message can't hold.
func (r *Repo) Log(ctx context.Context, from, to core.Commit) ([]core.CommitInfo, error) {
	out, err := run(ctx, r.root, "log", "-z", "--reverse", "--no-color", "--format="+logFormat,
		"--end-of-options", string(from)+".."+string(to))
	if err != nil {
		return nil, fmt.Errorf("listing commits: %w", err)
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(out) == 0 {
		fields = nil
	}
	if len(fields)%logFields != 0 {
		return nil, fmt.Errorf("listing commits: %w", errLogFields)
	}
	commits := make([]core.CommitInfo, 0, len(fields)/logFields)
	for i := 0; i < len(fields); i += logFields {
		commits = append(commits, core.CommitInfo{
			ID:      core.Commit(fields[i]),
			Short:   fields[i+1],
			Subject: fields[i+2],
			Author:  fields[i+3],
			Date:    fields[i+4],
			Merge:   strings.Contains(fields[i+5], " "),
		})
	}
	return commits, nil
}

// Stat returns the size in bytes of the file at path in a commit, or
// ErrFileNotFound. path is a slash-separated path from the repository root.
func (r *Repo) Stat(ctx context.Context, at core.Commit, path string) (int64, error) {
	// Only a clean path from the root names one file: git would read "./" and
	// "../" from its working directory.
	if !fs.ValidPath(path) || strings.ContainsAny(path, "\n\r") {
		return 0, ErrFileNotFound
	}
	cmd := command(ctx, r.root, "cat-file", "--batch-check=%(objecttype) %(objectsize)")
	cmd.Stdin = strings.NewReader(string(at) + ":" + path + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("checking file at commit: %w", describe(err, &stderr))
	}
	kind, size, ok := strings.Cut(strings.TrimSpace(stdout.String()), " ")
	if kind != "blob" || !ok {
		return 0, ErrFileNotFound
	}
	n, err := strconv.ParseInt(size, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("reading file size: %w", err)
	}
	return n, nil
}

// FilesContaining lists, in path order, the files at a commit that contain
// word as a whole word.
func (r *Repo) FilesContaining(ctx context.Context, at core.Commit, word string) ([]string, error) {
	// The word follows -e, which takes the next argument as the pattern
	// whatever it looks like; at is a resolved commit, never client input.
	out, err := run(ctx, r.root, "grep", "-l", "-z", "-F", "-w", "-I", "--no-color", "-e", word, string(at), "--")
	if exitCode(err) == exitNotFound {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("searching files: %w", err)
	}
	prefix := string(at) + ":"
	files := []string{}
	for _, name := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		files = append(files, strings.TrimPrefix(name, prefix))
	}
	return files, nil
}

// ReadFile returns a file's contents at a commit. path is relative to the
// repository root.
func (r *Repo) ReadFile(ctx context.Context, at core.Commit, path string) ([]byte, error) {
	out, err := run(ctx, r.root, "cat-file", "blob", string(at)+":"+path)
	if err != nil {
		return nil, fmt.Errorf("reading file at commit: %w", err)
	}
	return out, nil
}

// Generated reports which of paths .gitattributes at a commit marks
// linguist-generated, as GitHub does to fold them in a pull request's diff.
// Reading the attributes at the commit, not from a working tree, works in a
// bare clone too.
func (r *Repo) Generated(ctx context.Context, at core.Commit, paths []string) (map[string]bool, error) {
	generated := map[string]bool{}
	if len(paths) == 0 {
		return generated, nil
	}
	cmd := command(ctx, r.root, "check-attr", "-z", "--stdin", "--source="+string(at), "linguist-generated")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := runCommand(cmd); err != nil {
		return nil, fmt.Errorf("reading attributes: %w", err)
	}
	// -z prints path, attribute, value, each ending in NUL.
	fields := strings.Split(stdout.String(), "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		if value := fields[i+2]; value == "set" || value == "true" {
			generated[fields[i]] = true
		}
	}
	return generated, nil
}

func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runWith(ctx, dir, nil, args...)
}

func runWith(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	cmd := command(ctx, dir, args...)
	cmd.Env = append(cmd.Env, env...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := runCommand(cmd); err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

func runCommand(cmd *exec.Cmd) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return describe(err, &stderr)
	}
	return nil
}

func command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	//nolint:gosec // G204: the program is always git; client input only reaches it after --end-of-options or -e, or as commit:path.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.quotePath=true", "--no-pager"}, args...)...)
	cmd.Env = environment(os.Environ())
	return cmd
}

// environment drops inherited GIT_* variables, which could point git at a
// different repository than the one asked for, such as when the server runs
// from a git hook.
func environment(inherited []string) []string {
	env := make([]string, 0, len(inherited)+2)
	for _, kv := range inherited {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
}

type commandError struct {
	err    error
	stderr string
}

func (e *commandError) Error() string {
	if e.stderr == "" {
		return fmt.Sprintf("git: %v", e.err)
	}
	return fmt.Sprintf("git: %v: %s", e.err, e.stderr)
}

func (e *commandError) Unwrap() error {
	return e.err
}

func describe(err error, stderr *bytes.Buffer) error {
	return &commandError{err: err, stderr: strings.TrimSpace(stderr.String())}
}

func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return 0
}
