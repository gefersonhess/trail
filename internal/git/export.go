package git

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/gefersonhess/trail/internal/core"
)

// Export writes the files of commit at into dir, which must exist, so a tool
// that reads a work tree, such as a language server, sees exactly that
// commit without touching the repository or its work tree. Regular files and
// directories are written; symbolic links and submodules are left out, and so
// is any file or folder named in leaveOut, wherever it is.
func (r *Repo) Export(ctx context.Context, at core.Commit, dir string, leaveOut []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := command(ctx, r.root, "archive", "--format=tar", "--end-of-options", string(at))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("exporting commit: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("exporting commit: %w", err)
	}
	extractErr := extract(stdout, dir, leaveOut)
	if extractErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if extractErr != nil {
		return fmt.Errorf("exporting commit: %w", extractErr)
	}
	if waitErr != nil {
		return fmt.Errorf("exporting commit: %w", describe(waitErr, &stderr))
	}
	return nil
}

// extract writes a tar stream into dir. It goes through os.Root, which
// refuses any entry that would land outside dir.
func extract(r io.Reader, dir string, leaveOut []string) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("opening export directory: %w", err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("closing export directory: %w", closeErr))
		}
	}()

	archive := tar.NewReader(r)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading archive: %w", err)
		}
		name := path.Clean(header.Name)
		if isLeftOut(name, leaveOut) {
			continue
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := mkdirAll(root, name); err != nil {
				return fmt.Errorf("creating directory: %w", err)
			}
		case tar.TypeReg:
			if err := mkdirAll(root, path.Dir(name)); err != nil {
				return fmt.Errorf("creating directory: %w", err)
			}
			perm := fs.FileMode(0o644)
			if header.Mode&0o111 != 0 {
				perm = 0o755
			}
			if err := writeFile(root, name, perm, archive); err != nil {
				return fmt.Errorf("writing file: %w", err)
			}
		}
	}
}

func isLeftOut(name string, leaveOut []string) bool {
	return slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool {
		part = foldName(part)
		return slices.ContainsFunc(leaveOut, func(out string) bool { return strings.EqualFold(part, out) })
	})
}

// foldName is the same for every spelling a file system may take for one name.
// macOS's ignores case the way Unicode folds it, where the one character \ufb06
// is st, and HFS+ also skips invisible characters.
func foldName(name string) string {
	visible := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name)
	return cases.Fold().String(norm.NFKC.String(visible))
}

func mkdirAll(root *os.Root, dir string) error {
	if dir == "." || dir == "" {
		return nil
	}
	parts := strings.Split(dir, "/")
	for i := range parts {
		err := root.Mkdir(strings.Join(parts[:i+1], "/"), 0o755)
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("making directory: %w", err)
		}
	}
	return nil
}

func writeFile(root *os.Root, name string, perm fs.FileMode, content io.Reader) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("creating file: %w", err)
	}
	_, copyErr := io.Copy(f, content)
	if err := errors.Join(copyErr, f.Close()); err != nil {
		return fmt.Errorf("copying file: %w", err)
	}
	return nil
}
